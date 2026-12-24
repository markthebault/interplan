package server

import (
	"bytes"
	"encoding/json"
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

func TestChromeEmbeddedAssetsAndSandboxedIframe(t *testing.T) {
	body := renderChromeForTest(&session.Session{
		Key:    "abc123",
		File:   `/tmp/review <plan> & "notes".html`,
		Status: "open",
	})

	// File path must be HTML-escaped
	if !strings.Contains(body, `/tmp/review &lt;plan&gt; &amp; &#34;notes&#34;.html`) {
		t.Fatalf("expected HTML-escaped file path in chrome")
	}

	// Sandboxed opaque-origin iframe WITHOUT allow-same-origin
	wantIframe := `<iframe id="artifact" title="Artifact preview" sandbox="allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox" src="/artifact/abc123/index.html"></iframe>`
	if !strings.Contains(body, wantIframe) {
		t.Fatalf("expected sandboxed iframe %q in chrome", wantIframe)
	}
	if strings.Contains(body, "allow-same-origin") {
		t.Fatalf("chrome must NOT grant allow-same-origin to artifact iframe")
	}

	// Must never touch same-origin iframe internals directly
	for _, forbidden := range []string{
		"frame.contentDocument",
		"contentWindow.document",
		"contentWindow.location.reload",
		"contentWindow.interplan",
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("chrome must not access opaque-origin iframe via %q", forbidden)
		}
	}

	// Safe JSON config block
	cfgRaw := extractScriptContent(t, body, `<script id="interplan-config" type="application/json">`)
	var cfg chromeConfig
	if err := json.Unmarshal([]byte(cfgRaw), &cfg); err != nil {
		t.Fatalf("invalid interplan-config JSON %q: %v", cfgRaw, err)
	}
	if cfg.Key != "abc123" || cfg.BrowserToken != "" || cfg.InitialSessionEnded {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestChromeBrowserTokenWiringAndEscaping(t *testing.T) {
	body := renderChromeForTest(&session.Session{
		Key:          "abc123",
		BrowserToken: "0123456789abcdef0123456789abcdef",
		File:         "/tmp/doc.html",
		Status:       "open",
	})

	wantSrc := `src="/artifact/abc123/0123456789abcdef0123456789abcdef/index.html"`
	if !strings.Contains(body, wantSrc) {
		t.Fatalf("expected tokenized artifact iframe src %q", wantSrc)
	}

	cfgRaw := extractScriptContent(t, body, `<script id="interplan-config" type="application/json">`)
	var cfg chromeConfig
	if err := json.Unmarshal([]byte(cfgRaw), &cfg); err != nil {
		t.Fatalf("invalid interplan-config JSON: %v", err)
	}
	if cfg.BrowserToken != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("browserToken = %q", cfg.BrowserToken)
	}

	// Token propagation in chrome.js
	for _, needle := range []string{
		`X-Interplan-Session`,
		`"?t=" + encodeURIComponent(browserToken)`,
		`withTokenQuery`,
		`isSafeAttachmentUrl`,
		`rawUrl.startsWith("/api/")`,
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("chrome missing capability-token handling %q", needle)
		}
	}

	// Script-breakout defense in JSON config
	evilBody := renderChromeForTest(&session.Session{
		Key:    `bad</script><script>alert(1)</script>`,
		File:   "/tmp/doc.html",
		Status: "open",
	})
	if strings.Contains(evilBody, `bad</script>`) {
		t.Fatalf("unencoded </script> leaked into interplan-config JSON")
	}
}

