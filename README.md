# Interplan

Interplan is a local browser review loop for coding agents.

It lets an agent create an HTML artifact, open it in your browser, collect your visual annotations and comments, reply in a live Conversation panel, and iterate through a structured CLI protocol.

Use it for things that are easier to review visually than in chat:

- implementation plans
- architecture diagrams
- UI mockups
- reports
- comparisons
- tables
- prototypes
- design reviews

## Quick Start

Install the Interplan CLI:

```sh
curl -fsSL https://raw.githubusercontent.com/markthebault/interplan/main/scripts/install.sh | sh
```

Install the Interplan skill in the [Agent Skills](https://agentskills.io) format with [`npx skills`](https://github.com/vercel-labs/skills):

```sh
npx skills add markthebault/interplan --skill interplan
```

Then ask your coding agent to create or open an Interplan artifact for browser review.

## Use With Coding Agents

After installing the skill, invoke it from your coding agent with a prompt and an HTML file path.

Pi:

```text
/skill:interplan Create a browser-reviewable implementation plan /tmp/plan.html
```

Codex:

```text
$interplan Create a browser-reviewable implementation plan /tmp/plan.html
```

You can also ask naturally if your agent auto-loads skills:

```text
Use Interplan to create a browser-reviewable architecture plan at /tmp/architecture.html
```

The agent can pull built-in guidance with `interplan design` and `interplan playbook <id>`, open the artifact, immediately run `interplan poll`, apply browser feedback, reply via `interplan reply` or `--agent-reply`, and continue until you end the session.

## Install Details

The CLI installer downloads the latest GitHub Release for your platform, verifies `checksums.txt`, and installs `interplan` into `/usr/local/bin` or `$HOME/.local/bin`.

To choose another install directory:

```sh
INTERPLAN_INSTALL_DIR="$HOME/bin" sh -c "$(curl -fsSL https://raw.githubusercontent.com/markthebault/interplan/main/scripts/install.sh)"
```

Coding agents need the Interplan skill so they know when to create browser-reviewable artifacts, how to poll for feedback, and when to stop. The skill install command places the skill in an Agent Skills-compatible location for supported coding agents.

## How it works

1. The agent checks design guidance (`interplan design`) and an optional artifact playbook (`interplan playbook plan`).
2. The agent writes a standalone HTML file.
3. The agent runs:

   ```sh
   interplan /absolute/path/to/artifact.html
   ```

4. Interplan starts a local server and opens a browser review page.
5. You review the artifact in the browser—clicking elements, highlighting text, filling forms, or typing general feedback.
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

Create an artifact:

```sh
cat > /tmp/plan.html <<'HTML'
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
interplan /tmp/plan.html
```

Wait for feedback:

```sh
interplan poll /tmp/plan.html
```

Send a standalone reply (inline or multi-line Markdown from stdin/file):

```sh
interplan reply /tmp/plan.html --agent-reply "Updated the timeline section."
interplan reply /tmp/plan.html --agent-reply-file - <<'MD'
Updated the rollout plan:
- Added phase 2 rollback steps
- Highlighted changes in the Revisions legend
MD
```

Use JSON output if needed:

```sh
interplan poll /tmp/plan.html --json
```

Take over an existing poll listener if another caller is still attached:

```sh
interplan poll /tmp/plan.html --takeover
```

End a session from the CLI or stop the background server:

```sh
interplan end /tmp/plan.html
interplan stop
```

Check the installed binary version:

```sh
interplan --version
```

## CLI commands

```sh
interplan                         # list sessions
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
--expose-external                 # bind to 0.0.0.0 and return a LAN URL
--reopen                          # reopen a user-ended session
--port <port>                     # local server port (default 37917)
--timeout-ms 30000                # bound a poll wait
--takeover                        # replace an existing active poll listener
--agent-reply "Updated."          # send an agent reply (with reply or before poll)
--agent-reply-file <path|->       # read an agent reply from a file or stdin (-)
--version                         # print the binary version
```

## What the browser provides

The browser review UI supports:

- local iframe preview of the artifact with collapsible sidebar
- unified Conversation panel with live presence badge (`Agent listening`, `Agent working`, `No agent listening`), Markdown agent replies, and 3-stage delivery receipts (**Seen**, **Working**, **Done**)
- element, selected-text, and table-cell (row + column header) annotations
- image attachments in both the annotation modal and composer (paste screenshots, drag-and-drop, or file picker; stored locally and returned as file paths in `interplan poll`)
- queued note cards with inline **Edit** (scrolling back to the target) and **Remove**, plus session-scoped draft persistence across reloads
- structured input collection from native form controls, `data-interplan-question`, and `data-interplan-action`
- opt-in **Revisions** legend popover (`data-interplan-revisions` + `data-interplan-revision`) with step-through **Reveal** highlighting
- keyboard shortcuts:
  - `Cmd/Ctrl+I` to toggle Annotate/Explore mode (works from chrome or inside the iframe)
  - `Enter` to send/queue, `Shift+Enter` for a newline, `Cmd/Ctrl+Enter` to queue and immediately send from the annotation modal, `Escape` to close when empty
  - `Cmd+click` (macOS) / `Ctrl+click` (Linux/Windows) to follow links while in Annotate mode
- automatic live reload via SSE when the artifact file changes, preserving scroll position
- local security: Origin/Referer CSRF protection on mutating routes and token-authenticated `/shutdown`

The source HTML file remains portable. Interplan injects review behavior only when serving the artifact through the local review server.

## Local state & server lifecycle

Interplan stores session state and running server metadata (`server.json`) locally.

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

Run tests:

```sh
go test -race ./...
```

Build locally:

```sh
go build -o ./bin/interplan ./cmd/interplan
```

Local builds without release flags report `interplan dev`. Release binaries embed the GitHub release tag at build time, so `interplan --version` reports values like `interplan v0.2.0`.

Manual browser demo:

```sh
./scripts/manual-complex-demo.sh
```

## Releases

Interplan uses GitHub Actions, Conventional Commits, and Release Please for automated versioning and release binaries.

See [`doc/RELEASES.md`](doc/RELEASES.md).

## Roadmap

The remaining feature specification is tracked in [`doc/REMAINING_FEATURES_SPEC.md`](doc/REMAINING_FEATURES_SPEC.md).
