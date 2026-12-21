# Interplan Implementation Status vs Spec

Comparison against the Interplan feature specification sections.

## ✅ Fully Implemented

### Core Infrastructure
- ✅ **CLI command normalization** - Bare HTML paths → `open`; flexible flag ordering before or after positional arguments
- ✅ **Session store** - JSON persistence with atomic writes
- ✅ **Session key derivation** - SHA256-based, stable per file
- ✅ **State directory** - OS-appropriate paths (macOS/Linux/Windows) for `state.json` and `server.json`
- ✅ **TOON output** - Default format with `github.com/toon-format/toon-go`
- ✅ **JSON output** - Via `--json` flag
- ✅ **Session status tracking** - open, waiting, feedback, ended
- ✅ **Network exposure** - `--expose-external` binds to `0.0.0.0` and returns a LAN URL

### Commands
- ✅ `interplan` / `interplan list` - Session listing
- ✅ `interplan <file>` - Alias for `open`
- ✅ `interplan open <file>` - Open/resume session (supports `--reopen`, `--no-open`, `--expose-external`)
- ✅ `interplan poll <file>` - Event-driven long-poll for feedback (supports `--timeout-ms`, `--takeover`, `--agent-reply`, `--agent-reply-file`)
- ✅ `interplan reply <file>` - Standalone agent reply to browser chat (`--agent-reply`, `--agent-reply-file <path|->`)
- ✅ `interplan end <file>` - End session from agent
- ✅ `interplan server` - Foreground server process
- ✅ `interplan stop` - Authenticated graceful shutdown of background server (`--port`)
- ✅ `interplan playbook [id]` - List playbooks or print guidance for `diagram`, `table`, `comparison`, `plan`, `code`, `input`, `slides`
- ✅ `interplan design` - Print design source priority, fallback layout/typography/color rules, and opt-in HTML snippets
- ❌ `interplan export <file>` - Export with inlined assets (not implemented)
- ❌ `interplan share <file>` - Publish to hosting (not implemented)
- ❌ `interplan setup hooks` - Install agent hooks (not implemented)

### HTTP API & Server Lifecycle (Protocol v3)
- ✅ `GET /health` - Health check returning `protocol_version: 3`, `pid`, `port` (CLI accepts v2 and v3)
- ✅ `POST /shutdown` - Token-authenticated (`X-Interplan-Token` from `server.json`) graceful shutdown
- ✅ **Multi-session safe shutdown** - Ending a session only stops the server when no other sessions remain open
- ✅ **Idle auto-shutdown** - `INTERPLAN_IDLE_TIMEOUT` (default `30m`; `0`/`off` disables) when no SSE clients, polls, or recent updates exist
- ✅ **Event-driven `GET /api/poll`** - In-memory event hub with single-listener guard (`409 LISTENER_ACTIVE` / `LISTENER_REPLACED` + `?takeover=true`)
- ✅ `POST /api/sessions` - Create/resume session
- ✅ `POST /api/{key}/prompts` - Queue user feedback; rejects ended sessions with `409 SESSION_ENDED`
- ✅ `POST /api/{key}/end` - End from browser
- ✅ `POST /api/end` - End from agent
- ✅ `POST /api/agent-reply` - Agent chat reply (marks delivered user messages `Done`)
- ✅ `GET /api/{key}/chat` - Unified chat history, presence (`listening`/`working`/`idle`), and 3-stage receipts (`seen_at`, `working_at`, `done_at`)
- ✅ `POST /api/{key}/layout-warnings` - Queue layout warnings
- ✅ `GET /session/{key}` - Browser chrome
- ✅ `GET /artifact/{key}/index.html` - Artifact with parser-safe SDK injection
- ✅ `GET /artifact/{key}/assets/*` - Relative assets with path traversal protection
- ✅ `GET /sse/{key}` - Server-Sent Events for `event: reload` and `event: state`
- ✅ **CSRF protection** - Origin/Referer host check middleware on mutating `POST` routes (`/api/*`, `/shutdown`)

