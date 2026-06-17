package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const serviceName = "orders-svc"

// ===================== MÉTRICAS PROMETHEUS =====================
// Counter, Histogram, Gauge — los tres tipos vistos en teoría.

var (
	requestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "app_requests_total",
		Help: "Total de peticiones procesadas por orders-svc.",
	}, []string{"endpoint", "status"})

	workErrorsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "app_work_errors_total",
		Help: "Total de errores que ocurrieron dentro de los workers.",
	})

	requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "app_request_duration_seconds",
		Help:    "Duración de las peticiones HTTP.",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"endpoint"})

	workDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "app_work_duration_seconds",
		Help:    "Duración de cada unidad de trabajo concurrente.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
	})

	activeWorkers = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "app_active_workers",
		Help: "Número de goroutines (workers) actualmente en ejecución.",
	})
)

var activeCount int64

// ===================== INICIALIZACIÓN DE OPENTELEMETRY =====================

func initTracer(ctx context.Context) (*sdktrace.TracerProvider, error) {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" {
		endpoint = "alloy:4317"
	}

	conn, err := grpc.NewClient(endpoint,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("grpc dial: %w", err)
	}

	exp, err := otlptracegrpc.New(ctx, otlptracegrpc.WithGRPCConn(conn))
	if err != nil {
		return nil, fmt.Errorf("otlp exporter: %w", err)
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(serviceName),
			semconv.ServiceVersion("2.0.0"),
			semconv.DeploymentEnvironment("demo"),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("resource: %w", err)
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp, sdktrace.WithBatchTimeout(2*time.Second)),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	return tp, nil
}

// ===================== LOGGER ESTRUCTURADO CON TRACE CONTEXT =====================

func logJSON(ctx context.Context, level, msg string, fields map[string]any) {
	sc := trace.SpanContextFromContext(ctx)
	entry := map[string]any{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"level":     level,
		"service":   serviceName,
		"message":   msg,
	}
	if sc.IsValid() {
		entry["trace_id"] = sc.TraceID().String()
		entry["span_id"] = sc.SpanID().String()
	}
	for k, v := range fields {
		entry[k] = v
	}
	b, _ := json.Marshal(entry)
	fmt.Fprintln(os.Stdout, string(b))
}

// ===================== LLAMADA HTTP CON PROPAGACIÓN W3C =====================

// callCatalog hace una llamada HTTP REAL a catalog-svc inyectando el
// trace_id en el header traceparent. Esta función es el corazón del
// "distributed tracing" — sin ella, cada servicio tendría su propio
// trace_id desconectado.
func callCatalog(ctx context.Context, sku string) (map[string]any, error) {
	tr := otel.Tracer(serviceName)
	catalogURL := os.Getenv("CATALOG_URL")
	if catalogURL == "" {
		catalogURL = "http://catalog:8083"
	}
	url := catalogURL + "/lookup?sku=" + sku

	ctx, span := tr.Start(ctx, "http.client.catalog",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.url", url),
			attribute.String("http.method", "GET"),
		))
	defer span.End()

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}

	// THE KEY LINE: inject W3C trace context into the outgoing HTTP request.
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer resp.Body.Close()

	span.SetAttributes(attribute.Int("http.status_code", resp.StatusCode))
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		err := fmt.Errorf("catalog returned %d", resp.StatusCode)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}

	var result map[string]any
	_ = json.Unmarshal(body, &result)
	return result, nil
}

// cpuHash hace trabajo CPU-bound: hash SHA-256 en bucle.
func cpuHash(ctx context.Context, iterations int) string {
	tr := otel.Tracer(serviceName)
	_, span := tr.Start(ctx, "cpu.hash",
		trace.WithAttributes(attribute.Int("iterations", iterations)),
	)
	defer span.End()

	h := sha256.New()
	buf := make([]byte, 1024)
	for i := 0; i < iterations; i++ {
		rand.Read(buf)
		h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// runWorker ejecuta una unidad de trabajo concurrente:
//  1. llamada HTTP a catalog-svc → catalog llama a payments → payments llama a inventory
//  2. trabajo CPU local (hash SHA-256)
var skus = []string{"BOOK-001", "TSHIRT-RED", "LAPTOP-PRO", "COFFEE-MUG", "HEADPHONES", "DESK-LAMP"}

func runWorker(ctx context.Context, idx int) error {
	tr := otel.Tracer(serviceName)
	ctx, span := tr.Start(ctx, "worker.run",
		trace.WithAttributes(attribute.Int("worker.index", idx)),
	)
	defer span.End()

	start := time.Now()
	atomic.AddInt64(&activeCount, 1)
	activeWorkers.Set(float64(atomic.LoadInt64(&activeCount)))
	defer func() {
		atomic.AddInt64(&activeCount, -1)
		activeWorkers.Set(float64(atomic.LoadInt64(&activeCount)))
		workDuration.Observe(time.Since(start).Seconds())
	}()

	// Fase I/O: llamada REAL a catalog-svc (que a su vez llama a payments → inventory).
	sku := skus[rand.Intn(len(skus))]
	if _, err := callCatalog(ctx, sku); err != nil {
		workErrorsTotal.Inc()
		// Log vago a propósito: para diagnosticar hay que ir a Jaeger.
		logJSON(ctx, "ERROR", "operation failed",
			map[string]any{"worker": idx, "sku": sku})
		span.SetStatus(codes.Error, "downstream error")
		return err
	}

	// Fase CPU local
	iterations := 200 + rand.Intn(600)
	cpuHash(ctx, iterations)

	logJSON(ctx, "INFO", "worker completed",
		map[string]any{"worker": idx, "iterations": iterations, "sku": sku})
	return nil
}

// ===================== HANDLERS HTTP =====================

func handleProcess(w http.ResponseWriter, r *http.Request) {
	tr := otel.Tracer(serviceName)
	ctx, span := tr.Start(r.Context(), "POST /process")
	defer span.End()

	start := time.Now()
	nStr := r.URL.Query().Get("n")
	n, err := strconv.Atoi(nStr)
	if err != nil || n <= 0 || n > 500 {
		n = 20
	}
	span.SetAttributes(attribute.Int("workers.count", n))

	logJSON(ctx, "INFO", "process request received",
		map[string]any{"workers": n})

	var wg sync.WaitGroup
	var errCount int64
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(idx int) {
			defer wg.Done()
			if err := runWorker(ctx, idx); err != nil {
				atomic.AddInt64(&errCount, 1)
			}
		}(i)
	}
	wg.Wait()

	dur := time.Since(start)
	requestDuration.WithLabelValues("/process").Observe(dur.Seconds())

	status := "200"
	if errCount > 0 {
		status = "207"
		span.SetAttributes(attribute.Int64("workers.errors", errCount))
	}
	requestsTotal.WithLabelValues("/process", status).Inc()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"workers":     n,
		"errors":      errCount,
		"duration_ms": dur.Milliseconds(),
		"trace_id":    span.SpanContext().TraceID().String(),
		"service":     serviceName,
	})
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// ===================== MAIN =====================

func main() {
	ctx := context.Background()

	tp, err := initTracer(ctx)
	if err != nil {
		log.Fatalf("init tracer: %v", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tp.Shutdown(shutdownCtx)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/process", handleProcess)
	mux.HandleFunc("/healthz", handleHealth)
	mux.Handle("/metrics", promhttp.Handler())

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := otel.GetTextMapPropagator().Extract(r.Context(),
			propagation.HeaderCarrier(r.Header))
		mux.ServeHTTP(w, r.WithContext(ctx))
	})

	addr := ":8080"
	log.Printf("%s listening on %s", serviceName, addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
