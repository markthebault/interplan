package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/markthebault/interplan/internal/session"
)

func renderChromeForTest(sess *session.Session) string {
	rec := httptest.NewRecorder()
	writeChrome(rec, sess)
	if rec.Code != http.StatusOK {
		panic("unexpected status")
	}
	return rec.Body.String()
}

func TestChromeTopBarConversationAndUXFeatures(t *testing.T) {
	body := renderChromeForTest(&session.Session{
		Key:    "abc123",
		File:   `/tmp/review <plan> & "notes".html`,
		Status: "open",
	})

	// File path must be HTML-escaped
	if !strings.Contains(body, `/tmp/review &lt;plan&gt; &amp; &#34;notes&#34;.html`) {
		t.Fatalf("expected HTML-escaped file path in chrome")
	}

	// Top bar controls, revisions popover, presence badge, sidebar toggle
	topBar := []string{
		`<strong>Interplan</strong>`,
		`id="annotate"`,
		`id="revisionsWrap" hidden`,
		`id="revisionsBtn"`,
		`id="revisionsPopover" hidden`,
		`id="revealRevision"`,
		`id="reload"`,
		`id="presenceBadge"`,
		`Agent listening`,
		`Agent working`,
		`No agent listening`,
		`id="toggleSidebar"`,
		`id="sidebarBadge"`,
		`id="endOnly"`,
		`localStorage.getItem(SIDEBAR_STORAGE_KEY)`,
		`localStorage.setItem(SIDEBAR_STORAGE_KEY`,
		`REVISION_SWATCHES`,
		`borderStyle: "solid"`,
		`borderStyle: "dashed"`,
		`borderStyle: "dotted"`,
		`borderStyle: "double"`,
		`borderStyle: "groove"`,
		`borderStyle: "ridge"`,
	}
	for _, needle := range topBar {
		if !strings.Contains(body, needle) {
			t.Errorf("chrome missing top bar / revisions / presence feature %q", needle)
		}
	}

	// Unified conversation panel, SSE state + 3s fallback polling, receipts, markdown, queued edit/remove
	conversation := []string{
		`id="chatFeed"`,
		`id="chips"`,
		`"/api/" + key + "/chat"`,
		`sse.addEventListener("state"`,
		`sse.addEventListener("reload"`,
		`setInterval(fetchChat, 3000)`,
		`👀 Seen`,
		`🛠️ Working`,
		`✅ Done`,
		`seen_at`,
		`working_at`,
		`done_at`,
		`function escapeHTML`,
		`function renderMarkdown`,
		`function renderInlineMarkdown`,
		`https?:\/\/`,
		`rel="noopener noreferrer"`,
		`border:1.5px dashed`,
		`"Queued"`,
		`editBtn.textContent = "Edit"`,
		`removeBtn.textContent = "Remove"`,
		`scrollArtifactToSelector`,
	}
	for _, needle := range conversation {
		if !strings.Contains(body, needle) {
			t.Errorf("chrome missing conversation / receipt / markdown / queue feature %q", needle)
		}
	}

	// Table-cell awareness, keyboard shortcuts, link following, draft persistence, DOM snapshot, 409 handling, responsive layout
	interactions := []string{
		`extractTableTargetMeta`,
		`table_column`,
		`table_row`,
		`colSpan`,
		`rowSpan`,
		`scope`,
		`isComposing`,
		`DRAFT_STORAGE_KEY`,
		`sessionStorage.setItem(DRAFT_STORAGE_KEY`,
		`sessionStorage.getItem(DRAFT_STORAGE_KEY`,
		`interplan:toggleAnnotate`,
		`IS_MAC`,
		`window.open(link.href, "_blank", "noopener,noreferrer")`,
		`hasModalContent`,
		`extractClipboardImages`,
		`bindImageDropAndPaste`,
		`uploadAttachmentEntry`,
		`renderAttachmentGallery`,
		`/attachments`,
		`composerAttachBtn`,
		`modalAttachBtn`,
		`collectDomSnapshot`,
		`collectNativeInputs`,
		`res.status === 409`,
		`data-interplan-action`,
		`data-interplan-annotate`,
		`· Interplan`,
		`data:image/svg+xml`,
		`@media (max-width: 860px)`,
	}
	for _, needle := range interactions {
		if !strings.Contains(body, needle) {
			t.Errorf("chrome missing interaction / shortcut / safety feature %q", needle)
		}
	}
}

