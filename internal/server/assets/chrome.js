(function(){
  const configEl = document.getElementById("interplan-config");
  let config = {};
  if(configEl){
    try {
      const parsed = JSON.parse(configEl.textContent || "{}");
      if(parsed && typeof parsed === "object") config = parsed;
    } catch {}
  }
  const key = typeof config.key === "string" ? config.key : "";
  const browserToken = typeof config.browserToken === "string" ? config.browserToken : "";
  const initialSessionEnded = config.initialSessionEnded === true;

  const DRAFT_STORAGE_KEY = "interplan:draft:" + key;
  const SIDEBAR_STORAGE_KEY = "interplan:sidebarCollapsed";
  const MOBILE_SHEET_STORAGE_KEY = "interplan:mobileSheetOpen:" + key;
  const MOBILE_BREAKPOINT_QUERY = "(max-width: 860px)";
  const IS_MAC = /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent || "");
  const MOD_KEY = IS_MAC ? "⌘" : "Ctrl+";
  const MAX_ATTACHMENTS_PER_PROMPT = 4;
  const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024;
  const ALLOWED_IMAGE_MIME = new Set(["image/png", "image/jpeg", "image/webp", "image/gif"]);
  const REVISION_SWATCHES = [
    {color: "#2563eb", borderStyle: "solid",  bg: "rgba(37,99,235,0.14)"},
    {color: "#059669", borderStyle: "dashed", bg: "rgba(5,150,105,0.14)"},
    {color: "#d97706", borderStyle: "dotted", bg: "rgba(217,119,6,0.14)"},
    {color: "#7c3aed", borderStyle: "double", bg: "rgba(124,58,237,0.14)"},
    {color: "#dc2626", borderStyle: "groove", bg: "rgba(220,38,38,0.14)"},
    {color: "#0891b2", borderStyle: "ridge",  bg: "rgba(8,145,178,0.14)"}
  ];

  const frame = document.getElementById("artifact");
  const baseArtifactSrc = frame ? (frame.getAttribute("src") || "") : "";
  const prompt = document.getElementById("prompt");
  const statusEl = document.getElementById("status");
  const annotateBtn = document.getElementById("annotate");
  const reloadBtn = document.getElementById("reload");
  const sendBtn = document.getElementById("send");
  const endBtn = document.getElementById("end");
  const endOnlyBtn = document.getElementById("endOnly");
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
  const modalDrawToggleBtn = document.getElementById("modalDrawToggleBtn");
  const modalDrawPad = document.getElementById("modalDrawPad");
  const modalDrawCanvas = document.getElementById("modalDrawCanvas");
  const modalDrawUndoBtn = document.getElementById("modalDrawUndoBtn");
  const modalDrawClearBtn = document.getElementById("modalDrawClearBtn");
  const modalDrawAttachBtn = document.getElementById("modalDrawAttachBtn");
  const drawioModal = document.getElementById("drawioModal");
  const drawioModalTitle = document.getElementById("drawioModalTitle");
  const drawioModalStatus = document.getElementById("drawioModalStatus");
  const drawioModalClose = document.getElementById("drawioModalClose");
  const drawioFrame = document.getElementById("drawioFrame");
  const annotationText = document.getElementById("annotationText");
  const modalTitle = document.getElementById("modalTitle");
  const modalTarget = document.getElementById("modalTarget");
  const modalHint = document.getElementById("modalHint");
  const presenceBadge = document.getElementById("presenceBadge");
  const presenceText = document.getElementById("presenceText");
  const toggleSidebarBtn = document.getElementById("toggleSidebar");
  const sidebarBadge = document.getElementById("sidebarBadge");
  const mobileDock = document.getElementById("mobileDock");
  const mobileDockSummary = document.getElementById("mobileDockSummary");
  const mobileDockBadge = document.getElementById("mobileDockBadge");
  const sheetBackdrop = document.getElementById("sheetBackdrop");
  const closeMobileSheetBtn = document.getElementById("closeMobileSheet");
  const sheetDragHandle = document.getElementById("sheetDragHandle");
  const mobileMenuWrap = document.getElementById("mobileMenuWrap");
  const mobileMenuBtn = document.getElementById("mobileMenuBtn");
  const mobileMenuPopover = document.getElementById("mobileMenuPopover");
  const mobileMenuStatus = document.getElementById("mobileMenuStatus");
  const mobileReloadBtn = document.getElementById("mobileReloadBtn");
  const mobileEndBtn = document.getElementById("mobileEndBtn");
  const revisionsWrap = document.getElementById("revisionsWrap");
  const revisionsBtn = document.getElementById("revisionsBtn");
  const revisionsPopover = document.getElementById("revisionsPopover");
  const revisionsList = document.getElementById("revisionsList");
  const revisionsStatus = document.getElementById("revisionsStatus");
  const revealRevisionBtn = document.getElementById("revealRevision");

  const composerAttState = {list: [], generation: 0, container: composerAttachmentsEl};
  const modalAttState = {list: [], generation: 0, container: modalAttachmentsEl};

  let annotate = !initialSessionEnded;
  let userToggledAnnotate = false;
  let pendingTarget = null;
  let queued = [];
  let editingQueuedIndex = -1;
  let editingDraft = null;
  let focusChipEditorOnRender = false;
  let chatEntries = [];
  let hydratedChat = false;
  let unreadWhileCollapsed = 0;
  let seenAgentCount = 0;
  let sidebarCollapsed = false;
  let mobileSheetOpen = false;
  let currentPresenceLabel = "No agent listening";
  let revisionsData = [];
  let selectedRevisionId = "";
  let revealIndex = 0;
  let savedScroll = {x: 0, y: 0};
  let pendingScrollRestore = false;
  let lastReloadAt = 0;
  let lastArtifactVersion = null;
  let sessionEnded = false;
  let sending = false;
  let chatPollTimer = null;
  let sse = null;
  let sseConnected = false;
  let collectReqSeq = 0;
  const pendingCollectRequests = new Map();
  let lastFocusedBeforeModal = null;
  let endConfirmPending = false;
  let endConfirmTimer = null;

  // Annotation drawing pad state
  const DRAW_CANVAS_H = 210;
  let drawTool = "pen";
  let drawColor = "#dc2626";
  let drawSize = 4;
  let drawStrokes = [];
  let activeDrawStroke = null;
  let drawExporting = false;

  // Embedded draw.io editor modal state
  const DRAWIO_EMBED_ORIGIN = "https://embed.diagrams.net";
  let drawioEditorState = null;

  function apiHeaders(extra){
    const headers = Object.assign({}, extra || {});
    if(browserToken) headers["X-Interplan-Session"] = browserToken;
    return headers;
  }

  function isSafeAttachmentUrl(rawUrl){
    return typeof rawUrl === "string" && rawUrl.startsWith("/api/") && !rawUrl.startsWith("//");
  }

  function withTokenQuery(rawUrl){
    if(!browserToken || !rawUrl) return rawUrl;
    try {
      const parsed = new URL(rawUrl, window.location.origin);
      if(!parsed.searchParams.has("t")){
        parsed.searchParams.set("t", browserToken);
      }
      return parsed.pathname + parsed.search + parsed.hash;
    } catch {
      if(/[?&]t=/.test(rawUrl)) return rawUrl;
      return rawUrl + (rawUrl.includes("?") ? "&" : "?") + "t=" + encodeURIComponent(browserToken);
    }
  }

  function postToFrame(msg){
    if(!frame || !frame.contentWindow) return;
    try { frame.contentWindow.postMessage(msg, "*"); } catch {}
  }

  function readyAttachments(state){
    return (state && state.list ? state.list : [])
      .filter(item => item && item.status === "ready" && item.data)
      .map(item => item.data);
  }

  function hasUploadingAttachments(state){
    return (state && state.list ? state.list : []).some(item => item && item.status === "uploading");
  }

  function hasModalContent(){
    return annotationText.value.trim() !== "" || modalAttState.list.length > 0 || drawStrokes.length > 0;
  }

  function hasUnsentContent(){
    return queued.length > 0 || prompt.value.trim() !== "" || composerAttState.list.length > 0;
  }

  function sanitizeStoredAttachment(att){
    if(!att || typeof att !== "object" || Array.isArray(att)) return null;
    if(typeof att.id !== "string" || !att.id.trim()) return null;
    if(!isSafeAttachmentUrl(att.url)) return null;
    const out = {id: att.id, url: att.url};
    if(typeof att.filename === "string") out.filename = att.filename;
    if(typeof att.bytes === "number" && Number.isFinite(att.bytes)) out.bytes = att.bytes;
    if(typeof att.width === "number" && Number.isFinite(att.width)) out.width = att.width;
    if(typeof att.height === "number" && Number.isFinite(att.height)) out.height = att.height;
    if(typeof att.mime_type === "string") out.mime_type = att.mime_type;
    return out;
  }

  function sanitizeStoredTarget(t){
    if(!t || typeof t !== "object" || Array.isArray(t)) return null;
    const out = {};
    for(const field of ["kind", "tag", "selector", "text", "context", "label", "action", "table_column", "table_row", "type", "name", "diagram_id", "cell_id"]){
      if(typeof t[field] === "string" && t[field]) out[field] = t[field];
    }
    if(typeof t.multiple === "boolean") out.multiple = t.multiple;
    return Object.keys(out).length ? out : null;
  }

  function sanitizeStoredQueuedItem(item){
    if(!item || typeof item !== "object" || Array.isArray(item)) return null;
    const tag = typeof item.tag === "string" ? item.tag.trim() : "";
    const body = typeof item.prompt === "string" ? item.prompt.trim() : "";
    if(!tag || !body) return null;
    const out = {tag: tag, prompt: body};
    if(typeof item.text === "string" && item.text) out.text = item.text;
    if(typeof item.selector === "string" && item.selector) out.selector = item.selector;
    const qk = typeof item.queueKey === "string" && item.queueKey.trim()
      ? item.queueKey.trim()
      : (typeof item.queue_key === "string" && item.queue_key.trim() ? item.queue_key.trim() : "");
    if(qk){
      out.queueKey = qk;
      out.queue_key = qk;
    }
    const target = sanitizeStoredTarget(item.target);
    if(target) out.target = target;
    if(item.value !== undefined) out.value = item.value;
    if(Array.isArray(item.attachments)){
      const cleanAtts = item.attachments.map(sanitizeStoredAttachment).filter(Boolean).slice(0, MAX_ATTACHMENTS_PER_PROMPT);
      if(cleanAtts.length) out.attachments = cleanAtts;
    }
    return out;
  }

  function saveDraftState(){
    try {
      const payload = {
        queued: queued,
        composer: prompt.value,
        composerAttachments: readyAttachments(composerAttState),
        modalDraft: annotationText.value,
        modalAttachments: readyAttachments(modalAttState),
        pendingTarget: pendingTarget,
        modalOpen: modal.classList.contains("open")
      };
      sessionStorage.setItem(DRAFT_STORAGE_KEY, JSON.stringify(payload));
    } catch (err) {
      if(err && (err.name === "QuotaExceededError" || err.code === 22 || err.code === 1014)){
        if(statusEl) statusEl.textContent = "Draft could not be saved locally (storage full).";
      }
    }
  }

  function clearDraftState(){
    try { sessionStorage.removeItem(DRAFT_STORAGE_KEY); } catch {}
  }

  function restoreDraftState(){
    try {
      const raw = sessionStorage.getItem(DRAFT_STORAGE_KEY);
      if(!raw) return;
      const saved = JSON.parse(raw);
      if(!saved || typeof saved !== "object" || Array.isArray(saved)) return;
      if(Array.isArray(saved.queued)){
        queued = saved.queued.map(sanitizeStoredQueuedItem).filter(Boolean);
      }
      if(typeof saved.composer === "string") prompt.value = saved.composer;
      if(Array.isArray(saved.composerAttachments)){
        composerAttState.list = saved.composerAttachments
          .map(sanitizeStoredAttachment)
          .filter(Boolean)
          .slice(0, MAX_ATTACHMENTS_PER_PROMPT)
          .map(att => ({status: "ready", data: att, previewUrl: withTokenQuery(att.url)}));
      }
      if(!initialSessionEnded && saved.modalOpen === true){
        const cleanTarget = sanitizeStoredTarget(saved.pendingTarget);
        if(cleanTarget){
          const restoredModalAtts = Array.isArray(saved.modalAttachments)
            ? saved.modalAttachments
                .map(sanitizeStoredAttachment)
                .filter(Boolean)
                .slice(0, MAX_ATTACHMENTS_PER_PROMPT)
                .map(att => ({status: "ready", data: att, previewUrl: withTokenQuery(att.url)}))
            : [];
          openAnnotation(cleanTarget, typeof saved.modalDraft === "string" ? saved.modalDraft : "", restoredModalAtts);
        }
      }
    } catch {}
  }

  function formatBytes(n){
    const v = Number(n || 0);
    if(v >= 1048576) return (v / 1048576).toFixed(1) + " MB";
    if(v >= 1024) return Math.round(v / 1024) + " KB";
    return v + " B";
  }

  function clearAttachmentList(state, onlyEntries){
    if(!state) return;
    if(Array.isArray(onlyEntries)){
      const removeSet = new Set(onlyEntries);
      for(const entry of onlyEntries){
        if(entry && entry.controller){ try { entry.controller.abort(); } catch {} entry.controller = null; }
        if(entry && entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} entry.objectUrl = ""; }
      }
      state.list = state.list.filter(entry => !removeSet.has(entry));
    } else {
      state.generation++;
      for(const entry of state.list){
        if(entry && entry.controller){ try { entry.controller.abort(); } catch {} entry.controller = null; }
        if(entry && entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} entry.objectUrl = ""; }
      }
      state.list = [];
    }
    renderAttachmentStrip(state);
  }

  function renderAttachmentStrip(state){
    const container = state.container;
    const list = state.list;
    container.innerHTML = "";
    list.forEach((entry, idx) => {
      const chip = document.createElement("div");
      chip.className = "att-chip" + (entry.status === "error" ? " att-error" : "");
      let src = "";
      if(entry.data && isSafeAttachmentUrl(entry.data.url)){
        src = withTokenQuery(entry.data.url);
      } else if(entry.previewUrl && (entry.previewUrl.startsWith("blob:") || isSafeAttachmentUrl(entry.previewUrl))){
        src = entry.previewUrl;
      }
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
        retryBtn.onclick = () => uploadAttachmentEntry(entry, state);
        chip.appendChild(retryBtn);
      }

      const rmBtn = document.createElement("button");
      rmBtn.type = "button";
      rmBtn.className = "att-btn";
      rmBtn.textContent = "×";
      rmBtn.title = "Remove image";
      rmBtn.setAttribute("aria-label", "Remove image " + ((entry.data && entry.data.filename) || entry.filename || ""));
      rmBtn.onclick = () => {
        if(entry.controller){ try { entry.controller.abort(); } catch {} entry.controller = null; }
        if(entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} entry.objectUrl = ""; }
        const curIdx = list.indexOf(entry);
        if(curIdx >= 0) list.splice(curIdx, 1);
        renderAttachmentStrip(state);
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
      if(!att || !isSafeAttachmentUrl(att.url)) continue;
      const safeHref = withTokenQuery(att.url);
      const link = document.createElement("a");
      link.href = safeHref;
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      link.title = (att.filename || "image") + (att.width && att.height ? (" (" + att.width + "×" + att.height + ")") : "");
      const img = document.createElement("img");
      img.src = safeHref;
      img.alt = att.filename || "Attached image";
      link.appendChild(img);
      wrap.appendChild(link);
    }
    return wrap.childNodes.length ? wrap : null;
  }

  async function uploadAttachmentEntry(entry, state){
    const gen = state.generation;
    const controller = typeof AbortController === "function" ? new AbortController() : null;
    entry.controller = controller;
    entry.status = "uploading";
    entry.error = "";
    renderAttachmentStrip(state);
    try {
      const form = new FormData();
      form.append("file", entry.file, entry.filename || "pasted-image.png");
      const res = await fetch("/api/" + key + "/attachments", {
        method: "POST",
        headers: apiHeaders(),
        body: form,
        signal: controller ? controller.signal : undefined
      });
      if(state.generation !== gen || !state.list.includes(entry)) return;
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
        entry.controller = null;
        renderAttachmentStrip(state);
        return;
      }
      const att = await res.json();
      if(state.generation !== gen || !state.list.includes(entry)) return;
      if(!att || !isSafeAttachmentUrl(att.url)){
        entry.status = "error";
        entry.error = "Invalid attachment URL";
        entry.controller = null;
        renderAttachmentStrip(state);
        return;
      }
      entry.status = "ready";
      entry.data = att;
      entry.file = null;
      entry.controller = null;
      if(entry.objectUrl){ try { URL.revokeObjectURL(entry.objectUrl); } catch {} entry.objectUrl = ""; }
      renderAttachmentStrip(state);
      saveDraftState();
    } catch (err) {
      if(err && err.name === "AbortError") return;
      if(state.generation !== gen || !state.list.includes(entry)) return;
      entry.status = "error";
      entry.error = "Network error";
      entry.controller = null;
      renderAttachmentStrip(state);
    }
  }

  function attachFilesToList(files, state, feedbackEl){
    if(sessionEnded) return;
    const allFiles = Array.from(files || []).filter(Boolean);
    if(!allFiles.length) return;
    for(const file of allFiles){
      const mime = String(file.type || "").toLowerCase();
      if(!ALLOWED_IMAGE_MIME.has(mime)){
        if(feedbackEl) feedbackEl.textContent = "Unsupported image type. Allowed: PNG, JPEG, WebP, or GIF.";
        continue;
      }
      if(typeof file.size === "number" && file.size > MAX_ATTACHMENT_BYTES){
        if(feedbackEl) feedbackEl.textContent = "Image exceeds 10 MB limit (" + formatBytes(file.size) + ").";
        continue;
      }
      if(state.list.length >= MAX_ATTACHMENTS_PER_PROMPT){
        if(feedbackEl) feedbackEl.textContent = "Up to " + MAX_ATTACHMENTS_PER_PROMPT + " images per note.";
        break;
      }
      const ext = mime.split("/")[1] || "png";
      const fname = file.name && file.name.trim() ? file.name.trim() : ("screenshot-" + Date.now() + "." + ext.replace("jpeg", "jpg"));
      let objUrl = "";
      try { objUrl = URL.createObjectURL(file); } catch {}
      const entry = {status: "uploading", file: file, filename: fname, previewUrl: objUrl, objectUrl: objUrl, data: null, error: "", controller: null};
      state.list.push(entry);
      uploadAttachmentEntry(entry, state);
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

  function bindImageDropAndPaste(targetEl, dropZoneEl, state, feedbackEl){
    targetEl.addEventListener("paste", event => {
      const imgs = extractClipboardImages(event);
      if(!imgs.length) return;
      const plain = event.clipboardData ? String(event.clipboardData.getData("text/plain") || "") : "";
      if(!plain.trim()) event.preventDefault();
      attachFilesToList(imgs, state, feedbackEl);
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
      const files = event.dataTransfer && event.dataTransfer.files ? Array.from(event.dataTransfer.files) : [];
      if(files.length){
        event.preventDefault();
        attachFilesToList(files, state, feedbackEl);
      }
    });
  }

  function isMobileViewport(){
    return typeof window.matchMedia === "function" && window.matchMedia(MOBILE_BREAKPOINT_QUERY).matches;
  }

  function isConversationHidden(){
    return isMobileViewport() ? !mobileSheetOpen : sidebarCollapsed;
  }

  function updateMobileDock(){
    if(!mobileDock) return;
    const totalBadge = queued.length + unreadWhileCollapsed;
    if(mobileDockBadge){
      if(totalBadge > 0){
        mobileDockBadge.textContent = String(totalBadge);
        mobileDockBadge.hidden = false;
      } else {
        mobileDockBadge.hidden = true;
      }
    }
    if(mobileDockSummary){
      const parts = [];
      if(queued.length > 0){
        parts.push(queued.length + " queued");
      }
      if(unreadWhileCollapsed > 0){
        parts.push(unreadWhileCollapsed === 1 ? "New reply" : (unreadWhileCollapsed + " new replies"));
      }
      if(parts.length === 0){
        if(chatEntries.length > 0){
          parts.push(chatEntries.length === 1 ? "1 message" : (chatEntries.length + " messages"));
        } else {
          parts.push("No messages yet");
        }
      }
      if(currentPresenceLabel && currentPresenceLabel !== "No agent listening"){
        parts.push(currentPresenceLabel);
      }
      mobileDockSummary.textContent = parts.join(" · ");
    }
  }

  function setMobileSheetOpen(open, skipSave){
    mobileSheetOpen = !!open;
    document.body.classList.toggle("mobile-sheet-open", mobileSheetOpen);
    if(mobileDock) mobileDock.setAttribute("aria-expanded", mobileSheetOpen ? "true" : "false");
    if(sheetBackdrop) sheetBackdrop.setAttribute("aria-hidden", mobileSheetOpen ? "false" : "true");
    if(mobileSheetOpen){
      unreadWhileCollapsed = 0;
      closeMobileMenu();
      setTimeout(() => {
        if(conversationScroll) conversationScroll.scrollTop = conversationScroll.scrollHeight;
      }, 40);
    }
    if(!skipSave){
      try { sessionStorage.setItem(MOBILE_SHEET_STORAGE_KEY, mobileSheetOpen ? "1" : "0"); } catch {}
    }
    updateSidebarBadge();
    updateMobileDock();
  }

  function restoreMobileSheetState(){
    try {
      const saved = sessionStorage.getItem(MOBILE_SHEET_STORAGE_KEY);
      setMobileSheetOpen(saved === "1", true);
    } catch {
      setMobileSheetOpen(false, true);
    }
  }

  function closeMobileMenu(){
    if(!mobileMenuPopover) return;
    mobileMenuPopover.hidden = true;
    if(mobileMenuBtn) mobileMenuBtn.setAttribute("aria-expanded", "false");
  }

  function updateSidebarBadge(){
    const total = queued.length + unreadWhileCollapsed;
    if(sidebarCollapsed && total > 0){
      sidebarBadge.textContent = String(total);
      sidebarBadge.hidden = false;
    } else {
      sidebarBadge.hidden = true;
    }
    updateMobileDock();
  }

  function updateSendButtonLabel(){
    if(sending){
      sendBtn.textContent = "Sending...";
      endBtn.textContent = "Sending...";
      sendBtn.disabled = true;
      endBtn.disabled = true;
      return;
    }
    sendBtn.textContent = queued.length > 0 ? ("Send (" + queued.length + ")") : "Send";
    endBtn.textContent = "Send & End";
    if(!sessionEnded){
      sendBtn.disabled = false;
      endBtn.disabled = false;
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
      applySidebarState(saved === "1");
    } catch {
      applySidebarState(false);
    }
  }

  function updatePresence(presence){
    const state = String(presence || "idle").toLowerCase();
    presenceBadge.classList.remove("presence-listening", "presence-working", "presence-idle", "presence-disconnected");
    if(state === "listening"){
      presenceBadge.classList.add("presence-listening");
      currentPresenceLabel = "Agent listening";
    } else if(state === "working"){
      presenceBadge.classList.add("presence-working");
      currentPresenceLabel = "Agent working";
    } else if(state === "reconnecting"){
      presenceBadge.classList.add("presence-disconnected");
      currentPresenceLabel = "Reconnecting...";
    } else if(state === "disconnected"){
      presenceBadge.classList.add("presence-disconnected");
      currentPresenceLabel = "Disconnected";
    } else {
      presenceBadge.classList.add("presence-idle");
      currentPresenceLabel = "No agent listening";
    }
    presenceText.textContent = currentPresenceLabel;
    presenceBadge.title = currentPresenceLabel;
    if(mobileMenuStatus) mobileMenuStatus.textContent = currentPresenceLabel;
    updateMobileDock();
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
    let text = escapedLine.replace(/`([^`]+)`/g, function(_, code){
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
      if(/^\s*```/.test(line)){
        const codeLines = [];
        i++;
        while(i < lines.length && !/^\s*```\s*$/.test(lines[i])){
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
        !/^\s*```/.test(lines[i]) &&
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

  function anchorLabelForItem(tag, target){
    const t = target && typeof target === "object" ? target : {};
    const kind = String(t.kind || tag || "").toLowerCase();
    if(t.table_row || t.table_column){
      const parts = ["Table"];
      if(t.table_row) parts.push("Row " + displaySnippet(t.table_row));
      if(t.table_column) parts.push("Col " + displaySnippet(t.table_column));
      return parts.join(" · ");
    }
    if(kind === "drawio-cell"){
      const dLabel = t.label ? ("draw.io · " + t.label) : (t.cell_id ? ("draw.io · Cell " + t.cell_id) : "draw.io node");
      return dLabel;
    }
    if(kind === "drawio-edit"){
      return t.diagram_id ? ("draw.io edit · " + t.diagram_id) : "draw.io edit";
    }
    if(kind === "text") return "Selected text";
    if(kind === "action") return t.label ? ("Action · " + t.label) : "Action";
    if(kind === "choice") return t.label ? ("Choice · " + t.label) : "Choice";
    if(kind === "input") return t.label ? ("Input · " + t.label) : "Form input";
    if(kind === "message") return "Comment";
    if(t.tag) return capitalizeLabel(friendlyTargetLabel(t.tag));
    if(tag && tag !== "message") return capitalizeLabel(tag);
    return "Comment";
  }

  function chatEntryKey(entry, idx){
    if(entry && typeof entry.id === "string" && entry.id) return entry.id;
    return (entry.role || "u") + ":" + (entry.created_at || "") + ":" + idx;
  }

  function buildReceiptStages(entry){
    return [
      {key: "seen", label: "👀 Seen", at: entry.seen_at, pendingTip: "Waiting for agent to see", reachedPrefix: "Seen at "},
      {key: "working", label: "🛠️ Working", at: entry.working_at, pendingTip: "Agent has not edited artifact yet", reachedPrefix: "Working since "},
      {key: "done", label: "✅ Done", at: entry.done_at, pendingTip: "Waiting for agent reply", reachedPrefix: "Done at "}
    ];
  }

  function patchBubbleReceipts(bubble, entry){
    const receipts = bubble.querySelector(".receipts");
    if(!receipts) return;
    const badges = receipts.querySelectorAll(".receipt-stage");
    const stages = buildReceiptStages(entry);
    stages.forEach((st, idx) => {
      const badge = badges[idx];
      if(!badge) return;
      const reached = !!st.at;
      if(badge.classList.contains("reached") !== reached){
        badge.classList.toggle("reached", reached);
      }
      const nextTitle = st.at ? (st.reachedPrefix + (formatTime(st.at) || st.at)) : st.pendingTip;
      if(badge.title !== nextTitle) badge.title = nextTitle;
    });
  }

  function createChatBubble(entry, idKey){
    const isAgent = entry.role === "agent";
    const bubble = document.createElement("div");
    bubble.className = "bubble " + (isAgent ? "bubble-agent" : "bubble-user");
    bubble.dataset.bubbleId = idKey;

    const head = document.createElement("div");
    head.className = "bubble-head";
    const selector = !isAgent ? (entry.selector || (entry.target && entry.target.selector) || "") : "";
    const labelText = isAgent ? "Agent" : anchorLabelForItem(entry.tag, entry.target);
    if(selector){
      const anchorBtn = document.createElement("button");
      anchorBtn.type = "button";
      anchorBtn.className = "bubble-anchor locate-btn";
      anchorBtn.textContent = labelText;
      anchorBtn.title = "Locate element in artifact";
      anchorBtn.onclick = () => scrollArtifactToSelector(selector);
      head.appendChild(anchorBtn);
    } else {
      const anchor = document.createElement("span");
      anchor.className = "bubble-anchor";
      anchor.textContent = labelText;
      head.appendChild(anchor);
    }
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
      for(const st of buildReceiptStages(entry)){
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

    return bubble;
  }

  function syncEmptyState(){
    const existingEmpty = chatFeed.querySelector(".chat-empty");
    const shouldShowEmpty = chatEntries.length === 0 && queued.length === 0;
    if(shouldShowEmpty){
      if(!existingEmpty){
        const empty = document.createElement("div");
        empty.className = "chat-empty";
        empty.textContent = "Click any element or highlight text in the artifact to queue an annotation, or send a message below.";
        chatFeed.appendChild(empty);
      }
    } else if(existingEmpty){
      existingEmpty.remove();
    }
  }

  function renderChat(fromServer){
    const wasNearBottom = conversationScroll.scrollHeight - conversationScroll.scrollTop - conversationScroll.clientHeight < 64;

    const agentCount = chatEntries.filter(e => e && e.role === "agent").length;
    if(fromServer){
      if(!hydratedChat){
        seenAgentCount = agentCount;
        hydratedChat = true;
      } else if(isConversationHidden() && agentCount > seenAgentCount){
        unreadWhileCollapsed += (agentCount - seenAgentCount);
        updateSidebarBadge();
        seenAgentCount = agentCount;
      } else {
        seenAgentCount = agentCount;
      }
      updateMobileDock();
    }

    syncEmptyState();

    const existingNodes = Array.from(chatFeed.querySelectorAll(".bubble[data-bubble-id]"));
    const nextKeys = chatEntries.map((entry, idx) => chatEntryKey(entry, idx));
    let canPatch = existingNodes.length <= nextKeys.length;
    if(canPatch){
      for(let i = 0; i < existingNodes.length; i++){
        if(existingNodes[i].dataset.bubbleId !== nextKeys[i]){
          canPatch = false;
          break;
        }
      }
    }

    let appended = false;
    if(canPatch){
      for(let i = 0; i < existingNodes.length; i++){
        if(chatEntries[i].role !== "agent"){
          patchBubbleReceipts(existingNodes[i], chatEntries[i]);
        }
      }
      for(let i = existingNodes.length; i < chatEntries.length; i++){
        chatFeed.appendChild(createChatBubble(chatEntries[i], nextKeys[i]));
        appended = true;
      }
    } else {
      for(const node of existingNodes) node.remove();
      for(let i = 0; i < chatEntries.length; i++){
        chatFeed.appendChild(createChatBubble(chatEntries[i], nextKeys[i]));
      }
      appended = chatEntries.length > 0;
    }

    if(wasNearBottom && appended){
      conversationScroll.scrollTop = conversationScroll.scrollHeight;
    }
  }

  function reloadArtifactFrame(opts){
    if(sessionEnded) return;
    const force = !!(opts && opts.force);
    const now = Date.now();
    if(!force && now - lastReloadAt < 200) return;
    lastReloadAt = now;
    pendingScrollRestore = true;
    const sep = baseArtifactSrc.includes("?") ? "&" : "?";
    frame.src = baseArtifactSrc + sep + "v=" + now;
  }

  function applyServerState(state){
    if(!state || typeof state !== "object") return;
    if(typeof state.artifact_version === "number" && Number.isFinite(state.artifact_version)){
      if(lastArtifactVersion !== null && state.artifact_version > lastArtifactVersion){
        reloadArtifactFrame();
      }
      lastArtifactVersion = state.artifact_version;
    }
    if(Array.isArray(state.chat)){
      chatEntries = state.chat;
      renderChat(true);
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
      const res = await fetch("/api/" + key + "/chat", {headers: apiHeaders()});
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

  function connectSSE(){
    if(sessionEnded || sse) return;
    const sseUrl = "/sse/" + key + (browserToken ? ("?t=" + encodeURIComponent(browserToken)) : "");
    sse = new EventSource(sseUrl);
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
      reloadArtifactFrame();
    });
    sse.onerror = () => {
      sseConnected = false;
      if(!sessionEnded){
        const isClosed = typeof EventSource !== "undefined" && sse && sse.readyState === EventSource.CLOSED;
        updatePresence(isClosed ? "disconnected" : "reconnecting");
        startChatPoll();
      }
    };
  }

  function restorePendingScroll(){
    if(!pendingScrollRestore) return;
    if(savedScroll.x > 0 || savedScroll.y > 0){
      postToFrame({type: "interplan:restoreScroll", scrollX: savedScroll.x, scrollY: savedScroll.y});
    }
  }

  frame.addEventListener("load", () => {
    postToFrame({
      type: "interplan:requestInit",
      annotate: annotate,
      userToggled: userToggledAnnotate,
      modalOpen: modal.classList.contains("open")
    });
    if(pendingScrollRestore){
      setTimeout(() => {
        restorePendingScroll();
        pendingScrollRestore = false;
      }, 50);
    }
  });

  function applyAnnotateUI(){
    annotateBtn.classList.toggle("active", annotate);
    annotateBtn.setAttribute("aria-pressed", annotate ? "true" : "false");
    document.body.classList.toggle("annotating", annotate);
    annotateBtn.textContent = annotate ? "Annotating" : "Annotate";
    postToFrame({type: "interplan:setAnnotate", annotate: annotate});
  }

  function setAnnotate(next, fromUser){
    if(sessionEnded) return;
    if(fromUser) userToggledAnnotate = true;
    annotate = !!next;
    applyAnnotateUI();
    statusEl.textContent = annotate ? "Annotation mode: click an element or select text." : "Explore mode: interact with the artifact normally.";
  }

  function resetEndConfirm(){
    endConfirmPending = false;
    if(endConfirmTimer){
      clearTimeout(endConfirmTimer);
      endConfirmTimer = null;
    }
    endOnlyBtn.textContent = "End Session";
    endOnlyBtn.classList.remove("danger-confirm");
    if(mobileEndBtn){
      mobileEndBtn.textContent = "End Session";
      mobileEndBtn.classList.remove("danger-confirm");
    }
  }

  function markSessionEnded(message){
    sessionEnded = true;
    annotate = false;
    sending = false;
    resetEndConfirm();
    closeMobileMenu();
    setMobileSheetOpen(false, true);
    stopChatPoll();
    clearDraftState();
    clearAttachmentList(composerAttState);
    clearAttachmentList(modalAttState);
    document.body.classList.add("session-ended");
    document.body.classList.remove("annotating");
    annotateBtn.classList.remove("active");
    annotateBtn.setAttribute("aria-pressed", "false");
    annotateBtn.textContent = "Annotate";
    postToFrame({type: "interplan:setAnnotate", annotate: false});
    for(const id of ["annotate", "reload", "send", "end", "endOnly", "queueAnnotation", "revisionsBtn", "revealRevision", "composerAttachBtn", "modalAttachBtn", "modalDrawToggleBtn", "mobileMenuBtn", "mobileReloadBtn", "mobileEndBtn", "mobileDock"]){
      const el = document.getElementById(id);
      if(el) el.disabled = true;
    }
    closeDrawioEditor();
    prompt.disabled = true;
    annotationText.disabled = true;
    modal.classList.remove("open");
    modal.setAttribute("aria-hidden", "true");
    revisionsPopover.hidden = true;
    statusEl.textContent = message || "Session ended.";
    if(sse){
      sse.close();
      sse = null;
    }
  }

  function scrollArtifactToSelector(selector){
    if(!selector) return;
    if(isMobileViewport() && mobileSheetOpen){
      setMobileSheetOpen(false);
    }
    postToFrame({type: "interplan:flashSelector", selector: selector});
  }

  function commitOpenChipEdit(){
    if(editingQueuedIndex < 0 || !editingDraft || !queued[editingQueuedIndex]) return;
    const nextVal = String(editingDraft.text || "").trim();
    const nextAtts = Array.isArray(editingDraft.attachments) ? editingDraft.attachments : [];
    if(nextVal || nextAtts.length > 0){
      queued[editingQueuedIndex].prompt = nextVal || "[image attachment]";
      queued[editingQueuedIndex].attachments = nextAtts;
    }
    editingQueuedIndex = -1;
    editingDraft = null;
    saveDraftState();
    renderChips();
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
        if(existingIdx === editingQueuedIndex) return;
        queued[existingIdx] = copy;
      } else {
        queued.push(copy);
      }
    } else {
      queued.push(copy);
    }
    saveDraftState();
    renderChips();
    syncEmptyState();
    updateSidebarBadge();
    updateSendButtonLabel();
  }

  function renderChips(){
    // Preserve active inline editor focus & caret if user is currently editing a chip
    let activeEditorSel = null;
    if(editingQueuedIndex >= 0 && document.activeElement && document.activeElement.classList.contains("chip-edit-input")){
      activeEditorSel = {
        start: document.activeElement.selectionStart,
        end: document.activeElement.selectionEnd
      };
    }

    chips.innerHTML = "";
    queued.forEach((item, index) => {
      const chip = document.createElement("div");
      chip.className = "chip";
      const target = item.target || {};
      const snippet = displaySnippet(target.kind === "text" ? item.text : (item.text || target.text));

      const head = document.createElement("div");
      head.className = "chip-head";
      const labelText = anchorLabelForItem(item.tag, target);
      if(item.selector){
        const locateBtn = document.createElement("button");
        locateBtn.type = "button";
        locateBtn.className = "locate-btn";
        locateBtn.textContent = labelText;
        locateBtn.title = "Locate element in artifact";
        locateBtn.onclick = () => scrollArtifactToSelector(item.selector);
        head.appendChild(locateBtn);
      } else {
        const label = document.createElement("strong");
        label.textContent = labelText;
        head.appendChild(label);
      }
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
        if(!editingDraft || editingDraft.index !== index){
          const initAtts = Array.isArray(item.attachments) ? item.attachments.slice() : [];
          const initText = (item.prompt === "[image attachment]" && initAtts.length > 0) ? "" : (item.prompt || "");
          editingDraft = {index: index, text: initText, attachments: initAtts};
        }

        const editor = document.createElement("textarea");
        editor.className = "chip-edit-input";
        editor.setAttribute("aria-label", "Edit queued note");
        editor.value = editingDraft.text;
        editor.addEventListener("input", () => {
          if(editingDraft) editingDraft.text = editor.value;
        });
        chip.appendChild(editor);

        if(editingDraft.attachments.length > 0){
          const editAttStrip = document.createElement("div");
          editAttStrip.className = "att-strip";
          editingDraft.attachments.forEach((att, attIdx) => {
            if(!att || !isSafeAttachmentUrl(att.url)) return;
            const attChip = document.createElement("div");
            attChip.className = "att-chip";
            const img = document.createElement("img");
            img.className = "att-thumb";
            img.src = withTokenQuery(att.url);
            img.alt = att.filename || "Attached image";
            attChip.appendChild(img);
            const meta = document.createElement("div");
            meta.className = "att-meta";
            const nm = document.createElement("span");
            nm.className = "att-name";
            nm.textContent = att.filename || "image";
            meta.appendChild(nm);
            attChip.appendChild(meta);
            const rmAttBtn = document.createElement("button");
            rmAttBtn.type = "button";
            rmAttBtn.className = "att-btn";
            rmAttBtn.textContent = "×";
            rmAttBtn.title = "Remove image";
            rmAttBtn.setAttribute("aria-label", "Remove attached image");
            rmAttBtn.onclick = () => {
              editingDraft.attachments.splice(attIdx, 1);
              renderChips();
            };
            attChip.appendChild(rmAttBtn);
            editAttStrip.appendChild(attChip);
          });
          chip.appendChild(editAttStrip);
        }

        const actions = document.createElement("div");
        actions.className = "chip-actions";
        const saveBtn = document.createElement("button");
        saveBtn.type = "button";
        saveBtn.className = "primary";
        saveBtn.textContent = "Save";
        const commitEdit = () => {
          const nextVal = editor.value.trim();
          const nextAtts = editingDraft ? editingDraft.attachments : [];
          if(!nextVal && nextAtts.length === 0) return;
          queued[index].prompt = nextVal || "[image attachment]";
          queued[index].attachments = nextAtts;
          editingQueuedIndex = -1;
          editingDraft = null;
          saveDraftState();
          renderChips();
        };
        saveBtn.onclick = commitEdit;
        const cancelBtn = document.createElement("button");
        cancelBtn.type = "button";
        cancelBtn.textContent = "Cancel";
        cancelBtn.onclick = () => {
          editingQueuedIndex = -1;
          editingDraft = null;
          renderChips();
        };
        editor.addEventListener("keydown", ev => {
          if(ev.key === "Enter" && !ev.shiftKey && !ev.isComposing && ev.keyCode !== 229){
            ev.preventDefault();
            commitEdit();
          } else if(ev.key === "Escape"){
            ev.preventDefault();
            editingQueuedIndex = -1;
            editingDraft = null;
            renderChips();
          }
        });
        actions.appendChild(saveBtn);
        actions.appendChild(cancelBtn);
        chip.appendChild(actions);
        if(activeEditorSel || focusChipEditorOnRender){
          focusChipEditorOnRender = false;
          setTimeout(() => {
            editor.focus();
            if(activeEditorSel){
              editor.setSelectionRange(activeEditorSel.start, activeEditorSel.end);
            } else {
              editor.setSelectionRange(editor.value.length, editor.value.length);
            }
          }, 0);
        }
      } else {
        const body = document.createElement("p");
        body.textContent = item.prompt || "";
        chip.appendChild(body);

        const chipGallery = renderAttachmentGallery(item.attachments);
        if(chipGallery) chip.appendChild(chipGallery);

        const actions = document.createElement("div");
        actions.className = "chip-actions";
        const editBtn = document.createElement("button");
        editBtn.type = "button";
        editBtn.textContent = "Edit";
        editBtn.onclick = () => {
          if(item.selector) scrollArtifactToSelector(item.selector);
          editingQueuedIndex = index;
          editingDraft = null;
          focusChipEditorOnRender = true;
          renderChips();
        };
        const removeBtn = document.createElement("button");
        removeBtn.type = "button";
        removeBtn.textContent = "Remove";
        removeBtn.onclick = () => {
          queued.splice(index, 1);
          if(editingQueuedIndex === index){
            editingQueuedIndex = -1;
            editingDraft = null;
          } else if(editingQueuedIndex > index){
            editingQueuedIndex--;
            if(editingDraft) editingDraft.index = editingQueuedIndex;
          }
          saveDraftState();
          renderChips();
          syncEmptyState();
          updateSidebarBadge();
          updateSendButtonLabel();
        };
        actions.appendChild(editBtn);
        actions.appendChild(removeBtn);
        chip.appendChild(actions);
      }
      chips.appendChild(chip);
    });
    syncEmptyState();
    updateSidebarBadge();
    updateSendButtonLabel();
  }

  // ---- Annotation Drawing Canvas ----

  function updateDrawButtons(){
    const hasStrokes = drawStrokes.length > 0;
    if(modalDrawUndoBtn) modalDrawUndoBtn.disabled = !hasStrokes || drawExporting;
    if(modalDrawClearBtn) modalDrawClearBtn.disabled = !hasStrokes || drawExporting;
    if(modalDrawAttachBtn) modalDrawAttachBtn.disabled = !hasStrokes || drawExporting;
  }

  function resizeDrawCanvas(){
    if(!modalDrawCanvas || !modalDrawPad || modalDrawPad.hidden) return;
    const rect = modalDrawCanvas.getBoundingClientRect();
    const cssW = Math.max(240, Math.round(rect.width || 560));
    const cssH = Math.max(150, Math.round(rect.height || DRAW_CANVAS_H));
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    if(modalDrawCanvas.width !== Math.round(cssW * dpr) || modalDrawCanvas.height !== Math.round(cssH * dpr)){
      modalDrawCanvas.width = Math.round(cssW * dpr);
      modalDrawCanvas.height = Math.round(cssH * dpr);
    }
    redrawCanvas();
  }

  function drawArrowHead(ctx, x1, y1, x2, y2, size){
    const angle = Math.atan2(y2 - y1, x2 - x1);
    const headLen = Math.max(10, size * 3.5);
    ctx.beginPath();
    ctx.moveTo(x2, y2);
    ctx.lineTo(x2 - headLen * Math.cos(angle - Math.PI / 6), y2 - headLen * Math.sin(angle - Math.PI / 6));
    ctx.moveTo(x2, y2);
    ctx.lineTo(x2 - headLen * Math.cos(angle + Math.PI / 6), y2 - headLen * Math.sin(angle + Math.PI / 6));
    ctx.stroke();
  }

  function renderStrokeOnContext(ctx, stroke, w, h){
    if(!stroke || !Array.isArray(stroke.points) || !stroke.points.length) return;
    ctx.save();
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.strokeStyle = stroke.tool === "eraser" ? "#ffffff" : (stroke.color || "#dc2626");
    ctx.lineWidth = stroke.tool === "eraser" ? Math.max(14, (stroke.size || 4) * 3.5) : (stroke.size || 4);

    if(stroke.tool === "arrow" && stroke.points.length >= 2){
      const p0 = stroke.points[0];
      const p1 = stroke.points[stroke.points.length - 1];
      const x1 = p0.x * w, y1 = p0.y * h, x2 = p1.x * w, y2 = p1.y * h;
      ctx.beginPath();
      ctx.moveTo(x1, y1);
      ctx.lineTo(x2, y2);
      ctx.stroke();
      if(Math.hypot(x2 - x1, y2 - y1) > 4){
        drawArrowHead(ctx, x1, y1, x2, y2, stroke.size || 4);
      }
    } else if(stroke.tool === "rect" && stroke.points.length >= 2){
      const p0 = stroke.points[0];
      const p1 = stroke.points[stroke.points.length - 1];
      ctx.strokeRect(p0.x * w, p0.y * h, (p1.x - p0.x) * w, (p1.y - p0.y) * h);
    } else {
      ctx.beginPath();
      const first = stroke.points[0];
      ctx.moveTo(first.x * w, first.y * h);
      if(stroke.points.length === 1){
        ctx.lineTo(first.x * w + 0.5, first.y * h + 0.5);
      } else {
        for(let i = 1; i < stroke.points.length - 1; i++){
          const cur = stroke.points[i];
          const nxt = stroke.points[i + 1];
          const mx = ((cur.x + nxt.x) / 2) * w;
          const my = ((cur.y + nxt.y) / 2) * h;
          ctx.quadraticCurveTo(cur.x * w, cur.y * h, mx, my);
        }
        const last = stroke.points[stroke.points.length - 1];
        ctx.lineTo(last.x * w, last.y * h);
      }
      ctx.stroke();
    }
    ctx.restore();
  }

  function redrawCanvas(withSolidBg){
    if(!modalDrawCanvas) return;
    const ctx = modalDrawCanvas.getContext("2d");
    if(!ctx) return;
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = modalDrawCanvas.width / dpr;
    const h = modalDrawCanvas.height / dpr;
    ctx.save();
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    if(withSolidBg){
      ctx.fillStyle = "#ffffff";
      ctx.fillRect(0, 0, w, h);
    } else {
      ctx.clearRect(0, 0, w, h);
    }
    for(const st of drawStrokes){
      renderStrokeOnContext(ctx, st, w, h);
    }
    if(activeDrawStroke){
      renderStrokeOnContext(ctx, activeDrawStroke, w, h);
    }
    ctx.restore();
  }

  function closeDrawColorMenu(){
    const menu = document.getElementById("modalDrawColorMenu");
    const trigger = document.getElementById("modalDrawColorBtn");
    if(menu) menu.hidden = true;
    if(trigger) trigger.setAttribute("aria-expanded", "false");
  }

  function resetDrawingPad(hidePad){
    drawStrokes = [];
    activeDrawStroke = null;
    drawExporting = false;
    closeDrawColorMenu();
    redrawCanvas(false);
    updateDrawButtons();
    if(hidePad && modalDrawPad){
      modalDrawPad.hidden = true;
      if(modalDrawToggleBtn){
        modalDrawToggleBtn.setAttribute("aria-expanded", "false");
        modalDrawToggleBtn.classList.remove("active");
      }
    }
  }

  function setDrawPadOpen(open){
    if(!modalDrawPad) return;
    modalDrawPad.hidden = !open;
    if(modalDrawToggleBtn){
      modalDrawToggleBtn.setAttribute("aria-expanded", open ? "true" : "false");
      modalDrawToggleBtn.classList.toggle("active", !!open);
    }
    if(open){
      setTimeout(resizeDrawCanvas, 0);
    }
  }

  function exportDrawingPngFile(){
    return new Promise(resolve => {
      if(!modalDrawCanvas || drawStrokes.length === 0){
        resolve(null);
        return;
      }
      resizeDrawCanvas();
      redrawCanvas(true);
      modalDrawCanvas.toBlob(blob => {
        redrawCanvas(false);
        if(!blob){
          resolve(null);
          return;
        }
        const filename = "sketch-" + Date.now() + ".png";
        let file = blob;
        try {
          file = new File([blob], filename, {type: "image/png"});
        } catch {
          blob.name = filename;
        }
        resolve(file);
      }, "image/png");
    });
  }

  async function uploadDrawingAndAttach(){
    if(drawExporting) return false;
    if(drawStrokes.length === 0) return true;
    if(modalAttState.list.length >= MAX_ATTACHMENTS_PER_PROMPT){
      modalHint.textContent = "Up to " + MAX_ATTACHMENTS_PER_PROMPT + " images per note. Remove an attachment first.";
      return false;
    }
    drawExporting = true;
    updateDrawButtons();
    try {
      const file = await exportDrawingPngFile();
      if(!file){
        modalHint.textContent = "Could not export drawing.";
        return false;
      }
      const fname = file.name || ("sketch-" + Date.now() + ".png");
      let objUrl = "";
      try { objUrl = URL.createObjectURL(file); } catch {}
      const entry = {status: "uploading", file: file, filename: fname, previewUrl: objUrl, objectUrl: objUrl, data: null, error: "", controller: null};
      modalAttState.list.push(entry);
      await uploadAttachmentEntry(entry, modalAttState);
      if(entry.status !== "ready"){
        modalHint.textContent = entry.error || "Drawing upload failed.";
        return false;
      }
      resetDrawingPad(false);
      return true;
    } finally {
      drawExporting = false;
      updateDrawButtons();
    }
  }

  function bindDrawingPad(){
    if(!modalDrawCanvas) return;
    function canvasNormPoint(ev){
      const rect = modalDrawCanvas.getBoundingClientRect();
      const w = Math.max(1, rect.width);
      const h = Math.max(1, rect.height);
      return {
        x: Math.max(0, Math.min(1, (ev.clientX - rect.left) / w)),
        y: Math.max(0, Math.min(1, (ev.clientY - rect.top) / h))
      };
    }

    modalDrawCanvas.addEventListener("pointerdown", ev => {
      if(sessionEnded || drawExporting) return;
      if(ev.button !== 0 && ev.pointerType === "mouse") return;
      closeDrawColorMenu();
      ev.preventDefault();
      try { modalDrawCanvas.setPointerCapture(ev.pointerId); } catch {}
      const pt = canvasNormPoint(ev);
      activeDrawStroke = {tool: drawTool, color: drawColor, size: drawSize, points: [pt]};
      redrawCanvas(false);
    });

    modalDrawCanvas.addEventListener("pointermove", ev => {
      if(!activeDrawStroke) return;
      ev.preventDefault();
      const pt = canvasNormPoint(ev);
      if(activeDrawStroke.tool === "arrow" || activeDrawStroke.tool === "rect"){
        if(activeDrawStroke.points.length === 1) activeDrawStroke.points.push(pt);
        else activeDrawStroke.points[1] = pt;
      } else {
        activeDrawStroke.points.push(pt);
      }
      redrawCanvas(false);
    });

    function finishStroke(ev){
      if(!activeDrawStroke) return;
      if(ev && ev.pointerId !== undefined){
        try { modalDrawCanvas.releasePointerCapture(ev.pointerId); } catch {}
      }
      drawStrokes.push(activeDrawStroke);
      activeDrawStroke = null;
      redrawCanvas(false);
      updateDrawButtons();
    }
    modalDrawCanvas.addEventListener("pointerup", finishStroke);
    modalDrawCanvas.addEventListener("pointercancel", finishStroke);

    document.querySelectorAll("[data-draw-tool]").forEach(btn => {
      btn.addEventListener("click", () => {
        drawTool = btn.getAttribute("data-draw-tool") || "pen";
        document.querySelectorAll("[data-draw-tool]").forEach(b => {
          const active = b === btn;
          b.classList.toggle("active", active);
          b.setAttribute("aria-pressed", active ? "true" : "false");
        });
      });
    });

    const colorBtn = document.getElementById("modalDrawColorBtn");
    const colorDot = document.getElementById("modalDrawColorDot");
    const colorMenu = document.getElementById("modalDrawColorMenu");
    if(colorBtn && colorMenu){
      colorBtn.addEventListener("click", ev => {
        ev.stopPropagation();
        const nextOpen = colorMenu.hidden;
        colorMenu.hidden = !nextOpen;
        colorBtn.setAttribute("aria-expanded", nextOpen ? "true" : "false");
      });
      document.addEventListener("click", ev => {
        if(!colorMenu.hidden && !colorMenu.contains(ev.target) && ev.target !== colorBtn && !colorBtn.contains(ev.target)){
          closeDrawColorMenu();
        }
      });
    }

    document.querySelectorAll("[data-draw-color]").forEach(btn => {
      btn.addEventListener("click", () => {
        drawColor = btn.getAttribute("data-draw-color") || "#dc2626";
        if(colorDot) colorDot.style.setProperty("--swatch", drawColor);
        if(drawTool === "eraser"){
          drawTool = "pen";
          document.querySelectorAll("[data-draw-tool]").forEach(b => {
            const active = b.getAttribute("data-draw-tool") === "pen";
            b.classList.toggle("active", active);
            b.setAttribute("aria-pressed", active ? "true" : "false");
          });
        }
        document.querySelectorAll("[data-draw-color]").forEach(b => {
          const active = b === btn;
          b.classList.toggle("active", active);
          b.setAttribute("aria-pressed", active ? "true" : "false");
        });
        closeDrawColorMenu();
      });
    });

    const sizeBtn = document.getElementById("modalDrawSizeBtn");
    const sizeDot = document.getElementById("modalDrawSizeDot");
    const sizePresets = [
      {size: 2, r: "2", label: "Thin"},
      {size: 4, r: "3.5", label: "Medium"},
      {size: 8, r: "5", label: "Thick"}
    ];
    let sizeIdx = 1;
    if(sizeBtn){
      sizeBtn.addEventListener("click", () => {
        sizeIdx = (sizeIdx + 1) % sizePresets.length;
        const p = sizePresets[sizeIdx];
        drawSize = p.size;
        if(sizeDot) sizeDot.setAttribute("r", p.r);
        sizeBtn.title = "Stroke width: " + p.label + " (click to cycle)";
        sizeBtn.setAttribute("aria-label", "Stroke width: " + p.label);
      });
    }

    if(modalDrawUndoBtn) modalDrawUndoBtn.onclick = () => {
      if(!drawStrokes.length) return;
      drawStrokes.pop();
      redrawCanvas(false);
      updateDrawButtons();
    };
    if(modalDrawClearBtn) modalDrawClearBtn.onclick = () => {
      resetDrawingPad(false);
    };
    if(modalDrawAttachBtn) modalDrawAttachBtn.onclick = () => {
      uploadDrawingAndAttach();
    };
    if(modalDrawToggleBtn) modalDrawToggleBtn.onclick = () => {
      if(sessionEnded) return;
      setDrawPadOpen(modalDrawPad.hidden);
    };
    window.addEventListener("resize", resizeDrawCanvas);
  }

  // ---- Embedded draw.io Editor & Relative Asset Loader ----

  async function fetchRelativeDrawioSrc(diagramId, relSrc){
    const cleaned = String(relSrc || "").trim();
    if(!cleaned || cleaned.startsWith("/") || cleaned.includes("..") || /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(cleaned)){
      postToFrame({type: "interplan:drawioSrcLoaded", diagramId: diagramId, error: "Invalid relative draw.io path."});
      return;
    }
    try {
      const baseUrl = new URL(baseArtifactSrc, window.location.origin);
      const dirPath = baseUrl.pathname.slice(0, baseUrl.pathname.lastIndexOf("/") + 1);
      const targetUrl = new URL(cleaned, window.location.origin + dirPath);
      if(targetUrl.origin !== window.location.origin || !targetUrl.pathname.startsWith(dirPath)){
        postToFrame({type: "interplan:drawioSrcLoaded", diagramId: diagramId, error: "draw.io asset escapes artifact directory."});
        return;
      }
      const res = await fetch(targetUrl.pathname + targetUrl.search, {headers: apiHeaders()});
      if(!res.ok){
        postToFrame({type: "interplan:drawioSrcLoaded", diagramId: diagramId, error: "Could not load " + cleaned + " (" + res.status + ")."});
        return;
      }
      const xml = await res.text();
      postToFrame({type: "interplan:drawioSrcLoaded", diagramId: diagramId, xml: xml});
    } catch {
      postToFrame({type: "interplan:drawioSrcLoaded", diagramId: diagramId, error: "Failed to fetch " + cleaned + "."});
    }
  }

  function openDrawioEditor(req){
    if(sessionEnded || !drawioModal || !drawioFrame) return;
    const diagramId = typeof req.diagramId === "string" && req.diagramId.trim() ? req.diagramId.trim() : "diagram";
    const title = typeof req.title === "string" && req.title.trim() ? req.title.trim() : diagramId;
    const xml = typeof req.xml === "string" ? req.xml : "";
    const selector = typeof req.selector === "string" ? req.selector : "";
    drawioEditorState = {diagramId: diagramId, title: title, xml: xml, pendingXml: "", selector: selector};
    if(drawioModalTitle) drawioModalTitle.textContent = "Edit draw.io: " + title;
    if(drawioModalStatus) drawioModalStatus.textContent = "Loading diagrams.net editor...";
    drawioModal.classList.add("open");
    drawioModal.setAttribute("aria-hidden", "false");
    drawioFrame.src = DRAWIO_EMBED_ORIGIN + "/?embed=1&proto=json&spin=1&ui=min&libraries=1&saveAndExit=1&noExitBtn=0";
  }

  function closeDrawioEditor(){
    drawioEditorState = null;
    if(drawioModal){
      drawioModal.classList.remove("open");
      drawioModal.setAttribute("aria-hidden", "true");
    }
    if(drawioFrame){
      drawioFrame.src = "about:blank";
    }
  }

  async function uploadDataUrlPng(dataUrl, filename){
    if(typeof dataUrl !== "string" || !dataUrl.startsWith("data:image/png;base64,")) return null;
    try {
      const res = await fetch(dataUrl);
      const blob = await res.blob();
      const form = new FormData();
      form.append("file", blob, filename || "drawio-diagram.png");
      const up = await fetch("/api/" + key + "/attachments", {method: "POST", headers: apiHeaders(), body: form});
      if(!up.ok) return null;
      const att = await up.json();
      return sanitizeStoredAttachment(att);
    } catch {
      return null;
    }
  }

  async function finalizeDrawioSave(xml, pngDataUrl){
    if(!drawioEditorState) return;
    const st = drawioEditorState;
    const updatedXml = String(xml || st.pendingXml || st.xml || "").trim();
    if(!updatedXml){
      closeDrawioEditor();
      return;
    }
    let atts = [];
    if(pngDataUrl){
      const uploaded = await uploadDataUrlPng(pngDataUrl, st.diagramId.replace(/[^a-zA-Z0-9_-]/g, "_") + ".png");
      if(uploaded) atts = [uploaded];
    }
    postToFrame({type: "interplan:updateDrawioXml", diagramId: st.diagramId, xml: updatedXml});
    upsertQueuedPrompt({
      tag: "drawio-edit",
      queueKey: "drawio:" + st.diagramId,
      prompt: "Updated embedded draw.io diagram \"" + st.title + "\" (id: " + st.diagramId + "). Apply the updated draw.io XML in value.xml to the HTML artifact.",
      selector: st.selector,
      target: {kind: "drawio-edit", diagram_id: st.diagramId, label: st.title, selector: st.selector},
      value: {diagram_id: st.diagramId, xml: updatedXml},
      attachments: atts
    });
    statusEl.textContent = "Queued draw.io edits for \"" + st.title + "\". Click Send to deliver to the agent.";
    closeDrawioEditor();
  }

  function openAnnotation(target, initialDraft, initialAttachments){
    if(sessionEnded) return;
    lastFocusedBeforeModal = document.activeElement;
    pendingTarget = target;
    resetDrawingPad(true);
    clearAttachmentList(modalAttState);
    if(Array.isArray(initialAttachments) && initialAttachments.length){
      modalAttState.list = initialAttachments.slice(0, MAX_ATTACHMENTS_PER_PROMPT);
      renderAttachmentStrip(modalAttState);
    }
    const label = friendlyTargetLabel(target.tag);
    const snippet = displaySnippet(target.text);
    const tableParts = [];
    if(target.table_row) tableParts.push("Row " + displaySnippet(target.table_row));
    if(target.table_column) tableParts.push("Col " + displaySnippet(target.table_column));
    const tableSuffix = tableParts.length ? " (" + tableParts.join(" · ") + ")" : "";

    if(target.kind === "drawio-cell"){
      modalTitle.textContent = "Comment on draw.io node";
      const dMeta = (target.diagram_id ? ("Diagram: " + target.diagram_id + " · ") : "") + "Cell #" + (target.cell_id || "?") + (snippet ? (": " + snippet) : "");
      modalTarget.textContent = dMeta;
      annotationText.placeholder = "Comment on this diagram node (or click Draw to sketch)";
    } else if(target.kind === "text"){
      modalTitle.textContent = "Comment on selected text";
      modalTarget.textContent = "Text selected: " + snippet + tableSuffix;
      annotationText.placeholder = "Comment on this selected text (paste screenshots or click Draw)";
    } else {
      modalTitle.textContent = "Comment on this " + label;
      modalTarget.textContent = (snippet ? "Selected " + label + ": " + snippet : "Selected " + label) + tableSuffix;
      annotationText.placeholder = "Comment on this " + label + " (paste screenshots or click Draw)";
    }
    annotationText.value = typeof initialDraft === "string" ? initialDraft : "";
    modalHint.textContent = "Enter to queue · Shift+Enter for newline · " + MOD_KEY + "Enter to queue & send · Paste images or Draw · Esc to close when empty";
    modal.classList.add("open");
    modal.setAttribute("aria-hidden", "false");
    postToFrame({type: "interplan:modalState", open: true});
    saveDraftState();
    setTimeout(() => annotationText.focus(), 0);
  }

  function closeAnnotation(){
    modal.classList.remove("open");
    modal.setAttribute("aria-hidden", "true");
    postToFrame({type: "interplan:modalState", open: false});
    pendingTarget = null;
    annotationText.value = "";
    resetDrawingPad(true);
    clearAttachmentList(modalAttState);
    saveDraftState();
    const restoreEl = lastFocusedBeforeModal;
    lastFocusedBeforeModal = null;
    if(restoreEl && typeof restoreEl.focus === "function" && document.contains(restoreEl)){
      try { restoreEl.focus(); } catch {}
    }
  }

  let queueingAnnotation = false;

  async function queueCurrentAnnotation(){
    if(!pendingTarget || queueingAnnotation) return false;
    queueingAnnotation = true;
    const queueBtn = document.getElementById("queueAnnotation");
    if(queueBtn) queueBtn.disabled = true;
    try {
      if(drawStrokes.length > 0){
        const ok = await uploadDrawingAndAttach();
        if(!ok) return false;
      }
      if(hasUploadingAttachments(modalAttState)){
        modalHint.textContent = "Wait for image uploads to finish before queueing.";
        return false;
      }
      const atts = readyAttachments(modalAttState);
      const text = annotationText.value.trim();
      if(!text && !atts.length) return false;
      const promptText = text || "[drawing / image attachment]";
      if(pendingTarget.kind === "drawio-cell"){
        const t = {
          kind: "drawio-cell",
          selector: pendingTarget.selector,
          tag: pendingTarget.tag || "g",
          diagram_id: pendingTarget.diagram_id || "",
          cell_id: pendingTarget.cell_id || "",
          label: pendingTarget.label || pendingTarget.text || "",
          text: pendingTarget.text || ""
        };
        upsertQueuedPrompt({
          tag: "drawio-cell",
          prompt: promptText,
          text: pendingTarget.text || "",
          selector: pendingTarget.selector,
          target: t,
          attachments: atts
        });
      } else if(pendingTarget.kind === "text"){
        const t = {kind: "text", selector: pendingTarget.selector, tag: pendingTarget.tag, text: pendingTarget.text || "", context: pendingTarget.context || ""};
        if(pendingTarget.table_column) t.table_column = pendingTarget.table_column;
        if(pendingTarget.table_row) t.table_row = pendingTarget.table_row;
        upsertQueuedPrompt({
          tag: "text",
          prompt: promptText,
          text: pendingTarget.text || "",
          selector: pendingTarget.selector,
          target: t,
          attachments: atts
        });
      } else {
        const t = {kind: "element", selector: pendingTarget.selector, tag: pendingTarget.tag, text: pendingTarget.text || ""};
        if(pendingTarget.table_column) t.table_column = pendingTarget.table_column;
        if(pendingTarget.table_row) t.table_row = pendingTarget.table_row;
        upsertQueuedPrompt({
          tag: "element",
          prompt: promptText,
          text: pendingTarget.text || "",
          selector: pendingTarget.selector,
          target: t,
          attachments: atts
        });
      }
      closeAnnotation();
      return true;
    } finally {
      queueingAnnotation = false;
      if(queueBtn) queueBtn.disabled = false;
    }
  }

  function requestArtifactSnapshotAndInputs(){
    return new Promise(resolve => {
      if(!frame || !frame.contentWindow){
        resolve({domSnapshot: "", inputs: [], fingerprints: []});
        return;
      }
      const requestId = "col-" + (++collectReqSeq) + "-" + Date.now();
      const timer = setTimeout(() => {
        pendingCollectRequests.delete(requestId);
        resolve({domSnapshot: "", inputs: [], fingerprints: []});
      }, 1500);
      pendingCollectRequests.set(requestId, data => {
        clearTimeout(timer);
        pendingCollectRequests.delete(requestId);
        resolve({
          domSnapshot: typeof data.domSnapshot === "string" ? data.domSnapshot : "",
          inputs: Array.isArray(data.inputs) ? data.inputs : [],
          fingerprints: Array.isArray(data.fingerprints) ? data.fingerprints : []
        });
      });
      try {
        frame.contentWindow.postMessage({type: "interplan:collectRequest", requestId: requestId}, "*");
      } catch {
        clearTimeout(timer);
        pendingCollectRequests.delete(requestId);
        resolve({domSnapshot: "", inputs: [], fingerprints: []});
      }
    });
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
    if(sessionEnded || sending) return;
    resetEndConfirm();
    commitOpenChipEdit();
    if(hasUploadingAttachments(composerAttState)){
      statusEl.textContent = "Wait for image uploads to finish before sending.";
      return;
    }

    sending = true;
    updateSendButtonLabel();

    try {
      const sentTextRaw = prompt.value;
      const sentTextTrimmed = sentTextRaw.trim();
      const sentComposerAttEntries = composerAttState.list.filter(item => item && item.status === "ready" && item.data);
      const sentComposerAtts = sentComposerAttEntries.map(item => item.data);
      const sentQueuedSnapshot = queued.slice();

      const collected = await requestArtifactSnapshotAndInputs();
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
      for(const item of sentQueuedSnapshot) addPrompt(item);
      for(const inputItem of collected.inputs){
        const qk = inputItem.queueKey || inputItem.queue_key || "";
        if(qk && seenKeys.has(qk)) continue;
        addPrompt(inputItem);
      }
      if(sentTextTrimmed || sentComposerAtts.length){
        addPrompt({tag: "message", prompt: sentTextTrimmed || "[image attachment]", attachments: sentComposerAtts});
      }
      if(!combined.length && !endSession){
        statusEl.textContent = "Type a comment, attach an image, or queue an annotation first.";
        return;
      }

      let res;
      try {
        res = await fetch("/api/" + key + "/prompts", {
          method: "POST",
          headers: apiHeaders({"content-type": "application/json"}),
          body: JSON.stringify({prompts: combined, domSnapshot: collected.domSnapshot, endSession: !!endSession})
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

      if(collected.fingerprints.length > 0){
        postToFrame({type: "interplan:commitInputs", fingerprints: collected.fingerprints});
      }

      statusEl.textContent = endSession ? "Sent and ended." : "Sent.";

      // Only clear the exact text, attachments, and queued items that were sent
      if(prompt.value === sentTextRaw){
        prompt.value = "";
      } else if(sentTextRaw && prompt.value.startsWith(sentTextRaw)){
        prompt.value = prompt.value.slice(sentTextRaw.length).replace(/^\s+/, "");
      }
      if(sentComposerAttEntries.length > 0){
        clearAttachmentList(composerAttState, sentComposerAttEntries);
      }
      if(sentQueuedSnapshot.length > 0){
        const sentSet = new Set(sentQueuedSnapshot);
        const editingItem = editingQueuedIndex >= 0 ? queued[editingQueuedIndex] : null;
        queued = queued.filter(item => !sentSet.has(item));
        if(editingItem){
          const nextIdx = queued.indexOf(editingItem);
          editingQueuedIndex = nextIdx;
          if(nextIdx < 0) editingDraft = null;
          else if(editingDraft) editingDraft.index = nextIdx;
        }
      }
      saveDraftState();
      renderChips();
      fetchChat();
      if(endSession) markSessionEnded("Session ended.");
    } finally {
      sending = false;
      updateSendButtonLabel();
    }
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
    postToFrame({
      type: "interplan:revealRevision",
      revisionId: selectedRevisionId,
      index: revealIndex,
      color: swatch.color,
      borderStyle: swatch.borderStyle
    });
    revealIndex++;
  }

  window.addEventListener("message", event => {
    // Handle embed.diagrams.net JSON postMessage protocol strictly from its exact origin
    if(drawioFrame && event.source === drawioFrame.contentWindow && event.origin === DRAWIO_EMBED_ORIGIN){
      let msg = event.data;
      if(typeof msg === "string"){
        try { msg = JSON.parse(msg); } catch { return; }
      }
      if(!msg || typeof msg !== "object" || !drawioEditorState) return;
      if(msg.event === "init"){
        if(drawioModalStatus) drawioModalStatus.textContent = "Ready — click Save & Exit in draw.io to queue changes";
        try {
          drawioFrame.contentWindow.postMessage(JSON.stringify({action: "load", xml: drawioEditorState.xml, autosave: 0}), DRAWIO_EMBED_ORIGIN);
        } catch {}
      } else if(msg.event === "save"){
        drawioEditorState.pendingXml = typeof msg.xml === "string" ? msg.xml : drawioEditorState.xml;
        if(drawioModalStatus) drawioModalStatus.textContent = "Exporting diagram preview...";
        try {
          drawioFrame.contentWindow.postMessage(JSON.stringify({action: "export", format: "xmlpng", xml: drawioEditorState.pendingXml, spin: "Saving diagram..."}), DRAWIO_EMBED_ORIGIN);
        } catch {
          finalizeDrawioSave(drawioEditorState.pendingXml, "");
        }
      } else if(msg.event === "export"){
        finalizeDrawioSave(msg.xml || drawioEditorState.pendingXml, typeof msg.data === "string" ? msg.data : "");
      } else if(msg.event === "exit"){
        closeDrawioEditor();
      }
      return;
    }

    if(event.source !== frame.contentWindow) return;
    const data = event.data;
    if(!data || typeof data !== "object") return;
    if(data.type === "interplan:ready"){
      if(!userToggledAnnotate && data.exploreDefault === true && !sessionEnded){
        annotate = false;
        applyAnnotateUI();
      } else {
        postToFrame({type: "interplan:setAnnotate", annotate: annotate});
      }
      if(pendingScrollRestore){
        restorePendingScroll();
        pendingScrollRestore = false;
      }
    } else if(data.type === "interplan:config"){
      if(!userToggledAnnotate && (data.exploreDefault === true || data.annotateDefault === "off") && !sessionEnded){
        annotate = false;
        applyAnnotateUI();
      }
    } else if(data.type === "interplan:meta"){
      updateDocumentMeta(data);
    } else if(data.type === "interplan:scroll"){
      if(typeof data.scrollX === "number" && Number.isFinite(data.scrollX)) savedScroll.x = data.scrollX;
      if(typeof data.scrollY === "number" && Number.isFinite(data.scrollY)) savedScroll.y = data.scrollY;
    } else if(data.type === "interplan:openAnnotation" && data.target){
      if(sessionEnded || !annotate || modal.classList.contains("open")) return;
      const cleanTarget = sanitizeStoredTarget(data.target);
      if(cleanTarget) openAnnotation(cleanTarget);
    } else if(data.type === "interplan:collectResponse"){
      const reqId = typeof data.requestId === "string" ? data.requestId : "";
      const resolver = pendingCollectRequests.get(reqId);
      if(resolver) resolver(data);
    } else if(data.type === "interplan:queuePrompt" && data.prompt){
      if(sessionEnded) return;
      const p = data.prompt;
      if(typeof p.tag === "string" && p.tag.trim() && typeof p.prompt === "string" && p.prompt.trim()){
        // Security: never allow untrusted artifact JS to auto-send or inject arbitrary attachments
        const sanitized = {
          tag: p.tag.trim(),
          prompt: p.prompt.trim()
        };
        const qk = typeof p.queueKey === "string" && p.queueKey.trim()
          ? p.queueKey.trim()
          : (typeof p.queue_key === "string" && p.queue_key.trim() ? p.queue_key.trim() : "");
        if(qk){
          sanitized.queueKey = qk;
          sanitized.queue_key = qk;
        }
        if(typeof p.text === "string" && p.text) sanitized.text = p.text;
        if(typeof p.selector === "string" && p.selector) sanitized.selector = p.selector;
        const cleanTarget = sanitizeStoredTarget(p.target);
        if(cleanTarget) sanitized.target = cleanTarget;
        if(p.value !== undefined) sanitized.value = p.value;
        upsertQueuedPrompt(sanitized);
        statusEl.textContent = "Queued note.";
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
    } else if(data.type === "interplan:fetchDrawioSrc" && typeof data.diagramId === "string"){
      fetchRelativeDrawioSrc(data.diagramId, data.src || "");
    } else if(data.type === "interplan:openDrawioEditor"){
      openDrawioEditor(data);
    } else if(data.type === "interplan:toggleAnnotate"){
      setAnnotate(!annotate, true);
    }
  });

  function trapModalTabFocus(event){
    if(event.key !== "Tab" || !modal.classList.contains("open")) return;
    const focusables = Array.from(modalBox.querySelectorAll('button:not(:disabled),textarea:not(:disabled),input:not([hidden]):not(:disabled),[tabindex]:not([tabindex="-1"])'))
      .filter(el => el.offsetParent !== null || el === document.activeElement);
    if(!focusables.length) return;
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    if(event.shiftKey){
      if(document.activeElement === first || !modalBox.contains(document.activeElement)){
        event.preventDefault();
        last.focus();
      }
    } else {
      if(document.activeElement === last || !modalBox.contains(document.activeElement)){
        event.preventDefault();
        first.focus();
      }
    }
  }

  function bindSheetSwipeGestures(){
    if(mobileDock){
      let dockStartY = null;
      mobileDock.addEventListener("touchstart", ev => {
        if(ev.touches && ev.touches.length === 1) dockStartY = ev.touches[0].clientY;
      }, {passive: true});
      mobileDock.addEventListener("touchend", ev => {
        if(dockStartY === null || !ev.changedTouches || !ev.changedTouches.length) return;
        const dy = ev.changedTouches[0].clientY - dockStartY;
        dockStartY = null;
        if(dy < -28 && !sessionEnded) setMobileSheetOpen(true);
      }, {passive: true});
    }
    if(sheetDragHandle){
      let handleStartY = null;
      sheetDragHandle.addEventListener("touchstart", ev => {
        if(ev.touches && ev.touches.length === 1) handleStartY = ev.touches[0].clientY;
      }, {passive: true});
      sheetDragHandle.addEventListener("touchend", ev => {
        if(handleStartY === null || !ev.changedTouches || !ev.changedTouches.length) return;
        const dy = ev.changedTouches[0].clientY - handleStartY;
        handleStartY = null;
        if(dy > 40) setMobileSheetOpen(false);
      }, {passive: true});
    }
  }

  async function handleEndSessionClick(){
    if(sessionEnded) return;
    if(hasUnsentContent() && !endConfirmPending){
      endConfirmPending = true;
      endOnlyBtn.textContent = "Discard & End?";
      endOnlyBtn.classList.add("danger-confirm");
      if(mobileEndBtn){
        mobileEndBtn.textContent = "Discard & End?";
        mobileEndBtn.classList.add("danger-confirm");
      }
      statusEl.textContent = "Unsent feedback will be discarded. Click \"Discard & End?\" again to confirm, or click Send & End.";
      endConfirmTimer = setTimeout(resetEndConfirm, 5000);
      return;
    }
    resetEndConfirm();
    closeMobileMenu();
    try {
      const res = await fetch("/api/" + key + "/end", {method: "POST", headers: apiHeaders()});
      if(res.ok || res.status === 409) markSessionEnded("Session ended.");
      else statusEl.textContent = "End failed.";
    } catch {
      statusEl.textContent = "End failed.";
    }
  }

  annotateBtn.title = "Toggle annotate mode (" + MOD_KEY + "I)";
  annotateBtn.onclick = () => setAnnotate(!annotate, true);
  toggleSidebarBtn.onclick = () => applySidebarState(!sidebarCollapsed);
  if(mobileDock) mobileDock.onclick = () => { if(!sessionEnded) setMobileSheetOpen(true); };
  if(closeMobileSheetBtn) closeMobileSheetBtn.onclick = () => setMobileSheetOpen(false);
  if(sheetBackdrop) sheetBackdrop.onclick = () => setMobileSheetOpen(false);
  if(mobileMenuBtn) mobileMenuBtn.onclick = () => {
    if(!mobileMenuPopover) return;
    const nextHidden = !mobileMenuPopover.hidden;
    mobileMenuPopover.hidden = nextHidden;
    mobileMenuBtn.setAttribute("aria-expanded", nextHidden ? "false" : "true");
    if(!nextHidden && !revisionsPopover.hidden){
      revisionsPopover.hidden = true;
      revisionsBtn.setAttribute("aria-expanded", "false");
    }
  };
  if(mobileReloadBtn) mobileReloadBtn.onclick = () => {
    closeMobileMenu();
    reloadArtifactFrame({force: true});
  };
  if(mobileEndBtn) mobileEndBtn.onclick = () => handleEndSessionClick();
  revisionsBtn.onclick = () => {
    const nextHidden = !revisionsPopover.hidden;
    revisionsPopover.hidden = nextHidden;
    revisionsBtn.setAttribute("aria-expanded", nextHidden ? "false" : "true");
    if(!nextHidden) closeMobileMenu();
  };
  revealRevisionBtn.onclick = () => triggerRevisionReveal();
  document.addEventListener("click", event => {
    if(!revisionsPopover.hidden && !revisionsWrap.contains(event.target)){
      revisionsPopover.hidden = true;
      revisionsBtn.setAttribute("aria-expanded", "false");
    }
    if(mobileMenuPopover && !mobileMenuPopover.hidden && mobileMenuWrap && !mobileMenuWrap.contains(event.target)){
      closeMobileMenu();
    }
    if(endConfirmPending && event.target !== endOnlyBtn && event.target !== mobileEndBtn){
      resetEndConfirm();
    }
  });
  reloadBtn.onclick = () => reloadArtifactFrame({force: true});
  sendBtn.onclick = () => send(false);
  endBtn.onclick = () => send(true);
  endOnlyBtn.onclick = () => handleEndSessionClick();
  document.getElementById("cancelAnnotation").onclick = closeAnnotation;
  document.getElementById("queueAnnotation").onclick = () => { queueCurrentAnnotation(); };
  if(drawioModalClose) drawioModalClose.onclick = closeDrawioEditor;

  prompt.addEventListener("input", saveDraftState);
  prompt.addEventListener("keydown", event => {
    if(event.key === "Enter" && !event.shiftKey && !event.isComposing && event.keyCode !== 229){
      event.preventDefault();
      send(false);
    }
  });

  annotationText.addEventListener("input", saveDraftState);
  annotationText.addEventListener("keydown", async event => {
    if(event.key === "Enter" && !event.isComposing && event.keyCode !== 229){
      if(event.metaKey || event.ctrlKey){
        event.preventDefault();
        if(await queueCurrentAnnotation()) send(false);
      } else if(!event.shiftKey){
        event.preventDefault();
        await queueCurrentAnnotation();
      }
    }
  });

  composerAttachBtn.onclick = () => { if(!sessionEnded) composerFileInput.click(); };
  composerFileInput.addEventListener("change", () => {
    attachFilesToList(composerFileInput.files, composerAttState, statusEl);
    composerFileInput.value = "";
  });
  modalAttachBtn.onclick = () => { if(!sessionEnded) modalFileInput.click(); };
  modalFileInput.addEventListener("change", () => {
    attachFilesToList(modalFileInput.files, modalAttState, modalHint);
    modalFileInput.value = "";
  });
  bindImageDropAndPaste(composerBox, composerBox, composerAttState, statusEl);
  bindImageDropAndPaste(modalBox, modalBox, modalAttState, modalHint);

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
    if(event.key === "Tab" && modal.classList.contains("open")){
      trapModalTabFocus(event);
      return;
    }
    if(event.key === "Escape"){
      if(drawioModal && drawioModal.classList.contains("open")){
        closeDrawioEditor();
        return;
      }
      if(endConfirmPending){
        resetEndConfirm();
        return;
      }
      if(mobileMenuPopover && !mobileMenuPopover.hidden){
        closeMobileMenu();
        return;
      }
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
        return;
      }
      if(isMobileViewport() && mobileSheetOpen){
        setMobileSheetOpen(false);
      }
    }
  }, true);

  bindDrawingPad();
  bindSheetSwipeGestures();
  restoreSidebarState();
  restoreMobileSheetState();
  restoreDraftState();
  renderAttachmentStrip(composerAttState);
  renderAttachmentStrip(modalAttState);
  applyAnnotateUI();
  renderChips();
  renderChat(false);
  if(initialSessionEnded){
    markSessionEnded("Session ended.");
  } else {
    connectSSE();
    fetchChat();
  }
})();
