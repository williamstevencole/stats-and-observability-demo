# CCC309 — Demo de Observabilidad en Sistemas Distribuidos

> Stack 100% open source con **OpenTelemetry**, **Grafana Alloy**, **Prometheus**, **Loki**, **Jaeger** y **Grafana**, aplicado a una **app Go concurrente** que mezcla carga CPU + I/O.

Este repositorio acompaña la exposición de la asignatura **Concurrencia y Sistemas Distribuidos (CCC309)**. Para la teoría, ver [`TEORIA.md`](./TEORIA.md).

---

## 📌 Tabla de contenidos

1. [Qué demuestra esta demo](#-qué-demuestra-esta-demo)
2. [Arquitectura del stack](#-arquitectura-del-stack)
3. [Componentes y su finalidad](#-componentes-y-su-finalidad)
4. [Requisitos](#-requisitos)
5. [Cómo levantarlo](#-cómo-levantarlo)
6. [Interfaces gráficas — qué probar](#-interfaces-gráficas--qué-probar)
7. [Guion de la demo en vivo (25 min)](#-guion-de-la-demo-en-vivo-25-min)
8. [Estructura del proyecto](#-estructura-del-proyecto)
9. [Troubleshooting](#-troubleshooting)
10. [Cómo apagar y limpiar](#-cómo-apagar-y-limpiar)

---

## 🎯 Qué demuestra esta demo

La práctica del PDF pide instrumentar una aplicación concurrente y desplegar un stack unificado de observabilidad para demostrar **correlación cruzada entre los 3 pilares (MELT)**: una traza fallida debe llevarnos al log exacto y al pico de saturación en métricas del mismo microsegundo.

La app es un servicio HTTP en **Go** con un endpoint `POST /process?n=N` que lanza **N goroutines concurrentes**. Cada goroutine ejecuta una unidad de trabajo mixta:

- **Fase I/O:** llamada HTTP simulada con latencia variable (cola pesada al 5%).
- **Fase CPU:** hash SHA-256 iterado (200–1000 iteraciones).

Inyectamos errores aleatorios (~3% en I/O) para generar **trazas rojas** que aterricen en Jaeger, **logs `ERROR`** en Loki, e incrementen el contador `app_work_errors_total` en Prometheus.

---

## 🏗 Arquitectura del stack

```
                              ┌────────────────────────────┐
                              │   Tu navegador             │
                              │  http://localhost:8080     │
                              └─────────────┬──────────────┘
                                            │ HTTP POST /process
                                            ▼
                         ┌─────────────────────────────────┐
                         │  App Go (servicio "go-app")     │
                         │  - N goroutines concurrentes    │
                         │  - OTel SDK (trazas)            │
                         │  - prometheus/client_golang     │
                         │  - log JSON con trace_id        │
                         └────────┬────────┬─────────┬─────┘
                            OTLP  │ /metrics│  stdout │
                            gRPC  │ (scrape)│ (docker)│
                                  ▼         ▼         ▼
                         ┌─────────────────────────────────┐
                         │     Grafana Alloy (agente)      │
                         │  3 pipelines en un solo proceso │
                         └────────┬────────┬─────────┬─────┘
                                  │        │         │
                          traces  │ metrics│  logs   │
                                  ▼        ▼         ▼
                      ┌───────────┐ ┌───────────┐ ┌──────────┐
                      │  Jaeger   │ │ Prometheus│ │   Loki   │
                      └─────┬─────┘ └─────┬─────┘ └────┬─────┘
                            │             │             │
                            └─────────────┴─────────────┘
                                          │
                                          ▼
                                ┌──────────────────┐
                                │     Grafana      │
                                │  (dashboard +    │
                                │   correlación)   │
                                └──────────────────┘
```

---

## 🧩 Componentes y su finalidad

| Servicio | Imagen | Puerto host | Para qué sirve |
|---|---|---|---|
| **app** | Build local (`app/`) | `8080` | Aplicación target instrumentada. Expone HTML, `/process` para disparar carga concurrente, `/metrics` para Prometheus, `/healthz`. Envía trazas OTLP a Alloy y escribe logs JSON a stdout. |
| **alloy** | `grafana/alloy:v1.5.1` | `12345`, `4317`, `4318` | **Recolector unificado**. Recibe trazas OTLP (gRPC `4317` / HTTP `4318`), scrapea `/metrics` de la app, y lee los logs Docker. Reenvía cada flujo al backend correcto. UI en `12345`. |
| **prometheus** | `prom/prometheus:v2.55.1` | `9090` | TSDB para métricas. Activado en modo `remote_write` receiver: las métricas le llegan empujadas desde Alloy. UI propia con PromQL. |
| **loki** | `grafana/loki:3.2.1` | `3100` | Motor de logs indexado por etiquetas. Más ligero que Elasticsearch. Soporta *structured metadata* para guardar `trace_id` sin inflar cardinalidad. |
| **jaeger** | `jaegertracing/all-in-one:1.62.0` | `16686`, `14250` | Backend de trazas distribuidas. Recibe OTLP desde Alloy y muestra el árbol de spans en cascada. |
| **grafana** | `grafana/grafana:11.3.0` | `3000` | Dashboard unificado. Datasources y dashboards **provisionados automáticamente** (no hay que importar nada a mano). Configurado para saltar de logs/métricas a Jaeger por `trace_id`. |

> **¿Por qué Alloy y no Prometheus scrapeando directo?**
> Alloy es el "agente único" que unifica los 3 pipelines en un solo proceso. En un cluster real, ahorra tener 3 sidecars distintos. Aquí demuestra esa filosofía.

---

## ⚙️ Requisitos

- **Docker** ≥ 20.10 y **Docker Compose v2** (`docker compose`).
- ~2 GB de RAM libres.
- Puertos libres en el host: `3000, 3100, 4317, 4318, 8080, 9090, 12345, 14250, 16686`.

---

## 🚀 Cómo levantarlo

Desde la raíz del proyecto:

```bash
# 1) Construir y arrancar todo
docker compose up -d --build

# 2) Ver que todos los servicios están saludables
docker compose ps

# 3) (opcional) seguir logs de un servicio
docker compose logs -f app
```

La primera vez tarda ~1–2 min porque se baja la cadena de imágenes y se compila la app Go.

Cuando todo esté arriba, abre **http://localhost:8080**. Verás la página de control de la demo con un botón **"Disparar carga"**.

---

## 🖥 Interfaces gráficas — qué probar

### 1) App de demo — http://localhost:8080
Página HTML minimalista. Tres acciones:

- **Workers**: cuántas goroutines concurrentes lanzar por petición (default 30).
- **Burst**: cuántas peticiones HTTP enviar en paralelo (default 1).
- **Disparar carga**: ejecuta una vez.
- **Auto-load 30 s**: dispara cada 1.5 s durante 30 segundos (ideal para la demo).

La respuesta JSON incluye el `trace_id` de la petición — cópialo si quieres buscarla directamente en Jaeger.

### 2) Grafana — http://localhost:3000
Usuario `admin` / contraseña `admin` (o entras anónimo como admin).
Dashboard ya provisionado: **"CCC309 — Observabilidad (RED + Saturación + Logs)"**.

Verás:

- **Stat panels arriba:** Request rate, Error rate, P95, Workers activos.
- **Time series:** latencia P50/P95/P99 de `/process`, throughput por status, gauge de workers concurrentes, distribución de duración del worker.
- **Panel de logs (Loki):** logs JSON de la app en tiempo real.

**Para probar la correlación cruzada:**
- En el panel "Logs", expande una línea `level=ERROR` → verás un botón **"View trace"** que abre Jaeger filtrado por ese `trace_id`.
- En cualquier panel de Prometheus, clic derecho sobre un punto → **"Explore"** → cambia a Jaeger para ver trazas de esa ventana temporal.

### 3) Jaeger — http://localhost:16686
- Service: `go-app` → **Find Traces**.
- Verás trazas como `POST /process` (250–500 ms). Entra en una.
- Observa el **árbol de spans en cascada**: el span root, sus N spans hijos `worker.run`, y dentro de cada uno `http.fake_call` y `cpu.hash`. Los rojos son los que fallaron.

### 4) Prometheus — http://localhost:9090
PromQL útil para mostrar en vivo:

```promql
# Throughput
sum(rate(app_requests_total[1m]))

# P99 latency
histogram_quantile(0.99, sum(rate(app_request_duration_seconds_bucket[5m])) by (le))

# Workers concurrentes
app_active_workers

# Tasa de errores
rate(app_work_errors_total[1m])
```

### 5) Alloy — http://localhost:12345
Página de estado. Útil para mostrar al docente:
- En **Components** se ven los 3 pipelines (otelcol, prometheus, loki).
- En **Graph** se ve cómo fluyen los datos entre componentes.

---

## 🎬 Guion de la demo en vivo (25 min)

| Min | Acción | Pantalla |
|---|---|---|
| 0–2 | Levantar `docker compose up -d --build` y mostrar `docker compose ps` con los 6 servicios *Up*. | Terminal |
| 2–4 | Abrir la **App** (`:8080`) y mostrar la página. Disparar 1 request con 10 workers para demostrar que responde y devuelve `trace_id`. | Navegador |
| 4–6 | Abrir **Alloy** (`:12345`) → Graph. Explicar los 3 pipelines: OTLP→Jaeger, scrape→Prometheus, docker→Loki. | Navegador |
| 6–9 | Abrir **Grafana** → dashboard. Está vacío. Explicar paneles (RED + saturación). | Navegador |
| 9–14 | En la App, clic en **"Auto-load 30 s"** con burst=3, workers=40. Volver a Grafana. Ver cómo se llenan todos los paneles. | Navegador (split) |
| 14–17 | Abrir **Jaeger** → service `go-app` → Find Traces. Filtrar por **min duration: 500ms** o **tags: error=true**. Entrar a una traza roja y mostrar el árbol de spans. | Navegador |
| 17–22 | **El momento clave.** En Jaeger, copia el `trace_id` de una traza fallida. Vuelve a Grafana → panel de logs. Busca `{service="go-app"} \| json \| trace_id="<el_id>"`. Demuestra: misma traza, mismo log, mismo timestamp. Luego ve al panel de métricas y muestra que en ese mismo instante el gauge de **active_workers** estaba saturado. | Navegador |
| 22–25 | Cierre: explicar que sin observabilidad ese error en producción habría sido invisible al polling tradicional. | — |

---

## 📁 Estructura del proyecto

```
stats-and-observability/
├── TEORIA.md                       # Marco teórico para la exposición
├── README.md                       # Este archivo
├── docker-compose.yml              # Orquestación de los 6 servicios
├── load.sh                         # Script de carga continua opcional
│
├── app/                            # Aplicación Go instrumentada
│   ├── main.go                     # Servidor HTTP + workload + OTel + métricas
│   ├── go.mod
│   ├── Dockerfile                  # Build multi-stage Alpine
│   └── .dockerignore
│
├── alloy/
│   └── config.alloy                # 3 pipelines: OTLP, Prometheus, Loki
│
├── prometheus/
│   └── prometheus.yml              # Receiver remote_write activado
│
├── loki/
│   └── loki-config.yml             # Storage filesystem, schema v13
│
└── grafana/
    ├── provisioning/
    │   ├── datasources/
    │   │   └── datasources.yml     # Prom + Loki + Jaeger con derived fields
    │   └── dashboards/
    │       └── dashboards.yml      # Auto-load del JSON
    └── dashboards/
        └── observability.json      # Dashboard principal
```

---

## 🛠 Troubleshooting

**La app no arranca / falla el `go mod tidy`:**
La compilación necesita internet para bajar las dependencias OTel. Verifica conexión y ejecuta:
```bash
docker compose build --no-cache app
docker compose up -d app
```

**Grafana no muestra métricas:**
- Revisa Alloy: `docker compose logs alloy | grep -i error`.
- Comprueba que la app expone métricas: `curl http://localhost:8080/metrics | head`.
- En Prometheus UI (`:9090` → Status → TSDB Status) confirma que llegan datos.

**No aparecen logs en Loki:**
- Alloy necesita acceso a `/var/run/docker.sock` (ya está montado en `docker-compose.yml`). En **Windows/WSL2** o **rootless Docker** puede requerir ajuste.
- Test rápido en Grafana → Explore → datasource Loki → query: `{source="docker"}`.

**Jaeger no recibe trazas:**
- Confirma que la variable `OTEL_EXPORTER_OTLP_ENDPOINT=alloy:4317` esté en la app: `docker compose exec app env | grep OTEL`.
- En Alloy logs busca: `Exporting traces` o errores OTLP.

**Puertos ocupados:**
Cambia el mapeo `host:container` en `docker-compose.yml`. El interno entre contenedores no se toca.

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

- [ ] `docker compose up -d --build` levanta todo sin errores.
- [ ] **App** responde en `:8080` y muestra la página.
- [ ] **Grafana** muestra el dashboard provisionado con datos al disparar carga.
- [ ] **Jaeger** lista trazas del servicio `go-app` con spans hijos visibles.
- [ ] **Prometheus** retorna valores a las queries del dashboard.
- [ ] **Loki** muestra logs JSON con `trace_id` extraído.
- [ ] Funciona el **salto de log → traza** desde Grafana al hacer clic en `TraceID`.
- [ ] Funciona el **salto de span → logs** desde Jaeger usando el botón "Logs for this span".

Cuando todos los checks estén verdes, estás listo para el laboratorio en vivo. 🚀
