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
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Interplan Review</title>
<style>
*{box-sizing:border-box}
body{margin:0;font:14px/1.45 system-ui,-apple-system,Segoe UI,Roboto,sans-serif;display:grid;grid-template-columns:minmax(0,1fr) 370px;grid-template-rows:48px minmax(0,1fr);height:100vh;color:#1f2933;background:#f6f7f9;overflow:hidden}
body.sidebar-collapsed{grid-template-columns:minmax(0,1fr) 0}
body.sidebar-collapsed aside{display:none}
header{grid-column:1 / -1;display:flex;align-items:center;gap:8px;padding:0 12px;border-bottom:1px solid #d6dbe1;background:#fff;z-index:12;min-height:48px}
header strong{font-size:14px;letter-spacing:-0.01em;margin-right:4px}
.spacer{flex:1;min-width:8px}
iframe{width:100%;height:100%;border:0;background:#fff;display:block}
main{min-width:0;min-height:0;position:relative;overflow:hidden}
aside{border-left:1px solid #d6dbe1;background:#fff;display:flex;flex-direction:column;min-height:0;min-width:0;overflow:hidden}
.aside-header{padding:12px 14px 10px;border-bottom:1px solid #e5e9ef;flex-shrink:0}
h1{font-size:15px;margin:0 0 2px;font-weight:700}
.meta{font-size:11px;color:#657282;word-break:break-all}
.conversation-scroll{flex:1;min-height:0;overflow-y:auto;padding:12px 14px;display:flex;flex-direction:column;gap:10px}
.chat-feed{display:flex;flex-direction:column;gap:10px}
.chat-empty{font-size:12px;color:#657282;background:#f8fafc;border:1px solid #e5e9ef;border-radius:8px;padding:12px;line-height:1.5}
.bubble{border-radius:10px;padding:10px 12px;font-size:13px;line-height:1.45;word-wrap:break-word;overflow-wrap:anywhere}
.bubble-user{background:#eff6ff;border:1px solid #bfdbfe}
.bubble-agent{background:#f8fafc;border:1px solid #dde3ea}
.bubble-head{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:4px;font-size:11px;color:#52606d}
.bubble-anchor{font-weight:700;color:#1e3a8a}
.bubble-agent .bubble-anchor{color:#1f2933}
.bubble-time{color:#7b8794;white-space:nowrap}
.bubble-snippet{font-size:12px;color:#475569;background:rgba(255,255,255,.7);border-left:2px solid #93c5fd;padding:3px 8px;margin:4px 0 6px;border-radius:0 4px 4px 0}
.bubble-body{color:#1f2933;white-space:pre-wrap}
.bubble-agent .bubble-body{white-space:normal}
.bubble-agent .bubble-body p{margin:0 0 8px}
.bubble-agent .bubble-body p:last-child{margin-bottom:0}
.bubble-agent .bubble-body h3,.bubble-agent .bubble-body h4,.bubble-agent .bubble-body h5{margin:8px 0 4px;font-size:13px;font-weight:700;color:#111827}
.bubble-agent .bubble-body ul,.bubble-agent .bubble-body ol{margin:4px 0 8px;padding-left:20px}
.bubble-agent .bubble-body li{margin:2px 0}
.bubble-agent .bubble-body code{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12px;background:#e9eef5;padding:1px 4px;border-radius:4px}
.bubble-agent .bubble-body pre{margin:6px 0 8px;padding:8px 10px;background:#0f172a;color:#e2e8f0;border-radius:6px;overflow-x:auto;font-size:12px;line-height:1.4}
.bubble-agent .bubble-body pre code{background:transparent;padding:0;color:inherit}
.bubble-agent .bubble-body a{color:#174ea6;text-decoration:underline}
.receipts{display:flex;flex-wrap:wrap;gap:6px;margin-top:8px;padding-top:6px;border-top:1px solid rgba(59,130,246,.16);font-size:11px}
.receipt-stage{display:inline-flex;align-items:center;gap:3px;padding:1px 6px;border-radius:999px;background:rgba(255,255,255,.65);color:#64748b;opacity:.42;transition:opacity .15s ease}
.receipt-stage.reached{opacity:1;color:#1e3a8a;background:#dbeafe;font-weight:600}
.chips{display:flex;flex-direction:column;gap:8px}
.chips:empty{display:none}
.chip{border:1.5px dashed #94a3b8;border-radius:8px;padding:9px 10px;background:#fffbeb}
.chip-head{display:flex;align-items:center;justify-content:space-between;gap:6px;margin-bottom:4px}
.chip strong{font-size:12px;color:#1f2933}
.chip-pill{font-size:10px;font-weight:700;text-transform:uppercase;letter-spacing:.04em;color:#92400e;background:#fef3c7;border:1px solid #fcd34d;border-radius:999px;padding:1px 6px}
.chip-snippet{font-size:11px;color:#52606d;margin:0 0 4px;border-left:2px solid #f59e0b;padding-left:6px}
.chip p{margin:4px 0 0;font-size:13px;color:#1f2933;white-space:pre-wrap}
.chip-actions{display:flex;gap:6px;margin-top:8px}
.chip-actions button{padding:4px 8px;font-size:12px}
.chip-edit-input{width:100%;min-height:64px;margin-top:6px;padding:6px 8px;border:1px solid #9aa7b5;border-radius:6px;font:inherit;font-size:13px;resize:vertical}
.composer{flex-shrink:0;border-top:1px solid #d6dbe1;background:#fff;padding:10px 14px 12px;display:flex;flex-direction:column;gap:8px}
textarea{min-height:76px;max-height:200px;resize:vertical;font:inherit;padding:8px 10px;border:1px solid #bbc4cf;border-radius:6px;width:100%}
textarea:focus{outline:2px solid #2563eb;outline-offset:1px;border-color:#2563eb}
.actions{display:flex;gap:8px;flex-wrap:wrap;align-items:center}
button{padding:6px 10px;border:1px solid #9aa7b5;background:#f8fafc;color:#1f2933;border-radius:6px;cursor:pointer;font:inherit;font-size:13px;line-height:1.2;display:inline-flex;align-items:center;gap:5px}
button:hover:not(:disabled){background:#eef2f6}
button.primary{background:#174ea6;color:#fff;border-color:#174ea6}
button.primary:hover:not(:disabled){background:#143f87}
button.active{background:#111827;color:#fff;border-color:#111827}
button.active:hover:not(:disabled){background:#1f2937}
button:disabled{opacity:.55;cursor:not-allowed}
#status{font-size:12px;color:#52606d;min-height:16px}
.presence-badge{display:inline-flex;align-items:center;gap:6px;font-size:12px;font-weight:600;padding:4px 9px;border-radius:999px;border:1px solid #d6dbe1;background:#f8fafc;color:#52606d;white-space:nowrap}
.presence-dot{width:8px;height:8px;border-radius:50%;background:#94a3b8;flex-shrink:0}
.presence-badge.presence-listening{border-color:#86efac;background:#f0fdf4;color:#166534}
.presence-badge.presence-listening .presence-dot{background:#16a34a}
.presence-badge.presence-working{border-color:#fcd34d;background:#fffbeb;color:#92400e}
.presence-badge.presence-working .presence-dot{background:#d97706;animation:pulseDot 1.2s ease-in-out infinite}
@keyframes pulseDot{0%,100%{opacity:1;transform:scale(1)}50%{opacity:.45;transform:scale(.8)}}
.sidebar-badge{display:inline-flex;align-items:center;justify-content:center;min-width:18px;height:18px;padding:0 5px;border-radius:999px;background:#dc2626;color:#fff;font-size:11px;font-weight:700}
.sidebar-badge[hidden]{display:none}
.revisions-wrap{position:relative;display:inline-flex;align-items:center}
.revisions-wrap[hidden]{display:none}
.revisions-popover{position:absolute;top:calc(100% + 6px);left:0;width:320px;max-width:calc(100vw - 24px);background:#fff;border:1px solid #cbd5e1;border-radius:10px;box-shadow:0 12px 32px rgba(15,23,42,.18);padding:12px;z-index:16}
.revisions-popover[hidden]{display:none}
.revisions-head{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:8px}
.revisions-head strong{font-size:13px;margin:0}
.revisions-list{display:flex;flex-direction:column;gap:6px;max-height:260px;overflow-y:auto}
.revision-item{display:flex;align-items:flex-start;gap:8px;padding:6px 8px;border-radius:6px;border:1px solid #e2e8f0;background:#f8fafc;cursor:pointer;text-align:left;width:100%}
.revision-item:hover{background:#eef2f6}
.revision-item.selected{border-color:#174ea6;background:#eff6ff}
.revision-swatch{width:18px;height:14px;border-radius:4px;flex-shrink:0;margin-top:2px;border-width:2px}
.revision-info{min-width:0;flex:1}
.revision-title{display:flex;align-items:center;justify-content:space-between;gap:6px;font-size:12px;font-weight:700;color:#1f2933}
.revision-count{font-size:10px;font-weight:600;color:#52606d;background:#e2e8f0;border-radius:999px;padding:0 6px}
.revision-meta{font-size:11px;color:#64748b;margin-top:2px}
.revisions-status{font-size:11px;color:#52606d;margin-top:6px}
body.session-ended main,body.session-ended aside{filter:grayscale(1);opacity:.55}
body.session-ended button,body.session-ended textarea{cursor:not-allowed}
.ended-banner{display:none;position:fixed;inset:48px 0 0;z-index:25;align-items:center;justify-content:center;background:rgba(246,247,249,.74);backdrop-filter:blur(2px);color:#111827;text-align:center;font-weight:800;font-size:clamp(28px,6vw,64px);letter-spacing:0}
body.session-ended .ended-banner{display:flex}
body.annotating iframe{cursor:crosshair}
#annotationHoverOutline{position:fixed;display:none;box-sizing:border-box;border:2px solid #dc2626;border-radius:4px;pointer-events:none;z-index:9}
.modal-backdrop{position:fixed;inset:0;background:rgba(15,23,42,.34);display:none;align-items:center;justify-content:center;z-index:18}
.modal-backdrop.open{display:flex}
.modal{width:min(620px,calc(100vw - 32px));background:#0b1017;color:#f8fafc;border:1px solid #273241;border-radius:12px;box-shadow:0 20px 60px rgba(0,0,0,.35);padding:18px;display:flex;flex-direction:column;gap:12px}
.modal h2{font-size:17px;margin:0}
.modal textarea{background:#071015;color:#f8fafc;border-color:#273241;min-height:110px}
.modal .target{font-size:12px;color:#a7b2c1;word-break:break-all}
.modal-hint{font-size:11px;color:#94a3b8}
.modal button{background:#18212f;color:#e2e8f0;border-color:#334155}
.modal button:hover:not(:disabled){background:#243044}
.modal button.primary{background:#f6c84c;color:#111827;border-color:#f6c84c;font-weight:700}
.modal button.primary:hover:not(:disabled){background:#eab308}
.composer.drop-active,.modal.drop-active{outline:2px dashed #2563eb;outline-offset:-3px}
.att-strip{display:flex;flex-wrap:wrap;gap:6px}
.att-strip:empty{display:none}
.att-chip{position:relative;display:inline-flex;align-items:center;gap:6px;padding:4px 6px;border-radius:8px;border:1px solid #cbd5e1;background:#f8fafc;font-size:11px;color:#334155;max-width:100%}
.modal .att-chip{background:#111827;border-color:#334155;color:#cbd5e1}
.att-chip.att-error{border-color:#ef4444;background:#fef2f2;color:#991b1b}
.modal .att-chip.att-error{background:#2b1115;border-color:#f87171;color:#fecaca}
.att-thumb{width:38px;height:38px;object-fit:cover;border-radius:5px;border:1px solid rgba(148,163,184,.35);flex-shrink:0;background:#e2e8f0}
.att-meta{display:flex;flex-direction:column;min-width:0;max-width:130px}
.att-name{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;font-weight:600}
.att-state{font-size:10px;opacity:.8}
.att-btn{padding:2px 6px;font-size:11px;border-radius:5px}
.att-gallery{display:flex;flex-wrap:wrap;gap:6px;margin-top:6px}
.att-gallery a{display:inline-block;line-height:0;border-radius:6px;overflow:hidden;border:1px solid #cbd5e1}
.att-gallery img{display:block;width:64px;height:64px;object-fit:cover;background:#e2e8f0}
@media (max-width: 860px){
  body{grid-template-columns:minmax(0,1fr);grid-template-rows:auto minmax(42vh,1fr) minmax(240px,46vh)}
  body.sidebar-collapsed{grid-template-columns:minmax(0,1fr);grid-template-rows:auto minmax(0,1fr)}
  header{flex-wrap:wrap;padding:6px 10px;gap:6px}
  aside{border-left:0;border-top:1px solid #d6dbe1}
  .ended-banner{inset:0}
}
</style>
<header>
  <strong>Interplan</strong>
  <button id="annotate" title="Toggle annotate mode (Cmd/Ctrl+I)">Annotate</button>
  <div class="revisions-wrap" id="revisionsWrap" hidden>
    <button id="revisionsBtn" type="button" aria-expanded="false">Revisions</button>
    <div class="revisions-popover" id="revisionsPopover" hidden>
      <div class="revisions-head">
        <strong>Revisions</strong>
        <button id="revealRevision" type="button">Reveal</button>
      </div>
      <div class="revisions-list" id="revisionsList"></div>
      <div class="revisions-status" id="revisionsStatus"></div>
    </div>
  </div>
  <button id="reload">Reload</button>
  <span class="spacer"></span>
  <span id="presenceBadge" class="presence-badge presence-idle" aria-live="polite"><span class="presence-dot"></span><span id="presenceText">No agent listening</span></span>
  <button id="toggleSidebar" type="button" aria-expanded="true" title="Toggle review panel">Panel <span class="sidebar-badge" id="sidebarBadge" hidden>0</span></button>
  <button id="endOnly">End Session</button>
</header>
<main><iframe id="artifact" src="/artifact/` + html.EscapeString(sess.Key) + `/index.html"></iframe></main>
<aside id="sidebar">
  <div class="aside-header">
    <h1>Interplan Review</h1>
    <div class="meta">` + html.EscapeString(sess.File) + `</div>
  </div>
  <div class="conversation-scroll" id="conversationScroll">
    <div class="chat-feed" id="chatFeed"></div>
    <div class="chips" id="chips"></div>
  </div>
  <div class="composer" id="composerBox">
    <div class="att-strip" id="composerAttachments"></div>
    <textarea id="prompt" placeholder="Comment or paste screenshot (Enter to send, Shift+Enter for newline)"></textarea>
    <input type="file" id="composerFileInput" accept="image/png,image/jpeg,image/webp,image/gif" multiple hidden>
    <div class="actions"><button class="primary" id="send">Send</button><button id="end">Send &amp; End</button><button type="button" id="composerAttachBtn" title="Attach or paste image (PNG, JPEG, WebP, GIF)">Attach image</button></div>
    <div id="status"></div>
  </div>
</aside>
<div id="annotationHoverOutline" aria-hidden="true"></div>
<div class="ended-banner" id="endedBanner">Session ended</div>
<div class="modal-backdrop" id="modal">
  <div class="modal" id="modalBox">
    <h2 id="modalTitle">Annotate element</h2>
    <div class="target" id="modalTarget"></div>
    <div class="att-strip" id="modalAttachments"></div>
    <textarea id="annotationText" placeholder="Annotation for this UI element (paste or drop screenshots here)"></textarea>
    <input type="file" id="modalFileInput" accept="image/png,image/jpeg,image/webp,image/gif" multiple hidden>
    <div class="modal-hint" id="modalHint">Enter to queue · Shift+Enter for newline · Cmd/Ctrl+Enter to queue &amp; send · Paste/drop images · Esc to close when empty</div>
    <div class="actions"><button id="cancelAnnotation">Cancel</button><button type="button" id="modalAttachBtn" title="Attach or paste image (PNG, JPEG, WebP, GIF)">Attach image</button><button class="primary" id="queueAnnotation">Queue</button></div>
  </div>
</div>
<script>
const key = ` + strconv.Quote(sess.Key) + `;
const initialSessionEnded = ` + strconv.FormatBool(sess.Status == "ended") + `;
const DRAFT_STORAGE_KEY = "interplan:draft:" + key;
const SIDEBAR_STORAGE_KEY = "interplan:sidebarCollapsed";
const IS_MAC = /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent || "");
const REVISION_SWATCHES = [
  {color: "#2563eb", borderStyle: "solid",  bg: "rgba(37,99,235,0.14)"},
  {color: "#059669", borderStyle: "dashed", bg: "rgba(5,150,105,0.14)"},
  {color: "#d97706", borderStyle: "dotted", bg: "rgba(217,119,6,0.14)"},
  {color: "#7c3aed", borderStyle: "double", bg: "rgba(124,58,237,0.14)"},
  {color: "#dc2626", borderStyle: "groove", bg: "rgba(220,38,38,0.14)"},
  {color: "#0891b2", borderStyle: "ridge",  bg: "rgba(8,145,178,0.14)"}
];

const frame = document.getElementById("artifact");
const prompt = document.getElementById("prompt");
const statusEl = document.getElementById("status");
const annotateBtn = document.getElementById("annotate");
const chips = document.getElementById("chips");
const chatFeed = document.getElementById("chatFeed");
const conversationScroll = document.getElementById("conversationScroll");
const modal = document.getElementById("modal");
const modalBox = document.getElementById("modalBox");
const composerBox = document.getElementById("composerBox");
const composerAttachmentsEl = document.getElementById("composerAttachments");
const composerFileInput = document.getElementById("composerFileInput");
const composerAttachBtn = document.getElementById("composerAttachBtn");
const modalAttachmentsEl = document.getElementById("modalAttachments");
const modalFileInput = document.getElementById("modalFileInput");
const modalAttachBtn = document.getElementById("modalAttachBtn");
const annotationText = document.getElementById("annotationText");
const modalTitle = document.getElementById("modalTitle");
const modalTarget = document.getElementById("modalTarget");
const modalHint = document.getElementById("modalHint");
const annotationHoverOutline = document.getElementById("annotationHoverOutline");
const presenceBadge = document.getElementById("presenceBadge");
const presenceText = document.getElementById("presenceText");
const toggleSidebarBtn = document.getElementById("toggleSidebar");
const sidebarBadge = document.getElementById("sidebarBadge");
const revisionsWrap = document.getElementById("revisionsWrap");
const revisionsBtn = document.getElementById("revisionsBtn");
const revisionsPopover = document.getElementById("revisionsPopover");
const revisionsList = document.getElementById("revisionsList");
const revisionsStatus = document.getElementById("revisionsStatus");
const revealRevisionBtn = document.getElementById("revealRevision");

let annotate = !initialSessionEnded;
let userToggledAnnotate = false;
let pendingTarget = null;
let queued = [];
let composerAttachments = [];
let modalAttachments = [];
const MAX_ATTACHMENTS_PER_PROMPT = 4;
let editingQueuedIndex = -1;
let chatEntries = [];
let lastChatDigest = "";
let unreadWhileCollapsed = 0;
let seenAgentCount = 0;
let sidebarCollapsed = false;
let revisionsData = [];
let selectedRevisionId = "";
let revealIndex = 0;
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
let chatPollTimer = null;
let sseConnected = false;

function readyAttachments(list){
  return (list || []).filter(item => item && item.status === "ready" && item.data).map(item => item.data);
}
function hasUploadingAttachments(list){
  return (list || []).some(item => item && item.status === "uploading");
}
function hasModalContent(){
  return annotationText.value.trim() !== "" || modalAttachments.length > 0;
}
function saveDraftState(){
  try {
    const payload = {
      queued: queued,
      composer: prompt.value,
      composerAttachments: readyAttachments(composerAttachments),
      modalDraft: annotationText.value,
      modalAttachments: readyAttachments(modalAttachments),
      pendingTarget: pendingTarget,
      modalOpen: modal.classList.contains("open")
    };
    sessionStorage.setItem(DRAFT_STORAGE_KEY, JSON.stringify(payload));
  } catch {}
}

function clearDraftState(){
  try { sessionStorage.removeItem(DRAFT_STORAGE_KEY); } catch {}
}

function restoreDraftState(){
  try {
    const raw = sessionStorage.getItem(DRAFT_STORAGE_KEY);
    if(!raw) return;
    const saved = JSON.parse(raw);
    if(!saved || typeof saved !== "object") return;
    if(Array.isArray(saved.queued)) queued = saved.queued;
    if(typeof saved.composer === "string") prompt.value = saved.composer;
    if(Array.isArray(saved.composerAttachments)){
      composerAttachments = saved.composerAttachments.map(att => ({status: "ready", data: att, previewUrl: att.url || ""}));
    }
    if(!initialSessionEnded && saved.modalOpen && saved.pendingTarget){
      const restoredModalAtts = Array.isArray(saved.modalAttachments)
        ? saved.modalAttachments.map(att => ({status: "ready", data: att, previewUrl: att.url || ""}))
        : [];
      openAnnotation(saved.pendingTarget, typeof saved.modalDraft === "string" ? saved.modalDraft : "", restoredModalAtts);
    }
  } catch {}
}

function formatBytes(n){
  const v = Number(n || 0);
  if(v >= 1048576) return (v / 1048576).toFixed(1) + " MB";
  if(v >= 1024) return Math.round(v / 1024) + " KB";
  return v + " B";
}

function renderAttachmentStrip(container, list){
  container.innerHTML = "";
  list.forEach((entry, idx) => {
    const chip = document.createElement("div");
    chip.className = "att-chip" + (entry.status === "error" ? " att-error" : "");
    const src = (entry.data && entry.data.url) || entry.previewUrl || "";
    if(src){
      const img = document.createElement("img");
      img.className = "att-thumb";
      img.src = src;
      img.alt = (entry.data && entry.data.filename) || entry.filename || "image";
      chip.appendChild(img);
    }
    const meta = document.createElement("div");
    meta.className = "att-meta";
    const nameEl = document.createElement("span");
    nameEl.className = "att-name";
    nameEl.textContent = (entry.data && entry.data.filename) || entry.filename || "pasted-image.png";
    meta.appendChild(nameEl);
    const stateEl = document.createElement("span");
    stateEl.className = "att-state";
    if(entry.status === "uploading"){
      stateEl.textContent = "Uploading...";
    } else if(entry.status === "error"){
      stateEl.textContent = entry.error || "Upload failed";
    } else if(entry.data){
      const dims = (entry.data.width && entry.data.height) ? (entry.data.width + "×" + entry.data.height + " · ") : "";
      stateEl.textContent = dims + formatBytes(entry.data.bytes);
    }
    meta.appendChild(stateEl);
    chip.appendChild(meta);

    if(entry.status === "error" && entry.file){
      const retryBtn = document.createElement("button");
      retryBtn.type = "button";
      retryBtn.className = "att-btn";
      retryBtn.textContent = "Retry";
      retryBtn.onclick = () => uploadAttachmentEntry(entry, list, container);
      chip.appendChild(retryBtn);
    }

    const rmBtn = document.createElement("button");
    rmBtn.type = "button";
    rmBtn.className = "att-btn";
    rmBtn.textContent = "×";
    rmBtn.title = "Remove image";
    rmBtn.onclick = () => {
      if(entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} }
      list.splice(idx, 1);
      renderAttachmentStrip(container, list);
      saveDraftState();
    };
    chip.appendChild(rmBtn);
    container.appendChild(chip);
  });
}

function renderAttachmentGallery(attachments){
  if(!Array.isArray(attachments) || attachments.length === 0) return null;
  const wrap = document.createElement("div");
  wrap.className = "att-gallery";
  for(const att of attachments){
    if(!att || !att.url) continue;
    const link = document.createElement("a");
    link.href = att.url;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    link.title = (att.filename || "image") + (att.width && att.height ? (" (" + att.width + "×" + att.height + ")") : "");
    const img = document.createElement("img");
    img.src = att.url;
    img.alt = att.filename || "Attached image";
    link.appendChild(img);
    wrap.appendChild(link);
  }
  return wrap.childNodes.length ? wrap : null;
}

async function uploadAttachmentEntry(entry, list, container){
  entry.status = "uploading";
  entry.error = "";
  renderAttachmentStrip(container, list);
  try {
    const form = new FormData();
    form.append("file", entry.file, entry.filename || "pasted-image.png");
    const res = await fetch("/api/" + key + "/attachments", {method: "POST", body: form});
    if(res.status === 409){
      let msg = "Session ended.";
      try { const d = await res.json(); if(d && d.message) msg = d.message; } catch {}
      markSessionEnded(msg);
      return;
    }
    if(!res.ok){
      let msg = "Upload failed (" + res.status + ")";
      try { const d = await res.json(); if(d && d.message) msg = d.message; } catch {}
      entry.status = "error";
      entry.error = msg;
      renderAttachmentStrip(container, list);
      return;
    }
    const att = await res.json();
    entry.status = "ready";
    entry.data = att;
    entry.file = null;
    if(entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} entry.objectUrl = ""; }
    renderAttachmentStrip(container, list);
    saveDraftState();
  } catch {
    entry.status = "error";
    entry.error = "Network error";
    renderAttachmentStrip(container, list);
  }
}

function attachFilesToList(files, list, container, feedbackEl){
  if(sessionEnded) return;
  const arr = Array.from(files || []).filter(f => f && String(f.type || "").toLowerCase().startsWith("image/"));
  if(!arr.length) return;
  for(const file of arr){
    if(list.length >= MAX_ATTACHMENTS_PER_PROMPT){
      if(feedbackEl) feedbackEl.textContent = "Up to " + MAX_ATTACHMENTS_PER_PROMPT + " images per note.";
      break;
    }
    const ext = (file.type || "image/png").split("/")[1] || "png";
    const fname = file.name && file.name.trim() ? file.name.trim() : ("screenshot-" + Date.now() + "." + ext.replace("jpeg", "jpg"));
    let objUrl = "";
    try { objUrl = URL.createObjectURL(file); } catch {}
    const entry = {status: "uploading", file: file, filename: fname, previewUrl: objUrl, objectUrl: objUrl, data: null, error: ""};
    list.push(entry);
    uploadAttachmentEntry(entry, list, container);
  }
}

function extractClipboardImages(event){
  const cd = event && event.clipboardData;
  if(!cd) return [];
  const files = [];
  if(cd.items && cd.items.length){
    for(const item of Array.from(cd.items)){
      if(item && item.kind === "file" && String(item.type || "").toLowerCase().startsWith("image/")){
        const f = item.getAsFile();
        if(f) files.push(f);
      }
    }
  }
  if(!files.length && cd.files && cd.files.length){
    for(const f of Array.from(cd.files)){
      if(f && String(f.type || "").toLowerCase().startsWith("image/")) files.push(f);
    }
  }
  return files;
}

function bindImageDropAndPaste(targetEl, dropZoneEl, list, container, feedbackEl){
  targetEl.addEventListener("paste", event => {
    const imgs = extractClipboardImages(event);
    if(!imgs.length) return;
    const plain = event.clipboardData ? String(event.clipboardData.getData("text/plain") || "") : "";
    if(!plain.trim()) event.preventDefault();
    attachFilesToList(imgs, list, container, feedbackEl);
  });
  dropZoneEl.addEventListener("dragover", event => {
    if(sessionEnded) return;
    if(event.dataTransfer && Array.from(event.dataTransfer.types || []).includes("Files")){
      event.preventDefault();
      dropZoneEl.classList.add("drop-active");
    }
  });
  dropZoneEl.addEventListener("dragleave", event => {
    if(!dropZoneEl.contains(event.relatedTarget)){
      dropZoneEl.classList.remove("drop-active");
    }
  });
  dropZoneEl.addEventListener("drop", event => {
    dropZoneEl.classList.remove("drop-active");
    if(sessionEnded) return;
    const files = event.dataTransfer && event.dataTransfer.files ? event.dataTransfer.files : [];
    const imgs = Array.from(files).filter(f => f && String(f.type || "").toLowerCase().startsWith("image/"));
    if(imgs.length){
      event.preventDefault();
      attachFilesToList(imgs, list, container, feedbackEl);
    }
  });
}

function updateSidebarBadge(){
  const total = queued.length + unreadWhileCollapsed;
  if(sidebarCollapsed && total > 0){
    sidebarBadge.textContent = String(total);
    sidebarBadge.hidden = false;
  } else {
    sidebarBadge.hidden = true;
  }
}

function applySidebarState(collapsed){
  sidebarCollapsed = !!collapsed;
  document.body.classList.toggle("sidebar-collapsed", sidebarCollapsed);
  toggleSidebarBtn.setAttribute("aria-expanded", sidebarCollapsed ? "false" : "true");
  if(!sidebarCollapsed) unreadWhileCollapsed = 0;
  try { localStorage.setItem(SIDEBAR_STORAGE_KEY, sidebarCollapsed ? "1" : "0"); } catch {}
  updateSidebarBadge();
}

function restoreSidebarState(){
  try {
    const saved = localStorage.getItem(SIDEBAR_STORAGE_KEY);
    if(saved === "1") applySidebarState(true);
    else applySidebarState(false);
  } catch {
    applySidebarState(false);
  }
}

function updatePresence(presence){
  const state = String(presence || "idle").toLowerCase();
  presenceBadge.classList.remove("presence-listening", "presence-working", "presence-idle");
  if(state === "listening"){
    presenceBadge.classList.add("presence-listening");
    presenceText.textContent = "Agent listening";
  } else if(state === "working"){
    presenceBadge.classList.add("presence-working");
    presenceText.textContent = "Agent working";
  } else {
    presenceBadge.classList.add("presence-idle");
    presenceText.textContent = "No agent listening";
  }
}

function escapeHTML(str){
  return String(str || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function renderInlineMarkdown(escapedLine){
  const tokens = [];
  function stash(html){
    const idx = tokens.length;
    tokens.push(html);
    return "\u0000TOK" + idx + "\u0000";
  }
  let text = escapedLine.replace(/` + "`" + `([^` + "`" + `]+)` + "`" + `/g, function(_, code){
    return stash("<code>" + code + "</code>");
  });
  text = text.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, function(_, label, url){
    return stash('<a href="' + url + '" target="_blank" rel="noopener noreferrer">' + label + "</a>");
  });
  text = text.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
  text = text.replace(/(^|[^*])\*([^*]+)\*(?!\*)/g, "$1<em>$2</em>");
  text = text.replace(/\u0000TOK(\d+)\u0000/g, function(_, idx){
    return tokens[Number(idx)] || "";
  });
  return text;
}

function renderMarkdown(raw){
  const src = String(raw || "").replace(/\r\n/g, "\n");
  const lines = src.split("\n");
  const htmlParts = [];
  let i = 0;

  while(i < lines.length){
    const line = lines[i];
    if(/^\s*` + "```" + `/.test(line)){
      const codeLines = [];
      i++;
      while(i < lines.length && !/^\s*` + "```" + `\s*$/.test(lines[i])){
        codeLines.push(escapeHTML(lines[i]));
        i++;
      }
      if(i < lines.length) i++;
      htmlParts.push("<pre><code>" + codeLines.join("\n") + "</code></pre>");
      continue;
    }
    if(/^\s*$/.test(line)){
      i++;
      continue;
    }
    const headingMatch = line.match(/^(#{1,6})\s+(.+)$/);
    if(headingMatch){
      const level = Math.min(headingMatch[1].length + 2, 5);
      htmlParts.push("<h" + level + ">" + renderInlineMarkdown(escapeHTML(headingMatch[2].trim())) + "</h" + level + ">");
      i++;
      continue;
    }
    if(/^\s*[-*]\s+/.test(line)){
      const items = [];
      while(i < lines.length && /^\s*[-*]\s+/.test(lines[i])){
        const content = lines[i].replace(/^\s*[-*]\s+/, "");
        items.push("<li>" + renderInlineMarkdown(escapeHTML(content)) + "</li>");
        i++;
      }
      htmlParts.push("<ul>" + items.join("") + "</ul>");
      continue;
    }
    if(/^\s*\d+\.\s+/.test(line)){
      const items = [];
      while(i < lines.length && /^\s*\d+\.\s+/.test(lines[i])){
        const content = lines[i].replace(/^\s*\d+\.\s+/, "");
        items.push("<li>" + renderInlineMarkdown(escapeHTML(content)) + "</li>");
        i++;
      }
      htmlParts.push("<ol>" + items.join("") + "</ol>");
      continue;
    }
    const paraLines = [];
    while(
      i < lines.length &&
      !/^\s*$/.test(lines[i]) &&
      !/^\s*` + "```" + `/.test(lines[i]) &&
      !/^#{1,6}\s+/.test(lines[i]) &&
      !/^\s*[-*]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i])
    ){
      paraLines.push(renderInlineMarkdown(escapeHTML(lines[i])));
      i++;
    }
    if(paraLines.length){
      htmlParts.push("<p>" + paraLines.join("<br>") + "</p>");
    }
  }
  return htmlParts.join("");
}

function formatTime(iso){
  if(!iso) return "";
  try {
    const d = new Date(iso);
    if(isNaN(d.getTime())) return "";
    return d.toLocaleTimeString([], {hour: "2-digit", minute: "2-digit", second: "2-digit"});
  } catch {
    return "";
  }
}

function anchorLabelForItem(tag, target){
  const t = target && typeof target === "object" ? target : {};
  const kind = String(t.kind || tag || "").toLowerCase();
  if(t.table_row || t.table_column){
    const parts = ["Table"];
    if(t.table_row) parts.push("Row " + displaySnippet(t.table_row));
    if(t.table_column) parts.push("Col " + displaySnippet(t.table_column));
    return parts.join(" · ");
  }
  if(kind === "text") return "Selected text";
  if(kind === "action") return t.label ? ("Action · " + t.label) : "Action";
  if(kind === "input") return t.label ? ("Input · " + t.label) : "Form input";
  if(kind === "message") return "Comment";
  if(t.tag) return capitalizeLabel(friendlyTargetLabel(t.tag));
  if(tag && tag !== "message") return capitalizeLabel(tag);
  return "Comment";
}

function renderChat(){
  const digest = JSON.stringify(chatEntries);
  if(digest === lastChatDigest && chatFeed.childNodes.length > 0) return;
  const wasNearBottom = conversationScroll.scrollHeight - conversationScroll.scrollTop - conversationScroll.clientHeight < 64;
  lastChatDigest = digest;
  chatFeed.innerHTML = "";

  const agentCount = chatEntries.filter(e => e.role === "agent").length;
  if(sidebarCollapsed && agentCount > seenAgentCount){
    unreadWhileCollapsed += (agentCount - seenAgentCount);
    updateSidebarBadge();
  }
  seenAgentCount = agentCount;

  if(chatEntries.length === 0 && queued.length === 0){
    const empty = document.createElement("div");
    empty.className = "chat-empty";
    empty.textContent = "Click any element or highlight text in the artifact to queue an annotation, or send a message below.";
    chatFeed.appendChild(empty);
    return;
  }

  for(const entry of chatEntries){
    const isAgent = entry.role === "agent";
    const bubble = document.createElement("div");
    bubble.className = "bubble " + (isAgent ? "bubble-agent" : "bubble-user");

    const head = document.createElement("div");
    head.className = "bubble-head";
    const anchor = document.createElement("span");
    anchor.className = "bubble-anchor";
    anchor.textContent = isAgent ? "Agent" : anchorLabelForItem(entry.tag, entry.target);
    head.appendChild(anchor);
    const ts = formatTime(entry.created_at);
    if(ts){
      const timeEl = document.createElement("span");
      timeEl.className = "bubble-time";
      timeEl.textContent = ts;
      head.appendChild(timeEl);
    }
    bubble.appendChild(head);

    if(!isAgent){
      const snippet = displaySnippet(entry.text || (entry.target && entry.target.text));
      if(snippet){
        const snipEl = document.createElement("div");
        snipEl.className = "bubble-snippet";
        snipEl.textContent = snippet;
        bubble.appendChild(snipEl);
      }
      const msgEl = document.createElement("div");
      msgEl.className = "bubble-body";
      msgEl.textContent = entry.message || "";
      bubble.appendChild(msgEl);

      const gallery = renderAttachmentGallery(entry.attachments);
      if(gallery) bubble.appendChild(gallery);

      const receipts = document.createElement("div");
      receipts.className = "receipts";
      const stages = [
        {label: "👀 Seen", at: entry.seen_at, pendingTip: "Waiting for agent to see", reachedPrefix: "Seen at "},
        {label: "🛠️ Working", at: entry.working_at, pendingTip: "Agent has not edited artifact yet", reachedPrefix: "Working since "},
        {label: "✅ Done", at: entry.done_at, pendingTip: "Waiting for agent reply", reachedPrefix: "Done at "}
      ];
      for(const st of stages){
        const badge = document.createElement("span");
        badge.className = "receipt-stage" + (st.at ? " reached" : "");
        badge.textContent = st.label;
        badge.title = st.at ? (st.reachedPrefix + (formatTime(st.at) || st.at)) : st.pendingTip;
        receipts.appendChild(badge);
      }
      bubble.appendChild(receipts);
    } else {
      const msgEl = document.createElement("div");
      msgEl.className = "bubble-body";
      msgEl.innerHTML = renderMarkdown(entry.message || "");
      bubble.appendChild(msgEl);
    }

    chatFeed.appendChild(bubble);
  }

  if(wasNearBottom){
    conversationScroll.scrollTop = conversationScroll.scrollHeight;
  }
}

function applyServerState(state){
  if(!state || typeof state !== "object") return;
  if(Array.isArray(state.chat)){
    chatEntries = state.chat;
    renderChat();
  }
  if(typeof state.presence === "string"){
    updatePresence(state.presence);
  }
  if(state.session_ended && !sessionEnded){
    const msg = state.ended_by === "agent" ? "Session ended by agent." : "Session ended.";
    markSessionEnded(msg);
  }
}

async function fetchChat(){
  if(sessionEnded) return;
  try {
    const res = await fetch("/api/" + key + "/chat");
    if(!res.ok) return;
    const data = await res.json();
    applyServerState(data);
  } catch {}
}

function startChatPoll(){
  if(chatPollTimer || sessionEnded) return;
  chatPollTimer = setInterval(fetchChat, 3000);
}

function stopChatPoll(){
  if(chatPollTimer){
    clearInterval(chatPollTimer);
    chatPollTimer = null;
  }
}

// Connect to SSE for live reload and conversation/presence state
const sse = new EventSource("/sse/"+key);
sse.addEventListener("connected", () => {
  sseConnected = true;
  stopChatPoll();
});
sse.addEventListener("state", event => {
  sseConnected = true;
  stopChatPoll();
  try {
    const data = JSON.parse(event.data || "{}");
    applyServerState(data);
  } catch {}
});
sse.addEventListener("reload", () => {
  hideAnnotationHoverOutline();
  try {
    const frameDoc = frame.contentDocument || frame.contentWindow.document;
    scrollPosition = frameDoc.documentElement.scrollTop || frameDoc.body.scrollTop;
  } catch {}
  frame.contentWindow.location.reload();
});
sse.onerror = () => {
  sseConnected = false;
  startChatPoll();
};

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
function cellHasSpan(cell){
  return !!(cell && ((cell.colSpan && cell.colSpan > 1) || (cell.rowSpan && cell.rowSpan > 1)));
}
function rowHasSpan(row){
  if(!row || !row.cells) return false;
  for(const c of row.cells){
    if(cellHasSpan(c)) return true;
  }
  return false;
}
function sectionHasPriorRowSpan(row){
  if(!row || !row.parentElement) return false;
  let prev = row.previousElementSibling;
  while(prev){
    if(prev.cells){
      for(const c of prev.cells){
        if(c.rowSpan && c.rowSpan > 1) return true;
      }
    }
    prev = prev.previousElementSibling;
  }
  return false;
}
function extractTableTargetMeta(cell){
  const meta = {};
  if(!cell || !cell.closest) return meta;
  const tr = cell.closest("tr");
  const table = cell.closest("table");
  if(!tr || !table) return meta;

  const priorRowSpan = sectionHasPriorRowSpan(tr);
  const currentRowSpan = rowHasSpan(tr);
  const inThead = !!(tr.closest && tr.closest("thead"));

  // Derive table_column when column mapping is unambiguous
  let headerRow = null;
  let headerAmbiguous = false;
  if(table.tHead && table.tHead.rows && table.tHead.rows.length > 0){
    for(const hr of table.tHead.rows){
      if(rowHasSpan(hr)){
        headerAmbiguous = true;
        break;
      }
    }
    if(!headerAmbiguous){
      headerRow = table.tHead.rows[table.tHead.rows.length - 1];
    }
  } else if(table.rows && table.rows.length > 0){
    const firstRow = table.rows[0];
    if(firstRow && firstRow.querySelector("th")){
      if(rowHasSpan(firstRow)){
        headerAmbiguous = true;
      } else {
        headerRow = firstRow;
      }
    }
  }

  if(!headerAmbiguous && !currentRowSpan && !priorRowSpan && headerRow && typeof cell.cellIndex === "number" && cell.cellIndex >= 0 && cell.cellIndex < headerRow.cells.length){
    const hCell = headerRow.cells[cell.cellIndex];
    if(hCell && hCell !== cell && !cellHasSpan(hCell)){
      const colText = textFor(hCell);
      if(colText) meta.table_column = colText;
    }
  }

  // Derive table_row for non-header rows when unambiguous
  if(!inThead && tr !== headerRow && !priorRowSpan){
    const scopeRows = Array.from(tr.cells || []).filter(c =>
      c.tagName && c.tagName.toLowerCase() === "th" &&
      (c.getAttribute("scope") || "").trim().toLowerCase() === "row"
    );
    let rowCell = null;
    if(scopeRows.length === 1){
      if(!cellHasSpan(scopeRows[0])) rowCell = scopeRows[0];
    } else if(scopeRows.length === 0 && tr.cells && tr.cells.length > 0){
      if(!cellHasSpan(tr.cells[0])) rowCell = tr.cells[0];
    }
    if(rowCell){
      const rowText = textFor(rowCell);
      if(rowText) meta.table_row = rowText;
    }
  }

  return meta;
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
  const cell = container && container.closest ? container.closest("td,th") : null;
  const tableMeta = cell ? extractTableTargetMeta(cell) : {};
  const target = {
    kind:"text",
    tag:el.tagName.toLowerCase(),
    selector:selectorFor(el, doc),
    text:selectedText,
    context:textFor(el)
  };
  if(tableMeta.table_column) target.table_column = tableMeta.table_column;
  if(tableMeta.table_row) target.table_row = tableMeta.table_row;
  openAnnotation(target);
  return true;
}
function captureSelectionSoon(doc){
  setTimeout(() => { maybeCaptureSelection(doc); }, 0);
}
function applyAnnotateUI(){
  annotateBtn.classList.toggle("active", annotate);
  document.body.classList.toggle("annotating", annotate);
  annotateBtn.textContent = annotate ? "Annotating" : "Annotate";
  if(!annotate) hideAnnotationHoverOutline();
}
function attachFrameAnnotation(){
  let doc;
  try { doc = frame.contentDocument; } catch { doc = null; }
  if(!doc || !doc.body) {
    statusEl.textContent = "Annotation unavailable for this artifact frame.";
    return;
  }
  if(!userToggledAnnotate && !sessionEnded){
    const rawAttr = (doc.documentElement.getAttribute("data-interplan-annotate") || "").trim().toLowerCase();
    if(rawAttr === "off"){
      annotate = false;
      applyAnnotateUI();
    }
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
    const actionEl = event.target && event.target.closest ? event.target.closest("[data-interplan-action]") : null;
    if(actionEl) return hideAnnotationHoverOutline();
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
    const rawTarget = event.target && event.target.nodeType === 1 ? event.target : (event.target ? event.target.parentElement : null);
    // Let [data-interplan-action] buttons queue their structured action via SDK
    if(rawTarget && rawTarget.closest && rawTarget.closest("[data-interplan-action]")){
      return;
    }
    // Cmd+click (macOS) / Ctrl+click (non-macOS) on links opens in a new tab instead of annotating
    const link = rawTarget && rawTarget.closest ? rawTarget.closest("a[href]") : null;
    const followMod = IS_MAC ? event.metaKey : event.ctrlKey;
    if(link && followMod){
      event.preventDefault();
      event.stopPropagation();
      event.stopImmediatePropagation();
      window.open(link.href, "_blank", "noopener,noreferrer");
      return;
    }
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
    const cell = rawTarget && rawTarget.closest ? rawTarget.closest("td,th") : null;
    const picked = pickAnnotationTarget(rawTarget);
    const el = cell && (!picked || !picked.matches || !picked.matches("[data-review-id],[data-testid],[data-id]")) ? cell : picked;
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
    if(cell){
      const tableMeta = extractTableTargetMeta(cell);
      if(tableMeta.table_column) target.table_column = tableMeta.table_column;
      if(tableMeta.table_row) target.table_row = tableMeta.table_row;
    }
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
  doc.documentElement.dataset.interplanAnnotating = annotate ? "true" : "false";
}
function setAnnotate(next, fromUser){
  if(sessionEnded) return;
  if(fromUser) userToggledAnnotate = true;
  annotate = next;
  applyAnnotateUI();
  attachFrameAnnotation();
  statusEl.textContent = annotate ? "Annotation mode: click an element or select text." : "Explore mode: interact with the artifact normally.";
}
function markSessionEnded(message){
  sessionEnded = true;
  annotate = false;
  stopChatPoll();
  clearDraftState();
  document.body.classList.add("session-ended");
  document.body.classList.remove("annotating");
  hideAnnotationHoverOutline();
  annotateBtn.classList.remove("active");
  annotateBtn.textContent = "Annotate";
  for(const id of ["annotate","reload","send","end","endOnly","queueAnnotation","revisionsBtn","revealRevision","composerAttachBtn","modalAttachBtn"]){
    const el = document.getElementById(id);
    if(el) el.disabled = true;
  }
  prompt.disabled = true;
  annotationText.disabled = true;
  modal.classList.remove("open");
  revisionsPopover.hidden = true;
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
function scrollArtifactToSelector(selector){
  if(!selector) return;
  try {
    frame.contentWindow.postMessage({type: "interplan:flashSelector", selector: selector}, "*");
  } catch {}
  try {
    const doc = frame.contentDocument;
    if(doc){
      const el = doc.querySelector(selector);
      if(el && typeof el.scrollIntoView === "function"){
        el.scrollIntoView({behavior: "smooth", block: "center", inline: "nearest"});
      }
    }
  } catch {}
}
function upsertQueuedPrompt(item){
  if(!item || typeof item !== "object") return;
  const qk = item.queueKey || item.queue_key || "";
  const copy = Object.assign({}, item);
  if(qk){
    copy.queueKey = qk;
    copy.queue_key = qk;
    const existingIdx = queued.findIndex(q => (q.queueKey || q.queue_key) === qk);
    if(existingIdx >= 0){
      queued[existingIdx] = copy;
    } else {
      queued.push(copy);
    }
  } else {
    queued.push(copy);
  }
  saveDraftState();
  renderChips();
  renderChat();
  updateSidebarBadge();
}
function renderChips(){
  chips.innerHTML = "";
  queued.forEach((item, index) => {
    const chip = document.createElement("div");
    chip.className = "chip";
    const target = item.target || {};
    const snippet = displaySnippet(target.kind === "text" ? item.text : (item.text || target.text));

    const head = document.createElement("div");
    head.className = "chip-head";
    const label = document.createElement("strong");
    label.textContent = anchorLabelForItem(item.tag, target);
    head.appendChild(label);
    const pill = document.createElement("span");
    pill.className = "chip-pill";
    pill.textContent = "Queued";
    head.appendChild(pill);
    chip.appendChild(head);

    if(snippet){
      const selection = document.createElement("div");
      selection.className = "chip-snippet";
      selection.textContent = snippet;
      chip.appendChild(selection);
    }

    if(editingQueuedIndex === index){
      const editor = document.createElement("textarea");
      editor.className = "chip-edit-input";
      editor.value = item.prompt || "";
      chip.appendChild(editor);

      const actions = document.createElement("div");
      actions.className = "chip-actions";
      const saveBtn = document.createElement("button");
      saveBtn.className = "primary";
      saveBtn.textContent = "Save";
      const commitEdit = () => {
        const nextVal = editor.value.trim();
        if(!nextVal) return;
        queued[index].prompt = nextVal;
        editingQueuedIndex = -1;
        saveDraftState();
        renderChips();
      };
      saveBtn.onclick = commitEdit;
      const cancelBtn = document.createElement("button");
      cancelBtn.textContent = "Cancel";
      cancelBtn.onclick = () => {
        editingQueuedIndex = -1;
        renderChips();
      };
      editor.addEventListener("keydown", ev => {
        if(ev.key === "Enter" && !ev.shiftKey && !ev.isComposing && ev.keyCode !== 229){
          ev.preventDefault();
          commitEdit();
        } else if(ev.key === "Escape"){
          ev.preventDefault();
          editingQueuedIndex = -1;
          renderChips();
        }
      });
      actions.appendChild(saveBtn);
      actions.appendChild(cancelBtn);
      chip.appendChild(actions);
      setTimeout(() => { editor.focus(); editor.setSelectionRange(editor.value.length, editor.value.length); }, 0);
    } else {
      const body = document.createElement("p");
      body.textContent = item.prompt || "";
      chip.appendChild(body);

      const chipGallery = renderAttachmentGallery(item.attachments);
      if(chipGallery) chip.appendChild(chipGallery);

      const actions = document.createElement("div");
      actions.className = "chip-actions";
      const editBtn = document.createElement("button");
      editBtn.textContent = "Edit";
      editBtn.onclick = () => {
        if(item.selector) scrollArtifactToSelector(item.selector);
        editingQueuedIndex = index;
        renderChips();
      };
      const removeBtn = document.createElement("button");
      removeBtn.textContent = "Remove";
      removeBtn.onclick = () => {
        queued.splice(index, 1);
        if(editingQueuedIndex === index) editingQueuedIndex = -1;
        else if(editingQueuedIndex > index) editingQueuedIndex--;
        saveDraftState();
        renderChips();
        renderChat();
        updateSidebarBadge();
      };
      actions.appendChild(editBtn);
      actions.appendChild(removeBtn);
      chip.appendChild(actions);
    }
    chips.appendChild(chip);
  });
  updateSidebarBadge();
}
function openAnnotation(target, initialDraft, initialAttachments){
  hideAnnotationHoverOutline();
  pendingTarget = target;
  modalAttachments = Array.isArray(initialAttachments) ? initialAttachments : [];
  renderAttachmentStrip(modalAttachmentsEl, modalAttachments);
  const label = friendlyTargetLabel(target.tag);
  const snippet = displaySnippet(target.text);
  const tableParts = [];
  if(target.table_row) tableParts.push("Row " + displaySnippet(target.table_row));
  if(target.table_column) tableParts.push("Col " + displaySnippet(target.table_column));
  const tableSuffix = tableParts.length ? " (" + tableParts.join(" · ") + ")" : "";

  if(target.kind === "text"){
    modalTitle.textContent = "Comment on selected text";
    modalTarget.textContent = "Text selected: " + snippet + tableSuffix;
    annotationText.placeholder = "Comment on this selected text (paste or drop screenshots here)";
  } else {
    modalTitle.textContent = "Comment on this " + label;
    modalTarget.textContent = (snippet ? "Selected " + label + ": " + snippet : "Selected " + label) + tableSuffix;
    annotationText.placeholder = "Comment on this " + label + " (paste or drop screenshots here)";
  }
  annotationText.value = typeof initialDraft === "string" ? initialDraft : "";
  modalHint.textContent = "Enter to queue · Shift+Enter for newline · Cmd/Ctrl+Enter to queue & send · Paste/drop images · Esc to close when empty";
  modal.classList.add("open");
  saveDraftState();
  setTimeout(() => annotationText.focus(), 0);
}
function closeAnnotation(){
  modal.classList.remove("open");
  pendingTarget = null;
  annotationText.value = "";
  for(const entry of modalAttachments){
    if(entry && entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} }
  }
  modalAttachments = [];
  renderAttachmentStrip(modalAttachmentsEl, modalAttachments);
  saveDraftState();
}
function queueCurrentAnnotation(){
  if(!pendingTarget) return false;
  if(hasUploadingAttachments(modalAttachments)){
    modalHint.textContent = "Wait for image uploads to finish before queueing.";
    return false;
  }
  const atts = readyAttachments(modalAttachments);
  const text = annotationText.value.trim();
  if(!text && !atts.length) return false;
  const promptText = text || "[image attachment]";
  if(pendingTarget.kind === "text"){
    const t = {kind:"text", selector:pendingTarget.selector, tag:pendingTarget.tag, text:pendingTarget.text || "", context:pendingTarget.context || ""};
    if(pendingTarget.table_column) t.table_column = pendingTarget.table_column;
    if(pendingTarget.table_row) t.table_row = pendingTarget.table_row;
    upsertQueuedPrompt({
      tag:"text",
      prompt:promptText,
      text:pendingTarget.text || "",
      selector:pendingTarget.selector,
      target:t,
      attachments:atts
    });
  } else {
    const t = {kind:"element", selector:pendingTarget.selector, tag:pendingTarget.tag, text:pendingTarget.text || ""};
    if(pendingTarget.table_column) t.table_column = pendingTarget.table_column;
    if(pendingTarget.table_row) t.table_row = pendingTarget.table_row;
    upsertQueuedPrompt({
      tag:"element",
      prompt:promptText,
      text:pendingTarget.text || "",
      selector:pendingTarget.selector,
      target:t,
      attachments:atts
    });
  }
  closeAnnotation();
  return true;
}
function collectDomSnapshot(){
  try {
    const api = frame.contentWindow && frame.contentWindow.interplan;
    if(api && typeof api.buildDomSnapshot === "function"){
      return String(api.buildDomSnapshot() || "");
    }
  } catch {}
  return "";
}
function collectNativeInputs(){
  try {
    const api = frame.contentWindow && frame.contentWindow.interplan;
    if(api && typeof api.collectStructuredInputs === "function"){
      const list = api.collectStructuredInputs();
      return Array.isArray(list) ? list : [];
    }
  } catch {}
  return [];
}
function toWirePrompt(item){
  const out = {tag: item.tag, prompt: item.prompt};
  if(item.text) out.text = item.text;
  if(item.selector) out.selector = item.selector;
  const qk = item.queueKey || item.queue_key;
  if(qk) out.queue_key = qk;
  if(item.target && typeof item.target === "object") out.target = item.target;
  if(item.value !== undefined) out.value = item.value;
  if(Array.isArray(item.attachments) && item.attachments.length){
    out.attachments = item.attachments.map(att => ({id: att.id, filename: att.filename || ""}));
  }
  return out;
}
async function send(endSession){
  if(sessionEnded) return;
  if(hasUploadingAttachments(composerAttachments)){
    statusEl.textContent = "Wait for image uploads to finish before sending.";
    return;
  }
  const text = prompt.value.trim();
  const compAtts = readyAttachments(composerAttachments);
  const combined = [];
  const seenKeys = new Map();
  function addPrompt(p){
    const qk = p.queueKey || p.queue_key || "";
    const wire = toWirePrompt(p);
    if(qk){
      if(seenKeys.has(qk)){
        combined[seenKeys.get(qk)] = wire;
      } else {
        seenKeys.set(qk, combined.length);
        combined.push(wire);
      }
    } else {
      combined.push(wire);
    }
  }
  for(const item of queued) addPrompt(item);
  for(const inputItem of collectNativeInputs()){
    const qk = inputItem.queueKey || inputItem.queue_key || "";
    if(qk && seenKeys.has(qk)) continue;
    addPrompt(inputItem);
  }
  if(text || compAtts.length){
    addPrompt({tag:"message", prompt: text || "[image attachment]", attachments: compAtts});
  }
  if(!combined.length && !endSession){
    statusEl.textContent = "Type a comment, attach an image, or queue an annotation first.";
    return;
  }
  const domSnapshot = collectDomSnapshot();
  let res;
  try {
    res = await fetch("/api/"+key+"/prompts",{
      method:"POST",
      headers:{"content-type":"application/json"},
      body:JSON.stringify({prompts:combined, domSnapshot:domSnapshot, endSession:!!endSession})
    });
  } catch {
    statusEl.textContent = "Send failed.";
    return;
  }
  if(res.status === 409){
    let msg = "Session ended.";
    try {
      const errData = await res.json();
      if(errData && errData.message) msg = errData.message;
    } catch {}
    markSessionEnded(msg);
    return;
  }
  if(!res.ok){
    let errMsg = "Send failed.";
    try {
      const errData = await res.json();
      if(errData && errData.message) errMsg = errData.message;
    } catch {}
    statusEl.textContent = errMsg;
    return;
  }
  statusEl.textContent = endSession ? "Sent and ended." : "Sent.";
  prompt.value = "";
  composerAttachments = [];
  renderAttachmentStrip(composerAttachmentsEl, composerAttachments);
  queued = [];
  editingQueuedIndex = -1;
  saveDraftState();
  renderChips();
  fetchChat();
  if(endSession) markSessionEnded("Session ended.");
}

function updateDocumentMeta(data){
  if(!data || typeof data !== "object") return;
  if(typeof data.title === "string"){
    const clean = data.title.replace(/\s+/g, " ").trim().slice(0, 120);
    document.title = clean ? (clean + " · Interplan") : "Interplan Review";
  }
  if(typeof data.icon === "string"){
    const icon = data.icon.trim();
    if(icon.length <= 8192 && icon.slice(0, 18).toLowerCase() === "data:image/svg+xml"){
      let link = document.getElementById("interplan-favicon");
      if(!link){
        link = document.createElement("link");
        link.id = "interplan-favicon";
        link.rel = "icon";
        document.head.appendChild(link);
      }
      link.href = icon;
    }
  }
}

function renderRevisions(){
  if(!Array.isArray(revisionsData) || revisionsData.length === 0){
    revisionsWrap.hidden = true;
    revisionsPopover.hidden = true;
    revisionsBtn.setAttribute("aria-expanded", "false");
    return;
  }
  revisionsWrap.hidden = false;
  revisionsList.innerHTML = "";
  revisionsData.slice(0, 6).forEach((rev, idx) => {
    const swatch = REVISION_SWATCHES[idx % REVISION_SWATCHES.length];
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "revision-item" + (selectedRevisionId === rev.id ? " selected" : "");

    const sw = document.createElement("span");
    sw.className = "revision-swatch";
    sw.style.borderColor = swatch.color;
    sw.style.borderStyle = swatch.borderStyle;
    sw.style.backgroundColor = swatch.bg;
    btn.appendChild(sw);

    const info = document.createElement("div");
    info.className = "revision-info";
    const titleRow = document.createElement("div");
    titleRow.className = "revision-title";
    const lbl = document.createElement("span");
    lbl.textContent = rev.label || rev.id;
    titleRow.appendChild(lbl);
    if(typeof rev.count === "number"){
      const cnt = document.createElement("span");
      cnt.className = "revision-count";
      cnt.textContent = String(rev.count);
      titleRow.appendChild(cnt);
    }
    info.appendChild(titleRow);
    const metaParts = [];
    if(rev.timestamp) metaParts.push(rev.timestamp);
    if(rev.summary) metaParts.push(rev.summary);
    if(metaParts.length){
      const metaEl = document.createElement("div");
      metaEl.className = "revision-meta";
      metaEl.textContent = metaParts.join(" · ");
      info.appendChild(metaEl);
    }
    btn.appendChild(info);

    btn.onclick = () => {
      if(selectedRevisionId === rev.id){
        selectedRevisionId = "";
      } else {
        selectedRevisionId = rev.id;
      }
      revealIndex = 0;
      renderRevisions();
      triggerRevisionReveal();
    };
    revisionsList.appendChild(btn);
  });
}

function triggerRevisionReveal(){
  if(!revisionsData.length) return;
  let swatch = REVISION_SWATCHES[0];
  if(selectedRevisionId){
    const idx = revisionsData.findIndex(r => r.id === selectedRevisionId);
    if(idx >= 0) swatch = REVISION_SWATCHES[idx % REVISION_SWATCHES.length];
  }
  try {
    frame.contentWindow.postMessage({
      type: "interplan:revealRevision",
      revisionId: selectedRevisionId,
      index: revealIndex,
      color: swatch.color,
      borderStyle: swatch.borderStyle
    }, "*");
  } catch {}
  revealIndex++;
}

window.addEventListener("message", event => {
  if(event.source !== frame.contentWindow) return;
  const data = event.data;
  if(!data || typeof data !== "object") return;
  if(data.type === "interplan:ready"){
    if(!userToggledAnnotate && data.exploreDefault === true && !sessionEnded){
      annotate = false;
      applyAnnotateUI();
    }
    attachFrameAnnotation();
  } else if(data.type === "interplan:config"){
    if(!userToggledAnnotate && (data.exploreDefault === true || data.annotateDefault === "off") && !sessionEnded){
      annotate = false;
      applyAnnotateUI();
      attachFrameAnnotation();
    }
  } else if(data.type === "interplan:meta"){
    updateDocumentMeta(data);
  } else if(data.type === "interplan:queuePrompt" && data.prompt){
    if(sessionEnded) return;
    const p = data.prompt;
    if(typeof p.tag === "string" && p.tag.trim() && typeof p.prompt === "string" && p.prompt.trim()){
      upsertQueuedPrompt(p);
      statusEl.textContent = p.send === true ? "Sending..." : "Queued note.";
      if(p.send === true) send(false);
    }
  } else if(data.type === "interplan:revisions"){
    revisionsData = Array.isArray(data.revisions) ? data.revisions.slice(0, 6) : [];
    selectedRevisionId = "";
    revealIndex = 0;
    revisionsStatus.textContent = "";
    renderRevisions();
  } else if(data.type === "interplan:revealAck"){
    if(data.total > 0){
      revisionsStatus.textContent = "Showing change " + (data.index + 1) + " of " + data.total;
    } else {
      revisionsStatus.textContent = "No matching revision blocks found.";
    }
  } else if(data.type === "interplan:toggleAnnotate"){
    setAnnotate(!annotate, true);
  }
});

annotateBtn.onclick = () => setAnnotate(!annotate, true);
toggleSidebarBtn.onclick = () => applySidebarState(!sidebarCollapsed);
revisionsBtn.onclick = () => {
  const nextHidden = !revisionsPopover.hidden;
  revisionsPopover.hidden = nextHidden;
  revisionsBtn.setAttribute("aria-expanded", nextHidden ? "false" : "true");
};
revealRevisionBtn.onclick = () => triggerRevisionReveal();
document.addEventListener("click", event => {
  if(!revisionsPopover.hidden && !revisionsWrap.contains(event.target)){
    revisionsPopover.hidden = true;
    revisionsBtn.setAttribute("aria-expanded", "false");
  }
});
document.getElementById("reload").onclick = () => {
  hideAnnotationHoverOutline();
  frame.contentWindow.location.reload();
};
document.getElementById("send").onclick = () => send(false);
document.getElementById("end").onclick = () => send(true);
document.getElementById("endOnly").onclick = async () => {
  if(sessionEnded) return;
  try {
    const res = await fetch("/api/"+key+"/end",{method:"POST"});
    if(res.ok || res.status === 409) markSessionEnded("Session ended.");
    else statusEl.textContent = "End failed.";
  } catch {
    statusEl.textContent = "End failed.";
  }
};
document.getElementById("cancelAnnotation").onclick = closeAnnotation;
document.getElementById("queueAnnotation").onclick = () => queueCurrentAnnotation();

prompt.addEventListener("input", saveDraftState);
prompt.addEventListener("keydown", event => {
  if(event.key === "Enter" && !event.shiftKey && !event.isComposing && event.keyCode !== 229){
    event.preventDefault();
    send(false);
  }
});

annotationText.addEventListener("input", saveDraftState);
annotationText.addEventListener("keydown", event => {
  if(event.key === "Enter" && !event.isComposing && event.keyCode !== 229){
    if(event.metaKey || event.ctrlKey){
      event.preventDefault();
      if(queueCurrentAnnotation()) send(false);
    } else if(!event.shiftKey){
      event.preventDefault();
      queueCurrentAnnotation();
    }
  }
});

composerAttachBtn.onclick = () => { if(!sessionEnded) composerFileInput.click(); };
composerFileInput.addEventListener("change", () => {
  attachFilesToList(composerFileInput.files, composerAttachments, composerAttachmentsEl, statusEl);
  composerFileInput.value = "";
});
modalAttachBtn.onclick = () => { if(!sessionEnded) modalFileInput.click(); };
modalFileInput.addEventListener("change", () => {
  attachFilesToList(modalFileInput.files, modalAttachments, modalAttachmentsEl, modalHint);
  modalFileInput.value = "";
});
bindImageDropAndPaste(composerBox, composerBox, composerAttachments, composerAttachmentsEl, statusEl);
bindImageDropAndPaste(modalBox, modalBox, modalAttachments, modalAttachmentsEl, modalHint);

modal.addEventListener("click", event => {
  if(event.target === modal && !hasModalContent()){
    closeAnnotation();
  }
});

document.addEventListener("keydown", event => {
  if((event.metaKey || event.ctrlKey) && !event.altKey && String(event.key || "").toLowerCase() === "i"){
    event.preventDefault();
    setAnnotate(!annotate, true);
    return;
  }
  if(event.key === "Escape"){
    if(!revisionsPopover.hidden){
      revisionsPopover.hidden = true;
      revisionsBtn.setAttribute("aria-expanded", "false");
      return;
    }
    if(modal.classList.contains("open")){
      if(!hasModalContent()){
        closeAnnotation();
      } else {
        modalHint.textContent = "Draft preserved — clear text/images or click Cancel to discard.";
      }
    }
  }
}, true);

restoreSidebarState();
restoreDraftState();
renderAttachmentStrip(composerAttachmentsEl, composerAttachments);
renderAttachmentStrip(modalAttachmentsEl, modalAttachments);
applyAnnotateUI();
renderChips();
renderChat();
if(initialSessionEnded){
  markSessionEnded("Session ended.");
} else {
  fetchChat();
}
</script>`
	_, _ = w.Write([]byte(body))
}
