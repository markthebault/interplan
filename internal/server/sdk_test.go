package server

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestInjectSDKParserSafePlacement(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantBefore    string // substring expected right after injected script ("" means appended at EOF)
		wantNotInside string // substring inside which SDK must not appear
		checkNoMutate bool
	}{
		{
			name:       "standard closing body",
			input:      `<!doctype html><html><body><h1>Draft</h1></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:          "closing body inside script string skipped",
			input:         `<!doctype html><html><body><script>const html = "</body>";</script><main>Real</main></body></html>`,
			wantBefore:    `</body></html>`,
			wantNotInside: `<script>const html = "`,
		},
		{
			name:          "closing body only inside script appends at EOF",
			input:         `<!doctype html><html><body><script>const html = "</body>";</script><main>No real close</main>`,
			wantBefore:    "",
			wantNotInside: `<script>const html = "`,
		},
		{
			name:       "closing body inside uppercase SCRIPT with > in attr",
			input:      `<html><body><SCRIPT type="text/javascript" data-expr="a > b">var s = "</body>";</SCRIPT><div>ok</div></BODY></html>`,
			wantBefore: `</BODY></html>`,
		},
		{
			name:       "closing body inside style comment skipped",
			input:      `<html><head><style>/* </body> */ .x::after { content: "</body>"; }</style></head><body><p>Hi</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside html comment skipped",
			input:      `<html><body><!-- </body> --><p>Visible</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body only inside html comment appends at EOF",
			input:      `<html><body><!-- </body> --><p>Visible</p>`,
			wantBefore: "",
		},
		{
			name:       "abrupt html comments handled",
			input:      `<html><body><!--><!--><!---><p>Text</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside quoted attribute skipped",
			input:      `<html><body><div data-template="</body>">Hi</div></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "uppercase mixed-case closing body with whitespace",
			input:      `<html><body><h1>Hi</h1></BoDy   ></html>`,
			wantBefore: `</BoDy   ></html>`,
		},
		{
			name:       "multiple real closing body tags uses last",
			input:      `<html><body><p>First</p></body><p>Second</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:          "missing body appends at EOF without mutating input",
			input:         `<!doctype html><title>Minimal</title><p>Hello</p>`,
			wantBefore:    "",
			checkNoMutate: true,
		},
		{
			name:       "stray less-than in text does not swallow closing body",
			input:      `<html><body><p>1 < 2 and 3 > 1</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "unclosed script tag appends cleanly at EOF",
			input:      `<html><body><script>const s = "</body>";`,
			wantBefore: "",
		},
		{
			name:       "unclosed html comment appends cleanly at EOF",
			input:      `<html><body><!-- </body>`,
			wantBefore: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			orig := make([]byte, len(tc.input), len(tc.input)+512)
			copy(orig, tc.input)
			out := string(injectSDK(orig, "test-key"))

			if tc.checkNoMutate && string(orig) != tc.input {
				t.Fatalf("injectSDK mutated caller input slice")
			}

			sdkMarker := `<script data-interplan-sdk="true">`
			sdkIdx := strings.Index(out, sdkMarker)
			if sdkIdx < 0 {
				t.Fatalf("injected SDK marker not found in output:\n%s", out)
			}
			sdkEnd := strings.Index(out[sdkIdx:], `</script>`)
			if sdkEnd < 0 {
				t.Fatalf("injected SDK closing script tag not found")
			}
			afterSDK := out[sdkIdx+sdkEnd+len(`</script>`):]

			if tc.wantBefore == "" {
				if afterSDK != "" {
					t.Fatalf("expected SDK appended at EOF, got trailing content: %q", afterSDK)
				}
			} else {
				if afterSDK != tc.wantBefore {
					t.Fatalf("expected %q immediately after SDK, got %q", tc.wantBefore, afterSDK)
				}
			}

			if tc.wantNotInside != "" {
				prefixIdx := strings.Index(out, tc.wantNotInside)
				if prefixIdx >= 0 && sdkIdx > prefixIdx && sdkIdx < strings.Index(out[prefixIdx:], `</script>`)+prefixIdx {
					t.Fatalf("SDK was erroneously injected inside script block:\n%s", out)
				}
			}
		})
	}
}