func TestChromeEndedState(t *testing.T) {
	body := renderChromeForTest(&session.Session{
		Key:    "ended-key",
		File:   "/tmp/doc.html",
		Status: "ended",
	})
	for _, needle := range []string{
		`const initialSessionEnded = true;`,
		`class="ended-banner"`,
		`markSessionEnded("Session ended.")`,
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("ended chrome missing %q", needle)
		}
	}
}

func TestChromeScriptSyntaxAndMarkdownSafety(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available in PATH")
	}

	body := renderChromeForTest(&session.Session{
		Key:    "syntax-key",
		File:   "/tmp/doc.html",
		Status: "open",
	})
	script := extractScriptContent(t, body, "<script>")

	// 1. Verify JS parses cleanly
	checkCmd := exec.Command("node", "--check")
	checkCmd.Stdin = bytes.NewBufferString(script)
	if output, err := checkCmd.CombinedOutput(); err != nil {
		t.Fatalf("node --check failed on chrome script: %v\n%s", err, string(output))
	}

	// 2. Extract and functionally test escapeHTML + renderInlineMarkdown + renderMarkdown
	startFn := strings.Index(script, "function escapeHTML(")
	endFn := strings.Index(script, "function formatTime(")
	if startFn < 0 || endFn <= startFn {
		t.Fatalf("could not locate markdown functions in chrome script")
	}
	mdFunctions := script[startFn:endFn]
	harness := mdFunctions + `
const assert = require("assert");

// XSS prevention
const xss = renderMarkdown('<script>alert(1)</script> [bad](javascript:alert(2))');
assert(!xss.includes('<script>'), 'raw script tag must be escaped: ' + xss);
assert(!xss.includes('href="javascript:'), 'javascript: URL must not become a link: ' + xss);
assert(xss.includes('&lt;script&gt;alert(1)&lt;/script&gt;'), 'script tag should be HTML-escaped');

// Safe https link with asterisks inside URL
const linkOut = renderMarkdown('See [docs](https://example.com/a*b*c) and **bold** and *italic* and ` + "`" + `code *raw*` + "`" + `.');
assert(linkOut.includes('<a href="https://example.com/a*b*c" target="_blank" rel="noopener noreferrer">docs</a>'), 'link corrupted: ' + linkOut);
assert(linkOut.includes('<strong>bold</strong>'), 'bold missing: ' + linkOut);
assert(linkOut.includes('<em>italic</em>'), 'italic missing: ' + linkOut);
assert(linkOut.includes('<code>code *raw*</code>'), 'inline code should not parse italic: ' + linkOut);

// Headings, lists, fenced code, paragraphs + line breaks
const rich = renderMarkdown([
  '# Summary',
  '',
  'Line one',
  'Line two',
  '',
  '- Item A',
  '- Item B',
  '',
  '1. First',
  '2. Second',
  '',
  '` + "```" + `js',
  'const x = "<b>bold</b>";',
  '` + "```" + `'
].join('\n'));
assert(rich.includes('<h3>Summary</h3>'), 'heading missing: ' + rich);
assert(rich.includes('<p>Line one<br>Line two</p>'), 'paragraph break missing: ' + rich);
assert(rich.includes('<ul><li>Item A</li><li>Item B</li></ul>'), 'ul missing: ' + rich);
assert(rich.includes('<ol><li>First</li><li>Second</li></ol>'), 'ol missing: ' + rich);
assert(rich.includes('<pre><code>const x = &quot;&lt;b&gt;bold&lt;/b&gt;&quot;;</code></pre>'), 'fenced code missing: ' + rich);
console.log("OK");
`
	runCmd := exec.Command("node")
	runCmd.Stdin = bytes.NewBufferString(harness)
	if output, err := runCmd.CombinedOutput(); err != nil {
		t.Fatalf("markdown safety harness failed: %v\n%s", err, string(output))
	}

	// 3. Extract and functionally test extractTableTargetMeta
	startTbl := strings.Index(script, "function textFor(")
	endTbl := strings.Index(script, "function hideAnnotationHoverOutline(")
	if startTbl < 0 || endTbl <= startTbl {
		t.Fatalf("could not locate table target helpers in chrome script")
	}
	tableFunctions := script[startTbl:endTbl]
	tableHarness := tableFunctions + `
const assert = require("assert");

function makeCell(tag, text, opts = {}) {
  return {
    tagName: tag.toUpperCase(),
    innerText: text,
    textContent: text,
    colSpan: opts.colSpan || 1,
    rowSpan: opts.rowSpan || 1,
    cellIndex: opts.cellIndex ?? 0,
    _attrs: opts.attrs || {},
    getAttribute(k) { return this._attrs[k] ?? null; },
    closest(sel) {
      if (sel === "tr") return this._row || null;
      if (sel === "table") return this._table || null;
      if (sel === "thead") return this._inThead ? {} : null;
      return null;
    }
  };
}
function makeRow(cells, opts = {}) {
  const row = {
    cells,
    previousElementSibling: opts.prev || null,
    parentElement: opts.parent || {},
    querySelector(sel) {
      if (sel === "th") return cells.find(c => c.tagName === "TH") || null;
      return null;
    },
    closest(sel) {
      if (sel === "thead") return opts.inThead ? {} : null;
      return null;
    }
  };
  cells.forEach((c, idx) => { c._row = row; c.cellIndex = idx; c._inThead = !!opts.inThead; });
  return row;
}
function bindTable(headRows, bodyRows) {
  const table = { tHead: headRows.length ? { rows: headRows } : null, rows: [...headRows, ...bodyRows] };
  bodyRows.forEach((r, i) => { if (i > 0) r.previousElementSibling = bodyRows[i - 1]; });
  for (const r of [...headRows, ...bodyRows]) {
    for (const c of r.cells) c._table = table;
  }
  return table;
}

// Case 1: Clean thead + <th scope="row">
{
  const hRow = makeRow([makeCell("th", "Service"), makeCell("th", "Latency"), makeCell("th", "Status")], { inThead: true });
  const bRow = makeRow([makeCell("th", "Auth", { attrs: { scope: "row" } }), makeCell("td", "12ms"), makeCell("td", "OK")]);
  bindTable([hRow], [bRow]);
  const meta = extractTableTargetMeta(bRow.cells[1]);
  assert.strictEqual(meta.table_column, "Latency");
  assert.strictEqual(meta.table_row, "Auth");
}

// Case 2: Merged colspan header omits table_column rather than guessing
{
  const hRow = makeRow([makeCell("th", "Service"), makeCell("th", "Metrics", { colSpan: 2 })], { inThead: true });
  const bRow = makeRow([makeCell("th", "Billing", { attrs: { scope: "row" } }), makeCell("td", "40ms"), makeCell("td", "OK")]);
  bindTable([hRow], [bRow]);
  const meta = extractTableTargetMeta(bRow.cells[1]);
  assert.strictEqual(meta.table_column, undefined);
  assert.strictEqual(meta.table_row, "Billing");
}

// Case 3: Prior row with rowspan > 1 omits ambiguous headers
{
  const hRow = makeRow([makeCell("th", "Group"), makeCell("th", "Item"), makeCell("th", "Value")], { inThead: true });
  const bRow1 = makeRow([makeCell("td", "Core", { rowSpan: 2 }), makeCell("td", "API"), makeCell("td", "99%")]);
  const bRow2 = makeRow([makeCell("td", "Worker"), makeCell("td", "98%")]);
  bindTable([hRow], [bRow1, bRow2]);
  const meta = extractTableTargetMeta(bRow2.cells[1]);
  assert.strictEqual(meta.table_column, undefined);
  assert.strictEqual(meta.table_row, undefined);
}

console.log("TABLE_OK");
`
	tableCmd := exec.Command("node")
	tableCmd.Stdin = bytes.NewBufferString(tableHarness)
	if output, err := tableCmd.CombinedOutput(); err != nil {
		t.Fatalf("table target harness failed: %v\n%s", err, string(output))
	}
}
