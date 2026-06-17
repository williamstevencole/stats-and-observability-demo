#!/usr/bin/env bash
# Genera carga continua contra la app durante la demo.
# Uso: ./load.sh [duracion_segundos] [workers_por_request] [requests_concurrentes]
set -euo pipefail

DURATION=${1:-60}
WORKERS=${2:-30}
CONCURRENCY=${3:-3}
URL="http://localhost:8080/process?n=${WORKERS}"

echo "▶ Lanzando carga: ${DURATION}s, ${WORKERS} workers/req, ${CONCURRENCY} reqs concurrentes"
end=$((SECONDS + DURATION))

while (( SECONDS < end )); do
  for _ in $(seq 1 "$CONCURRENCY"); do
    curl -s -X POST "$URL" > /dev/null &
  done
  wait
  sleep 1
done

echo "✔ Carga finalizada."
