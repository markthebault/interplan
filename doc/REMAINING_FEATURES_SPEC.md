# Interplan Remaining Features Specification

This document specifies the **genuinely unimplemented** features remaining on the Interplan roadmap.

## Already Shipped (Out of Scope Here)

The following capabilities from earlier versions of this specification are already implemented and tested (see [`doc/IMPLEMENTATION_STATUS.md`](IMPLEMENTATION_STATUS.md)):

- Unified Conversation panel, Markdown agent replies (`interplan reply`, `--agent-reply`, `--agent-reply-file`), live presence, and 3-stage delivery receipts (**Seen**, **Working**, **Done**).
- Rich DOM snapshot generation (12,000-char cap, visibility filtering).
- Dirty-only structured input collection (`window.interplan.queuePrompt`, native controls producing `tag: "input"` / `tag: "choice"`, `data-interplan-action`, `data-interplan-question`).
- Image attachments (paste, drag-and-drop, file picker; session-scoped storage and local file path delivery in `interplan poll`).
- Server lifecycle management (`server.json` / `server-<port>.json`, Protocol v3 `/health`, token-authenticated `/shutdown`, `interplan stop`, multi-session safe shutdown, `INTERPLAN_IDLE_TIMEOUT`).
- Playbooks (`interplan playbook [id]`) and design guidance (`interplan design`).
- Security hardening: `X-Interplan-Token` on all CLI control routes, per-session browser capability tokens, DNS rebinding `Host` allowlist (`INTERPLAN_ALLOWED_HOSTS`), opaque-origin sandboxed artifact `<iframe>` (`sandbox="allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox"` without `allow-same-origin`) + validated `postMessage` bridge, `Sec-Fetch-Site` + `Origin`/`Referer` CSRF guard, symlink-safe asset serving, and `//go:embed` frontend assets.

---

## Remaining Implementation Order

Implement the remaining features in this order:

1. Mermaid SVG node annotation.
2. Browser layout warning detection and open-time layout gate.
3. `interplan export` command.
4. `interplan share` command.
5. `interplan setup hooks` command.

---

## 1. Mermaid Node Annotation

### 1.1 Supported Markup

Support Mermaid diagrams rendered inside elements matching one of:

```css
.mermaid
[data-interplan-diagram]
svg[aria-roledescription="flowchart-v2"]
```

Authors may identify diagrams with:

```html
<div class="mermaid" data-interplan-diagram="checkout-flow">
```

If no `data-interplan-diagram` exists, derive a diagram id as `mermaid-<index>` based on document order.

### 1.2 Annotation Behavior

In Annotate mode, clicking a Mermaid SVG node must create `tag: "mermaid-node"` instead of generic `tag: "element"`.

Prompt target shape:

```json
{
  "tag": "mermaid-node",
  "prompt": "This transition should mention retry behavior.",
  "target": {
    "kind": "mermaid-node",
    "diagram_id": "checkout-flow",
    "node_id": "PaymentFailed",
    "label": "Payment failed",
    "selector": "[data-interplan-diagram=\"checkout-flow\"]"
  }
}
```

### 1.3 Node Identification Rules

When a clicked element is inside Mermaid-rendered SVG:

1. Find the nearest ancestor SVG group with an `id`, `data-id`, or class containing `node`.
2. Extract `node_id` from `data-id` first, then `id`, then normalized visible label text.
3. Extract `label` from `span`, `text`, or `foreignObject` content inside the node group.
4. Use the diagram container selector as `target.selector`.

### 1.4 Pan And Zoom

Explore mode must allow normal Mermaid pan and zoom behavior when the diagram provides it.

Annotate mode must prevent pan and zoom gestures on Mermaid diagrams and use clicks for annotation.

### 1.5 Tests

Add a browser/SDK fixture containing a Mermaid-rendered SVG and prove that a node click queues `tag: "mermaid-node"` with `diagram_id`, `node_id`, `label`, and `selector`.

---

## 2. Layout Warning Detection And Open-Time Gate

> Note: Server ingestion (`POST /api/{key}/layout-warnings`) and poll delivery already exist; this section covers the browser-side detector, deduplication persistence, and open-time gate UX.

### 2.1 Required Checks

Run layout checks inside the artifact iframe (`sdk.js`) after:

1. The iframe `load` event.
2. `document.fonts.ready` resolves, when available.
3. One `requestAnimationFrame` after fonts are ready.

Checks must detect:

- Horizontal document overflow (`document-overflow`).
- Element overflow outside viewport or nearest scroll container (`element-overflow`).
- Clipped text where scroll dimensions exceed client dimensions on non-scrollable elements (`clipped-text`).
- Overlapping visible text boxes (`overlapping-text`).
- Text spilling outside parent container (`spilling-text`).
- Unreadably small content caused by iframe zoom or scale errors (`small-content`).

### 2.2 Exclusions

Exclude elements where:

- `display: none`, `visibility: hidden`, or `opacity: 0`.
- The element or nearest relevant container has intentional `overflow-x` or `overflow-y` set to `auto` or `scroll`.
- The element has `data-interplan-ignore-layout`.

