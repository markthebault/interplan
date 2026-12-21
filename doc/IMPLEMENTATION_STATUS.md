# Interplan Implementation Status

Current implementation status across CLI, local server, browser UI, security hardening, and planned roadmap features.

## Shipped

### Core Infrastructure
- **CLI command normalization & flexible flags** — Bare HTML paths map to `open`; flags work cleanly before or after subcommands/files, with proper `--` terminator handling and port/timeout validation.
- **Session store** — Cached JSON persistence with `os.CreateTemp` + `Sync()` + atomic rename and automatic quarantine recovery if `state.json` is corrupt.
- **Session keys & capability tokens** — Stable SHA-256 session keys per canonical file paired with random 16-byte hex per-session browser capability tokens (`BrowserToken`).
- **Per-port server metadata** — OS-appropriate state paths (macOS/Linux/Windows) storing `state.json` and `server.json` (or `server-<port>.json` for custom ports) with `0600` permissions.
- **TOON & JSON output** — Default TOON format via `github.com/toon-format/toon-go`, plus `--json` across all commands.
- **Session status tracking** — `open`, `waiting`, `feedback`, and `ended`.
- **Network exposure** — `--expose-external` binds `0.0.0.0` and selects a routable LAN/VPN address (intended for trusted private networks / VPNs such as Tailscale or a trusted LAN).

### Commands
- `interplan` / `interplan list` — Session listing (queries running server when available, falls back to local state).
- `interplan <file>` / `interplan open <file>` — Open or resume a session (`--reopen`, `--no-open`, `--expose-external`, `--port`).
- `interplan poll <file>` — Event-driven long-poll for feedback (`--timeout-ms`, `--takeover`, `--agent-reply`, `--agent-reply-file`).
- `interplan reply <file>` — Standalone agent reply to browser chat (`--agent-reply`, `--agent-reply-file <path|->`).
- `interplan end <file>` — End a session from the agent side.
- `interplan server` — Foreground local server process with graceful `SIGINT`/`SIGTERM` shutdown.
- `interplan stop` — Token-authenticated graceful shutdown of a running background server (`--port`, refusing cross-port token reuse).
- `interplan playbook [id]` — List playbooks or print guidance for `diagram`, `table`, `comparison`, `plan`, `code`, `input`, `slides`.
- `interplan design` — Print design source priority, fallback layout/typography/color rules, and opt-in HTML snippets.
- `interplan --version` / `interplan help` — Version and CLI usage output.

### HTTP API & Server Lifecycle (Protocol v3)
- `GET /health` — Returns `protocol_version: 3`, `pid`, and `port`.
- `POST /shutdown` — Always fail-closed; requires `X-Interplan-Token` from per-port server metadata.
- **Token-authenticated CLI control routes** — `GET /api/sessions`, `POST /api/sessions`, `GET/POST /api/poll`, `POST /api/agent-reply`, `POST /api/end`, and `POST /shutdown` require `X-Interplan-Token` (constant-time comparison).
- **Per-session browser capability tokens** — `/session/{key}`, `/sse/{key}`, `/api/{key}/*`, and `/artifact/{key}/{token}/*` require the session's random capability token (`?t=<token>` or `X-Interplan-Session`).
- **Multi-session safe shutdown** — Ending a session stops the server only when no other open sessions, active polls, or pending prompts remain.
- **Idle auto-shutdown** — `INTERPLAN_IDLE_TIMEOUT` (default `30m`; `0`/`off` disables) when no SSE clients, active polls, or recent updates exist.
- **Event-driven `GET/POST /api/poll`** — In-memory event hub with single-listener guard (`409 LISTENER_ACTIVE` / `LISTENER_REPLACED` + `?takeover=true`) and `503 SERVER_SHUTTING_DOWN` on server shutdown.
- `POST /api/{key}/prompts` — Queue user feedback (with optional uploaded image attachments); rejects ended sessions with `409 SESSION_ENDED`.
- `POST /api/{key}/attachments` & `GET /api/{key}/attachments/{id}.{ext}` — Session-scoped image upload and serving (PNG, JPEG, WebP, GIF; dimension decoding, dedup, size cap, `CSP: default-src 'none'`).
- `GET /api/{key}/chat` — Unified chat history, presence (`listening`/`working`/`idle`), 3-stage receipts (`seen_at`, `working_at`, `done_at`), and `artifact_version`.
- `POST /api/{key}/layout-warnings` — Server-side ingestion and poll delivery (capped and rejected on ended sessions).
- `GET /session/{key}` & `GET /artifact/{key}/{token}/index.html` — Self-contained `//go:embed` browser chrome and parser-safe SDK injection.
- `GET /artifact/{key}/{token}/assets/*` — Symlink-safe (`EvalSymlinks`), directory-listing-free relative asset serving strictly confined to the artifact directory.
- `GET /sse/{key}` — Server-Sent Events for `event: reload`, `event: state`, and 25s keepalives.

