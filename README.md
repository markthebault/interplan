# Interplan

Interplan is a local browser review loop for coding agents.

It lets an agent create an HTML artifact, open it in your browser, collect your visual annotations, screenshots, form inputs, and comments, reply in a live Conversation panel, and iterate through a structured CLI protocol.

Use it for things that are easier to review visually than in chat:

- implementation plans
- architecture diagrams
- UI mockups
- reports
- comparisons
- tables
- prototypes
- design reviews

## Architecture

```text
+-----------------------+     X-Interplan-Token + JSON     +----------------------------------+
|     Coding Agent      | -------------------------------> |     Local Interplan Server       |
|  interplan open/poll  | <------------------------------- |  127.0.0.1:37917 (loopback)      |
|  reply / end / stop   |      TOON / JSON feedback        |  - Host allowlist + CSRF guard   |
+-----------------------+                                  |  - SSE (/sse/{key}) live updates |
           |                                               |  - state.json + server.json      |
           | writes standalone .html                       +----------------------------------+
           v                                                  |                           |
+-----------------------+       file watcher                  | /session/{key}?t=<tok>    | /artifact/{key}/{tok}/*
|  Dedicated Temp Dir   | ------------------------------------+                           | (symlink-safe)
|  $(mktemp -d)/plan.html                                     v                           v
+-----------------------+                          +--------------------------------------------------+
                                                   | Browser Chrome (/session/{key})                  |
                                                   | - Conversation panel, presence & receipts        |
                                                   | - Image attachments & queued annotations         |
                                                   |   +------------------------------------------+   |
                                                   |   | Sandboxed Opaque-Origin Artifact Iframe  |   |
                                                   |   | (sandbox without allow-same-origin)      |   |
                                                   |   | <--- validated postMessage bridge --->   |   |
                                                   |   +------------------------------------------+   |
                                                   +--------------------------------------------------+
```

## Quick Start

