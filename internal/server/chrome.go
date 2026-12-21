package server

import (
	"html"
	"net/http"
	"strconv"

	"github.com/markthebault/interplan/internal/session"
)

func writeChrome(w http.ResponseWriter, sess *session.Session) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	body := `<!doctype html>
<meta charset="utf-8">
<title>Interplan Review</title>
<style>
body{margin:0;font:14px system-ui,sans-serif;display:grid;grid-template-columns:minmax(0,1fr) 340px;grid-template-rows:48px minmax(0,1fr);height:100vh;color:#1f2933;background:#f6f7f9}
header{grid-column:1 / -1;display:flex;align-items:center;gap:10px;padding:0 12px;border-bottom:1px solid #d6dbe1;background:#fff}
header strong{font-size:14px}.spacer{flex:1}
iframe{width:100%;height:100%;border:0;background:white}
main{min-width:0;min-height:0}
aside{border-left:1px solid #d6dbe1;background:#fff;padding:16px;display:flex;flex-direction:column;gap:12px;min-height:0;overflow:auto}
body.session-ended main,body.session-ended aside{filter:grayscale(1);opacity:.55}
body.session-ended button,body.session-ended textarea{cursor:not-allowed}
.ended-banner{display:none;position:fixed;inset:48px 0 0;z-index:20;align-items:center;justify-content:center;background:rgba(246,247,249,.74);backdrop-filter:blur(2px);color:#111827;text-align:center;font-weight:800;font-size:clamp(28px,6vw,64px);letter-spacing:0}
body.session-ended .ended-banner{display:flex}
h1{font-size:16px;margin:0}.meta{font-size:12px;color:#657282;word-break:break-all}
textarea{min-height:160px;resize:vertical;font:inherit;padding:10px;border:1px solid #bbc4cf;border-radius:6px}
.actions{display:flex;gap:8px;flex-wrap:wrap}button{padding:8px 10px;border:1px solid #9aa7b5;background:#f8fafc;border-radius:6px;cursor:pointer}button.primary{background:#174ea6;color:white;border-color:#174ea6}button.active{background:#111827;color:#fff;border-color:#111827}
#status{font-size:12px;color:#52606d}
body.annotating iframe{cursor:crosshair}
#annotationHoverOutline{position:fixed;display:none;box-sizing:border-box;border:2px solid #dc2626;border-radius:4px;pointer-events:none;z-index:9}
.chips{display:flex;flex-direction:column;gap:8px}.chip{border:1px solid #d6dbe1;border-radius:6px;padding:8px;background:#f8fafc}.chip strong{display:block;font-size:12px}.chip code{font-size:11px;color:#52606d;word-break:break-all}.chip p{margin:6px 0 0}
.modal-backdrop{position:fixed;inset:0;background:rgba(15,23,42,.28);display:none;align-items:center;justify-content:center;z-index:10}.modal-backdrop.open{display:flex}
.modal{width:min(620px,calc(100vw - 32px));background:#0b1017;color:#f8fafc;border:1px solid #273241;border-radius:12px;box-shadow:0 20px 60px rgba(0,0,0,.35);padding:18px;display:flex;flex-direction:column;gap:14px}
.modal h2{font-size:18px;margin:0}.modal textarea{background:#071015;color:#f8fafc;border-color:#273241;min-height:120px}.modal .target{font-size:12px;color:#a7b2c1;word-break:break-all}.modal button.primary{background:#f6c84c;color:#111827;border-color:#f6c84c;font-weight:700}
</style>
<header><strong>Interplan</strong><button id="annotate">Annotate</button><button id="reload">Reload</button><span class="spacer"></span><button id="endOnly">End Session</button></header>
<main><iframe id="artifact" src="/artifact/` + html.EscapeString(sess.Key) + `/index.html"></iframe></main>
<aside>
<h1>Interplan Review</h1>
<div class="meta">` + html.EscapeString(sess.File) + `</div>
<div class="chips" id="chips"></div>
<textarea id="prompt" placeholder="Comment for the agent"></textarea>
<div class="actions"><button class="primary" id="send">Send</button><button id="end">Send & End</button></div>
<div id="status"></div>
</aside>
<div id="annotationHoverOutline" aria-hidden="true"></div>
<div class="ended-banner" id="endedBanner">Session ended</div>
<div class="modal-backdrop" id="modal">
  <div class="modal">
    <h2 id="modalTitle">Annotate element</h2>
    <div class="target" id="modalTarget"></div>
    <textarea id="annotationText" placeholder="Annotation for this UI element"></textarea>
    <div class="actions"><button id="cancelAnnotation">Cancel</button><button class="primary" id="queueAnnotation">Queue</button></div>
  </div>
</div>
<script>
const key = ` + strconv.Quote(sess.Key) + `;
const initialSessionEnded = ` + strconv.FormatBool(sess.Status == "ended") + `;
const frame = document.getElementById("artifact");
const prompt = document.getElementById("prompt");
const statusEl = document.getElementById("status");
const annotateBtn = document.getElementById("annotate");
const chips = document.getElementById("chips");
const modal = document.getElementById("modal");
const annotationText = document.getElementById("annotationText");
const modalTitle = document.getElementById("modalTitle");
const modalTarget = document.getElementById("modalTarget");
const annotationHoverOutline = document.getElementById("annotationHoverOutline");
let annotate = false;
let pendingTarget = null;
let queued = [];
let frameClickHandler = null;
let frameMouseMoveHandler = null;
let frameMouseLeaveHandler = null;
let frameScrollHandler = null;
let frameMouseUpHandler = null;
let frameDblClickHandler = null;
let frameKeyUpHandler = null;
let hoveredAnnotationTarget = null;
let pendingElementClickTimer = null;
let suppressNextClick = false;
let suppressClickTimer = null;
let scrollPosition = 0;
let sessionEnded = false;

// Connect to SSE for live reload
const sse = new EventSource("/sse/"+key);
sse.addEventListener("reload", () => {
  hideAnnotationHoverOutline();
  // Save scroll position before reload
  try {
    const frameDoc = frame.contentDocument || frame.contentWindow.document;
    scrollPosition = frameDoc.documentElement.scrollTop || frameDoc.body.scrollTop;
  } catch {}
  
  frame.contentWindow.location.reload();
});

// Restore scroll position after reload
frame.addEventListener("load", () => {
  hideAnnotationHoverOutline();
  if(scrollPosition > 0) {
    setTimeout(() => {
      try {
        const frameDoc = frame.contentDocument || frame.contentWindow.document;
        frameDoc.documentElement.scrollTop = scrollPosition;
        frameDoc.body.scrollTop = scrollPosition;
      } catch {}
    }, 50);
  }
  attachFrameAnnotation();
});

function cssEscape(value){
  if(window.CSS && CSS.escape) return CSS.escape(value);
  return String(value).replace(/[^a-zA-Z0-9_-]/g, "\\$&");
}
function selectorFor(el, doc){
  if(el.id && doc.querySelectorAll("#"+cssEscape(el.id)).length === 1) return "#"+cssEscape(el.id);
  for(const attr of ["data-review-id","data-testid","data-id"]){
    const value = el.getAttribute(attr);
    if(value){
      const safe = value.replace(/\\/g, "\\\\").replace(/"/g, "\\\"");
      const sel = el.tagName.toLowerCase()+"["+attr+"=\""+safe+"\"]";
      if(doc.querySelectorAll(sel).length === 1) return sel;
    }
  }
  const parts = [];
  let node = el;
  while(node && node.nodeType === 1 && node !== doc.documentElement){
    const tag = node.tagName.toLowerCase();
    let index = 1;
    let sib = node;
    while((sib = sib.previousElementSibling)){
      if(sib.tagName.toLowerCase() === tag) index++;
    }
    parts.unshift(tag+":nth-of-type("+index+")");
    node = node.parentElement;
    if(parts.length >= 6) break;
  }
  return parts.join(" > ");
}
function textFor(el){
  return (el.innerText || el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 240);
}
function normalizeSelectionText(value){
  return String(value || "").replace(/\s+/g, " ").trim().slice(0, 500);
}
function isEditableSelectionContext(doc){
  const active = doc.activeElement;
  if(!active || !active.closest) return false;
  const tag = active.tagName ? active.tagName.toLowerCase() : "";
  return tag === "input" || tag === "textarea" ||
    !!active.closest("[contenteditable=''],[contenteditable='true'],[contenteditable]:not([contenteditable='false'])");
}
function elementFromSelectionRange(range){
  let node = range.commonAncestorContainer;
  if(!node) return null;
  if(node.nodeType === 1) return node;
  return node.parentElement || null;
}
function pickAnnotationTarget(start){
  if(!start || !start.closest) return start;
  return start.closest("[data-review-id],[data-testid],[data-id]") ||
    start.closest("article,section,aside,header,main,nav,div,li,tr,td,th,button,a,label") ||
    start;
}
function hideAnnotationHoverOutline(){
  hoveredAnnotationTarget = null;
  annotationHoverOutline.style.display = "none";
}
function selectionIsActive(doc){
  const selection = doc && doc.getSelection ? doc.getSelection() : null;
  return !!selection && selection.rangeCount > 0 && !selection.isCollapsed && !!normalizeSelectionText(selection.toString());
}
function updateAnnotationHoverOutline(el, doc){
  if(!annotate || sessionEnded || modal.classList.contains("open") || !el || !el.getBoundingClientRect || selectionIsActive(doc)){
    hideAnnotationHoverOutline();
    return;
  }
  const rect = el.getBoundingClientRect();
  const frameRect = frame.getBoundingClientRect();
  const left = Math.max(frameRect.left, frameRect.left + rect.left);
  const top = Math.max(frameRect.top, frameRect.top + rect.top);
  const right = Math.min(frameRect.right, frameRect.left + rect.right);
  const bottom = Math.min(frameRect.bottom, frameRect.top + rect.bottom);
  const width = right - left;
  const height = bottom - top;
  if(width <= 0 || height <= 0){
    hideAnnotationHoverOutline();
    return;
  }
  hoveredAnnotationTarget = el;
  annotationHoverOutline.style.display = "block";
  annotationHoverOutline.style.left = left + "px";
  annotationHoverOutline.style.top = top + "px";
  annotationHoverOutline.style.width = width + "px";
  annotationHoverOutline.style.height = height + "px";
}
function maybeCaptureSelection(doc){
  if(!annotate || isEditableSelectionContext(doc)) return false;
  const selection = doc.getSelection ? doc.getSelection() : null;
  if(!selection || selection.rangeCount < 1 || selection.isCollapsed) return false;
  const selectedText = normalizeSelectionText(selection.toString());
  if(!selectedText) return false;
  hideAnnotationHoverOutline();
  const container = elementFromSelectionRange(selection.getRangeAt(0));
  const el = pickAnnotationTarget(container);
  if(!el || !el.tagName) return false;
  if(pendingElementClickTimer){
    clearTimeout(pendingElementClickTimer);
    pendingElementClickTimer = null;
  }
  suppressNextClick = true;
  if(suppressClickTimer) clearTimeout(suppressClickTimer);
  suppressClickTimer = setTimeout(() => { suppressNextClick = false; suppressClickTimer = null; }, 400);
  openAnnotation({
    kind:"text",
    tag:el.tagName.toLowerCase(),
    selector:selectorFor(el, doc),
    text:selectedText,
    context:textFor(el)
  });
  return true;
}
function captureSelectionSoon(doc){
  setTimeout(() => { maybeCaptureSelection(doc); }, 0);
}
function attachFrameAnnotation(){
  let doc;
  try { doc = frame.contentDocument; } catch { doc = null; }
  if(!doc || !doc.body) {
    statusEl.textContent = "Annotation unavailable for this artifact frame.";
    return;
  }
  if(frameClickHandler) doc.removeEventListener("click", frameClickHandler, true);
  if(frameMouseMoveHandler) doc.removeEventListener("mousemove", frameMouseMoveHandler, true);
  if(frameMouseLeaveHandler) doc.removeEventListener("mouseleave", frameMouseLeaveHandler, true);
  if(frameScrollHandler) doc.removeEventListener("scroll", frameScrollHandler, true);
  if(frameMouseUpHandler) doc.removeEventListener("mouseup", frameMouseUpHandler, true);
  if(frameDblClickHandler) doc.removeEventListener("dblclick", frameDblClickHandler, true);
  if(frameKeyUpHandler) doc.removeEventListener("keyup", frameKeyUpHandler, true);
  frameMouseMoveHandler = event => {
    if(!annotate) return hideAnnotationHoverOutline();
    const el = pickAnnotationTarget(event.target);
    updateAnnotationHoverOutline(el, doc);
  };
  frameMouseLeaveHandler = () => { hideAnnotationHoverOutline(); };
  frameScrollHandler = () => {
    if(hoveredAnnotationTarget) updateAnnotationHoverOutline(hoveredAnnotationTarget, doc);
  };
  frameMouseUpHandler = () => { captureSelectionSoon(doc); };
  frameDblClickHandler = () => { captureSelectionSoon(doc); };
  frameKeyUpHandler = () => { captureSelectionSoon(doc); };
  frameClickHandler = event => {
    if(!annotate) return;
    if(suppressNextClick){
      suppressNextClick = false;
      if(suppressClickTimer){ clearTimeout(suppressClickTimer); suppressClickTimer = null; }
      event.preventDefault();
      event.stopPropagation();
      event.stopImmediatePropagation();
      return;
    }
    if(event.detail > 1){
      event.preventDefault();
      event.stopPropagation();
      event.stopImmediatePropagation();
      return;
    }
    const el = pickAnnotationTarget(event.target);
    if(!el) return;
    event.preventDefault();
    event.stopPropagation();
    event.stopImmediatePropagation();
    const target = {
      kind:"element",
      tag:el.tagName.toLowerCase(),
      selector:selectorFor(el, doc),
      text:textFor(el)
    };
    if(pendingElementClickTimer) clearTimeout(pendingElementClickTimer);
    pendingElementClickTimer = setTimeout(() => {
      pendingElementClickTimer = null;
      if(!annotate || suppressNextClick) return;
      if(maybeCaptureSelection(doc)) return;
      openAnnotation(target);
    }, 400);
  };
  doc.addEventListener("mousemove", frameMouseMoveHandler, true);
  doc.addEventListener("mouseleave", frameMouseLeaveHandler, true);
  doc.addEventListener("scroll", frameScrollHandler, true);
  doc.addEventListener("mouseup", frameMouseUpHandler, true);
  doc.addEventListener("dblclick", frameDblClickHandler, true);
  doc.addEventListener("keyup", frameKeyUpHandler, true);
  doc.addEventListener("click", frameClickHandler, true);
  doc.documentElement.dataset.interplanAnnotate = annotate ? "true" : "false";
}
function setAnnotate(next){
  if(sessionEnded) return;
  annotate = next;
  annotateBtn.classList.toggle("active", annotate);
  document.body.classList.toggle("annotating", annotate);
  annotateBtn.textContent = annotate ? "Annotating" : "Annotate";
  if(!annotate) hideAnnotationHoverOutline();
  attachFrameAnnotation();
  statusEl.textContent = annotate ? "Annotation mode: click an element in the artifact." : "";
}
function markSessionEnded(message){
  sessionEnded = true;
  annotate = false;
  document.body.classList.add("session-ended");
  document.body.classList.remove("annotating");
  hideAnnotationHoverOutline();
  annotateBtn.classList.remove("active");
  annotateBtn.textContent = "Annotate";
  for(const id of ["annotate","reload","send","end","endOnly","queueAnnotation"]){
    const el = document.getElementById(id);
    if(el) el.disabled = true;
  }
  prompt.disabled = true;
  annotationText.disabled = true;
  modal.classList.remove("open");
  statusEl.textContent = message || "Session ended.";
  if(sse) sse.close();
}
function friendlyTargetLabel(tag){
  const value = String(tag || "").toLowerCase();
  if(/^h[1-6]$/.test(value)) return "heading";
  if(value === "p") return "paragraph";
  if(value === "a") return "link";
  if(value === "button") return "button";
  if(value === "img") return "image";
  if(value === "ul" || value === "ol" || value === "li") return "list item";
  if(value === "table" || value === "tr" || value === "td" || value === "th") return "table";
  if(value === "nav") return "navigation";
  if(value === "header") return "header";
  if(value === "footer") return "footer";
  if(value === "input" || value === "textarea" || value === "select") return "form field";
  return "section";
}
function capitalizeLabel(value){
  const label = String(value || "section");
  return label.charAt(0).toUpperCase() + label.slice(1);
}
function displaySnippet(value){
  const normalized = String(value || "").replace(/\s+/g, " ").trim();
  if(!normalized) return "";
  const chars = Array.from(normalized);
  const clipped = chars.length > 90 ? chars.slice(0, 90).join("") + "..." : normalized;
  return "\"" + clipped + "\"";
}
function renderChips(){
  chips.innerHTML = "";
  queued.forEach((item, index) => {
    const chip = document.createElement("div");
    chip.className = "chip";
    const target = item.target || {};
    const snippet = displaySnippet(target.kind === "text" ? item.text : target.text);
    const label = document.createElement("strong");
    label.textContent = target.kind === "text" ? "Selected text" : capitalizeLabel(friendlyTargetLabel(target.tag));
    chip.appendChild(label);
    if(snippet){
      const selection = document.createElement("p");
      selection.textContent = snippet;
      chip.appendChild(selection);
    }
    const body = document.createElement("p");
    body.textContent = item.prompt || "";
    chip.appendChild(body);
    const remove = document.createElement("button");
    remove.textContent = "Remove";
    remove.onclick = () => { queued.splice(index,1); renderChips(); };
    chip.appendChild(remove);
    chips.appendChild(chip);
  });
}
function openAnnotation(target){
  hideAnnotationHoverOutline();
  pendingTarget = target;
  const label = friendlyTargetLabel(target.tag);
  const snippet = displaySnippet(target.text);
  if(target.kind === "text"){
    modalTitle.textContent = "Comment on selected text";
    modalTarget.textContent = "Text selected: " + snippet;
    annotationText.placeholder = "Comment on this selected text";
  } else {
    modalTitle.textContent = "Comment on this " + label;
    modalTarget.textContent = snippet ? "Selected " + label + ": " + snippet : "Selected " + label;
    annotationText.placeholder = "Comment on this " + label;
  }
  annotationText.value = "";
  modal.classList.add("open");
  setTimeout(() => annotationText.focus(), 0);
}
function closeAnnotation(){
  modal.classList.remove("open");
  pendingTarget = null;
}
async function send(endSession){
  if(sessionEnded) return;
  const text = prompt.value.trim();
  const prompts = queued.slice();
  if(text) prompts.push({tag:"message",prompt:text});
  if(!prompts.length && !endSession){ statusEl.textContent = "Type a comment or queue an annotation first."; return; }
  const res = await fetch("/api/"+key+"/prompts",{method:"POST",headers:{"content-type":"application/json"},body:JSON.stringify({prompts,domSnapshot:"",endSession})});
  statusEl.textContent = res.ok ? (endSession ? "Sent and ended." : "Sent.") : "Send failed.";
  if(res.ok){ prompt.value = ""; queued = []; renderChips(); }
  if(res.ok && endSession) markSessionEnded("Session ended.");
}
window.addEventListener("message", event => {
  if(event.source !== frame.contentWindow) return;
  if(event.data && event.data.type === "interplan:ready") attachFrameAnnotation();
});
annotateBtn.onclick = () => setAnnotate(!annotate);
document.getElementById("reload").onclick = () => {
  hideAnnotationHoverOutline();
  frame.contentWindow.location.reload();
};
document.getElementById("send").onclick = () => send(false);
document.getElementById("end").onclick = () => send(true);
document.getElementById("endOnly").onclick = async () => {
  if(sessionEnded) return;
  const res = await fetch("/api/"+key+"/end",{method:"POST"});
  if(res.ok) markSessionEnded("Session ended.");
  else statusEl.textContent = "End failed.";
};
document.getElementById("cancelAnnotation").onclick = closeAnnotation;
document.getElementById("queueAnnotation").onclick = () => {
  const text = annotationText.value.trim();
  if(!text || !pendingTarget) return;
  if(pendingTarget.kind === "text"){
    queued.push({
      tag:"text",
      prompt:text,
      text:pendingTarget.text || "",
      selector:pendingTarget.selector,
      target:{kind:"text", selector:pendingTarget.selector, tag:pendingTarget.tag, text:pendingTarget.text || "", context:pendingTarget.context || ""}
    });
  } else {
    queued.push({
      tag:"element",
      prompt:text,
      text:pendingTarget.text || "",
      selector:pendingTarget.selector,
      target:{kind:"element", selector:pendingTarget.selector, tag:pendingTarget.tag, text:pendingTarget.text || ""}
    });
  }
  renderChips();
  closeAnnotation();
};
modal.addEventListener("click", event => { if(event.target === modal) closeAnnotation(); });
document.addEventListener("keydown", event => { if(event.key === "Escape" && modal.classList.contains("open")) closeAnnotation(); });
if(initialSessionEnded) markSessionEnded("Session ended.");
</script>`
	_, _ = w.Write([]byte(body))
}
