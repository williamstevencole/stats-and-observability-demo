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

const serviceName = "payments-svc"

var (
	requestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "app_requests_total",
		Help: "Total requests handled by payments-svc.",
	}, []string{"endpoint", "status"})

	workErrorsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "app_work_errors_total",
		Help: "Total errors injected in payments-svc.",
	})

	requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "app_request_duration_seconds",
		Help:    "Latency of payments-svc requests.",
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

// callDownstream performs an HTTP GET propagating the W3C trace context.
// This is the canonical "distributed tracing" mechanism — the trace_id
// travels from caller → callee via the `traceparent` header.
func callDownstream(ctx context.Context, spanName, url string) (map[string]any, error) {
	tr := otel.Tracer(serviceName)
	ctx, span := tr.Start(ctx, spanName,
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

	// THE KEY LINE: inject trace context into HTTP headers.
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))

	client := &http.Client{Timeout: 10 * time.Second}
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
		err := fmt.Errorf("downstream returned %d: %s", resp.StatusCode, string(body))
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}

	var result map[string]any
	_ = json.Unmarshal(body, &result)
	return result, nil
}

// handleAuthorize is the middle of the chain: payments → inventory.
func handleAuthorize(w http.ResponseWriter, r *http.Request) {
	tr := otel.Tracer(serviceName)
	ctx, span := tr.Start(r.Context(), "GET /authorize")
	defer span.End()

	start := time.Now()
	amount := r.URL.Query().Get("amount")
	if amount == "" {
		amount = "100"
	}
	sku := r.URL.Query().Get("sku")
	if sku == "" {
		sku = fmt.Sprintf("SKU-%d", rand.Intn(1000))
	}
	span.SetAttributes(
		attribute.String("payments.amount", amount),
		attribute.String("payments.sku", sku),
	)

	// Light CPU work to simulate auth processing
	doCPUWork(ctx, 30+rand.Intn(100))

	// 2% pre-downstream error — causa real solo en los tags del span.
	if rand.Float64() < 0.02 {
		realCause := fmt.Sprintf("insufficient_funds amount=%s", amount)
		err := fmt.Errorf("internal error")
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		span.SetAttributes(
			attribute.String("error.reason", "insufficient_funds"),
			attribute.String("error.detail", realCause),
		)
		workErrorsTotal.Inc()
		logJSON(ctx, "ERROR", "operation failed",
			map[string]any{"amount": amount})
		requestsTotal.WithLabelValues("/authorize", "402").Inc()
		requestDuration.WithLabelValues("/authorize").Observe(time.Since(start).Seconds())
		http.Error(w, "internal error", http.StatusPaymentRequired)
		return
	}

	// Call downstream: inventory-svc
	inventoryURL := os.Getenv("INVENTORY_URL")
	if inventoryURL == "" {
		inventoryURL = "http://inventory:8082"
	}
	invResp, err := callDownstream(ctx, "http.client.inventory",
		inventoryURL+"/reserve?sku="+sku)
	if err != nil {
		// Downstream failure propagates upward — log y respuesta genéricos.
		span.SetStatus(codes.Error, "downstream error")
		workErrorsTotal.Inc()
		logJSON(ctx, "ERROR", "operation failed", nil)
		requestsTotal.WithLabelValues("/authorize", "502").Inc()
		requestDuration.WithLabelValues("/authorize").Observe(time.Since(start).Seconds())
		http.Error(w, "internal error", http.StatusBadGateway)
		return
	}

	authID := fmt.Sprintf("auth_%d", rand.Int63())
	span.SetAttributes(
		attribute.String("payments.auth_id", authID),
		attribute.Int("http.status_code", 200),
	)
	logJSON(ctx, "INFO", "payment authorized",
		map[string]any{"auth_id": authID, "amount": amount, "sku": sku})

	requestsTotal.WithLabelValues("/authorize", "200").Inc()
	requestDuration.WithLabelValues("/authorize").Observe(time.Since(start).Seconds())

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"auth_id":     authID,
		"amount":      amount,
		"reservation": invResp,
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
	mux.HandleFunc("/authorize", handleAuthorize)
	mux.HandleFunc("/healthz", handleHealth)
	mux.Handle("/metrics", promhttp.Handler())

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := otel.GetTextMapPropagator().Extract(r.Context(),
			propagation.HeaderCarrier(r.Header))
		mux.ServeHTTP(w, r.WithContext(ctx))
	})

	addr := ":8081"
	log.Printf("%s listening on %s", serviceName, addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
