package server

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestInjectSDKParserSafePlacement(t *testing.T) {
	tests := []struct {
		name                     string
		input                    string
		wantBefore               string // substring expected right after injected script ("" means appended at EOF)
		wantImmediatelyBeforeSDK string // optional substring expected immediately before SDK <script> tag
		wantNotInside            string // substring inside which SDK must not appear
		checkNoMutate            bool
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
			name:                     "unclosed script tag closes script before injecting at EOF",
			input:                    `<html><body><script>const s = "</body>";`,
			wantBefore:               "",
			wantImmediatelyBeforeSDK: `</script>`,
		},
		{
			name:                     "unclosed html comment closes comment before injecting at EOF",
			input:                    `<html><body><!-- </body>`,
			wantBefore:               "",
			wantImmediatelyBeforeSDK: `-->`,
		},
		{
			name:       "closing body inside textarea skipped",
			input:      `<html><body><textarea>example </body> text</textarea><p>Real</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside title skipped",
			input:      `<html><head><title>Doc </body> Title</title></head><body><p>Real</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside xmp iframe noembed noframes skipped",
			input:      `<html><body><xmp></body></xmp><iframe></body></iframe><noembed></body></noembed><noframes></body></noframes><p>Real</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside plaintext skipped to EOF",
			input:      `<html><body><p>Intro</p><plaintext></body></html>`,
			wantBefore: "",
		},
		{
			name:       "closing body inside embedded drawio xml script skipped",
			input:      `<html><body><div class="interplan-drawio" data-interplan-drawio="d1"><script type="application/xml"><mxfile><diagram name="P1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/><mxCell id="2" value="Hello </body>" vertex="1" parent="1"><mxGeometry x="10" y="10" width="100" height="40" as="geometry"/></mxCell></root></mxGraphModel></diagram></mxfile></script></div></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside nested template skipped",
			input:      `<html><body><template><div><template></body></template></body></div></template><main>Real</main></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "closing body inside svg CDATA skipped",
			input:      `<html><body><svg><![CDATA[ </body> ]]></svg><p>Real</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "self-closing script inside svg does not swallow body close",
			input:      `<html><body><svg><script href="a.js"/><rect/></svg><p>Real</p></body></html>`,
			wantBefore: `</body></html>`,
		},
		{
			name:       "self-closing syntax on html script outside svg still skips raw text",
			input:      `<html><body><script/>const s = "</body>";</script><p>Real</p></body></html>`,
			wantBefore: `</body></html>`,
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

			sdkMarker := `<script data-interplan-sdk="true" data-interplan-key="test-key">`
			sdkIdx := strings.Index(out, sdkMarker)
			if sdkIdx < 0 {
				t.Fatalf("injected SDK marker not found in output:\n%s", out)
			}
			if tc.wantImmediatelyBeforeSDK != "" {
				if sdkIdx < len(tc.wantImmediatelyBeforeSDK) || out[sdkIdx-len(tc.wantImmediatelyBeforeSDK):sdkIdx] != tc.wantImmediatelyBeforeSDK {
					t.Fatalf("expected %q immediately before SDK tag, got %q", tc.wantImmediatelyBeforeSDK, out[:sdkIdx])
				}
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

func TestSDKFeaturesSyntaxAndRuntime(t *testing.T) {
	out := string(injectSDK([]byte("<!doctype html><html><body><h1>Test</h1></body></html>"), `key-"quoted"`))

	required := []string{
		`data-interplan-sdk="true"`,
		`data-interplan-key="key-&#34;quoted&#34;"`,
		`window.interplan`,
		`queuePrompt`,
		`setDocumentMeta`,
		`buildDomSnapshot`,
		`collectStructuredInputs`,
		`discoverRevisions`,
		`revealRevision`,
		`extractTableTargetMeta`,
		`interplan:queuePrompt`,
		`interplan:openAnnotation`,
		`interplan:requestInit`,
		`interplan:setAnnotate`,
		`interplan:modalState`,
		`interplan:scroll`,
		`interplan:restoreScroll`,
		`interplan:collectRequest`,
		`interplan:collectResponse`,
		`interplan:commitInputs`,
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
		`resolved.protocol === "http:" || resolved.protocol === "https:"`,
	}
	for _, needle := range required {
		if !strings.Contains(out, needle) {
			t.Errorf("SDK output missing expected snippet %q", needle)
		}
	}

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available in PATH")
	}

	// 1. Verify embedded sdk.js parses cleanly directly
	embedCheck := exec.Command("node", "--check")
	embedCheck.Stdin = bytes.NewBufferString(sdkJS)
	if output, err := embedCheck.CombinedOutput(); err != nil {
		t.Fatalf("node --check failed on embedded sdk.js: %v\n%s", err, string(output))
	}

	// 2. Verify extracted injected SDK script parses cleanly
	script := extractScriptContent(t, out, `<script data-interplan-sdk="true" data-interplan-key="key-&#34;quoted&#34;">`)
	cmd := exec.Command("node", "--check")
	cmd.Stdin = bytes.NewBufferString(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --check failed on SDK script: %v\n%s", err, string(output))
	}

	// 3. Execute SDK in a mock DOM environment to verify runtime behavior:
	//    - dataset key reading, meta, revisions, exploreDefault
	//    - buildDomSnapshot visibility memoization & 12,000 char early-exit truncation
	//    - collectStructuredInputs dirty-only tracking, choice vs input tags, commit deduplication
	//    - revealRevision trimmed matching, zero-block no-fallback, rapid-click highlight restoration
	//    - extractTableTargetMeta clean/colspan/rowspan cases
	harness := `
const assert = require("assert");
const posted = [];
const docListeners = {};
const winListeners = {};

const revScript = {
  textContent: JSON.stringify([
    {id: "r1", label: "v1", timestamp: "10:00", summary: "Initial"},
    {id: "r2", label: "v2", timestamp: "10:05", summary: "Second"},
    {id: "r3", label: "v3"}, {id: "r4", label: "v4"},
    {id: "r5", label: "v5"}, {id: "r6", label: "v6"},
    {id: "r7", label: "v7-overflow"}
  ])
};

function makeRevBlock(id) {
  return {
    style: { outline: "1px solid gray", outlineOffset: "0px", boxShadow: "none", transition: "" },
    scrolled: 0,
    getAttribute(a){ return a === "data-interplan-revision" ? id : null; },
    scrollIntoView(){ this.scrolled++; }
  };
}
const revBlocks = [
  makeRevBlock(" r1 "),
  makeRevBlock("r1"),
  makeRevBlock("r2")
];

const longHeading = {
  nodeType: 1, tagName: "H1", id: "hero", hidden: false,
  innerText: "A".repeat(150), textContent: "A".repeat(150),
  childNodes: [], parentElement: null,
  getAttribute(a){ return a === "data-review-id" ? "hero-1" : null; },
  hasAttribute(){ return false; },
  closest(){ return null; }
};
const hiddenEl = {
  nodeType: 1, tagName: "H2", id: "secret", hidden: false,
  innerText: "Hidden", textContent: "Hidden",
  childNodes: [], parentElement: null,
  getAttribute(){ return null; },
  hasAttribute(){ return false; },
  closest(){ return null; },
  _hiddenStyle: true
};
const manyNodes = Array.from({length: 140}, (_, i) => ({
  nodeType: 1, tagName: "H2", id: "sec-" + i, hidden: false,
  innerText: "Heading " + i + " " + "X".repeat(120),
  textContent: "Heading " + i + " " + "X".repeat(120),
  childNodes: [], parentElement: null,
  getAttribute(){ return null; },
  hasAttribute(){ return false; },
  closest(){ return null; }
}));

// Mock form controls for dirty-only collectStructuredInputs test
function makeControl(tag, opts = {}) {
  const attrs = Object.assign({}, opts.attrs || {});
  return {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    id: opts.id || "",
    value: opts.value ?? "",
    checked: !!opts.checked,
    disabled: !!opts.disabled,
    hidden: false,
    multiple: !!opts.multiple,
    selectedOptions: opts.selectedOptions || [],
    labels: opts.labelText ? [{ innerText: opts.labelText, textContent: opts.labelText }] : [],
    parentElement: null,
    getAttribute(k){ return attrs[k] ?? null; },
    hasAttribute(k){ return Object.prototype.hasOwnProperty.call(attrs, k); },
    closest(){ return null; }
  };
}

const defaultUntouchedText = makeControl("input", { id: "untouched", value: "default val", attrs: { type: "text", name: "untouched" }, labelText: "Untouched" });
const userText = makeControl("input", { id: "notes-input", value: "initial", attrs: { type: "text", name: "title" }, labelText: "Plan Title" });
const userArea = makeControl("textarea", { id: "summary-area", value: "Draft details", attrs: { name: "summary" }, labelText: "Summary" });
const userSelect = makeControl("select", {
  id: "priority-sel",
  value: "high",
  attrs: { name: "priority" },
  labelText: "Priority",
  selectedOptions: [{ value: "high", textContent: "High Priority" }]
});
const radioA = makeControl("input", { id: "db-pg", value: "postgres", checked: false, attrs: { type: "radio", name: "db", "data-interplan-question": "Database" }, labelText: "PostgreSQL" });
const radioB = makeControl("input", { id: "db-sq", value: "sqlite", checked: true, attrs: { type: "radio", name: "db", "data-interplan-question": "Database" }, labelText: "SQLite" });
const cbA = makeControl("input", { id: "feat-1", value: "auth", checked: true, attrs: { type: "checkbox", name: "features", "data-interplan-question": "Features" }, labelText: "Auth" });
const cbB = makeControl("input", { id: "feat-2", value: "metrics", checked: false, attrs: { type: "checkbox", name: "features", "data-interplan-question": "Features" }, labelText: "Metrics" });
const allControls = [defaultUntouchedText, userText, userArea, userSelect, radioA, radioB, cbA, cbB];

let computedStyleCalls = 0;
global.document = {
  readyState: "complete",
  currentScript: { dataset: { interplanKey: 'key-"quoted"' } },
  title: "  " + "T".repeat(140) + "  ",
  documentElement: {
    dataset: {},
    getAttribute(a){ return a === "data-interplan-annotate" ? "off" : null; }
  },
  body: {
    querySelectorAll(sel){
      if (sel.includes("h1,h2")) return [longHeading, hiddenEl, ...manyNodes];
      if (sel === "input,textarea,select") return allControls;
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
  addEventListener(ev, fn){ (docListeners[ev] = docListeners[ev] || []).push(fn); }
};
global.window = {
  parent: { postMessage(msg){ posted.push(msg); } },
  addEventListener(ev, fn){ (winListeners[ev] = winListeners[ev] || []).push(fn); },
  getComputedStyle(el){
    computedStyleCalls++;
    if (el && el._hiddenStyle) return { display: "none", visibility: "visible", opacity: "1" };
    return { display: "block", visibility: "visible", opacity: "1" };
  }
};

function dispatchDoc(ev, payload) {
  for (const fn of (docListeners[ev] || [])) fn(payload);
}
function dispatchWinMsg(data) {
  for (const fn of (winListeners["message"] || [])) fn({ source: global.window.parent, data });
}
` + script + `
// 1. Key read from dataset
assert.strictEqual(window.interplan.key, 'key-"quoted"');

// 2. Check initial reports: meta, revisions, exploreDefault config, ready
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

// 3. interplan:requestInit re-emits metadata (fixes load startup race)
posted.length = 0;
dispatchWinMsg({ type: "interplan:requestInit", annotate: true, userToggled: false, modalOpen: false });
assert(posted.some(m => m.type === "interplan:meta"), "requestInit should re-emit meta");
assert(posted.some(m => m.type === "interplan:revisions"), "requestInit should re-emit revisions");
assert(posted.some(m => m.type === "interplan:ready"), "requestInit should re-emit ready");

// 4. Validate queuePrompt rejects invalid inputs and never emits send:true
assert.throws(() => window.interplan.queuePrompt({tag: "", prompt: "hi"}));
assert.throws(() => window.interplan.queuePrompt({tag: "note", prompt: "   "}));
posted.length = 0;
window.interplan.queuePrompt({tag: "decision", prompt: "Use Go", queueKey: "lang", send: true});
const qpMsg = posted.find(m => m.type === "interplan:queuePrompt");
assert(qpMsg && qpMsg.prompt.queueKey === "lang" && qpMsg.prompt.queue_key === "lang");
assert.strictEqual(qpMsg.prompt.send, undefined, "queuePrompt should not forward send:true");

// 5. Validate setDocumentMeta ignores non-SVG or oversized icons
posted.length = 0;
window.interplan.setDocumentMeta({title: "Plan", icon: "javascript:alert(1)"});
assert.strictEqual(posted[0].title, "Plan");
assert.strictEqual(posted[0].icon, undefined);

posted.length = 0;
window.interplan.setDocumentMeta({title: "Plan", icon: "data:image/svg+xml," + "a".repeat(9000)});
assert.strictEqual(posted[0].icon, undefined);

// 6. Validate buildDomSnapshot excludes hidden elements, early-exits, and caps at 12000
computedStyleCalls = 0;
const snap = window.interplan.buildDomSnapshot();
assert(snap.length <= 12000, "snapshot exceeded 12000: " + snap.length);
assert(snap.endsWith("\n... truncated"), "snapshot missing truncation suffix");
assert(!snap.includes("Hidden"), "hidden element leaked into snapshot");
assert(snap.includes("h1#hero[data-review-id=\"hero-1\"]"), "hero heading missing from snapshot");
assert(computedStyleCalls < manyNodes.length, "expected early-exit before scanning all " + manyNodes.length + " nodes, got " + computedStyleCalls);

// 7. Dirty-only collectStructuredInputs + choice/input tags + commit deduplication
// Nothing touched yet -> empty!
assert.deepStrictEqual(window.interplan.collectStructuredInputs(), [], "untouched default controls must not be collected");

// Touch text, textarea, select, radio, checkbox
userText.value = "Updated Title";
dispatchDoc("input", { target: userText });
dispatchDoc("input", { target: userArea });
dispatchDoc("change", { target: userSelect });
radioA.checked = true;
radioB.checked = false;
dispatchDoc("change", { target: radioA });
cbB.checked = true;
dispatchDoc("change", { target: cbB });

const collected1 = window.interplan.collectStructuredInputs();
assert.strictEqual(collected1.length, 5, "expected 5 dirty controls, got " + JSON.stringify(collected1));
const byQK = Object.fromEntries(collected1.map(item => [item.queueKey, item]));
assert.strictEqual(byQK["untouched"], undefined, "untouched control must not be collected");
assert.strictEqual(byQK["title"].tag, "input");
assert.strictEqual(byQK["title"].value, "Updated Title");
assert.strictEqual(byQK["summary"].tag, "input");
assert.strictEqual(byQK["priority"].tag, "input");
assert.strictEqual(byQK["Database"].tag, "choice");
assert.strictEqual(byQK["Database"].value, "postgres");
assert.strictEqual(byQK["Features"].tag, "choice");
assert.deepStrictEqual(byQK["Features"].value, ["auth", "metrics"]);

// Simulate postMessage collectRequest + commitInputs
posted.length = 0;
dispatchWinMsg({ type: "interplan:collectRequest", requestId: "req-1" });
const colResp = posted.find(m => m.type === "interplan:collectResponse" && m.requestId === "req-1");
assert(colResp && colResp.inputs.length === 5 && colResp.fingerprints.length === 5);

dispatchWinMsg({ type: "interplan:commitInputs", fingerprints: colResp.fingerprints });
assert.deepStrictEqual(window.interplan.collectStructuredInputs(), [], "already-submitted unchanged inputs must not be re-sent");

// Modify just one control -> only that control is emitted!
userText.value = "Final Title";
dispatchDoc("input", { target: userText });
const collected2 = window.interplan.collectStructuredInputs();
assert.strictEqual(collected2.length, 1);
assert.strictEqual(collected2[0].queueKey, "title");
assert.strictEqual(collected2[0].value, "Final Title");

// 8. revealRevision: trimmed ID match + zero-block revision never falls back + rapid clicks don't stick highlight
posted.length = 0;
window.interplan.revealRevision({ revisionId: "r1", index: 0, color: "#2563eb", borderStyle: "solid" });
const ack1 = posted.find(m => m.type === "interplan:revealAck");
assert(ack1 && ack1.total === 2 && ack1.index === 0, "expected 2 trimmed matches for r1, got " + JSON.stringify(ack1));

posted.length = 0;
window.interplan.revealRevision({ revisionId: "r-zero-blocks", index: 0 });
const ackZero = posted.find(m => m.type === "interplan:revealAck");
assert(ackZero && ackZero.total === 0 && ackZero.index === -1, "must never fall back to other revisions: " + JSON.stringify(ackZero));

// Rapid reveal highlight check: verify WeakMap cancels first timer and restores true original styles
const blk = revBlocks[1];
const origOutline = blk.style.outline;
const origOffset = blk.style.outlineOffset;
const origShadow = blk.style.boxShadow;
const origTransition = blk.style.transition;
const realSetTimeout = global.setTimeout;
const realClearTimeout = global.clearTimeout;
const pendingTimers = new Map();
let nextTimerId = 1;
global.setTimeout = (fn) => { const id = nextTimerId++; pendingTimers.set(id, fn); return id; };
global.clearTimeout = (id) => { pendingTimers.delete(id); };
window.interplan.revealRevision({ revisionId: "r1", index: 1, color: "#dc2626", borderStyle: "dashed" });
assert.strictEqual(pendingTimers.size, 1, "first flash should schedule one timer");
window.interplan.revealRevision({ revisionId: "r1", index: 1, color: "#059669", borderStyle: "dotted" });
assert.strictEqual(pendingTimers.size, 1, "second rapid flash must cancel prior timer");
assert(blk.style.outline.includes("#059669"), "highlight should update on second rapid click");
for (const fn of Array.from(pendingTimers.values())) fn();
pendingTimers.clear();
global.setTimeout = realSetTimeout;
global.clearTimeout = realClearTimeout;
assert.strictEqual(blk.style.outline, origOutline, "original outline must be restored without sticking");
assert.strictEqual(blk.style.outlineOffset, origOffset, "original outlineOffset must be restored");
assert.strictEqual(blk.style.boxShadow, origShadow, "original boxShadow must be restored");
assert.strictEqual(blk.style.transition, origTransition, "original transition must be restored");

// 9. Table-cell header extraction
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

// Case A: Clean thead + <th scope="row">
{
  const hRow = makeRow([makeCell("th", "Service"), makeCell("th", "Latency"), makeCell("th", "Status")], { inThead: true });
  const bRow = makeRow([makeCell("th", "Auth", { attrs: { scope: "row" } }), makeCell("td", "12ms"), makeCell("td", "OK")]);
  bindTable([hRow], [bRow]);
  const meta = window.interplan.extractTableTargetMeta(bRow.cells[1]);
  assert.strictEqual(meta.table_column, "Latency");
  assert.strictEqual(meta.table_row, "Auth");
}

// Case B: Merged colspan header omits table_column
{
  const hRow = makeRow([makeCell("th", "Service"), makeCell("th", "Metrics", { colSpan: 2 })], { inThead: true });
  const bRow = makeRow([makeCell("th", "Billing", { attrs: { scope: "row" } }), makeCell("td", "40ms"), makeCell("td", "OK")]);
  bindTable([hRow], [bRow]);
  const meta = window.interplan.extractTableTargetMeta(bRow.cells[1]);
  assert.strictEqual(meta.table_column, undefined);
  assert.strictEqual(meta.table_row, "Billing");
}

// Case C: Prior row with rowspan > 1 omits ambiguous headers
{
  const hRow = makeRow([makeCell("th", "Group"), makeCell("th", "Item"), makeCell("th", "Value")], { inThead: true });
  const bRow1 = makeRow([makeCell("td", "Core", { rowSpan: 2 }), makeCell("td", "API"), makeCell("td", "99%")]);
  const bRow2 = makeRow([makeCell("td", "Worker"), makeCell("td", "98%")]);
  bindTable([hRow], [bRow1, bRow2]);
  const meta = window.interplan.extractTableTargetMeta(bRow2.cells[1]);
  assert.strictEqual(meta.table_column, undefined);
  assert.strictEqual(meta.table_row, undefined);
}

// 10. Embedded draw.io renderer: shapes, labels, parent offsets, edges, and cell annotations
{
  const page = {
    name: "Architecture",
    cells: [
      { id: "0", parent: "", value: "", style: "", vertex: false, edge: false, source: "", target: "", geom: null },
      { id: "1", parent: "0", value: "", style: "", vertex: false, edge: false, source: "", target: "", geom: null },
      { id: "n1", parent: "1", value: "Browser <b>UI</b>", style: "rounded=1;whiteSpace=wrap;html=1;fillColor=#dae8fc;strokeColor=#6c8ebf;", vertex: true, edge: false, source: "", target: "", geom: { x: 20, y: 30, width: 140, height: 56, relative: false, points: [] } },
      { id: "n2", parent: "1", value: "Go Server", style: "shape=cylinder3;whiteSpace=wrap;html=1;fillColor=#d5e8d4;strokeColor=#82b366;", vertex: true, edge: false, source: "", target: "", geom: { x: 240, y: 30, width: 120, height: 64, relative: false, points: [] } },
      { id: "e1", parent: "1", value: "SSE + JSON", style: "edgeStyle=orthogonalEdgeStyle;endArrow=classic;html=1;", vertex: false, edge: true, source: "n1", target: "n2", geom: { x: 0, y: 0, width: 0, height: 0, relative: true, points: [] } }
    ]
  };
  const svg = window.interplan.renderDrawioPageToSvgString(page, "arch-1");
  assert(svg.startsWith("<svg "), "expected SVG output, got: " + svg.slice(0, 80));
  assert(svg.includes('data-drawio-diagram-id="arch-1"'), "missing diagram id attr");
  assert(svg.includes('data-drawio-cell-id="n1"'), "missing vertex n1 attr");
  assert(svg.includes('data-drawio-cell-id="n2"'), "missing vertex n2 attr");
  assert(svg.includes('data-drawio-cell-id="e1"'), "missing edge e1 attr");
  assert(svg.includes("Browser UI"), "HTML tags in label should be stripped to plain text");
  assert(!svg.includes("<b>"), "raw HTML tag leaked into SVG text");
  assert(svg.includes("Go Server"), "missing n2 label");
  assert(svg.includes("SSE + JSON"), "missing edge label");
  assert(svg.includes("<marker "), "missing arrowhead marker definition");
}

console.log("SDK_RUNTIME_OK");
process.exit(0);
`
	runCmd := exec.Command("node")
	runCmd.Stdin = bytes.NewBufferString(harness)
	if output, err := runCmd.CombinedOutput(); err != nil {
		t.Fatalf("SDK runtime harness failed: %v\n%s", err, string(output))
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
