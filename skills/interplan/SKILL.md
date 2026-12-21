---
name: interplan
description: Use Interplan for browser-reviewable local HTML artifacts when an agent needs user feedback on plans, UI mockups, architecture docs, reports, tables, or other rich HTML deliverables. Trigger when asked to open an artifact for review, collect browser annotations, poll for user feedback, send replies to the browser conversation, or apply targeted comments returned by `interplan poll`.
---

# Interplan Review

Use Interplan to present a local HTML artifact in a browser, collect visual/text/table/form annotations, reply in the unified Conversation panel, and iterate until the user ends the session.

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

Opt-in artifact hooks supported by the browser review UI:
- `data-interplan-revisions` + `data-interplan-revision="<id>"`: populate the browser **Revisions** legend popover (up to 6 entries).
- `data-interplan-annotate="off"` on `<html>`: start in Explore mode for interactive artifacts.
- `data-interplan-action="<id>"` (with optional `data-interplan-prompt`): turn buttons into one-click structured decisions.
- `data-interplan-question="<key>"` / `data-interplan-queue-key="<key>"`: deduplicate reversible form inputs so only the latest choice is sent.
- `data-interplan-diagram="<id>"`: identify Mermaid or diagram containers.

## Core Review Loop

1. Write a standalone `.html` artifact (following `interplan design` and the matching `interplan playbook <id>`).
2. Open the review session:

```sh
interplan /absolute/path/to/artifact.html
```

   Pass `--expose-external` when a remote device on the LAN needs to review (binds to `0.0.0.0` and returns a LAN URL). Share the printed URL if the browser does not open automatically.
3. **Start polling immediately** without asking the user to confirm they are ready:

```sh
interplan poll /absolute/path/to/artifact.html
```

   Polling blocks until the user submits feedback (**Send** or **Send & End**), the session ends, or `--timeout-ms` elapses.
4. Apply the returned feedback to the HTML artifact or project files. Editing the HTML file automatically triggers:
   - browser live reload (preserving scroll position), and
   - the `Working` delivery receipt on the user's message.
5. Reply to the user in the browser Conversation panel (marks user messages `Done`):
   - Standalone reply (without blocking):
     ```sh
     interplan reply /absolute/path/to/artifact.html --agent-reply "Updated layout and card contrast."
     ```
   - Or send a reply and immediately resume polling:
     ```sh
     interplan poll /absolute/path/to/artifact.html --agent-reply "Updated layout; ready for another look."
     ```
   - For multi-line Markdown replies, use `--agent-reply-file <path>` or `-` for stdin (mutually exclusive with `--agent-reply`):
     ```sh
     interplan reply /absolute/path/to/artifact.html --agent-reply-file - <<'MD'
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
- `tag: text`: selected-text annotation (`text` quote + `target.context` + `selector`).
- `tag: input` / `choice` / `action`: structured values from native form controls or `data-interplan-action` buttons.
- `attachments`: optional uploaded reference images (`path`, `mime_type`, `width`, `height`, `bytes`) — open `path` directly to inspect user screenshots.
- `dom_snapshot`: compact snapshot of visible headings, landmarks, and annotated anchors.

Single-listener guard:
- Only one `poll` listener may watch a session at a time.
- If another caller is already polling, `poll` fails with `LISTENER_ACTIVE`. Pass `--takeover` to replace the existing listener (the displaced listener receives `LISTENER_REPLACED`).

## Ending & Server Lifecycle

- End a session from the agent side: `interplan end /absolute/path/to/artifact.html`
- Stop the background local server cleanly: `interplan stop` (or `interplan stop --port <port>`)
- Default port is `37917` (override via `--port` or `INTERPLAN_PORT`). The server writes `server.json` next to `state.json` and auto-shuts down after idle timeout (`INTERPLAN_IDLE_TIMEOUT`, default `30m`, `0`/`off` to disable).

## Manual Demo Scripts

For human UI testing (not normal agent review loops), `./scripts/manual-complex-demo.sh` opens the browser without polling so a developer can interact manually and then run `interplan poll` separately.