func TestChromeTopBarConversationAccessibilityAndUXFeatures(t *testing.T) {
	body := renderChromeForTest(&session.Session{
		Key:    "abc123",
		File:   "/tmp/doc.html",
		Status: "open",
	})

	required := []string{
		// Top bar, revisions, presence, sidebar
		`<strong>Interplan</strong>`,
		`id="annotate"`,
		`aria-pressed="true"`,
		`id="revisionsWrap" hidden`,
		`id="revisionsBtn"`,
		`id="revisionsPopover" hidden`,
		`id="revealRevision"`,
		`id="reload"`,
		`id="presenceBadge"`,
		`Agent listening`,
		`Agent working`,
		`No agent listening`,
		`Reconnecting...`,
		`Disconnected`,
		`id="toggleSidebar"`,
		`id="sidebarBadge"`,
		`id="endOnly"`,
		`id="mobileDock"`,
		`id="mobileDockSummary"`,
		`id="mobileDockBadge"`,
		`id="sheetBackdrop"`,
		`id="closeMobileSheet"`,
		`id="mobileMenuBtn"`,
		`id="mobileMenuPopover"`,
		`MOBILE_SHEET_STORAGE_KEY`,
		`setMobileSheetOpen`,
		`viewport-fit=cover`,
		`100dvh`,
		`safe-area-inset-bottom`,
		`localStorage.getItem(SIDEBAR_STORAGE_KEY)`,
		`localStorage.setItem(SIDEBAR_STORAGE_KEY`,
		`REVISION_SWATCHES`,
		`borderStyle: "solid"`,
		`borderStyle: "dashed"`,
		`borderStyle: "dotted"`,
		`borderStyle: "double"`,
		`borderStyle: "groove"`,
		`borderStyle: "ridge"`,
		// Conversation, receipts, markdown, queued edit, locate buttons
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
		`locate-btn`,
		// PostMessage bridge & reload & security
		`event.source !== frame.contentWindow`,
		`interplan:requestInit`,
		`interplan:setAnnotate`,
		`interplan:modalState`,
		`interplan:openAnnotation`,
		`interplan:scroll`,
		`interplan:restoreScroll`,
		`interplan:collectRequest`,
		`interplan:collectResponse`,
		`interplan:commitInputs`,
		`interplan:toggleAnnotate`,
		`artifact_version`,
		`reloadArtifactFrame`,
		// Reliability & safety
		`let sending = false`,
		`Sending...`,
		`clearAttachmentList`,
		`AbortController`,
		`ALLOWED_IMAGE_MIME`,
		`MAX_ATTACHMENT_BYTES`,
		`commitOpenChipEdit`,
		`patchBubbleReceipts`,
		`syncEmptyState`,
		`hydratedChat`,
		`QuotaExceededError`,
		`sanitizeStoredQueuedItem`,
		// Accessibility & UX polish
		`role="dialog"`,
		`aria-modal="true"`,
		`aria-labelledby="modalTitle"`,
		`trapModalTabFocus`,
		`aria-live="polite"`,
		`:focus-visible`,
		`Send (" + queued.length + ")"`,
		`IS_MAC`,
		`Discard & End?`,
		`@media (max-width: 860px)`,
		// Freehand annotation drawing canvas
		`id="modalDrawPad"`,
		`id="modalDrawCanvas"`,
		`id="modalDrawToggleBtn"`,
		`id="modalDrawUndoBtn"`,
		`id="modalDrawClearBtn"`,
		`id="modalDrawAttachBtn"`,
		`data-draw-tool="pen"`,
		`data-draw-tool="arrow"`,
		`data-draw-tool="rect"`,
		`data-draw-tool="eraser"`,
		`exportDrawingPngFile`,
		`uploadDrawingAndAttach`,
		`queueingAnnotation`,
		// Embedded draw.io editor overlay & bridge
		`id="drawioModal"`,
		`id="drawioFrame"`,
		`DRAWIO_EMBED_ORIGIN`,
		`https://embed.diagrams.net`,
		`interplan:fetchDrawioSrc`,
		`interplan:drawioSrcLoaded`,
		`interplan:openDrawioEditor`,
		`interplan:updateDrawioXml`,
		`drawio-cell`,
		`drawio-edit`,
	}
	for _, needle := range required {
		if !strings.Contains(body, needle) {
			t.Errorf("chrome missing expected feature %q", needle)
		}
	}

	// Ensure interplan:queuePrompt never auto-sends
	if strings.Contains(body, `if(p.send === true) send(false)`) {
		t.Errorf("chrome must never auto-send on interplan:queuePrompt")
	}

	// Verify light modal palette (old dark modal background removed)
	if strings.Contains(body, `background:#0b1017`) {
		t.Errorf("expected modal palette aligned to light chrome theme")
	}
}

func TestChromeEndedState(t *testing.T) {
	body := renderChromeForTest(&session.Session{
		Key:    "ended-key",
		File:   "/tmp/doc.html",
		Status: "ended",
	})
	for _, needle := range []string{
		`"initialSessionEnded":true`,
		`class="ended-banner"`,
		`markSessionEnded("Session ended.")`,
		`if(initialSessionEnded)`,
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

	// 1. Verify embedded chrome.js parses cleanly directly
	checkEmbedCmd := exec.Command("node", "--check")
	checkEmbedCmd.Stdin = bytes.NewBufferString(chromeJS)
	if output, err := checkEmbedCmd.CombinedOutput(); err != nil {
		t.Fatalf("node --check failed on embedded chrome.js: %v\n%s", err, string(output))
	}

	// 2. Verify rendered HTML's inline chrome script parses cleanly
	body := renderChromeForTest(&session.Session{
		Key:          "syntax-key",
		BrowserToken: "abcdef0123456789abcdef0123456789",
		File:         "/tmp/doc.html",
		Status:       "open",
	})
	script := extractScriptContent(t, body, "<script>\n")

	checkCmd := exec.Command("node", "--check")
	checkCmd.Stdin = bytes.NewBufferString(script)
	if output, err := checkCmd.CombinedOutput(); err != nil {
		t.Fatalf("node --check failed on rendered chrome script: %v\n%s", err, string(output))
	}

	// 3. Extract and functionally test escapeHTML + renderInlineMarkdown + renderMarkdown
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
}
