#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEMO_DIR="${INTERPLAN_DEMO_DIR:-$(mktemp -d "${TMPDIR:-/tmp}/interplan-demo.XXXXXX")}"
chmod 700 "$DEMO_DIR"
HTML_FILE="${INTERPLAN_DEMO_HTML:-$DEMO_DIR/complex-demo.html}"
PORT_FILE="${INTERPLAN_DEMO_PORT_FILE:-$DEMO_DIR/complex-demo.port}"
BIN="${INTERPLAN_BIN:-$ROOT/bin/interplan}"

port_in_use() {
  local port="$1"
  if command -v ss >/dev/null 2>&1; then
    ss -H -ltn "sport = :$port" 2>/dev/null | grep -q .
  elif command -v lsof >/dev/null 2>&1; then
    lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1
  elif command -v nc >/dev/null 2>&1; then
    nc -z 127.0.0.1 "$port" >/dev/null 2>&1
  else
    (echo >/dev/tcp/127.0.0.1/"$port") >/dev/null 2>&1
  fi
}

if [[ -z "${INTERPLAN_PORT:-}" ]]; then
  for candidate in $(seq 37918 38018); do
    if ! port_in_use "$candidate"; then
      export INTERPLAN_PORT="$candidate"
      break
    fi
  done
fi
export INTERPLAN_PORT="${INTERPLAN_PORT:-37918}"
printf '%s\n' "$INTERPLAN_PORT" > "$PORT_FILE"