func TestSDKFeaturesAndSyntax(t *testing.T) {
	out := string(injectSDK([]byte("<!doctype html><html><body><h1>Test</h1></body></html>"), `key-"quoted"`))

	required := []string{
		`window.interplan`,
		`queuePrompt`,
		`setDocumentMeta`,
		`buildDomSnapshot`,
		`collectStructuredInputs`,
		`discoverRevisions`,
		`interplan:queuePrompt`,
		`interplan:meta`,
		`interplan:revisions`,
		`interplan:revealRevision`,
		`interplan:revealAck`,
		`interplan:toggleAnnotate`,
		`interplan:ready`,
		`data-interplan-annotate`,
		`data-interplan-action`,
		`data-interplan-queue-key`,
		`data-interplan-question`,
		`data-interplan-revisions`,
		`data-interplan-revision`,
		`data:image/svg+xml`,
		`MAX_TITLE_LEN = 120`,
		`MAX_ICON_LEN = 8192`,
		`MAX_SNAPSHOT_LEN = 12000`,
		`MAX_REVISIONS = 6`,
		`\n... truncated`,
		`"password"`,
		`"file"`,
		`"action:" + action`,
		`"key-\"quoted\""`,
	}
	for _, needle := range required {
		if !strings.Contains(out, needle) {
			t.Errorf("SDK output missing expected snippet %q", needle)
		}
	}

	// Verify generated SDK JS parses with zero syntax errors and passes behavioral checks when node is available.
	if _, err := exec.LookPath("node"); err == nil {
		script := extractScriptContent(t, out, `<script data-interplan-sdk="true">`)
		cmd := exec.Command("node", "--check")
		cmd.Stdin = bytes.NewBufferString(script)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("node --check failed on SDK script: %v\n%s", err, string(output))
		}

		// Execute SDK in a lightweight mock DOM environment to verify runtime behavior.
		harness := `
const assert = require("assert");
const posted = [];
const listeners = {};
const revScript = {
  textContent: JSON.stringify([
    {id: "r1", label: "v1", timestamp: "10:00", summary: "Initial"},
    {id: "r2", label: "v2", timestamp: "10:05", summary: "Second"},
    {id: "r3", label: "v3"}, {id: "r4", label: "v4"},
    {id: "r5", label: "v5"}, {id: "r6", label: "v6"},
    {id: "r7", label: "v7-overflow"}
  ])
};
const revBlocks = [
  {getAttribute(a){ return a === "data-interplan-revision" ? "r1" : null; }},
  {getAttribute(a){ return a === "data-interplan-revision" ? "r1" : null; }},
  {getAttribute(a){ return a === "data-interplan-revision" ? "r2" : null; }}
];
const longHeading = {
  nodeType: 1, tagName: "H1", id: "hero", hidden: false,
  innerText: "A".repeat(150), textContent: "A".repeat(150),
  childNodes: [], parentElement: null,
  getAttribute(a){ return a === "data-review-id" ? "hero-1" : null; },
  closest(){ return null; }
};
const hiddenEl = {
  nodeType: 1, tagName: "H2", id: "secret", hidden: false,
  innerText: "Hidden", textContent: "Hidden",
  childNodes: [], parentElement: null,
  getAttribute(){ return null; },
  closest(){ return null; },
  _hiddenStyle: true
};
const manyNodes = Array.from({length: 120}, (_, i) => ({
  nodeType: 1, tagName: "H2", id: "sec-" + i, hidden: false,
  innerText: "Heading " + i + " " + "X".repeat(120),
  textContent: "Heading " + i + " " + "X".repeat(120),
  childNodes: [], parentElement: null,
  getAttribute(){ return null; },
  closest(){ return null; }
}));

global.document = {
  readyState: "complete",
  title: "  " + "T".repeat(140) + "  ",
  documentElement: {
    getAttribute(a){ return a === "data-interplan-annotate" ? "off" : null; }
  },
  body: {
    querySelectorAll(sel){
      if (sel.includes("h1,h2")) return [longHeading, hiddenEl, ...manyNodes];
      return [];
    }
  },
  querySelector(sel){
    if (sel.includes("data-interplan-revisions")) return revScript;
    if (sel.includes('link[rel~="icon"]')) return { getAttribute(){ return "data:image/svg+xml,<svg></svg>"; } };
    return null;
  },
  querySelectorAll(sel){
    if (sel === "[data-interplan-revision]") return revBlocks;
    return [];
  },
  addEventListener(ev, fn){ (listeners[ev] = listeners[ev] || []).push(fn); }
};
global.window = {
  parent: { postMessage(msg){ posted.push(msg); } },
  addEventListener(){},
  getComputedStyle(el){
    if (el && el._hiddenStyle) return { display: "none", visibility: "visible", opacity: "1" };
    return { display: "block", visibility: "visible", opacity: "1" };
  }
};
` + script + `
// Check initial reports: meta, revisions, exploreDefault config, ready
const metaMsg = posted.find(m => m.type === "interplan:meta");
assert(metaMsg && metaMsg.title.length === 120, "title should clip to 120 chars");
assert.strictEqual(metaMsg.icon, "data:image/svg+xml,<svg></svg>");

const revMsg = posted.find(m => m.type === "interplan:revisions");
assert(revMsg && revMsg.revisions.length === 6, "revisions must cap at 6");
assert.strictEqual(revMsg.revisions[0].count, 2);
assert.strictEqual(revMsg.revisions[1].count, 1);
assert.strictEqual(revMsg.totalBlocks, 3);

const cfgMsg = posted.find(m => m.type === "interplan:config");
assert(cfgMsg && cfgMsg.exploreDefault === true, "exploreDefault should be reported");

// Validate queuePrompt rejects invalid inputs
assert.throws(() => window.interplan.queuePrompt({tag: "", prompt: "hi"}));
assert.throws(() => window.interplan.queuePrompt({tag: "note", prompt: "   "}));

// Validate queuePrompt posts normalized payload
window.interplan.queuePrompt({tag: "decision", prompt: "Use Go", queueKey: "lang", send: true});
const qpMsg = posted.find(m => m.type === "interplan:queuePrompt");
assert(qpMsg && qpMsg.prompt.queueKey === "lang" && qpMsg.prompt.queue_key === "lang" && qpMsg.prompt.send === true);

// Validate setDocumentMeta ignores non-SVG or oversized icons
posted.length = 0;
window.interplan.setDocumentMeta({title: "Plan", icon: "javascript:alert(1)"});
assert.strictEqual(posted[0].title, "Plan");
assert.strictEqual(posted[0].icon, undefined);

posted.length = 0;
window.interplan.setDocumentMeta({title: "Plan", icon: "data:image/svg+xml," + "a".repeat(9000)});
assert.strictEqual(posted[0].icon, undefined);

// Validate buildDomSnapshot excludes hidden elements and caps at 12000 with truncation suffix
const snap = window.interplan.buildDomSnapshot();
assert(snap.length <= 12000, "snapshot exceeded 12000: " + snap.length);
assert(snap.endsWith("\n... truncated"), "snapshot missing truncation suffix");
assert(!snap.includes("Hidden"), "hidden element leaked into snapshot");
assert(snap.includes("h1#hero[data-review-id=\"hero-1\"]"), "hero heading missing from snapshot");
console.log("SDK_RUNTIME_OK");
`
		runCmd := exec.Command("node")
		runCmd.Stdin = bytes.NewBufferString(harness)
		if output, err := runCmd.CombinedOutput(); err != nil {
			t.Fatalf("SDK runtime harness failed: %v\n%s", err, string(output))
		}
	}
}

func extractScriptContent(t *testing.T, htmlDoc, openTag string) string {
	t.Helper()
	start := strings.Index(htmlDoc, openTag)
	if start < 0 {
		t.Fatalf("opening tag %q not found", openTag)
	}
	start += len(openTag)
	end := strings.Index(htmlDoc[start:], "</script>")
	if end < 0 {
		t.Fatalf("closing </script> not found after %q", openTag)
	}
	return htmlDoc[start : start+end]
}
