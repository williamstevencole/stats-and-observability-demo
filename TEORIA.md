# Observabilidad y Estadísticas en Sistemas Distribuidos

> **Curso:** CCC309 — Concurrencia y Sistemas Distribuidos
> **Tema:** Stats, Metrics & Observability en Entornos Distribuidos
> **Documento:** Fundamentos teóricos para la exposición + laboratorio

---

## Tabla de Contenidos

1. [El Paradigma de la Observabilidad vs. Monitoreo](#1-el-paradigma-de-la-observabilidad-vs-monitoreo)
2. [Los Tres Pilares de la Telemetría (MELT)](#2-los-tres-pilares-de-la-telemetría-melt)
3. [El Costo de Rendimiento (Overhead Teórico)](#3-el-costo-de-rendimiento-overhead-teórico)
4. [Arquitectura del Stack de Observabilidad](#4-arquitectura-del-stack-de-observabilidad)
5. [Glosario rápido](#5-glosario-rápido)

---

## 1. El Paradigma de la Observabilidad vs. Monitoreo

### 1.1 Definiciones formales

| Concepto | Definición | Pregunta que responde |
|----------|------------|------------------------|
| **Monitoreo (Monitoring)** | Proceso de **recolectar, agregar y alertar** sobre un conjunto **predefinido** de métricas que describen el estado conocido del sistema. | *"¿Está el sistema funcionando como esperaba?"* |
| **Observabilidad (Observability)** | Propiedad de un sistema que permite **inferir su estado interno** a partir únicamente de sus **salidas externas** (telemetría). Concepto importado de la **Teoría de Control** (Kalman, 1960). | *"¿Por qué el sistema se comporta así, incluso si nunca lo había visto antes?"* |

> **Idea clave:** El monitoreo te dice **qué** está roto. La observabilidad te ayuda a entender **por qué** está roto, incluyendo fallos que **nunca anticipaste** (los famosos *unknown unknowns*).

### 1.2 ¿Por qué el monitoreo tradicional (polling) es insuficiente?

El monitoreo clásico se basa en **polling** periódico de métricas del host:

- Cada N segundos se consulta CPU, RAM, disco, red.
- Se compara con umbrales fijos (`CPU > 80%` → alerta).
- Funciona bien en un **monolito** corriendo en un solo servidor.

**El problema en sistemas distribuidos y concurrentes:**

1. **Explosión de cardinalidad.** Con 50 microservicios × N réplicas × M endpoints, los umbrales fijos por host pierden sentido. Una réplica al 90% de CPU puede ser normal si las demás están al 20%.
2. **Fallos parciales (partial failures).** En distribuido, un nodo puede responder lento, otro caerse, otro corromper datos. El polling de CPU no detecta una **latencia P99 degradada** en una sola ruta del grafo de llamadas.
3. **Estados emergentes.** Race conditions, deadlocks entre hilos, contención de locks distribuidos, *cascading failures*: ninguno se ve en un gauge de CPU.
4. **Frecuencia insuficiente.** El polling cada 15-60s pierde *spikes* de microsegundos que sí matan SLOs.
5. **Unknown unknowns.** No puedes alertar sobre lo que no pensaste en medir. La observabilidad permite **explorar** datos de alta cardinalidad después de que ocurre el incidente.

### 1.3 Las propiedades de un sistema observable

Un sistema es observable si, dadas sus salidas (logs, métricas, trazas), un ingeniero puede:

- **Reconstruir** el camino exacto de cualquier petición.
- **Correlacionar** eventos entre nodos, hilos y servicios.
- **Formular y responder** preguntas arbitrarias (no pre-codificadas) sobre el comportamiento del sistema.

---

## 2. Los Tres Pilares de la Telemetría (MELT)

**MELT** = **M**etrics, **E**vents, **L**ogs, **T**races. Tradicionalmente se habla de tres pilares: Métricas, Logs y Trazas (los Events suelen agruparse con Logs).

### 2.1 Métricas (Metrics)

Series temporales numéricas agregadas. Baratas de almacenar, óptimas para alertas y dashboards.

Estructura típica: `<nombre>{<etiqueta1>=<valor>, ...} <valor numérico> <timestamp>`

```
http_requests_total{method="POST", status="200", route="/api/process"} 1532 @ 1718220000
```

#### Tipos de métricas

| Tipo | Descripción | Ejemplo | Operación típica |
|------|-------------|---------|------------------|
| **Counter** | Valor monótonamente creciente (solo sube, o se resetea a 0). | Total de peticiones HTTP, errores acumulados. | `rate()` para obtener req/s. |
| **Gauge** | Valor que sube y baja libremente. | Hilos activos, memoria usada, conexiones abiertas. | Lectura directa, `avg()`, `max()`. |
| **Histogram** | Distribución de valores en **buckets** preconfigurados. El cliente acumula conteos por bucket. | Latencia de peticiones, tamaño de payloads. | `histogram_quantile(0.99, ...)` → P99. |
| **Summary** | Similar a histogram pero calcula los **percentiles en el cliente**. No se pueden agregar entre instancias. | Latencia local sin agregación. | Lectura directa de cuantiles. |

> **En concurrencia:** un `Gauge` de hilos en estado *RUNNABLE* vs *BLOCKED* permite detectar contención. Un `Histogram` del tiempo en cola de un worker pool revela saturación antes que la CPU lo refleje.

#### Modelos de recolección: Pull vs Push

- **Pull (Prometheus):** el servidor *scrapea* un endpoint `/metrics` HTTP del cliente cada N segundos. Ventaja: descubrimiento de servicios y health implícito.
- **Push (StatsD, OTLP push):** el cliente empuja métricas hacia un agregador. Ventaja: batch jobs cortos que no viven lo suficiente para ser scrapeados.

### 2.2 Logs

Registro de **eventos discretos** ocurridos en el sistema. A diferencia de las métricas (agregadas), los logs son **alta cardinalidad** y conservan el detalle.

#### Logs estructurados (JSON)

```json
{
  "timestamp": "2026-06-12T14:32:01.123456789Z",
  "level": "ERROR",
  "service": "image-processor",
  "thread_id": 47,
  "trace_id": "a3f2c8e1b9d4...",
  "span_id": "1c2d3e4f...",
  "message": "Failed to decode image",
  "image_id": "img_8821",
  "error": "InvalidJpegHeader"
}
```

Ventajas sobre los logs en texto plano:
- **Parseables** sin regex frágiles.
- **Indexables** por campo (search por `trace_id`, por `level`, etc.).
- **Correlacionables** con métricas y trazas vía `trace_id` y `span_id`.

#### El problema de los relojes distribuidos

En un sistema distribuido **no existe un reloj global**. Cada nodo tiene su propio reloj físico con *clock skew* (deriva). Si dos nodos loguean el mismo evento, sus timestamps pueden estar desordenados.

**Soluciones prácticas:**

1. **Timestamps de alta precisión (nanosegundos)** + sincronización NTP/PTP. Reduce el desorden a milisegundos en LAN.
2. **Relojes lógicos (Lamport, vector clocks)** para establecer relaciones *happened-before* sin depender del reloj físico.
3. **Trace IDs y Span IDs** que reconstruyen el orden causal de eventos vía el contexto de propagación, **no** vía timestamps.

### 2.3 Trazas (Traces)

Una **traza** representa el ciclo de vida completo de una petición a través de **múltiples servicios, hilos y procesos**.

#### Anatomía

- **Trace:** árbol de spans con un único `trace_id`.
- **Span:** unidad atómica de trabajo. Cada span tiene:
  - `span_id` único.
  - `parent_span_id` (NULL para el root span).
  - `trace_id` compartido por toda la traza.
  - `start_time`, `end_time` → duración.
  - `attributes` (k/v): método HTTP, ruta, DB query, etc.
  - `events`: marcadores temporales dentro del span (logs estructurados).
  - `status`: OK / ERROR.

```
trace_id = abc123
└── span: HTTP POST /api/process            (root, 250ms)
    ├── span: auth.validate_token            (5ms)
    ├── span: db.query SELECT user           (12ms)
    ├── span: image.decode                   (80ms)   ← thread #1
    ├── span: image.resize                   (95ms)   ← thread #2
    └── span: s3.upload                      (45ms)
```

#### Propagación de contexto (Context Propagation)

Para que una traza atraviese servicios y red, el `trace_id` y `span_id` viajan como **headers HTTP** (W3C Trace Context: `traceparent`, `tracestate`) o equivalentes en gRPC / colas de mensajes.

En sistemas concurrentes esto incluye también:
- Propagación entre **hilos** (`ThreadLocal`, `AsyncLocal`, contextos de coroutines).
- Propagación a **goroutines / tasks** vía `context.Context` (Go), `Activity.Current` (.NET), `Span.current()` (Java).

#### Sampling

Capturar el 100% de las trazas en producción es caro. Estrategias:

- **Head-based sampling:** decisión al inicio (ej. 1% de las trazas).
- **Tail-based sampling:** decisión al final, conservando trazas que tuvieron errores o alta latencia.

### 2.4 ¿Cómo se complementan los tres pilares?

| Vas a... | Empieza por... | Profundiza con... |
|----------|----------------|--------------------|
| Detectar que algo falla | **Métricas** (alertas sobre SLOs). | Trazas para encontrar el span lento; Logs para el detalle. |
| Entender una petición específica | **Trazas** (filtra por `trace_id`). | Logs de cada span; Métricas del nodo en ese momento. |
| Debuggear un error puntual | **Logs** (`level=ERROR`). | Traza completa para ver qué la disparó; Métricas para ver si es sistémico. |

> **Regla práctica:** un buen stack de observabilidad permite saltar **entre los tres pilares** desde un mismo punto (correlación por `trace_id`).

---

## 3. El Costo de Rendimiento (Overhead Teórico)

Emitir telemetría **no es gratis**. Cada métrica incrementada, cada log serializado a JSON, cada span enviado por la red, consume:

- **CPU** (serialización, compresión, formato de timestamps).
- **Memoria** (buffers de envío, batching).
- **I/O de red** (envíos al agente recolector).
- **Bloqueo en secciones críticas** (un counter atómico contenido por miles de hilos genera *cache line bouncing*).

### 3.1 Modelado con la Ley de Amdahl

La **Ley de Amdahl** modela el *speedup* máximo alcanzable al paralelizar un programa:

$$
S(p) = \frac{1}{f + \frac{1 - f}{p}}
$$

donde:

- $S(p)$ = speedup teórico con $p$ procesadores.
- $f$ = **fracción serial** del programa (no paralelizable), $0 \le f \le 1$.
- $1 - f$ = fracción paralelizable.
- $p$ = número de procesadores / hilos.

#### Caso límite

Cuando $p \to \infty$:

$$
S_{\max} = \lim_{p \to \infty} S(p) = \frac{1}{f}
$$

Es decir, **la fracción serial impone un techo duro** al speedup, sin importar cuántos núcleos agregues.

#### Aplicación a la telemetría

Cuando instrumentamos la aplicación, **la captura y serialización de telemetría se ejecuta dentro de cada hilo trabajador**. Esa porción de trabajo:

- Es **secuencial dentro del hilo** (no se paraleliza con el trabajo útil).
- A menudo requiere **sincronización** (lock en el exportador, contención en el buffer).

Por lo tanto, instrumentar **aumenta $f$**, la fracción serial efectiva del sistema. Sea $f_0$ la fracción serial original y $\Delta f$ el incremento por telemetría:

$$
f' = f_0 + \Delta f
$$

$$
S'(p) = \frac{1}{f_0 + \Delta f + \frac{1 - f_0 - \Delta f}{p}}
$$

#### Ejemplo numérico

Supón un programa con $f_0 = 0.05$ (5% serial). En 16 hilos:

$$
S(16) = \frac{1}{0.05 + \frac{0.95}{16}} \approx \frac{1}{0.05 + 0.0594} \approx 9.14
$$

Si la instrumentación añade $\Delta f = 0.03$ (3% serial extra):

$$
S'(16) = \frac{1}{0.08 + \frac{0.92}{16}} \approx \frac{1}{0.08 + 0.0575} \approx 7.27
$$

→ **Pérdida de ~20% del speedup** solo por instrumentar. Y a 64 hilos la pérdida relativa crece.

### 3.2 Implicaciones de ingeniería

1. **Batching y async export:** acumula spans/métricas en buffers y envíalos en lotes asíncronos para sacar la serialización del *hot path*.
2. **Sampling agresivo en trazas de alto volumen.**
3. **Cardinalidad controlada en métricas:** una etiqueta con `user_id` explota el cardinal y mata Prometheus.
4. **Estructuras lock-free** (counters atómicos, ring buffers) para reducir contención.
5. **Compresión** (gzip, zstd) al exportar OTLP por red.

> **Conclusión:** observar es una inversión. La Ley de Amdahl nos da la **herramienta cuantitativa** para decidir cuánto observar antes de matar el rendimiento que queríamos medir.

---

## 4. Arquitectura del Stack de Observabilidad

El laboratorio usa un stack **100% open source** basado en estándares (OpenTelemetry).

### 4.1 Flujo de datos

```
┌────────────────────┐   OTLP/HTTP    ┌──────────────────┐
│  Aplicación target │ ─────────────▶ │   Grafana Alloy  │
│  (C# / Java / Go)  │   /metrics     │   (recolector)   │
│  - Concurrente     │ ◀───scrape──── │                  │
└────────────────────┘                └────────┬─────────┘
                                               │
                  ┌────────────────────────────┼────────────────────────────┐
                  │                            │                            │
                  ▼                            ▼                            ▼
         ┌────────────────┐          ┌────────────────┐          ┌────────────────┐
         │  Prometheus    │          │      Loki      │          │     Jaeger     │
         │  (métricas)    │          │     (logs)     │          │    (trazas)    │
         └────────┬───────┘          └────────┬───────┘          └────────┬───────┘
                  │                           │                           │
                  └───────────────┬───────────┴───────────────────────────┘
                                  ▼
                          ┌──────────────┐
                          │   Grafana    │
                          │  (dashboard) │
                          └──────────────┘
```

### 4.2 Rol de cada componente

| Componente | Rol | Por qué se eligió |
|------------|-----|-------------------|
| **Aplicación target** | Servicio instrumentado que ejecuta tareas concurrentes (procesamiento de imágenes, hilos en paralelo o peticiones de red). | Genera carga real con concurrencia para ver MELT en acción. |
| **Grafana Alloy** | Agente recolector unificado (sucesor de Grafana Agent). Recibe OTLP, scrapea `/metrics`, parsea logs y los enruta a cada backend. | Un único agente para los 3 pilares. Reduce sidecars. |
| **Prometheus** | TSDB para almacenamiento a largo plazo de métricas numéricas. Lenguaje de consulta: PromQL. | Estándar de facto. Modelo pull, ideal para descubrimiento de servicios. |
| **Loki** | Motor de logs indexado por **etiquetas** (no por contenido completo). Inspirado en el modelo de Prometheus. | Mucho más barato que ElasticSearch para logs estructurados. |
| **Jaeger** | Backend de trazas distribuidas. Visualiza spans en cascada (waterfall). | Madurez, compatible con OTLP, UI clara para árboles de spans. |
| **Grafana** | Dashboard unificado. Permite **correlación cruzada**: clic en un span de Jaeger → logs de Loki en ese rango → métrica de saturación de Prometheus. | Único panel de vidrio (*single pane of glass*). |

### 4.3 OpenTelemetry como puente

**OpenTelemetry (OTel)** es la especificación CNCF que define:

- **API:** cómo el código instrumenta (crea spans, emite métricas).
- **SDK:** implementación por lenguaje.
- **OTLP (OpenTelemetry Protocol):** protocolo de cable (gRPC/HTTP+protobuf) para transportar telemetría.

> Gracias a OTel, la aplicación es **agnóstica del backend**. Mañana cambias Jaeger por Tempo y el código no se toca.

### 4.4 La demo de correlación (el "wow moment")

El objetivo de la demo en vivo (25 min en la rúbrica) es mostrar el flujo:

1. Se ejecuta carga concurrente sobre la app.
2. En Grafana se ve un **pico de latencia P99** (Prometheus).
3. Se hace clic en ese instante → se abre la **traza fallida** en Jaeger.
4. Se localiza el **span rojo** (error o lento).
5. Desde ese span, se saltan a los **logs de Loki** filtrados por `trace_id` en esa ventana.
6. Se observa la **métrica de saturación** (CPU, threads bloqueados) en el mismo timestamp.

Esto demuestra los tres pilares **correlacionados**, no aislados.

---

## 5. Glosario rápido

| Término | Definición |
|---------|------------|
| **SLO / SLI / SLA** | *Service Level Objective / Indicator / Agreement.* Objetivos de calidad medibles. |
| **RED** | *Rate, Errors, Duration.* Métricas clave para servicios request-driven. |
| **USE** | *Utilization, Saturation, Errors.* Métricas clave para recursos (CPU, disco, red). |
| **Cardinalidad** | Número de combinaciones únicas de etiquetas en una métrica. Alta cardinalidad rompe TSDBs. |
| **Scrape** | Acción de Prometheus de hacer GET al endpoint `/metrics` de un target. |
| **Span** | Unidad atómica de trabajo dentro de una traza. |
| **Context propagation** | Mecanismo para pasar `trace_id`/`span_id` entre servicios, hilos y procesos. |
| **TSDB** | *Time Series Database.* Optimizada para escritura masiva append-only y queries por rango temporal. |
| **OTLP** | *OpenTelemetry Protocol.* Protocolo estándar de transporte de telemetría. |
| **Cold path / Hot path** | El *hot path* es el código crítico en latencia; la telemetría debe salir de ahí cuanto antes. |

---

## Mapeo Teoría ↔ Rúbrica

| Pregunta esperada por el docente | Sección de este documento |
|----------------------------------|---------------------------|
| ¿Por qué observabilidad ≠ monitoreo? | §1.1, §1.2 |
| Diferencia entre Counter, Gauge, Histogram | §2.1 |
| ¿Por qué logs estructurados y no texto? | §2.2 |
| ¿Cómo se mantiene el orden causal sin reloj global? | §2.2 (relojes distribuidos), §2.3 (trace context) |
| Anatomía de un span y propagación de contexto | §2.3 |
| Sustentar matemáticamente el overhead | §3.1 (Ley de Amdahl aplicada) |
| Justificar la elección del stack | §4.2 |
| Demostrar correlación en vivo | §4.4 |