### Security Hardening
- **DNS rebinding defense** — Global `Host` header allowlist (loopback by default, local interface IPs + hostname in `--expose-external` mode, plus `INTERPLAN_ALLOWED_HOSTS`).
- **Sandboxed opaque-origin artifact `<iframe>`** — `sandbox="allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox"` (no `allow-same-origin`) with strict `postMessage` bridge (`event.source` verification, no auto-send from artifact JS, safe `/api/` attachment URL checks, `http:`/`https:` link validation).
- **CSRF & request hardening** — `Sec-Fetch-Site` + `Origin`/`Referer` host checks, JSON `Content-Type` validation, `MaxBytesReader` body caps, and HTTP server `ReadHeaderTimeout`/`IdleTimeout`.
- **Response security headers** — Global `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`; `X-Frame-Options: DENY` + `Content-Security-Policy: frame-ancestors 'none'` on `/session/*`; `Content-Security-Policy: frame-ancestors 'self'` on `/artifact/*`; `Cache-Control: no-store` on served artifact HTML.
- **Strict artifact & platform validation** — `.html`/`.htm` regular-file + 32 MiB size enforcement server-side; strict `http:`/`https:` URL validation in `OpenBrowser`; SHA-pinned GitHub Actions with `persist-credentials: false`; TLS 1.2+ hardened `install.sh` with atomic binary replacement.

### Browser UI, `//go:embed` Assets & SDK
- **`//go:embed` frontend assets** — Clean standalone `chrome.html`, `chrome.css`, `chrome.js`, and `sdk.js` under `internal/server/assets/` with `json.Marshal` config injection.
- **Hardened HTML5 SDK scanner** — Skips `<script>`, `<style>`, `<textarea>`, `<title>`, `<xmp>`, `<iframe>`, `<noembed>`, `<noframes>`, `<plaintext>`, nested `<template>`, CDATA, and SVG self-closing `<script/>`, handling unclosed tags at EOF.
- **Unified Conversation panel + sticky composer** — Live SSE `event: state` sync, disconnect/reconnect indicators, Markdown agent replies, presence badge, and 3-stage receipts (**Seen**, **Working**, **Done**).
- **Image attachments** — Paste screenshots, drag-and-drop, or pick files in both the annotation modal and composer; previews, cancellation safety, and file paths delivered in `interplan poll`.
- **Element, text, and table-cell annotations** — Click elements, highlight text, or target `<td>`/`<th>` cells (`table_row` / `table_column` headers), with clickable bubbles to re-locate elements.
- **Queued note editing, draft safety & accessibility** — Inline Edit (including attachment removal) and Remove, `sessionStorage` draft persistence, modal focus trap + ARIA attributes, WCAG AA contrast, and `Send (N)` counter.
- **Dirty-only structured input collection** — Captures modified native controls (`tag: "input"` for text/textarea/select, `tag: "choice"` for radio/checkbox groups), `data-interplan-question`, `data-interplan-action`, and `window.interplan.queuePrompt()`.
- **Opt-in Revisions legend** — `data-interplan-revisions` + `data-interplan-revision` popover with swatches and step-through `Reveal` highlighting.
- **Rich DOM snapshot & live reload** — Compact visible structure snapshot (12,000-char cap) and SSE live reload preserving scroll position across the `postMessage` bridge.

## Partially Implemented

### Layout Warnings
- Server ingestion endpoint (`POST /api/{key}/layout-warnings`) and poll delivery are implemented.
- Browser-side layout defect detection (overflow, clipped/overlapping/spilling text), open-time gate (`--no-gate` / `?gate=false`), and persistent warning banner are not yet implemented.

## Planned (Not Yet Implemented)

- **Mermaid SVG node annotation** — Diagram-aware SVG node picker producing `tag: "mermaid-node"` with `diagram_id` and `node_id`.
- **Browser layout warning detection & open-time gate** — Automated overflow/clipping audit and gate overlay.
- **Standalone export (`interplan export <file>`)** — Inline local CSS, images, and fonts into a single portable HTML file.
- **Local share (`interplan share <file> --provider local-dir`)** — Export and publish to a local directory with manifest.
- **Agent hook installer (`interplan setup hooks`)** — Install the bundled skill file into `.agents/skills/interplan/SKILL.md`.

See [`doc/REMAINING_FEATURES_SPEC.md`](REMAINING_FEATURES_SPEC.md) for specifications of the remaining planned items.