### 2.3 Warning Shape

```json
{
  "key": "clipped-text:.summary-card h2:Text appears clipped vertically.",
  "kind": "clipped-text",
  "severity": "error",
  "selector": ".summary-card h2",
  "message": "Text appears clipped vertically.",
  "overflowPx": 92,
  "viewportWidth": 1440,
  "viewport": {"width": 1440, "height": 900},
  "box": {"x": 240, "y": 180, "width": 320, "height": 32},
  "persistent": false
}
```

Allowed `severity` values: `error`, `warning`, `note`.

### 2.4 Deduplication

Compute `key` as `kind + ":" + selector + ":" + message`.

The server records delivered warning keys in `delivered_layout_warning_keys` after `poll` returns warnings to the agent. If the same warning key is posted again after being delivered once, the server sets `persistent: true`.

### 2.5 Open-Time Gate & Persistent Banner

On initial session page load (unless `--no-gate` / `?gate=false` is set):

1. Show an overlay over the artifact iframe: `Checking layout before review...`
2. Run layout audit via `postMessage` into the sandboxed iframe.
3. If no `severity: "error"` warnings exist, remove the overlay.
4. If one or more error warnings exist, post warnings to `POST /api/{key}/layout-warnings`, change overlay text to `Layout issues were found and sent to the agent.`, and show a `Show anyway` button.
5. If audit does not complete within 5000ms, remove the overlay and show a non-blocking banner: `Layout audit timed out.`
6. After revealing with active warnings, show a persistent banner (`Layout warnings were sent to the agent.`) until a reload audit returns zero warnings.

### 2.6 Tests

Add tests proving horizontal overflow and clipped text detection, intentional scroll container exclusions, persistent warning deduplication, gate masking on error warnings, and `?gate=false` bypass.

---

## 3. Export Command

### 3.1 Command

```sh
interplan export <html-file> [--out <output-file>]
```

If `--out` is omitted, default to `<input basename>.export.html` (e.g., `/path/plan.html` -> `/path/plan.export.html`).

### 3.2 Parsing & Asset Resolution

Use `golang.org/x/net/html` for HTML parsing and serialization (no regex HTML parsing).

Resolve local relative assets strictly inside the artifact directory (symlink-safe via `filepath.EvalSymlinks`), inlining:

- `<link rel="stylesheet" href="local.css">`
- `<script src="local.js"></script>` (only when no CSP meta tag blocks inline scripts)
- `<img src="local.png">` and `<source src="local.webm">`
- CSS `url(...)` and `@font-face` URLs inside local stylesheets

Rules:

- Remote `http:` / `https:` references remain unchanged.
- Root-relative references (e.g. `/assets/app.css`) remain unchanged with a warning.
- `file://` references are removed and reported as rejected.
- Read the source artifact from disk so no Interplan SDK or `/api/` references are included.

### 3.3 Size Limits & CSP Handling

- Maximum single asset size: 10 MB (larger assets stay unchanged with warning `asset-too-large`).
- Maximum exported HTML size: 25 MB (exceeding fails with non-zero exit without writing output).
- If a CSP meta tag exists, permit `'unsafe-inline'` in `style-src` and `data:` in `img-src`/`font-src`/`media-src` as needed; never add `'unsafe-inline'` to `script-src` (emit warning `script-blocked-by-csp` instead).

### 3.4 Output Shape

```toon
export:
  source: /path/artifact.html
  output: /path/artifact.export.html
  bytes: 123456
  unresolved_local_assets: 0
  rejected_file_urls: 0
warnings[1]{kind,path,message}:
  asset-too-large,/path/big.png,"Asset exceeds 10 MB and was left unchanged."
next_step: Wrote standalone HTML.
```

---

## 4. Share Command

### 4.1 Command

```sh
interplan share <html-file> --provider local-dir --out-dir <directory>
```

Supports only `--provider local-dir` (unknown providers return `unsupported share provider "<provider>"`). Runs `export`, copies the exported HTML into `<directory>`, and writes `<directory>/interplan-share.json` with `public: false`.

### 4.2 Output Shape

```toon
share:
  provider: local-dir
  source: /path/artifact.html
  output: /path/shared/artifact.export.html
  public: false
next_step: Shared exported HTML in local directory.
```

---

## 5. Agent Hook Installer

### 5.1 Command

```sh
interplan setup hooks
```

Installs the bundled Interplan skill markdown into `.agents/skills/interplan/SKILL.md` relative to the current working directory (backing up any existing file to `SKILL.md.bak`), printing TOON by default or JSON with `--json`.

---

## 6. Verification Requirements

Before marking any remaining feature complete:

```sh
gofmt -w .
go vet ./...
go test -race ./...
go build -o ./bin/interplan ./cmd/interplan
```

Update `README.md`, `doc/IMPLEMENTATION_STATUS.md`, and `skills/interplan/SKILL.md` to reflect newly shipped capabilities.