### Browser UI & SDK
- ✅ **Unified Conversation panel + sticky composer** - Live chat synced via SSE `event: state` (with fallback polling)
- ✅ **Agent Markdown rendering** - Safe HTML-escaped Markdown subset in agent chat bubbles
- ✅ **Agent presence badge** - Live `Agent listening` / `Agent working` / `No agent listening` indicator
- ✅ **3-stage delivery receipts** - `Seen` (on poll delivery), `Working` (on artifact file edit), `Done` (on agent reply)
- ✅ **Collapsible sidebar** - Remembers state in `localStorage` and shows queued count badge when collapsed
- ✅ **Annotate / Explore toggle** - With `Cmd/Ctrl+I` shortcut from chrome or iframe, plus opt-in `data-interplan-annotate="off"`
- ✅ **Element, text, and table-cell annotations** - Click elements, select text, or click `<td>`/`<th>` cells (resolving `table_row` and `table_column` headers)
- ✅ **Queued note editing & draft safety** - Inline Edit (scrolls back to target) and Remove; `sessionStorage` draft persistence across reloads
- ✅ **Keyboard shortcuts** - `Cmd/Ctrl+I`, `Enter`/`Shift+Enter`, `Cmd/Ctrl+Enter` queue & send, `Escape` guard, `Cmd/Ctrl+click` link following
- ✅ **Opt-in Revisions legend** - `data-interplan-revisions` popover with swatches and step-through `Reveal` highlighting
- ✅ **Parser-safe SDK injection** - Stdlib HTML scanner skipping comments, `<script>`, and `<style>` blocks
- ✅ **Rich DOM snapshot** - Compact visible structure snapshot (capped at 12,000 chars) sent with feedback
- ✅ **Structured input collection** - `window.interplan.queuePrompt()`, native form control scanning (`input`, `textarea`, `select`, radios, checkboxes), `data-interplan-question` deduplication, and `data-interplan-action` click capture
- ✅ **Document meta syncing** - `window.interplan.setDocumentMeta({title, icon})` and load-time `<title>`/favicon propagation
- ✅ **Live reload** - File watching with SSE push and scroll preservation

### Playbooks & Design Guidance
- ✅ `interplan playbook` (list all 7) and `interplan playbook <id>` (`diagram`, `table`, `comparison`, `plan`, `code`, `input`, `slides`)
- ✅ `interplan design` with source priority (`user-request`, `project-system`, `interplan-fallback`), fallback styling rules, and opt-in HTML snippets
- ✅ Strict TOON and `--json` output for all guidance commands

## ⚠️ Partially Implemented

### Layout Warnings
- ✅ Ingestion endpoint (`POST /api/{key}/layout-warnings`) and poll delivery
- ❌ Browser-side layout defect detection (overflow, clipped/overlapping/spilling text)
- ❌ Open-time layout gate (`--no-gate` / `?gate=false`) and persistent warning banner

### Security Hardening
- ✅ Path traversal protection on relative assets
- ✅ Origin/Referer CSRF middleware on mutating `POST` routes
- ✅ Token-authenticated `/shutdown` endpoint
- ❌ Explicit CSP headers and `iframe` sandbox attributes

## ❌ Not Implemented

### Mermaid Node Annotation
- ❌ Mermaid SVG node picker producing `tag: "mermaid-node"` with `diagram_id` and `node_id`

### Export
- ❌ `interplan export <file> [--out <output>]` with local asset inlining, CSP handling, and size limits

### Share
- ❌ `interplan share <file>` hosting upload

### Agent Hooks
- ❌ `interplan setup hooks` runtime hook installer

## 📊 Implementation Progress Summary

### By Feature Area
- **CLI & Session Store**: ✅ 100% Complete
- **Local Server & Lifecycle**: ✅ 100% Complete (v3 health, `stop`, idle shutdown, multi-session safety, event-driven poll, CSRF)
- **Browser Chrome & Conversation UX**: ✅ 95% Complete (conversation, receipts, presence, table cells, revisions legend, shortcuts, drafts; missing Mermaid node picker & layout gate)
- **SDK Injection & Structured Inputs**: ✅ 95% Complete (parser-safe injection, DOM snapshot, native controls, actions, questions, doc meta)
- **Playbooks & Design Guidance**: ✅ 100% Complete
- **Layout Warning Detection & Gate**: ⚠️ 20% Complete (server API ready, browser detector pending)
- **Export / Share / Hooks**: ❌ 0% Complete

## 🚀 Recommended Next Steps

1. ✅ ~~Open, server, browser shell, prompt queue, poll, send-and-end, TOON output~~ - DONE
2. ✅ ~~Unified conversation panel, Markdown agent replies, presence, 3-stage receipts, `reply` command~~ - DONE
3. ✅ ~~Rich DOM snapshot, parser-safe SDK injection, structured native inputs, actions, table cells, revisions legend~~ - DONE
4. ✅ ~~Server lifecycle (`stop`, `server.json`, idle shutdown, multi-session safety, `--takeover`, CSRF)~~ - DONE
5. ✅ ~~Playbooks and design guidance (`playbook`, `design`)~~ - DONE
6. ❌ **Mermaid node annotation** - Diagram-aware SVG node targeting
7. ❌ **Layout warning detection & open-time gate** - Overflow/clipping checks + gate overlay
8. ❌ **Export** - Standalone HTML asset inlining
9. ❌ **Share & agent hooks**
