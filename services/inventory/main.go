package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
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

const serviceName = "inventory-svc"

var (
	requestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "app_requests_total",
		Help: "Total requests handled by inventory-svc.",
	}, []string{"endpoint", "status"})

	workErrorsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "app_work_errors_total",
		Help: "Total errors injected in inventory-svc.",
	})

	requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "app_request_duration_seconds",
		Help:    "Latency of inventory-svc requests.",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"endpoint"})
)

func initTracer(ctx context.Context) (*sdktrace.TracerProvider, error) {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" {
		endpoint = "alloy:4317"
	}
	conn, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	exp, err := otlptracegrpc.New(ctx, otlptracegrpc.WithGRPCConn(conn))
	if err != nil {
		return nil, err
	}
	res, err := resource.New(ctx, resource.WithAttributes(
		semconv.ServiceName(serviceName),
		semconv.ServiceVersion("1.0.0"),
		semconv.DeploymentEnvironment("demo"),
	))
	if err != nil {
		return nil, err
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

// doCPUWork burns some CPU doing SHA-256 hashes — generates a "cpu.hash" span.
func doCPUWork(ctx context.Context, iterations int) {
	tr := otel.Tracer(serviceName)
	_, span := tr.Start(ctx, "cpu.hash",
		trace.WithAttributes(attribute.Int("iterations", iterations)))
	defer span.End()
	h := sha256.New()
	buf := make([]byte, 1024)
	for i := 0; i < iterations; i++ {
		rand.Read(buf)
		h.Write(buf)
	}
	_ = hex.EncodeToString(h.Sum(nil))
}

// handleReserve is the terminal call in the chain.
// 2% error injection, 5% heavy-tail latency.
func handleReserve(w http.ResponseWriter, r *http.Request) {
	tr := otel.Tracer(serviceName)
	ctx, span := tr.Start(r.Context(), "GET /reserve")
	defer span.End()

	start := time.Now()
	sku := r.URL.Query().Get("sku")
	if sku == "" {
		sku = "SKU-UNKNOWN"
	}
	span.SetAttributes(attribute.String("inventory.sku", sku))

	// Base latency: 30-80ms
	delay := time.Duration(30+rand.Intn(50)) * time.Millisecond

	// 5% heavy tail
	heavyTail := rand.Float64() < 0.05
	if heavyTail {
		delay += time.Duration(500+rand.Intn(400)) * time.Millisecond
		span.SetAttributes(attribute.Bool("heavy_tail", true))
	}

	select {
	case <-time.After(delay):
	case <-ctx.Done():
		span.SetStatus(codes.Error, "context cancelled")
		http.Error(w, "cancelled", http.StatusRequestTimeout)
		return
	}

	// Light CPU work
	doCPUWork(ctx, 50+rand.Intn(150))

	// 2% error injection.
	// NOTE PEDAGÓGICA: el log y la respuesta HTTP son intencionalmente VAGOS.
	// La causa real ("out_of_stock for SKU-X") solo está en los span attributes
	// de Jaeger — eso fuerza al ingeniero a usar la traza para diagnosticar.
	if rand.Float64() < 0.02 {
		realCause := fmt.Sprintf("out_of_stock for %s", sku)
		err := fmt.Errorf("internal error")
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		// Causa real escondida en los tags del span:
		span.SetAttributes(
			attribute.String("error.reason", "out_of_stock"),
			attribute.String("error.detail", realCause),
		)
		workErrorsTotal.Inc()
		logJSON(ctx, "ERROR", "operation failed",
			map[string]any{"sku": sku})
		requestsTotal.WithLabelValues("/reserve", "500").Inc()
		requestDuration.WithLabelValues("/reserve").Observe(time.Since(start).Seconds())
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	reservationID := fmt.Sprintf("res_%d", rand.Int63())
	span.SetAttributes(
		attribute.String("inventory.reservation_id", reservationID),
		attribute.Int("http.status_code", 200),
	)
	logJSON(ctx, "INFO", "reservation created",
		map[string]any{"sku": sku, "reservation_id": reservationID, "heavy_tail": heavyTail})

	requestsTotal.WithLabelValues("/reserve", "200").Inc()
	requestDuration.WithLabelValues("/reserve").Observe(time.Since(start).Seconds())

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"reservation_id": reservationID,
		"sku":            sku,
	})
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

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
	mux.HandleFunc("/reserve", handleReserve)
	mux.HandleFunc("/healthz", handleHealth)
	mux.Handle("/metrics", promhttp.Handler())

	// Extract W3C trace context from incoming requests.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := otel.GetTextMapPropagator().Extract(r.Context(),
			propagation.HeaderCarrier(r.Header))
		mux.ServeHTTP(w, r.WithContext(ctx))
	})

	addr := ":8082"
	log.Printf("%s listening on %s", serviceName, addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
