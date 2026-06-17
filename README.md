# CCC309 — Demo de Observabilidad Distribuida

> Stack 100% open source con **OpenTelemetry**, **Grafana Alloy**, **Prometheus**, **Loki**, **Jaeger** y **Grafana**, aplicado a una **cadena de 4 microservicios Go concurrentes** que demuestra propagación de contexto W3C, correlación cruzada MELT y diagnóstico distribuido.

Este repositorio acompaña la exposición de la asignatura **Concurrencia y Sistemas Distribuidos (CCC309)**. Para la teoría, ver [`TEORIA.md`](./TEORIA.md).

---

## 📌 Tabla de contenidos

1. [Qué demuestra esta demo](#-qué-demuestra-esta-demo)
2. [Arquitectura del stack](#-arquitectura-del-stack)
3. [La cadena de microservicios](#-la-cadena-de-microservicios)
4. [Componentes y su finalidad](#-componentes-y-su-finalidad)
5. [Requisitos](#-requisitos)
6. [Cómo levantarlo](#-cómo-levantarlo)
7. [Interfaces gráficas — qué probar](#-interfaces-gráficas--qué-probar)
8. [Guion de la demo en vivo (25 min)](#-guion-de-la-demo-en-vivo-25-min)
9. [Estructura del proyecto](#-estructura-del-proyecto)
10. [Troubleshooting](#-troubleshooting)
11. [Cómo apagar y limpiar](#-cómo-apagar-y-limpiar)

---

## 🎯 Qué demuestra esta demo

La práctica del PDF pide instrumentar una aplicación concurrente y desplegar un stack unificado de observabilidad para demostrar **correlación cruzada entre los 3 pilares (MELT)**: una traza fallida debe llevarnos al log exacto y al pico de saturación en métricas del mismo microsegundo.

Esta versión va **un paso más allá** del PDF: en vez de una sola app, monta una **cadena lineal de 4 microservicios Go**, cada uno instrumentado con OpenTelemetry:

```
orders-svc → catalog-svc → payments-svc → inventory-svc
```

El servicio raíz (`orders-svc`) expone `POST /process?n=N` que lanza **N goroutines concurrentes**. Cada goroutine recorre la cadena completa: el `trace_id` se propaga vía el header W3C `traceparent` por los 4 servicios, generando una traza de **profundidad 5** con ~10 spans por worker.

**Errores inyectados intencionalmente vagos:**
- Cada servicio falla aleatoriamente al 2%.
- `inventory-svc` añade una "cola pesada" al 5% (latencia +500–900 ms — *heavy tail / straggler problem*).
- Los logs solo dicen `"operation failed"` y los HTTP responses `"internal error"`.
- **La causa real (`out_of_stock`, `insufficient_funds`, `sku_not_found`, etc.) vive únicamente en los span attributes de Jaeger.**

Eso fuerza al ingeniero a **usar la traza** para diagnosticar — observabilidad real, no logs verbosos.

---

## 🏗 Arquitectura del stack

```
                          ┌────────────────────────────┐
                          │   Tu navegador             │
                          │  http://localhost:8080     │
                          └─────────────┬──────────────┘
                                        │ POST /process?n=N
                                        ▼
                          ┌─────────────────────────────┐
                          │  orders-svc       :8080     │
                          │  - N goroutines concurrentes│
                          │  - lanza la cadena HTTP     │
                          └─────────────┬───────────────┘
                                        │ traceparent
                                        ▼
                          ┌─────────────────────────────┐
                          │  catalog-svc      :8083     │
                          └─────────────┬───────────────┘
                                        │ traceparent
                                        ▼
                          ┌─────────────────────────────┐
                          │  payments-svc     :8081     │
                          └─────────────┬───────────────┘
                                        │ traceparent
                                        ▼
                          ┌─────────────────────────────┐
                          │  inventory-svc    :8082     │
                          │  + heavy_tail 5%            │
                          └─────────────────────────────┘

        Cada uno de los 4 servicios emite trazas/métricas/logs:

                            OTLP gRPC   /metrics    stdout
                                │          │           │
                                ▼          ▼           ▼
                          ┌─────────────────────────────┐
                          │   Grafana Alloy   :12345    │
                          │   3 pipelines unificados    │
                          └─────┬───────┬───────┬───────┘
                                │       │       │
                          traces│metrics│  logs │
                                ▼       ▼       ▼
                       ┌────────┐ ┌─────────┐ ┌──────┐
                       │ Jaeger │ │Prometheus│ │ Loki │
                       │ :16686 │ │ :9090    │ │:3100 │
                       └───┬────┘ └────┬─────┘ └──┬───┘
                           │           │          │
                           └───────────┴──────────┘
                                       ▼
                            ┌────────────────────┐
                            │  Grafana   :3000   │
                            │  dashboard + xref  │
                            └────────────────────┘
```

---

## 🔗 La cadena de microservicios

Cada salto HTTP propaga el `trace_id` por header `traceparent` (estándar **W3C Trace Context**). Esto produce un árbol de spans único por petición:

```
orders-svc: POST /process                       (root)
├─ orders-svc: worker.run (#0)
│  ├─ orders-svc: http.client.catalog
│  │  └─ catalog-svc: GET /lookup
│  │     ├─ catalog-svc: cpu.hash
│  │     └─ catalog-svc: http.client.payments
│  │        └─ payments-svc: GET /authorize
│  │           ├─ payments-svc: cpu.hash
│  │           └─ payments-svc: http.client.inventory
│  │              └─ inventory-svc: GET /reserve
│  │                 └─ inventory-svc: cpu.hash
│  └─ orders-svc: cpu.hash
├─ orders-svc: worker.run (#1)  ...
└─ orders-svc: worker.run (#N)  ...
```

| Servicio | Endpoint | Puerto | Errores | Latencia |
|---|---|---|---|---|
| **orders-svc** | `POST /process?n=N` | 8080 | propaga upstream | ~CPU local + cadena |
| **catalog-svc** | `GET /lookup?sku=X` | 8083 | 2% `sku_not_found` | 20–100 ms |
| **payments-svc** | `GET /authorize?amount=X&sku=Y` | 8081 | 2% `insufficient_funds` | 30–130 ms |
| **inventory-svc** | `GET /reserve?sku=Y` | 8082 | 2% `out_of_stock` | 30–80 ms + **5% heavy tail (+500–900 ms)** |

> 💡 **Diagnóstico:** el span ROJO más profundo del árbol es siempre el origen del error. Los rojos en niveles superiores son víctimas de la propagación.

---

## 🧩 Componentes y su finalidad

| Servicio | Imagen | Puerto host | Para qué sirve |
|---|---|---|---|
| **orders** | Build local (`app/`) | `8080` | Punto de entrada. HTML de control + lanza N workers concurrentes. Llama a `catalog-svc`. |
| **catalog** | Build local (`services/catalog/`) | `8083` | Primer hop de la cadena. Llama a `payments-svc`. |
| **payments** | Build local (`services/payments/`) | `8081` | Segundo hop. Llama a `inventory-svc`. |
| **inventory** | Build local (`services/inventory/`) | `8082` | Terminal de la cadena. Heavy tail 5%. |
| **alloy** | `grafana/alloy:v1.5.1` | `12345`, `4317`, `4318` | **Recolector unificado**. Recibe OTLP (gRPC `4317` / HTTP `4318`), scrapea `/metrics` de los 4 servicios, y lee los logs Docker. UI en `12345`. |
| **prometheus** | `prom/prometheus:v2.55.1` | `9090` | TSDB para métricas. `remote_write` receiver. PromQL en `:9090`. |
| **loki** | `grafana/loki:3.2.1` | `3100` | Motor de logs indexado por labels. Structured metadata para `trace_id` sin inflar cardinalidad. |
| **jaeger** | `jaegertracing/all-in-one:1.62.0` | `16686`, `14250` | Backend de trazas distribuidas. UI en `:16686`. |
| **grafana** | `grafana/grafana:11.3.0` | `3000` | Dashboard unificado. Datasources provisionados. Correlación log → traza → métrica. |

> **¿Por qué Alloy y no Prometheus scrapeando directo?**
> Alloy unifica los 3 pipelines en un único proceso. En un cluster real, ahorra mantener 3 sidecars distintos.

> **¿Por qué Go?**
> Goroutines pesan ~2KB (ideal para concurrencia masiva), `context.Context` propaga el trace de forma natural, todo el ecosistema CNCF (Prom, Grafana, Loki, Jaeger, Alloy) está en Go.

---

## ⚙️ Requisitos

- **Docker** ≥ 20.10 y **Docker Compose v2** (`docker compose`).
- ~3 GB de RAM libres (4 microservicios + stack de observabilidad).
- Puertos libres en el host: `3000, 3100, 4317, 4318, 8080, 8081, 8082, 8083, 9090, 12345, 14250, 16686`.

---

## 🚀 Cómo levantarlo

Desde la raíz del proyecto:

```bash
# 1) Construir y arrancar los 9 contenedores
docker compose up -d --build

# 2) Verificar que todos están Up
docker compose ps

# 3) (opcional) seguir logs de un servicio
docker compose logs -f orders
```

La primera vez tarda ~2–3 min porque se compilan los **4 binarios Go** y se descarga la cadena de imágenes del stack.

Cuando todo esté arriba, abre **http://localhost:8080**. Verás el dashboard de control con sliders para configurar la carga.

---

## 🖥 Interfaces gráficas — qué probar

### 1) Dashboard de la demo — http://localhost:8080

Tema oscuro, layout en tarjetas, con 3 sliders configurables:

- **Workers** (1–200): cuántas goroutines concurrentes lanza cada petición.
- **Burst** (1–20): cuántas peticiones HTTP en paralelo por disparo.
- **Duración Auto-load** (5–120 s): cuánto tiempo dispara ráfagas continuas.

Y 2 botones:

- **⚡ Disparar 1 vez** — una sola ráfaga (instantánea).
- **🔁 Auto-load** — ráfagas cada 1.5s durante la duración elegida, con barra de progreso.

**Panel de resultados en vivo:**
- Stats: trazas totales / OK / con errores / latencia promedio.
- Lista de los últimos `trace_id` con badge OK/ERROR y **enlace directo a Jaeger** para cada uno.

### 2) Grafana — http://localhost:3000

Usuario `admin` / contraseña `admin` (también acceso anónimo como Admin).

Dashboard provisionado: **"CCC309 — Observabilidad Distribuida (orders → catalog → payments → inventory)"**

Paneles:
- **Stat cards** (arriba): Request rate, Error rate, P95 latency, Active workers.
- **Time series**: latencia P50/P95/P99, throughput por status, gauge de workers, distribución de duración de worker.
- **Throughput por servicio**: una línea por cada uno de los 4 microservicios.
- **Tasa de errores por servicio**: para identificar qué servicio falla más.
- **Logs (Loki)**: panel con `{service=~"orders-svc|catalog-svc|payments-svc|inventory-svc"}` para ver los logs JSON de toda la cadena correlacionados.

**Para probar la correlación cruzada:**
- Expande un log con `level=ERROR` → copia el `trace_id` → pégalo en Jaeger.
- O usa **Explore** con datasource Loki:
  ```logql
  {service=~"orders-svc|catalog-svc|payments-svc|inventory-svc"} | json | trace_id="<EL_ID>"
  ```

### 3) Jaeger — http://localhost:16686

- **Service**: cualquiera de los 4 (`orders-svc`, `catalog-svc`, `payments-svc`, `inventory-svc`).
- **Find Traces** → verás la cascada de spans coloreada por servicio.
- **Min Duration**: filtra por percentil (`700ms` ≈ P99 stragglers, `400ms` ≈ P95).
- **Tags**: `error=true` para trazas fallidas.
- **Compare**: pega 2 trace_ids para diff de performance.

**Cómo diagnosticar un fallo:**
1. Abre una traza con spans rojos.
2. Busca **el span rojo más profundo** (más indentado a la derecha) — ese es el origen.
3. Clic en él → mira los **Tags** abajo:
   - `error.reason`: categoría (`out_of_stock`, `sku_not_found`, `insufficient_funds`).
   - `error.detail`: detalle con el dato específico (qué SKU, qué amount).
   - `otel.status_description`: solo dice "internal error" — confirma que sin la traza estarías a ciegas.

### 4) Prometheus — http://localhost:9090

PromQL útil:

```promql
# Throughput total
sum(rate(app_requests_total[1m]))

# Throughput por servicio
sum(rate(app_requests_total[1m])) by (job)

# P99 latency
histogram_quantile(0.99, sum(rate(app_request_duration_seconds_bucket[5m])) by (le))

# P95 latency por servicio
histogram_quantile(0.95, sum(rate(app_request_duration_seconds_bucket[5m])) by (le, job))

# Workers concurrentes (gauge)
app_active_workers

# Tasa de errores por servicio
rate(app_work_errors_total[1m])
```

### 5) Alloy — http://localhost:12345

- **Components**: ves los 3 pipelines (`otelcol.receiver.otlp`, `prometheus.scrape`, `loki.source.docker`).
- **Graph**: visualiza el flujo de datos entre componentes — útil para explicar al docente.

---

## 🎬 Guion de la demo en vivo (25 min)

| Min | Acción | Pantalla |
|---|---|---|
| 0–3 | `docker compose up -d --build` y `docker compose ps` con los **9 contenedores Up**. | Terminal |
| 3–5 | Abrir **App** (`:8080`) y mostrar la cadena visual `orders → catalog → payments → inventory`. Disparar 1 vez con Workers=10 para verificar respuesta. | Navegador |
| 5–7 | Abrir **Alloy** (`:12345`) → **Graph**. Explicar los 3 pipelines unificados. | Navegador |
| 7–9 | Abrir **Grafana** → dashboard provisionado. Mostrar paneles vacíos: explicar RED + saturación + paneles por servicio. | Navegador |
| 9–13 | En la App: **Auto-load 30s** con Workers=40, Burst=3. Volver a Grafana. Ver paneles llenándose en tiempo real. Refresh cada 5s. | Navegador (split) |
| 13–16 | Abrir **Jaeger** → Service `orders-svc` → Find Traces. Mostrar **una traza limpia**: cascada de 4 servicios, depth 5, ~30 spans. Las N barras `worker.run` paralelas demuestran concurrencia. | Navegador |
| 16–19 | En Jaeger: filtrar `Min Duration: 700ms`. Abrir un **straggler**. Mostrar que el CPU es microsegundos pero `inventory-svc` ocupa todo el ancho → clic en su span → tag `heavy_tail: true`. **Diagnosticar el problema en 10 segundos.** | Navegador |
| 19–22 | Filtrar `Tags: error=true`. Abrir una **traza con error**. Identificar **el span rojo más profundo** = el origen. Clic en él → mostrar `error.reason` y `error.detail` en los tags. Sin la traza, el log solo dice "operation failed". | Navegador |
| 22–25 | **El momento clave (correlación cruzada).** Copiar el `trace_id` de la traza fallida → Grafana **Explore** → datasource Loki → query: `{service=~"orders-svc\|catalog-svc\|payments-svc\|inventory-svc"} \| json \| trace_id="<id>"`. Mostrar logs de los 4 servicios para esa única petición. Luego al gauge `app_active_workers` en el mismo timestamp → saturación. | Navegador |

**Cierre (frase final recomendada):**
> "El sistema es **observable** según la definición formal de Kalman: puedo inferir el estado interno completo en cualquier instante usando solo las salidas externas (telemetría). Sin observabilidad distribuida, el log 'operation failed' habría sido inútil. Con los 3 pilares correlacionados por `trace_id`, en 30 segundos sé **en qué servicio**, **en qué worker**, **con qué dato** y **por qué** falló."

---

## 📁 Estructura del proyecto

```
stats-and-observability/
├── README.md                       # Este archivo
├── TEORIA.md                       # Marco teórico para la exposición
├── 02.Stats_Observability.pdf      # PDF original de la práctica
├── docker-compose.yml              # Orquestación de 9 servicios
├── load.sh                         # Script opcional de carga continua
│
├── app/                            # orders-svc (punto de entrada)
│   ├── main.go                     # HTTP server + workload + OTel
│   ├── dashboard.go                # HTML del dashboard de control
│   ├── go.mod
│   ├── Dockerfile
│   └── .dockerignore
│
├── services/
│   ├── catalog/                    # catalog-svc (1er hop)
│   │   ├── main.go
│   │   ├── go.mod
│   │   └── Dockerfile
│   ├── payments/                   # payments-svc (2º hop)
│   │   ├── main.go
│   │   ├── go.mod
│   │   └── Dockerfile
│   └── inventory/                  # inventory-svc (terminal)
│       ├── main.go
│       ├── go.mod
│       └── Dockerfile
│
├── alloy/
│   └── config.alloy                # 3 pipelines, scrape de 4 servicios
│
├── prometheus/
│   └── prometheus.yml              # Receiver remote_write
│
├── loki/
│   └── loki-config.yml             # Storage filesystem, schema v13
│
└── grafana/
    ├── provisioning/
    │   ├── datasources/
    │   │   └── datasources.yml     # Prom + Loki + Jaeger
    │   └── dashboards/
    │       └── dashboards.yml      # Auto-load del JSON
    └── dashboards/
        └── observability.json      # Dashboard multi-servicio
```

---

## 🛠 Troubleshooting

**La compilación de un servicio Go falla:**
La compilación necesita internet para bajar las dependencias OTel. Verifica conexión y:
```bash
docker compose build --no-cache orders catalog payments inventory
docker compose up -d
```

**Grafana no muestra métricas:**
- Revisa Alloy: `docker compose logs alloy | grep -i error`.
- Verifica que cada servicio expone métricas:
  ```bash
  curl http://localhost:8080/metrics | head  # orders
  curl http://localhost:8083/metrics | head  # catalog
  curl http://localhost:8081/metrics | head  # payments
  curl http://localhost:8082/metrics | head  # inventory
  ```
- En Prometheus UI (`:9090` → Status → Targets) confirma que los 4 jobs están UP.

**No aparecen logs en Loki:**
- Alloy necesita acceso a `/var/run/docker.sock` (ya montado en `docker-compose.yml`). En Windows/WSL2 o rootless Docker puede requerir ajuste.
- Test rápido en Grafana → Explore → datasource Loki → query: `{source="docker"}`.

**Jaeger no recibe trazas:**
- Confirma que la variable está en cada servicio:
  ```bash
  docker compose exec orders env | grep OTEL
  docker compose exec catalog env | grep OTEL
  ```
- En Alloy logs busca: `Exporting traces` o errores OTLP.

**La traza no muestra los 4 servicios:**
- Probablemente la propagación del header `traceparent` se rompió. Verifica que cada llamada HTTP saliente usa:
  ```go
  otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
  ```

**Puertos ocupados:**
Cambia el mapeo `host:container` en `docker-compose.yml`. El internal port (`:8080`, `:8081`, etc.) no se toca porque los servicios se llaman entre sí por nombre DNS de Docker.

---

## 🧹 Cómo apagar y limpiar

```bash
# Parar pero conservar datos
docker compose stop

# Parar y borrar contenedores + red
docker compose down

# Limpieza total (incluye volúmenes anónimos)
docker compose down -v
docker image prune -f
```

---

## ✅ Checklist final para la exposición

- [ ] `docker compose up -d --build` levanta los 9 contenedores sin errores.
- [ ] **Dashboard de la app** responde en `:8080` y muestra los 3 sliders.
- [ ] Auto-load con Workers=40, Burst=3, 30s genera tráfico visible en Grafana.
- [ ] **Grafana** muestra el dashboard provisionado con datos en todos los paneles.
- [ ] **Jaeger** lista trazas con 4 servicios visibles (Services: 4 / Depth: 5).
- [ ] **Prometheus** retorna valores en `app_requests_total` por cada `job`.
- [ ] **Loki** muestra logs JSON de los 4 servicios con `trace_id` correlacionable.
- [ ] Una traza con `Tags: error=true` muestra spans rojos en cascada.
- [ ] El span rojo más profundo revela `error.reason` y `error.detail` en los tags.
- [ ] Funciona el salto **log → traza** (copy/paste de `trace_id` en Jaeger).
- [ ] Funciona el filtro por `Min Duration` para encontrar stragglers del P99.
- [ ] Funciona la query Loki: `{service=~"..."} | json | trace_id="<id>"`.

Cuando todos los checks estén verdes, estás listo para el laboratorio en vivo. 🚀