Install the Interplan CLI (macOS and Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/markthebault/interplan/main/scripts/install.sh | sh
```

Install the Interplan skill in the [Agent Skills](https://agentskills.io) format with [`npx skills`](https://github.com/vercel-labs/skills):

```sh
npx skills add markthebault/interplan --skill interplan
```

Then ask your coding agent to create or open an Interplan artifact for browser review.

## Use With Coding Agents

After installing the skill, ask any coding agent that supports Agent Skills or shell commands to create and review an artifact in a dedicated temp directory.

Agent-neutral prompt:

```text
Use Interplan to create a browser-reviewable implementation plan in a dedicated temp directory (mktemp -d) and poll for my feedback.
```

Gemini:

```text
Use the interplan skill to build a browser-reviewable architecture plan in a dedicated temp directory and wait for my annotations.
```

Claude:

```text
/interplan Create a browser-reviewable implementation plan in a dedicated temp directory and iterate on my browser feedback.
```

Codex:

```text
$interplan Create a browser-reviewable implementation plan in a dedicated temp directory.
```

Pi:

```text
/skill:interplan Create a browser-reviewable implementation plan in a dedicated temp directory.
```

The agent can pull built-in guidance with `interplan design` and `interplan playbook <id>`, open the artifact, immediately run `interplan poll`, apply browser feedback, reply via `interplan reply` or `--agent-reply`, and continue until you end the session.

## Install Details

The installer downloads the latest GitHub Release for macOS or Linux over HTTPS (TLS 1.2+), verifies `checksums.txt`, extracts only the `interplan` binary, and installs it atomically into `/usr/local/bin` or `$HOME/.local/bin`.

Install into a custom directory:

```sh
curl -fsSL https://raw.githubusercontent.com/markthebault/interplan/main/scripts/install.sh | INTERPLAN_INSTALL_DIR="$HOME/bin" sh
```

Pin a specific release version:

```sh
curl -fsSL https://raw.githubusercontent.com/markthebault/interplan/main/scripts/install.sh | INTERPLAN_VERSION=v0.3.0 sh
```

### Windows Manual Install

1. Download `interplan_vX.Y.Z_windows_amd64.zip` and `checksums.txt` from [GitHub Releases](https://github.com/markthebault/interplan/releases).
2. Verify the archive checksum with `Get-FileHash -Algorithm SHA256 .\interplan_vX.Y.Z_windows_amd64.zip` against `checksums.txt`.
3. Extract `interplan.exe` and place it in a folder on your `PATH`.

Alternatively, build from source on any platform with Go 1.24+:

```sh
go install github.com/markthebault/interplan/cmd/interplan@latest
```

Coding agents need the Interplan skill so they know when to create browser-reviewable artifacts, how to poll for feedback, and when to stop. The `npx skills` command places the skill in an Agent Skills-compatible location for supported coding agents.

## How it works

1. The agent checks design guidance (`interplan design`) and an optional artifact playbook (`interplan playbook plan`).
2. The agent writes a standalone HTML file into a dedicated temp directory (for example, `$(mktemp -d)/plan.html`).
3. The agent runs:

   ```sh
   interplan /absolute/path/to/artifact.html
   ```

4. Interplan starts a local server and opens a browser review page.
5. You review the artifact in the browser—clicking elements, highlighting text, annotating table cells, attaching screenshots, filling forms, or typing general feedback.
6. The agent immediately waits for feedback with:

   ```sh
   interplan poll /absolute/path/to/artifact.html
   ```

7. Poll returns structured feedback as TOON by default, or JSON with `--json`, and updates the browser receipt to **Seen**.
8. The agent edits the artifact or project files; the browser reloads automatically and updates the receipt to **Working**.
9. The agent sends a status reply (`interplan reply` or `interplan poll --agent-reply` / `--agent-reply-file`), rendering Markdown in the Conversation panel and marking messages **Done**.
10. The loop continues until you click **Send & End** or end the session.

The key behavior is that the agent does not ask you to "let me know when done". It opens the session, starts polling, and waits silently until browser feedback arrives.

## Basic usage

Create an artifact in a dedicated temp directory:

```sh
dir="$(mktemp -d)"
cat > "$dir/plan.html" <<'HTML'
<!doctype html>
<html>
  <head><meta charset="utf-8"><title>Plan</title></head>
  <body>
    <h1>Implementation Plan</h1>
    <p>Review this plan and annotate anything that should change.</p>
  </body>
</html>
HTML
```

Inspect design guidance or playbooks:

```sh
interplan design
interplan playbook
interplan playbook plan
```

Open an artifact for review:

```sh
interplan "$dir/plan.html"
```

Wait for feedback:

```sh
interplan poll "$dir/plan.html"
```

Send a standalone reply (inline or multi-line Markdown from stdin/file):

```sh
interplan reply "$dir/plan.html" --agent-reply "Updated the timeline section."
interplan reply "$dir/plan.html" --agent-reply-file - <<'MD'
Updated the rollout plan:
- Added phase 2 rollback steps
- Highlighted changes in the Revisions legend
MD
```

Use JSON output if needed:

```sh
interplan poll "$dir/plan.html" --json
```

Take over an existing poll listener if another caller is still attached:

```sh
interplan poll "$dir/plan.html" --takeover
```

List sessions, end a session from the CLI, or stop the background server:

```sh
interplan list
interplan end "$dir/plan.html"
interplan stop
```

Check the installed binary version:

```sh
interplan --version
```

## CLI commands

```sh
interplan                         # list sessions
interplan list                    # list sessions
interplan <file.html>             # open or resume a browser review session
interplan open <file.html>        # same as above
interplan poll <file.html>        # wait for browser feedback
interplan reply <file.html>       # send an agent reply to the browser chat
interplan end <file.html>         # end a session from the agent side
interplan server                  # run the local server in the foreground
interplan stop                    # stop the running local server
interplan playbook [id]           # list playbooks or print guidance for a playbook
interplan design                  # print design priority, fallback rules, and snippets
interplan --version               # print the binary version
interplan help                    # show usage help
```

Useful flags:

```sh
--json                            # print JSON instead of TOON
--no-open                         # do not open the browser automatically
--expose-external                 # bind to 0.0.0.0 and return a LAN URL (trusted networks only)
--reopen                          # reopen a user-ended session
--port <port>                     # local server port (default 37917)
--timeout-ms 30000                # bound a poll wait
--takeover                        # replace an existing active poll listener
--agent-reply "Updated."          # send an agent reply (with reply or before poll)
--agent-reply-file <path|->       # read an agent reply from a file or stdin (-)
--version                         # print the binary version
```

## Environment variables

| Variable | Default | Purpose |
|---|---|---|
| `INTERPLAN_PORT` | `37917` | Override the local HTTP server port (when `--port` is not passed). |
| `INTERPLAN_NO_OPEN` | unset | Set to `1` or `true` to disable automatic browser launch on `open`. |
| `INTERPLAN_ALLOWED_HOSTS` | unset | Comma- or space-separated extra hostnames/IPs permitted by the `Host` header allowlist. |
| `INTERPLAN_IDLE_TIMEOUT` | `30m` | Auto-shutdown timeout when idle (Go duration, e.g. `15m`; set `0` or `off` to disable). |
| `INTERPLAN_INSTALL_DIR` | `/usr/local/bin` or `~/.local/bin` | Target directory used by `scripts/install.sh`. |
| `INTERPLAN_VERSION` | latest release | Pin a specific release tag (e.g. `v0.3.0`) in `scripts/install.sh`. |

## Security Model

Interplan is designed for safe local review of HTML artifacts generated by coding agents:

- **Loopback by default**: The server binds to `127.0.0.1` (`port 37917`) unless `--expose-external` is explicitly passed.
- **Authenticated CLI control API**: On startup, the server generates a 32-byte random hex token (`crypto/rand`) stored with `0600` permissions in per-port server metadata (`server.json`, or `server-<port>.json` for custom ports). All CLI control routes (`GET /api/sessions`, `POST /api/sessions`, `GET/POST /api/poll`, `POST /api/agent-reply`, `POST /api/end`, and `POST /shutdown`) require `X-Interplan-Token`.
- **Per-session browser capability tokens**: Browser routes (`/session/{key}`, `/sse/{key}`, `/api/{key}/*`, and `/artifact/{key}/{token}/*`) are gated by a random per-session capability token (`?t=<token>` or `X-Interplan-Session`).
- **DNS rebinding defense (`Host` allowlist)**: Every request is checked against an allowlist of `Host` values—only `127.0.0.1`, `localhost`, and `::1` in loopback mode, plus local interface IPs and machine hostname when `--expose-external` is active, plus any entries in `INTERPLAN_ALLOWED_HOSTS`.
- **Sandboxed opaque-origin artifact iframe**: Artifacts render inside `<iframe sandbox="allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox">` (without `allow-same-origin`) and communicate with the browser chrome solely over a validated `postMessage` bridge. Artifact scripts cannot access chrome DOM, call `/api/*`, inject `javascript:` links, or auto-submit prompts without an explicit user click.
- **CSRF & header hardening**: Mutating `POST` routes enforce `Sec-Fetch-Site` and `Origin`/`Referer` host matching plus JSON content-type and body size limits. Responses set `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY` / `Content-Security-Policy: frame-ancestors 'none'` on the chrome shell, and `Content-Security-Policy: frame-ancestors 'self'` on artifact frames.
- **Symlink-safe asset & attachment serving**: Only regular `.html`/`.htm` files can be opened as artifacts. Relative asset serving resolves symlinks (`EvalSymlinks`), confines paths strictly inside the artifact's directory, and disables directory listings. Uploaded image attachments are scoped per session key and served with `Content-Security-Policy: default-src 'none'`. Place artifacts in a dedicated directory (such as `mktemp -d`) rather than bare `/tmp/` so unrelated sibling files are never alongside the artifact.

> **Warning on `--expose-external`**: Passing `--expose-external` intentionally binds the server to `0.0.0.0` over plain HTTP so you can review artifacts from another device (such as a phone, tablet, or remote workstation). **Use `--expose-external` only on trusted private networks or VPNs** (for example, Tailscale or a trusted home/office LAN)—never on untrusted or public Wi-Fi.

## What the browser provides

The browser review UI supports:

- sandboxed opaque-origin iframe preview of the artifact with collapsible sidebar (plus a mobile bottom dock & swipeable Conversation sheet on narrow viewports)
- unified Conversation panel with live presence badge (`Agent listening`, `Agent working`, `No agent listening`), Markdown agent replies, and 3-stage delivery receipts (**Seen**, **Working**, **Done**)
- element, selected-text, table-cell (row + column header), and draw.io node (`drawio-cell`) annotations
- **embedded draw.io diagrams directly in HTML**: place inline `<mxfile>` XML inside `<div class="interplan-drawio" data-interplan-drawio="..."><script type="application/xml">...</script></div>`, standard `<div class="mxgraph" data-mxgraph='{"xml":"..."}'></div>`, or reference a sibling `.drawio` file via `data-drawio-src="diagram.drawio"`. Interplan renders diagrams offline as crisp interactive SVG with zoom controls, multi-page tabs, per-cell annotations, and an **Edit in draw.io** button that opens `embed.diagrams.net` and queues the updated XML + PNG preview (`tag: "drawio-edit"`) for the agent
- **freehand drawing canvas in the annotation modal**: toggle **Draw** alongside the text note and image attachments to sketch with Pen, Arrow, Box, Eraser, colors, stroke sizes, and Undo; drawings auto-export as crisp PNG attachments delivered to the agent alongside your text comment
- image attachments in both the annotation modal and composer (paste screenshots, drag-and-drop, or file picker; stored locally per session and returned as file paths in `interplan poll`)
- queued note cards with inline **Edit** (scrolling back to the target) and **Remove**, plus session-scoped draft persistence across reloads
- dirty-only structured input collection from native form controls (`input`, `textarea`, `select`, radios, checkboxes), `data-interplan-question`, and `data-interplan-action`
- opt-in **Revisions** legend popover (`data-interplan-revisions` + `data-interplan-revision`) with step-through **Reveal** highlighting
- keyboard shortcuts:
  - `Cmd/Ctrl+I` to toggle Annotate/Explore mode (works from chrome or inside the iframe)
  - `Enter` to send/queue, `Shift+Enter` for a newline, `Cmd/Ctrl+Enter` to queue and immediately send from the annotation modal, `Escape` to close when empty
  - `Cmd+click` (macOS) / `Ctrl+click` (Linux/Windows) to follow `http`/`https` links while in Annotate mode
- automatic live reload via SSE when the artifact file changes, preserving scroll position

The source HTML file remains portable. Interplan injects review behavior only when serving the artifact through the local review server.

## Local state & server lifecycle

Interplan stores session state and running server metadata (`server.json`, or `server-<port>.json` for custom ports) locally.

macOS:

```text
~/Library/Application Support/interplan/state.json
~/Library/Application Support/interplan/server.json
```

Linux:

```text
${XDG_STATE_HOME:-~/.local/state}/interplan/state.json
${XDG_STATE_HOME:-~/.local/state}/interplan/server.json
```

Windows:

```text
%LocalAppData%\interplan\state.json
%LocalAppData%\interplan\server.json
```

Feedback is queued in local state until `interplan poll` delivers it to the agent. The background server automatically shuts down after 30 minutes of idle time (configurable via `INTERPLAN_IDLE_TIMEOUT`, or `0`/`off` to disable) and can be stopped anytime with `interplan stop`.

## Development

Requires **Go 1.24+**.

Run vet and tests:

```sh
go vet ./...
go test -race ./...
```

Build locally:

```sh
go build -o ./bin/interplan ./cmd/interplan
```

Local builds without release flags report `interplan dev`. Release binaries embed the GitHub release tag at build time, so `interplan --version` reports values like `interplan v0.3.0`.

Manual browser demo:

```sh
./scripts/manual-complex-demo.sh
```

## Releases

Interplan uses GitHub Actions, Conventional Commits, and Release Please for automated versioning and release binaries.

See [`doc/RELEASES.md`](doc/RELEASES.md).

## Roadmap

Planned enhancements beyond the current release:

- **Mermaid SVG node annotation**: diagram-aware SVG node picker producing `tag: "mermaid-node"` with diagram and node IDs.
- **Browser layout audit & open-time gate**: automated detection of horizontal overflow, clipped/overlapping text, and optional `--no-gate` bypass.
- **Standalone HTML export**: `interplan export <file>` to inline local CSS, images, and fonts into a portable single-file snapshot.
- **Local sharing & hook setup**: `interplan share <file> --provider local-dir` and `interplan setup hooks`.

See [`doc/IMPLEMENTATION_STATUS.md`](doc/IMPLEMENTATION_STATUS.md) for a detailed breakdown of shipped and planned capabilities.
