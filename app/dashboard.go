package main

import "net/http"

const indexHTML = `<!doctype html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>CCC309 · Observabilidad Demo</title>
<style>
  :root {
    color-scheme: dark;
    --bg: #0a0e1a;
    --bg-card: #11172a;
    --bg-input: #0a0e1a;
    --border: #1e2740;
    --border-hover: #334466;
    --text: #e8edf5;
    --text-muted: #8b95b0;
    --accent: #6366f1;
    --accent-hover: #818cf8;
    --success: #10b981;
    --warn: #f59e0b;
    --error: #ef4444;
    --catalog: #f472b6;
    --payments: #fbbf24;
    --inventory: #34d399;
  }
  * { box-sizing: border-box; }
  body {
    font-family: 'Inter', ui-sans-serif, system-ui, -apple-system, sans-serif;
    background: radial-gradient(ellipse at top, #1a2040 0%, #0a0e1a 50%);
    min-height: 100vh;
    color: var(--text);
    margin: 0;
    padding: 32px 16px;
    display: flex;
    justify-content: center;
  }
  .container { width: 100%; max-width: 1100px; }
  header { margin-bottom: 28px; }
  h1 { margin: 0 0 6px; font-size: 1.6rem; font-weight: 700; letter-spacing: -0.02em; }
  .subtitle { color: var(--text-muted); font-size: 0.95rem; margin: 0; }
  .chain-badge {
    display: inline-flex; gap: 6px; align-items: center;
    background: var(--bg-card); border: 1px solid var(--border);
    padding: 6px 14px; border-radius: 999px; font-size: 0.78rem;
    color: var(--text-muted); margin-top: 12px;
  }
  .chain-badge .dot { width: 6px; height: 6px; border-radius: 50%; background: var(--success); animation: pulse 2s infinite; }
  @keyframes pulse { 0%,100%{opacity:1} 50%{opacity:.4} }
  .chain-badge .svc { color: var(--text); font-weight: 600; }
  .chain-badge .svc.c1 { color: var(--accent-hover); }
  .chain-badge .svc.c2 { color: var(--catalog); }
  .chain-badge .svc.c3 { color: var(--payments); }
  .chain-badge .svc.c4 { color: var(--inventory); }
  .chain-badge .arrow { color: var(--border-hover); }

  .grid { display: grid; grid-template-columns: 1fr 1fr; gap: 20px; }
  @media (max-width: 800px) { .grid { grid-template-columns: 1fr; } }

  .card {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 14px;
    padding: 24px;
    box-shadow: 0 8px 24px rgba(0,0,0,.25);
  }
  .card h2 { margin: 0 0 16px; font-size: 0.85rem; text-transform: uppercase; letter-spacing: 0.08em; color: var(--text-muted); font-weight: 600; }

  .control { margin-bottom: 18px; }
  .control:last-child { margin-bottom: 0; }
  .control-label { display: flex; justify-content: space-between; margin-bottom: 8px; align-items: baseline; }
  .control-label span:first-child { font-size: 0.85rem; color: var(--text-muted); }
  .control-label span:last-child { font-size: 1.1rem; font-weight: 600; color: var(--accent-hover); font-variant-numeric: tabular-nums; }
  input[type=range] {
    width: 100%; appearance: none; height: 6px; background: var(--bg-input);
    border-radius: 3px; outline: none; border: 1px solid var(--border);
  }
  input[type=range]::-webkit-slider-thumb {
    appearance: none; width: 18px; height: 18px; border-radius: 50%;
    background: var(--accent); cursor: pointer; border: 2px solid #fff; box-shadow: 0 0 0 3px rgba(99,102,241,.2);
  }
  input[type=range]::-moz-range-thumb {
    width: 18px; height: 18px; border-radius: 50%; background: var(--accent); cursor: pointer; border: 2px solid #fff;
  }

  .buttons { display: flex; gap: 10px; margin-top: 24px; }
  button {
    flex: 1; background: var(--accent); color: white; border: 0; border-radius: 10px;
    padding: 12px 18px; font-weight: 600; font-size: 0.95rem; cursor: pointer;
    transition: all .15s; font-family: inherit;
  }
  button:hover { background: var(--accent-hover); transform: translateY(-1px); }
  button:disabled { opacity: 0.5; cursor: not-allowed; transform: none; }
  button.secondary { background: var(--bg-input); border: 1px solid var(--border); color: var(--text); }
  button.secondary:hover { border-color: var(--border-hover); background: var(--border); }
  button.stop { background: var(--error); }
  button.stop:hover { background: #dc2626; }

  .progress-wrap { margin-top: 14px; }
  .progress-bar {
    height: 6px; background: var(--bg-input); border-radius: 3px; overflow: hidden; border: 1px solid var(--border);
  }
  .progress-fill {
    height: 100%; background: linear-gradient(90deg, var(--accent), var(--accent-hover));
    width: 0%; transition: width .3s;
  }
  .progress-label { font-size: 0.78rem; color: var(--text-muted); margin-top: 6px; }

  .stats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; margin-top: 20px; }
  .stat { background: var(--bg-input); border: 1px solid var(--border); border-radius: 10px; padding: 12px; text-align: center; }
  .stat-value { font-size: 1.4rem; font-weight: 700; font-variant-numeric: tabular-nums; }
  .stat-value.ok { color: var(--success); }
  .stat-value.err { color: var(--error); }
  .stat-value.warn { color: var(--warn); }
  .stat-label { font-size: 0.7rem; color: var(--text-muted); margin-top: 4px; text-transform: uppercase; letter-spacing: 0.05em; }

  .traces {
    margin-top: 16px; max-height: 260px; overflow-y: auto;
    background: var(--bg-input); border: 1px solid var(--border); border-radius: 10px; padding: 8px;
  }
  .trace-item {
    display: flex; justify-content: space-between; align-items: center; gap: 8px;
    padding: 8px 10px; border-radius: 6px; font-size: 0.78rem; font-family: 'JetBrains Mono', ui-monospace, monospace;
    border-bottom: 1px solid var(--border);
  }
  .trace-item:last-child { border-bottom: 0; }
  .trace-item .id { color: var(--text-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 1; }
  .trace-item .badge {
    padding: 2px 8px; border-radius: 4px; font-size: 0.7rem; font-weight: 600;
    background: var(--bg-card); border: 1px solid var(--border);
  }
  .trace-item .badge.ok { color: var(--success); border-color: rgba(16,185,129,.3); background: rgba(16,185,129,.08); }
  .trace-item .badge.err { color: var(--error); border-color: rgba(239,68,68,.3); background: rgba(239,68,68,.08); }
  .trace-item a { color: var(--accent-hover); text-decoration: none; font-weight: 600; }
  .trace-item a:hover { text-decoration: underline; }
  .traces-empty { color: var(--text-muted); font-size: 0.85rem; text-align: center; padding: 40px 0; }

  .links { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--border); }
  .links a {
    background: var(--bg-card); border: 1px solid var(--border); padding: 8px 14px;
    border-radius: 8px; text-decoration: none; color: var(--text); font-size: 0.85rem;
    display: inline-flex; align-items: center; gap: 6px; transition: all .15s;
  }
  .links a:hover { border-color: var(--accent); color: var(--accent-hover); }
  .links a .ext { color: var(--text-muted); font-size: 0.75rem; }

  footer { color: var(--text-muted); font-size: 0.78rem; text-align: center; margin-top: 28px; }
  code { background: var(--bg-input); padding: 2px 6px; border-radius: 4px; font-size: 0.85em; color: var(--accent-hover); }
</style>
</head>
<body>
  <div class="container">
    <header>
      <h1>🛒 CCC309 · Observabilidad Distribuida</h1>
      <p class="subtitle">Cadena de microservicios instrumentada con OpenTelemetry. Dispara carga concurrente y observa los 3 pilares (métricas, logs, trazas) correlacionados por <code>trace_id</code>.</p>
      <div class="chain-badge">
        <span class="dot"></span>
        <span class="svc c1">orders</span><span class="arrow">→</span>
        <span class="svc c2">catalog</span><span class="arrow">→</span>
        <span class="svc c3">payments</span><span class="arrow">→</span>
        <span class="svc c4">inventory</span>
      </div>
    </header>

    <div class="grid">
      <!-- LEFT: Controls -->
      <div class="card">
        <h2>⚙️ Configuración de la carga</h2>

        <div class="control">
          <div class="control-label">
            <span>Workers (goroutines por petición)</span>
            <span id="workersLabel">30</span>
          </div>
          <input type="range" id="workers" min="1" max="200" value="30" oninput="document.getElementById('workersLabel').textContent=this.value">
        </div>

        <div class="control">
          <div class="control-label">
            <span>Burst (peticiones HTTP en paralelo)</span>
            <span id="burstLabel">3</span>
          </div>
          <input type="range" id="burst" min="1" max="20" value="3" oninput="document.getElementById('burstLabel').textContent=this.value">
        </div>

        <div class="control">
          <div class="control-label">
            <span>Duración del Auto-load (segundos)</span>
            <span id="secondsLabel">30s</span>
          </div>
          <input type="range" id="seconds" min="5" max="120" step="5" value="30" oninput="document.getElementById('secondsLabel').textContent=this.value+'s'">
        </div>

        <div class="buttons">
          <button id="btnShoot" onclick="trigger()">⚡ Disparar 1 vez</button>
          <button id="btnAuto" class="secondary" onclick="toggleAutoload()">🔁 Auto-load</button>
        </div>

        <div class="progress-wrap" id="progressWrap" style="display:none;">
          <div class="progress-bar"><div class="progress-fill" id="progressFill"></div></div>
          <div class="progress-label" id="progressLabel">—</div>
        </div>
      </div>

      <!-- RIGHT: Stats + Traces -->
      <div class="card">
        <h2>📊 Resultados en vivo</h2>
        <div class="stats">
          <div class="stat">
            <div class="stat-value" id="statTraces">0</div>
            <div class="stat-label">Trazas</div>
          </div>
          <div class="stat">
            <div class="stat-value ok" id="statOk">0</div>
            <div class="stat-label">OK</div>
          </div>
          <div class="stat">
            <div class="stat-value err" id="statErr">0</div>
            <div class="stat-label">Con errores</div>
          </div>
          <div class="stat">
            <div class="stat-value warn" id="statAvg">—</div>
            <div class="stat-label">Avg ms</div>
          </div>
        </div>

        <div class="traces" id="tracesList">
          <div class="traces-empty">Las trazas aparecerán aquí cuando dispares carga →<br>haz clic en un <code>trace_id</code> para abrirlo en Jaeger.</div>
        </div>
      </div>
    </div>

    <div class="links">
      <a href="http://localhost:3000" target="_blank">📊 Grafana <span class="ext">↗</span></a>
      <a href="http://localhost:16686" target="_blank">🔍 Jaeger <span class="ext">↗</span></a>
      <a href="http://localhost:9090" target="_blank">📈 Prometheus <span class="ext">↗</span></a>
      <a href="http://localhost:12345" target="_blank">🚚 Alloy <span class="ext">↗</span></a>
      <a href="/metrics" target="_blank">📉 /metrics <span class="ext">↗</span></a>
    </div>

    <footer>
      CCC309 — Concurrencia y Sistemas Distribuidos · OpenTelemetry + Grafana stack
    </footer>
  </div>

<script>
let autoTimer = null;
let progressTimer = null;
let autoEndAt = 0;
const stats = { traces: 0, ok: 0, err: 0, durations: [] };

function updateStats() {
  document.getElementById('statTraces').textContent = stats.traces;
  document.getElementById('statOk').textContent = stats.ok;
  document.getElementById('statErr').textContent = stats.err;
  if (stats.durations.length > 0) {
    const avg = Math.round(stats.durations.reduce((a,b)=>a+b,0) / stats.durations.length);
    document.getElementById('statAvg').textContent = avg;
  }
}

function addTrace(result) {
  stats.traces++;
  if (result.errors > 0) stats.err++; else stats.ok++;
  if (result.duration_ms) stats.durations.push(result.duration_ms);
  if (stats.durations.length > 50) stats.durations.shift();
  updateStats();

  const list = document.getElementById('tracesList');
  if (list.querySelector('.traces-empty')) list.innerHTML = '';

  const item = document.createElement('div');
  item.className = 'trace-item';
  const status = result.errors > 0 ? 'err' : 'ok';
  const label = result.errors > 0 ? (result.errors + ' err') : 'OK';
  const jaegerURL = 'http://localhost:16686/trace/' + result.trace_id;
  item.innerHTML =
    '<span class="badge ' + status + '">' + label + '</span>' +
    '<span class="id">' + result.trace_id + '</span>' +
    '<span style="color:var(--text-muted)">' + result.duration_ms + 'ms</span>' +
    '<a href="' + jaegerURL + '" target="_blank">Jaeger ↗</a>';
  list.insertBefore(item, list.firstChild);

  // Cap at 20 items
  while (list.children.length > 20) list.removeChild(list.lastChild);
}

async function trigger() {
  const n = document.getElementById('workers').value;
  const burst = parseInt(document.getElementById('burst').value, 10);
  const calls = [];
  for (let i = 0; i < burst; i++) {
    calls.push(
      fetch('/process?n=' + n, { method: 'POST' })
        .then(r => r.json())
        .then(addTrace)
        .catch(e => console.error(e))
    );
  }
  await Promise.all(calls);
}

function toggleAutoload() {
  const btn = document.getElementById('btnAuto');
  const wrap = document.getElementById('progressWrap');
  if (autoTimer) {
    stopAutoload();
    return;
  }
  const seconds = parseInt(document.getElementById('seconds').value, 10);
  autoEndAt = Date.now() + seconds * 1000;
  wrap.style.display = 'block';
  btn.textContent = '⏹ Detener';
  btn.classList.remove('secondary');
  btn.classList.add('stop');

  trigger();
  autoTimer = setInterval(trigger, 1500);
  progressTimer = setInterval(updateProgress, 200);

  setTimeout(stopAutoload, seconds * 1000);
}

function stopAutoload() {
  const btn = document.getElementById('btnAuto');
  const wrap = document.getElementById('progressWrap');
  if (autoTimer) { clearInterval(autoTimer); autoTimer = null; }
  if (progressTimer) { clearInterval(progressTimer); progressTimer = null; }
  wrap.style.display = 'none';
  btn.textContent = '🔁 Auto-load';
  btn.classList.remove('stop');
  btn.classList.add('secondary');
}

function updateProgress() {
  const remaining = Math.max(0, autoEndAt - Date.now());
  const total = parseInt(document.getElementById('seconds').value, 10) * 1000;
  const pct = ((total - remaining) / total) * 100;
  document.getElementById('progressFill').style.width = pct + '%';
  document.getElementById('progressLabel').textContent =
    remaining > 0 ? 'Carga en curso — ' + Math.ceil(remaining/1000) + 's restantes' : 'Completado';
}
</script>
</body>
</html>`

func handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(indexHTML))
}