cat > "$HTML_FILE" <<'HTML'
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Interplan Complex Demo</title>
  <style>
    body { margin: 0; font: 15px system-ui, sans-serif; background: #f4f6f8; color: #1f2933; }
    header { padding: 24px 32px; background: #172033; color: white; }
    main { display: grid; grid-template-columns: 1.4fr .9fr; gap: 20px; padding: 24px 32px; }
    section, aside { background: white; border: 1px solid #d8dee6; border-radius: 8px; padding: 18px; }
    h1, h2, h3 { margin-top: 0; }
    .cards { display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; }
    .card { border: 1px solid #d8dee6; border-radius: 8px; padding: 14px; background: #fbfcfd; }
    .card strong { display: block; font-size: 18px; margin-top: 6px; }
    .flow { display: grid; gap: 10px; margin-top: 14px; }
    .step { display: flex; gap: 12px; align-items: flex-start; border: 1px solid #e1e6ed; padding: 12px; border-radius: 8px; }
    .num { width: 28px; height: 28px; border-radius: 50%; background: #174ea6; color: white; display: grid; place-items: center; font-weight: 700; flex-shrink: 0; }
    table { width: 100%; border-collapse: collapse; margin-top: 12px; }
    th, td { border-bottom: 1px solid #e1e6ed; text-align: left; padding: 10px; }
    label { display: block; margin: 10px 0 4px; font-weight: 600; }
    input, select, textarea { width: 100%; box-sizing: border-box; padding: 9px; border: 1px solid #bbc4cf; border-radius: 6px; font: inherit; }
    fieldset { border: 1px solid #d8dee6; border-radius: 6px; padding: 10px 12px; margin-top: 12px; }
    fieldset label { display: flex; align-items: center; gap: 8px; font-weight: 400; margin: 6px 0; }
    fieldset input { width: auto; }
    button { margin-top: 12px; padding: 9px 12px; border: 0; border-radius: 6px; background: #174ea6; color: white; font-weight: 700; cursor: pointer; }
    .warning { border-color: #f4c542; background: #fff9db; }
    .tag { display: inline-block; padding: 2px 7px; border-radius: 999px; background: #e8f0fe; color: #174ea6; font-size: 12px; }
  </style>
  <script type="application/json" data-interplan-revisions>
    [
      {"id": "r1", "label": "Security hardening", "summary": "Added sandboxed opaque-origin iframe, Host allowlist, and CLI token auth.", "color": "#174ea6"},
      {"id": "r2", "label": "Review UX", "summary": "Added unified Conversation panel, 3-stage delivery receipts, image attachments, and table-cell targeting.", "color": "#0d7a5f"}
    ]
  </script>
</head>
<body>
  <header data-review-id="hero">
    <span class="tag">Interactive demo</span>
    <h1>Interplan review workflow</h1>
    <p>Exercise element, text, table-cell, form, image attachment, and revision-legend review controls inside the sandboxed browser shell.</p>
  </header>

  <main>
    <section data-review-id="overview">
      <h2>Architecture highlights</h2>

      <div class="cards">
        <div class="card" data-testid="browser-review-card" data-interplan-revision="r2">
          <span class="tag">Browser UI</span>
          <strong>Sandboxed preview &amp; chat</strong>
          <p>Artifacts render in an opaque-origin sandboxed iframe alongside a live Conversation panel with Seen, Working, and Done receipts.</p>
        </div>

        <div class="card warning" data-testid="long-poll-card" data-interplan-revision="r1">
          <span class="tag">Protocol</span>
          <strong>Event-driven poll bridge</strong>
          <p>The agent waits silently with a single-listener guard, token-authenticated CLI routes, and automatic live reload over SSE.</p>
        </div>

        <div class="card" data-testid="state-store-card" data-interplan-revision="r1">
          <span class="tag">Security</span>
          <strong>Local-first isolation</strong>
          <p>Loopback binding by default, DNS rebinding Host allowlist, per-session capability tokens, and session-scoped image attachments.</p>
        </div>
      </div>

      <div class="flow" data-review-id="flow">
        <div class="step">
          <div class="num">1</div>
          <div>
            <h3>Create artifact</h3>
            <p>Author a standalone HTML document in a dedicated temp directory using <code>interplan design</code> and <code>interplan playbook</code>.</p>
          </div>
        </div>

        <div class="step">
          <div class="num">2</div>
          <div>
            <h3>Open &amp; poll</h3>
            <p>Start the local server, open the browser review shell, and wait for structured feedback via <code>interplan poll</code>.</p>
          </div>
        </div>

        <div class="step">
          <div class="num">3</div>
          <div>
            <h3>Iterate &amp; reply</h3>
            <p>Edit the artifact for live reload, post Markdown replies via <code>interplan reply</code>, and finish cleanly with <code>interplan stop</code>.</p>
          </div>
        </div>
      </div>
    </section>

    <aside data-review-id="decision-panel">
      <h2>Decision inputs</h2>

      <label for="priority">Next milestone priority</label>
      <select id="priority" name="priority" data-interplan-question="next-milestone">
        <option>Mermaid SVG node annotation</option>
        <option>Browser layout audit &amp; open-time gate</option>
        <option>Standalone HTML export</option>
      </select>

      <fieldset data-interplan-question="network-mode">
        <legend>Default review environment</legend>
        <label><input type="radio" name="network_mode" value="loopback" checked> Local machine (127.0.0.1)</label>
        <label><input type="radio" name="network_mode" value="vpn"> Trusted VPN / Tailscale (--expose-external)</label>
      </fieldset>

      <label for="notes">Reviewer notes</label>
      <textarea id="notes" rows="3" placeholder="Edit this field to test dirty-only structured input capture..."></textarea>

      <button data-interplan-action="confirm-priority"
              data-interplan-prompt="User confirmed the next milestone priority.">
        Confirm priority
      </button>

      <h2 style="margin-top: 24px;">Feature status</h2>
      <table data-review-id="phase-table">
        <thead>
          <tr>
            <th>Capability</th>
            <th>Details</th>
            <th>Status</th>
          </tr>
        </thead>
        <tbody>
          <tr data-interplan-revision="r2">
            <td>Conversation &amp; receipts</td>
            <td>Live SSE chat, Markdown replies, Seen/Working/Done</td>
            <td>Shipped</td>
          </tr>
          <tr data-interplan-revision="r1">
            <td>Security hardening</td>
            <td>Sandboxed iframe, token auth, Host allowlist, CSRF guard</td>
            <td>Shipped</td>
          </tr>
          <tr data-interplan-revision="r2">
            <td>Annotations &amp; attachments</td>
            <td>Element, text, table cells, paste/drop screenshots</td>
            <td>Shipped</td>
          </tr>
          <tr>
            <td>Layout gate &amp; export</td>
            <td>Browser overflow detector and standalone asset inlining</td>
            <td>Planned</td>
          </tr>
        </tbody>
      </table>
    </aside>
  </main>
</body>
</html>
HTML

echo "Building $BIN"
(cd "$ROOT" && go build -o "$BIN" ./cmd/interplan)

echo "Created private demo directory: $DEMO_DIR"
echo "Wrote demo artifact: $HTML_FILE"
echo "Using Interplan port: $INTERPLAN_PORT"
echo "Wrote port file: $PORT_FILE"
echo
echo "Opening Interplan review..."
"$BIN" "$HTML_FILE"
echo
echo "Manual test steps:"
echo "1. Click the Revisions button to inspect and reveal tagged changes."
echo "2. Click the yellow Event-driven poll bridge card or a table cell to annotate it (optionally paste/attach an image)."
echo "3. Modify a form input or click Confirm priority, then click Send or Send & End."
echo
echo "Then poll for feedback:"
echo "  INTERPLAN_PORT=$INTERPLAN_PORT $BIN poll \"$HTML_FILE\" --timeout-ms 1000"
echo
echo "Stop the demo server when finished:"
echo "  $BIN stop --port $INTERPLAN_PORT"
