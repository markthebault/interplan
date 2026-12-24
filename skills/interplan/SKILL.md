---
name: interplan
description: Use Interplan for browser-reviewable local HTML artifacts when an agent needs user feedback on plans, UI mockups, architecture docs, reports, tables, or other rich HTML deliverables. Trigger when asked to open an artifact for review, collect browser annotations, poll for user feedback, send replies to the browser conversation, or apply targeted comments returned by `interplan poll`.
---

# Interplan Review

Use Interplan to present a local HTML artifact in a browser, collect visual/text/table/form annotations and image attachments, reply in the unified Conversation panel, and iterate until the user ends the session.

Discover all commands and flags directly from the CLI:

```sh
interplan --help
```

If `interplan` is not on `PATH`, check `./bin/interplan`.

## Before Authoring An Artifact

Pull built-in design rules, opt-in HTML snippets, and artifact-specific checks directly from the CLI:

```sh
interplan design
interplan playbook            # list available playbooks
interplan playbook <id>       # diagram | table | comparison | plan | code | input | slides
```

Use `--json` on any command if JSON is easier to parse than the default TOON output.

Place standalone review artifacts in a **dedicated temp directory** (`mktemp -d`, e.g. `"$(mktemp -d)/plan.html"`) instead of bare `/tmp/` so relative sibling assets stay isolated and unrelated files in `/tmp` are never in the artifact root directory.

Opt-in artifact hooks supported by the browser review UI:
- **Embedded draw.io diagrams (default for architecture/flow diagrams)**: Whenever an artifact includes an architecture, system, pipeline, data-flow, or state diagram, **prefer an embedded draw.io diagram** (`<div class="interplan-drawio" data-interplan-drawio="<id>" data-title="..."><script type="application/xml"><mxfile>...</mxfile></script></div>`, standard `.mxgraph`, or sibling `data-drawio-src="diagram.drawio"`) over CSS card stacks or hand-coded SVG. When diagramming cloud infrastructure (AWS, GCP, Azure), Kubernetes, networking, or other domains with rich draw.io icon libraries, **use official draw.io icon stencils and group containers as much as possible** (for example `shape=mxgraph.aws4.resourceIcon;resIcon=mxgraph.aws4.<service>` + `shape=mxgraph.aws4.group;grIcon=mxgraph.aws4.group_*`, `mxgraph.gcp2.*`, `mxgraph.azure.*`, `mxgraph.kubernetes.*`, or `shape=image;image=data:image/svg+xml,...`) instead of plain boxes. Interplan renders embedded draw.io offline as interactive SVG with zoom, multi-page tabs, clickable per-node annotations (`tag: "drawio-cell"`), and an **Edit in draw.io** overlay (`tag: "drawio-edit"` returning updated XML in `value.xml` + PNG preview attachment). Run `interplan design` and `interplan playbook diagram` for the exact template.
- `data-interplan-revisions` + `data-interplan-revision="<id>"`: populate the browser **Revisions** legend popover (up to 6 entries).
- `data-interplan-annotate="off"` on `<html>`: start in Explore mode for interactive artifacts.
- `data-interplan-action="<id>"` (with optional `data-interplan-prompt`): turn buttons into one-click structured decisions.
- `data-interplan-question="<key>"` / `data-interplan-queue-key="<key>"`: deduplicate reversible form inputs so only the latest choice is sent.

## Core Review Loop

1. Create a dedicated directory (`dir="$(mktemp -d)"`) and write a standalone `.html` artifact inside it (following `interplan design` and the matching `interplan playbook <id>`).
2. Open the review session:

```sh
interplan "$dir/artifact.html"
```

   Pass `--expose-external` only when a remote device on a **trusted private network or VPN** (such as Tailscale or a trusted LAN—never untrusted or public Wi-Fi) needs to review; it binds `0.0.0.0` and returns a LAN URL. Share the printed URL if the browser does not open automatically.
3. **Start polling immediately** without asking the user to confirm they are ready:

```sh
interplan poll "$dir/artifact.html"
```

   Polling blocks until the user submits feedback (**Send** or **Send & End**), the session ends, or `--timeout-ms` elapses.
4. Apply the returned feedback to the HTML artifact or project files. Editing the HTML file automatically triggers:
   - browser live reload (preserving scroll position), and
   - the `Working` delivery receipt on the user's message.
5. Reply to the user in the browser Conversation panel (marks user messages `Done`):
   - Standalone reply (without blocking):
     ```sh
     interplan reply "$dir/artifact.html" --agent-reply "Updated layout and card contrast."
     ```
   - Or send a reply and immediately resume polling:
     ```sh
     interplan poll "$dir/artifact.html" --agent-reply "Updated layout; ready for another look."
     ```
   - For multi-line Markdown replies, use `--agent-reply-file <path>` or `-` for stdin (mutually exclusive with `--agent-reply`):
     ```sh
     interplan reply "$dir/artifact.html" --agent-reply-file - <<'MD'
     ## Changes applied
     - Tightened the table column widths
     - Tagged round-2 edits in the Revisions legend
     MD
     ```
6. Repeat polling while `session_ended: false`. Stop when `poll` returns `session_ended: true` or `status: ended` (do not reopen a user-ended session unless explicitly asked with `--reopen`).

## Handling Feedback & Concurrency

Interplan feedback arrives only through `interplan poll`, never by grepping the HTML file.

Key fields in `poll` output:
- `tag: message`: general comment from the Conversation composer.
- `tag: element`: clicked element annotation (`selector`, `text`, and `target.table_row` / `target.table_column` when inside a table cell).
- `tag: drawio-cell`: clicked node/edge inside an embedded draw.io diagram (`target.diagram_id`, `target.cell_id`, `target.label`, `selector`).
- `tag: drawio-edit`: interactive diagram update saved from the **Edit in draw.io** overlay (`value.diagram_id`, `value.xml`, plus optional PNG preview in `attachments`); replace the diagram's XML in the HTML artifact with `value.xml`.
- `tag: text`: selected-text annotation (`text` quote + `target.context` + `selector`).
- `tag: input`: modified text, textarea, or select values from native form controls (only changed controls are sent).
- `tag: choice`: modified radio or checkbox group selections from native form controls.
- `tag: action`: one-click decision from a `data-interplan-action` button.
- `attachments`: optional uploaded reference images and freehand annotation sketches (`path`, `mime_type`, `width`, `height`, `bytes`) — open `path` directly to inspect user screenshots and drawings.
- `dom_snapshot`: compact snapshot of visible headings, landmarks, embedded draw.io containers, and annotated anchors.

Single-listener guard:
- Only one `poll` listener may watch a session at a time.
- If another caller is already polling, `poll` fails with `LISTENER_ACTIVE`. Pass `--takeover` to replace the existing listener (the displaced listener receives `LISTENER_REPLACED`).

## Ending & Server Lifecycle

- List sessions: `interplan list`
- End a session from the agent side: `interplan end "$dir/artifact.html"`
- Stop the background local server cleanly: `interplan stop` (or `interplan stop --port <port>`)
- Default port is `37917` (override via `--port` or `INTERPLAN_PORT`). The server binds loopback by default, writes per-port metadata (`server.json` or `server-<port>.json`) with `X-Interplan-Token` next to `state.json`, and auto-shuts down after idle timeout (`INTERPLAN_IDLE_TIMEOUT`, default `30m`, `0`/`off` to disable).

## Manual Demo Scripts

For human UI testing (not normal agent review loops), `./scripts/manual-complex-demo.sh` creates a private temp directory, opens the browser without polling so a developer can interact manually, and prints the exact `interplan poll` command to run separately.
