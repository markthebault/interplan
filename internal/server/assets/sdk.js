(function(){
  const currentScript = (typeof document !== "undefined" && (document.currentScript || (typeof document.querySelector === "function" && document.querySelector('script[data-interplan-sdk="true"]')))) || null;
  const key = (currentScript && currentScript.dataset && currentScript.dataset.interplanKey) ||
    (currentScript && typeof currentScript.getAttribute === "function" && currentScript.getAttribute("data-interplan-key")) ||
    "";
  const MAX_TITLE_LEN = 120;
  const MAX_ICON_LEN = 8192;
  const MAX_SNAPSHOT_LEN = 12000;
  const MAX_REVISIONS = 6;
  const IS_MAC = typeof navigator !== "undefined" && /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent || "");
  const rawAnnotateDefault = (document.documentElement && typeof document.documentElement.getAttribute === "function" && document.documentElement.getAttribute("data-interplan-annotate") || "").trim().toLowerCase();
  const exploreDefault = rawAnnotateDefault === "off";

  let annotate = !exploreDefault;
  let modalOpen = false;
  let hoveredAnnotationTarget = null;
  let pendingElementClickTimer = null;
  let suppressNextClick = false;
  let suppressClickTimer = null;
  let hoverOutlineEl = null;
  let scrollReportTimer = null;

  const dirtyControls = new WeakSet();
  const dirtyRadioNames = new Set();
  const dirtyCheckboxNames = new Set();
  const lastSubmittedInputs = new Map();
  const highlightState = new WeakMap();

  function postToParent(payload){
    if(window.parent && window.parent !== window){
      try { window.parent.postMessage(payload, "*"); } catch {}
    }
  }

  function cssEscape(value){
    if(window.CSS && CSS.escape) return CSS.escape(value);
    return String(value).replace(/[^a-zA-Z0-9_-]/g, "\\$&");
  }

  function normalizeSpace(value, maxLen){
    const s = String(value || "").replace(/\s+/g, " ").trim();
    if(maxLen && s.length > maxLen) return s.slice(0, maxLen).trim();
    return s;
  }

  function textFor(el){
    return (el && (el.innerText || el.textContent) || "").replace(/\s+/g, " ").trim().slice(0, 240);
  }

  function normalizeSelectionText(value){
    return String(value || "").replace(/\s+/g, " ").trim().slice(0, 500);
  }

  function isOverlayElement(el){
    if(!el || el.nodeType !== 1) return false;
    if(typeof el.hasAttribute === "function" && el.hasAttribute("data-interplan-overlay")) return true;
    if(typeof el.closest === "function" && el.closest("[data-interplan-overlay]")) return true;
    return false;
  }

  function selectorFor(el){
    if(!el || !el.tagName) return "";
    if(el.id && typeof document.querySelectorAll === "function" && document.querySelectorAll("#" + cssEscape(el.id)).length === 1){
      return "#" + cssEscape(el.id);
    }
    for(const attr of ["data-review-id", "data-testid", "data-id", "data-interplan-action", "name"]){
      const val = typeof el.getAttribute === "function" ? el.getAttribute(attr) : null;
      if(val){
        const safe = val.replace(/\\/g, "\\\\").replace(/"/g, "\\\"");
        const sel = el.tagName.toLowerCase() + "[" + attr + "=\"" + safe + "\"]";
        if(typeof document.querySelectorAll === "function" && document.querySelectorAll(sel).length === 1) return sel;
      }
    }
    const parts = [];
    let node = el;
    while(node && node.nodeType === 1 && node !== document.documentElement){
      const tag = node.tagName.toLowerCase();
      let index = 1;
      let sib = node;
      while((sib = sib.previousElementSibling)){
        if(sib.tagName && sib.tagName.toLowerCase() === tag) index++;
      }
      parts.unshift(tag + ":nth-of-type(" + index + ")");
      node = node.parentElement;
      if(parts.length >= 6) break;
    }
    return parts.join(" > ");
  }

  function isVisibleElement(el, visCache){
    if(!el || el.nodeType !== 1) return false;
    if(visCache && visCache.has(el)) return visCache.get(el);
    const cache = function(val){
      if(visCache) visCache.set(el, val);
      return val;
    };
    const tag = el.tagName.toLowerCase();
    if(tag === "script" || tag === "style" || tag === "noscript" || tag === "template" || tag === "meta" || tag === "link" || tag === "head" || tag === "title"){
      return cache(false);
    }
    if(isOverlayElement(el)) return cache(false);
    if(el.closest && el.closest("script,style,noscript,template")) return cache(false);
    if(el.hidden) return cache(false);
    if(typeof window.getComputedStyle === "function"){
      const cs = window.getComputedStyle(el);
      if(cs){
        if(cs.display === "none" || cs.visibility === "hidden" || parseFloat(cs.opacity) === 0){
          return cache(false);
        }
      }
      const parent = el.parentElement;
      if(parent && parent !== document.documentElement){
        if(!isVisibleElement(parent, visCache)) return cache(false);
      }
    }
    return cache(true);
  }

  function toWirePrompt(item){
    const wire = {
      tag: item.tag,
      prompt: item.prompt
    };
    if(item.text) wire.text = item.text;
    if(item.selector) wire.selector = item.selector;
    const qk = item.queueKey || item.queue_key;
    if(qk) wire.queue_key = qk;
    if(item.target && typeof item.target === "object") wire.target = item.target;
    if(item.value !== undefined) wire.value = item.value;
    return wire;
  }

  function queuePrompt(prompt){
    if(!prompt || typeof prompt !== "object"){
      throw new Error("interplan.queuePrompt requires an object with tag and prompt");
    }
    const tag = typeof prompt.tag === "string" ? prompt.tag.trim() : "";
    const body = typeof prompt.prompt === "string" ? prompt.prompt.trim() : "";
    if(!tag || !body){
      throw new Error("interplan.queuePrompt requires non-empty tag and prompt");
    }
    const qk = typeof prompt.queueKey === "string" && prompt.queueKey.trim()
      ? prompt.queueKey.trim()
      : (typeof prompt.queue_key === "string" && prompt.queue_key.trim() ? prompt.queue_key.trim() : "");
    const normalized = {
      tag: tag,
      prompt: body
    };
    if(qk){
      normalized.queueKey = qk;
      normalized.queue_key = qk;
    }
    if(typeof prompt.text === "string" && prompt.text) normalized.text = prompt.text;
    if(typeof prompt.selector === "string" && prompt.selector) normalized.selector = prompt.selector;
    if(prompt.target && typeof prompt.target === "object") normalized.target = prompt.target;
    if(prompt.value !== undefined) normalized.value = prompt.value;
    if(typeof prompt.action === "string" && prompt.action) normalized.action = prompt.action;
    if(typeof prompt.label === "string" && prompt.label) normalized.label = prompt.label;

    if(window.parent && window.parent !== window){
      postToParent({type: "interplan:queuePrompt", prompt: normalized});
      return Promise.resolve({ok: true, queued: true, prompt: normalized});
    }
    return fetch("/api/" + key + "/prompts", {
      method: "POST",
      headers: {"content-type": "application/json"},
      body: JSON.stringify({prompts: [toWirePrompt(normalized)]})
    });
  }

  function sanitizeIcon(icon){
    if(typeof icon !== "string") return "";
    const trimmed = icon.trim();
    if(!trimmed || trimmed.length > MAX_ICON_LEN) return "";
    if(trimmed.slice(0, 18).toLowerCase() !== "data:image/svg+xml") return "";
    return trimmed;
  }

  function setDocumentMeta(meta){
    if(!meta || typeof meta !== "object") return;
    const payload = {type: "interplan:meta"};
    if(typeof meta.title === "string"){
      payload.title = normalizeSpace(meta.title, MAX_TITLE_LEN);
    }
    if(typeof meta.icon === "string"){
      const cleanIcon = sanitizeIcon(meta.icon);
      if(cleanIcon) payload.icon = cleanIcon;
    }
    postToParent(payload);
  }

  function reportDocumentMeta(){
    const title = normalizeSpace(document.title || "", MAX_TITLE_LEN);
    const iconEl = typeof document.querySelector === "function" ? document.querySelector('link[rel~="icon"]') : null;
    const rawIcon = iconEl ? (iconEl.getAttribute("href") || "") : "";
    const icon = sanitizeIcon(rawIcon);
    const payload = {type: "interplan:meta", title: title};
    if(icon) payload.icon = icon;
    postToParent(payload);
  }

  function directTextFor(el){
    let out = "";
    for(const child of (el.childNodes || [])){
      if(child.nodeType === 3) out += " " + (child.nodeValue || "");
    }
    return normalizeSpace(out, 140);
  }

  function buildDomSnapshot(){
    const lines = [];
    let totalLen = 0;
    let truncated = false;
    const visCache = new WeakMap();

    function pushLine(line){
      const nextLen = totalLen + (lines.length ? 1 : 0) + line.length;
      lines.push(line);
      totalLen = nextLen;
      if(totalLen > MAX_SNAPSHOT_LEN){
        truncated = true;
        return false;
      }
      return true;
    }

    const title = normalizeSpace(document.title || "", MAX_TITLE_LEN);
    if(title) pushLine("title: " + title);

    const root = document.body || document.documentElement;
    if(root && !truncated && typeof root.querySelectorAll === "function"){
      const selector = "h1,h2,h3,h4,header,nav,main,aside,footer,section,article,[data-review-id],[data-testid],[data-id],[aria-label],[role],[id]";
      const nodes = root.querySelectorAll(selector);
      const landmarks = new Set(["header", "nav", "main", "aside", "footer", "section", "article"]);
      for(const el of nodes){
        if(!isVisibleElement(el, visCache)) continue;
        const tag = el.tagName.toLowerCase();
        let desc = tag;
        if(el.id) desc += "#" + el.id;
        for(const attr of ["data-review-id", "data-testid", "data-id", "role", "aria-label"]){
          const val = el.getAttribute(attr);
          if(val) desc += "[" + attr + "=\"" + normalizeSpace(val, 80) + "\"]";
        }
        let text = "";
        if(landmarks.has(tag)){
          text = directTextFor(el);
          if(!text && typeof el.querySelector === "function"){
            const heading = el.querySelector(":scope > h1, :scope > h2, :scope > h3, :scope > h4");
            if(heading && isVisibleElement(heading, visCache)) text = normalizeSpace(heading.innerText || heading.textContent || "", 120);
          }
        } else {
          text = normalizeSpace(el.innerText || el.textContent || "", 160);
        }
        if(text) desc += " " + text;
        if(desc === tag && landmarks.has(tag)) continue;
        if(!pushLine(desc)) break;
      }
    }

    const joined = lines.join("\n");
    if(!truncated && joined.length <= MAX_SNAPSHOT_LEN) return joined;
    const suffix = "\n... truncated";
    return joined.slice(0, MAX_SNAPSHOT_LEN - suffix.length) + suffix;
  }

  function labelForControl(el){
    if(!el) return "";
    const q = el.getAttribute("data-interplan-question");
    if(q && q.trim()) return normalizeSpace(q, 140);
    if(el.labels && el.labels.length > 0){
      const txt = normalizeSpace(Array.from(el.labels).map(l => l.innerText || l.textContent || "").join(" "), 140);
      if(txt) return txt;
    }
    if(el.id && typeof document.querySelector === "function"){
      const lbl = document.querySelector('label[for="' + cssEscape(el.id) + '"]');
      if(lbl){
        const txt = normalizeSpace(lbl.innerText || lbl.textContent || "", 140);
        if(txt) return txt;
      }
    }
    const wrapLabel = el.closest ? el.closest("label") : null;
    if(wrapLabel && typeof wrapLabel.cloneNode === "function"){
      const clone = wrapLabel.cloneNode(true);
      if(typeof clone.querySelectorAll === "function"){
        clone.querySelectorAll("input,textarea,select").forEach(n => n.remove());
      }
      const txt = normalizeSpace(clone.innerText || clone.textContent || "", 140);
      if(txt) return txt;
    }
    const aria = el.getAttribute("aria-label");
    if(aria && aria.trim()) return normalizeSpace(aria, 140);
    const labelledBy = el.getAttribute("aria-labelledby");
    if(labelledBy && typeof document.getElementById === "function"){
      const parts = labelledBy.trim().split(/\s+/).map(id => {
        const ref = document.getElementById(id);
        return ref ? (ref.innerText || ref.textContent || "") : "";
      }).filter(Boolean);
      const txt = normalizeSpace(parts.join(" "), 140);
      if(txt) return txt;
    }
    const ph = el.getAttribute("placeholder");
    if(ph && ph.trim()) return normalizeSpace(ph, 140);
    const name = el.getAttribute("name");
    if(name && name.trim()) return normalizeSpace(name, 140);
    if(el.id) return normalizeSpace(el.id, 140);
    return "";
  }

  function groupLabelFor(el, fallback){
    const q = el.getAttribute("data-interplan-question");
    if(q && q.trim()) return normalizeSpace(q, 140);
    const qParent = el.closest ? el.closest("[data-interplan-question]") : null;
    if(qParent){
      const pq = qParent.getAttribute("data-interplan-question");
      if(pq && pq.trim()) return normalizeSpace(pq, 140);
    }
    const fs = el.closest ? el.closest("fieldset") : null;
    if(fs && typeof fs.querySelector === "function"){
      const legend = fs.querySelector("legend");
      if(legend){
        const txt = normalizeSpace(legend.innerText || legend.textContent || "", 140);
        if(txt) return txt;
      }
    }
    const groupEl = el.closest ? el.closest('[role="radiogroup"],[role="group"]') : null;
    if(groupEl){
      const aria = groupEl.getAttribute("aria-label");
      if(aria && aria.trim()) return normalizeSpace(aria, 140);
    }
    if(fallback) return normalizeSpace(fallback, 140);
    return labelForControl(el);
  }

  function queueKeyForControl(el){
    const direct = el.getAttribute("data-interplan-queue-key");
    if(direct && direct.trim()) return direct.trim();
    const qParent = el.closest ? el.closest("[data-interplan-queue-key]") : null;
    if(qParent){
      const pq = qParent.getAttribute("data-interplan-queue-key");
      if(pq && pq.trim()) return pq.trim();
    }
    const q = el.getAttribute("data-interplan-question");
    if(q && q.trim()) return q.trim();
    const name = el.getAttribute("name");
    if(name && name.trim()) return name.trim();
    if(el.id) return el.id;
    return "input:" + selectorFor(el);
  }

  function markControlDirty(event){
    const el = event && event.target;
    if(!el || !el.tagName) return;
    const tag = el.tagName.toLowerCase();
    if(tag !== "input" && tag !== "textarea" && tag !== "select") return;
    dirtyControls.add(el);
    if(tag === "input"){
      const type = (el.getAttribute("type") || "text").trim().toLowerCase();
      const name = el.getAttribute("name") || "";
      if(type === "radio" && name) dirtyRadioNames.add(name);
      if(type === "checkbox" && name) dirtyCheckboxNames.add(name);
    }
  }

  function inputFingerprint(item){
    return JSON.stringify({tag: item.tag, value: item.value, prompt: item.prompt});
  }

  function commitStructuredInputs(entries){
    if(!Array.isArray(entries)) return;
    for(const entry of entries){
      if(!entry || typeof entry !== "object") continue;
      const qk = entry.queueKey || entry.queue_key || "";
      if(!qk) continue;
      const fp = typeof entry.fingerprint === "string" ? entry.fingerprint : inputFingerprint(entry);
      lastSubmittedInputs.set(qk, fp);
    }
  }

  function collectStructuredInputs(){
    const root = document.body || document.documentElement;
    if(!root || typeof root.querySelectorAll !== "function") return [];
    const controls = Array.from(root.querySelectorAll("input,textarea,select"));
    const visCache = new WeakMap();
    const skipTypes = new Set(["password", "file", "hidden", "submit", "button", "reset", "image"]);

    const activeControls = [];
    const radiosByName = new Map();
    const checkboxesByName = new Map();

    // Single O(N) pass to filter visible enabled controls and pre-group radios/checkboxes
    for(const el of controls){
      if(el.disabled || !isVisibleElement(el, visCache)) continue;
      const tag = el.tagName.toLowerCase();
      if(tag === "input"){
        const type = (el.getAttribute("type") || "text").trim().toLowerCase();
        if(skipTypes.has(type)) continue;
        const name = el.getAttribute("name") || "";
        if(type === "radio" && name){
          let group = radiosByName.get(name);
          if(!group){ group = []; radiosByName.set(name, group); }
          group.push(el);
        } else if(type === "checkbox" && name){
          let group = checkboxesByName.get(name);
          if(!group){ group = []; checkboxesByName.set(name, group); }
          group.push(el);
        }
      }
      activeControls.push(el);
    }

    const byKey = new Map();
    const seenRadioNames = new Set();
    const seenCheckboxNames = new Set();

    function maybeRecord(item){
      const qk = item.queueKey;
      const fp = inputFingerprint(item);
      if(lastSubmittedInputs.get(qk) === fp) return;
      byKey.set(qk, item);
    }

    for(const el of activeControls){
      const tag = el.tagName.toLowerCase();
      if(tag === "input"){
        const type = (el.getAttribute("type") || "text").trim().toLowerCase();

        if(type === "radio"){
          const name = el.getAttribute("name") || "";
          if(name){
            if(seenRadioNames.has(name)) continue;
            seenRadioNames.add(name);
            const radios = radiosByName.get(name) || [];
            const isDirty = dirtyRadioNames.has(name) || radios.some(r => dirtyControls.has(r));
            if(!isDirty) continue;
            const checked = radios.find(r => r.checked);
            if(!checked) continue;
            const gLabel = groupLabelFor(checked, name);
            const optLabel = labelForControl(checked);
            const val = checked.value && checked.value !== "on" ? checked.value : (optLabel || "selected");
            const display = optLabel && optLabel !== gLabel ? optLabel : val;
            const qk = queueKeyForControl(checked);
            const sel = selectorFor(checked);
            maybeRecord({
              tag: "choice",
              queueKey: qk,
              queue_key: qk,
              label: gLabel,
              prompt: gLabel ? (gLabel + ": " + display) : display,
              value: val,
              selector: sel,
              target: {kind: "choice", tag: "input", type: "radio", name: name, label: gLabel, selector: sel}
            });
          } else if(dirtyControls.has(el) && el.checked){
            const lbl = labelForControl(el);
            const val = el.value && el.value !== "on" ? el.value : true;
            const qk = queueKeyForControl(el);
            const sel = selectorFor(el);
            maybeRecord({
              tag: "choice",
              queueKey: qk,
              queue_key: qk,
              label: lbl,
              prompt: lbl ? (lbl + ": " + String(val)) : String(val),
              value: val,
              selector: sel,
              target: {kind: "choice", tag: "input", type: "radio", label: lbl, selector: sel}
            });
          }
          continue;
        }

        if(type === "checkbox"){
          const name = el.getAttribute("name") || "";
          const groupBoxes = name ? (checkboxesByName.get(name) || []) : [];
          if(name && groupBoxes.length > 1){
            if(seenCheckboxNames.has(name)) continue;
            seenCheckboxNames.add(name);
            const isDirty = dirtyCheckboxNames.has(name) || groupBoxes.some(b => dirtyControls.has(b));
            if(!isDirty) continue;
            const checked = groupBoxes.filter(b => b.checked);
            if(checked.length === 0) continue;
            const gLabel = groupLabelFor(checked[0], name);
            const vals = checked.map(b => b.value && b.value !== "on" ? b.value : (labelForControl(b) || "checked"));
            const qk = queueKeyForControl(checked[0]);
            const sel = selectorFor(checked[0]);
            maybeRecord({
              tag: "choice",
              queueKey: qk,
              queue_key: qk,
              label: gLabel,
              prompt: gLabel ? (gLabel + ": " + vals.join(", ")) : vals.join(", "),
              value: vals,
              selector: sel,
              target: {kind: "choice", tag: "input", type: "checkbox", name: name, label: gLabel, selector: sel}
            });
          } else if(dirtyControls.has(el) && el.checked){
            const lbl = labelForControl(el);
            const val = el.value && el.value !== "on" ? el.value : true;
            const display = typeof val === "boolean" ? "checked" : String(val);
            const qk = queueKeyForControl(el);
            const sel = selectorFor(el);
            maybeRecord({
              tag: "choice",
              queueKey: qk,
              queue_key: qk,
              label: lbl,
              prompt: lbl ? (lbl + ": " + display) : display,
              value: val,
              selector: sel,
              target: {kind: "choice", tag: "input", type: "checkbox", name: name, label: lbl, selector: sel}
            });
          }
          continue;
        }

        if(!dirtyControls.has(el)) continue;
        const rawVal = String(el.value || "").trim();
        if(!rawVal) continue;
        const lbl = labelForControl(el);
        const qk = queueKeyForControl(el);
        const sel = selectorFor(el);
        maybeRecord({
          tag: "input",
          queueKey: qk,
          queue_key: qk,
          label: lbl,
          prompt: lbl ? (lbl + ": " + rawVal) : rawVal,
          value: rawVal,
          selector: sel,
          target: {kind: "input", tag: "input", type: type, name: el.getAttribute("name") || "", label: lbl, selector: sel}
        });
        continue;
      }

      if(tag === "textarea"){
        if(!dirtyControls.has(el)) continue;
        const rawVal = String(el.value || "").trim();
        if(!rawVal) continue;
        const lbl = labelForControl(el);
        const qk = queueKeyForControl(el);
        const sel = selectorFor(el);
        maybeRecord({
          tag: "input",
          queueKey: qk,
          queue_key: qk,
          label: lbl,
          prompt: lbl ? (lbl + ": " + rawVal) : rawVal,
          value: rawVal,
          selector: sel,
          target: {kind: "input", tag: "textarea", name: el.getAttribute("name") || "", label: lbl, selector: sel}
        });
        continue;
      }

      if(tag === "select"){
        if(!dirtyControls.has(el)) continue;
        const lbl = labelForControl(el);
        const qk = queueKeyForControl(el);
        const sel = selectorFor(el);
        if(el.multiple){
          const selected = Array.from(el.selectedOptions || []).filter(o => String(o.value || "").trim() !== "");
          if(selected.length === 0) continue;
          const vals = selected.map(o => o.value);
          const displays = selected.map(o => normalizeSpace(o.textContent || o.value, 80));
          maybeRecord({
            tag: "input",
            queueKey: qk,
            queue_key: qk,
            label: lbl,
            prompt: lbl ? (lbl + ": " + displays.join(", ")) : displays.join(", "),
            value: vals,
            selector: sel,
            target: {kind: "input", tag: "select", multiple: true, name: el.getAttribute("name") || "", label: lbl, selector: sel}
          });
        } else {
          const val = String(el.value || "").trim();
          if(!val) continue;
          const opt = el.selectedOptions && el.selectedOptions[0];
          const display = opt ? normalizeSpace(opt.textContent || val, 120) : val;
          maybeRecord({
            tag: "input",
            queueKey: qk,
            queue_key: qk,
            label: lbl,
            prompt: lbl ? (lbl + ": " + display) : display,
            value: val,
            selector: sel,
            target: {kind: "input", tag: "select", name: el.getAttribute("name") || "", label: lbl, selector: sel}
          });
        }
      }
    }

    return Array.from(byKey.values());
  }

  function discoverRevisions(){
    const script = typeof document.querySelector === "function" ? document.querySelector('script[type="application/json"][data-interplan-revisions]') : null;
    const blocks = typeof document.querySelectorAll === "function" ? Array.from(document.querySelectorAll("[data-interplan-revision]")) : [];
    if(!script){
      const empty = {revisions: [], totalBlocks: blocks.length};
      postToParent({type: "interplan:revisions", revisions: empty.revisions, totalBlocks: empty.totalBlocks});
      return empty;
    }
    let parsed;
    try {
      parsed = JSON.parse(script.textContent || "");
    } catch {
      const empty = {revisions: [], totalBlocks: blocks.length};
      postToParent({type: "interplan:revisions", revisions: empty.revisions, totalBlocks: empty.totalBlocks});
      return empty;
    }
    const list = Array.isArray(parsed) ? parsed : (parsed && Array.isArray(parsed.revisions) ? parsed.revisions : []);
    const countsById = new Map();
    for(const block of blocks){
      const id = (block.getAttribute("data-interplan-revision") || "").trim();
      countsById.set(id, (countsById.get(id) || 0) + 1);
    }
    const revisions = [];
    for(let i = 0; i < list.length && revisions.length < MAX_REVISIONS; i++){
      const entry = list[i];
      if(!entry || typeof entry !== "object") continue;
      const id = String(entry.id || (i + 1)).trim();
      const label = normalizeSpace(entry.label || id || ("Revision " + (i + 1)), 80);
      const timestamp = normalizeSpace(entry.timestamp || "", 60);
      const summary = normalizeSpace(entry.summary || "", 200);
      revisions.push({
        id: id,
        label: label,
        timestamp: timestamp,
        summary: summary,
        count: countsById.get(id) || 0
      });
    }
    const result = {revisions: revisions, totalBlocks: blocks.length};
    postToParent({type: "interplan:revisions", revisions: result.revisions, totalBlocks: result.totalBlocks});
    return result;
  }

  function flashElementHighlight(el, color, borderStyle){
    if(!el || !el.style) return;
    let saved = highlightState.get(el);
    if(saved){
      clearTimeout(saved.timer);
    } else {
      saved = {
        outline: el.style.outline,
        outlineOffset: el.style.outlineOffset,
        boxShadow: el.style.boxShadow,
        transition: el.style.transition,
        timer: null
      };
      highlightState.set(el, saved);
    }
    const strokeColor = color || "#2563eb";
    const strokeStyle = borderStyle || "solid";
    el.style.transition = "outline-color 180ms ease, box-shadow 180ms ease";
    el.style.outline = "3px " + strokeStyle + " " + strokeColor;
    el.style.outlineOffset = "3px";
    el.style.boxShadow = "0 0 0 6px rgba(37, 99, 235, 0.18)";
    saved.timer = setTimeout(function(){
      el.style.outline = saved.outline;
      el.style.outlineOffset = saved.outlineOffset;
      el.style.boxShadow = saved.boxShadow;
      el.style.transition = saved.transition;
      highlightState.delete(el);
    }, 1500);
  }

  function revealRevision(msg){
    const revId = typeof msg.revisionId === "string" ? msg.revisionId.trim() : "";
    const allBlocks = typeof document.querySelectorAll === "function" ? Array.from(document.querySelectorAll("[data-interplan-revision]")) : [];
    let matches = [];
    if(revId){
      matches = allBlocks.filter(function(block){
        return (block.getAttribute("data-interplan-revision") || "").trim() === revId;
      });
    } else {
      matches = allBlocks;
    }
    if(matches.length === 0){
      postToParent({type: "interplan:revealAck", revisionId: revId, index: -1, total: 0});
      return;
    }
    const rawIdx = typeof msg.index === "number" && Number.isFinite(msg.index) ? msg.index : 0;
    const idx = ((rawIdx % matches.length) + matches.length) % matches.length;
    const el = matches[idx];
    if(typeof el.scrollIntoView === "function"){
      el.scrollIntoView({behavior: "smooth", block: "center", inline: "nearest"});
    }
    flashElementHighlight(el, msg.color, msg.borderStyle);
    postToParent({type: "interplan:revealAck", revisionId: revId, index: idx, total: matches.length});
  }

  // Table-cell metadata extraction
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

  // Hover outline & element/text annotation picking inside the artifact frame
  function ensureOverlayUI(){
    if(typeof document.createElement !== "function") return null;
    if(!hoverOutlineEl){
      const styleEl = document.createElement("style");
      styleEl.setAttribute("data-interplan-overlay", "true");
      styleEl.textContent = "html[data-interplan-annotating=\"true\"]{cursor:crosshair}#interplan-hover-outline{position:fixed;display:none;box-sizing:border-box;border:2px solid #dc2626;border-radius:4px;pointer-events:none;z-index:2147483647}";
      if(document.head && typeof document.head.appendChild === "function"){
        document.head.appendChild(styleEl);
      } else if(document.documentElement && typeof document.documentElement.appendChild === "function"){
        document.documentElement.appendChild(styleEl);
      }
      hoverOutlineEl = document.createElement("div");
      hoverOutlineEl.id = "interplan-hover-outline";
      hoverOutlineEl.setAttribute("data-interplan-overlay", "true");
      hoverOutlineEl.setAttribute("aria-hidden", "true");
      if(document.body && typeof document.body.appendChild === "function"){
        document.body.appendChild(hoverOutlineEl);
      } else if(document.documentElement && typeof document.documentElement.appendChild === "function"){
        document.documentElement.appendChild(hoverOutlineEl);
      }
    }
    return hoverOutlineEl;
  }

  function hideAnnotationHoverOutline(){
    hoveredAnnotationTarget = null;
    if(hoverOutlineEl && hoverOutlineEl.style){
      hoverOutlineEl.style.display = "none";
    }
  }

  function isEditableSelectionContext(){
    const active = document.activeElement;
    if(!active || !active.closest) return false;
    const tag = active.tagName ? active.tagName.toLowerCase() : "";
    return tag === "input" || tag === "textarea" ||
      !!active.closest("[contenteditable=''],[contenteditable='true'],[contenteditable]:not([contenteditable='false'])");
  }

  function selectionIsActive(){
    const selection = typeof document.getSelection === "function" ? document.getSelection() : null;
    return !!selection && selection.rangeCount > 0 && !selection.isCollapsed && !!normalizeSelectionText(selection.toString());
  }

  function elementFromSelectionRange(range){
    let node = range && range.commonAncestorContainer;
    if(!node) return null;
    if(node.nodeType === 1) return node;
    return node.parentElement || null;
  }

  function pickAnnotationTarget(start){
    if(!start || !start.closest) return start;
    if(isOverlayElement(start)) return null;
    return start.closest("[data-review-id],[data-testid],[data-id]") ||
      start.closest("article,section,aside,header,main,nav,div,li,tr,td,th,button,a,label") ||
      start;
  }

  function updateAnnotationHoverOutline(el){
    if(!annotate || modalOpen || !el || !el.getBoundingClientRect || isOverlayElement(el) || selectionIsActive()){
      hideAnnotationHoverOutline();
      return;
    }
    const outline = ensureOverlayUI();
    if(!outline || !outline.style) return;
    const rect = el.getBoundingClientRect();
    const vw = typeof window.innerWidth === "number" ? window.innerWidth : rect.right;
    const vh = typeof window.innerHeight === "number" ? window.innerHeight : rect.bottom;
    const left = Math.max(0, rect.left);
    const top = Math.max(0, rect.top);
    const right = Math.min(vw, rect.right);
    const bottom = Math.min(vh, rect.bottom);
    const width = right - left;
    const height = bottom - top;
    if(width <= 0 || height <= 0){
      hideAnnotationHoverOutline();
      return;
    }
    hoveredAnnotationTarget = el;
    outline.style.display = "block";
    outline.style.left = left + "px";
    outline.style.top = top + "px";
    outline.style.width = width + "px";
    outline.style.height = height + "px";
  }

  function applyAnnotateState(next){
    annotate = !!next;
    if(document.documentElement && document.documentElement.dataset){
      document.documentElement.dataset.interplanAnnotating = annotate ? "true" : "false";
    }
    if(annotate){
      ensureOverlayUI();
    } else {
      hideAnnotationHoverOutline();
    }
  }

  function maybeCaptureSelection(){
    if(!annotate || modalOpen || isEditableSelectionContext()) return false;
    const selection = typeof document.getSelection === "function" ? document.getSelection() : null;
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
    suppressClickTimer = setTimeout(function(){ suppressNextClick = false; suppressClickTimer = null; }, 400);
    const cell = container && container.closest ? container.closest("td,th") : null;
    const tableMeta = cell ? extractTableTargetMeta(cell) : {};
    const target = {
      kind: "text",
      tag: el.tagName.toLowerCase(),
      selector: selectorFor(el),
      text: selectedText,
      context: textFor(el)
    };
    if(tableMeta.table_column) target.table_column = tableMeta.table_column;
    if(tableMeta.table_row) target.table_row = tableMeta.table_row;
    postToParent({type: "interplan:openAnnotation", target: target});
    return true;
  }

  function captureSelectionSoon(){
    setTimeout(function(){ maybeCaptureSelection(); }, 0);
  }

  function reportScrollPosition(){
    const scrollX = typeof window.scrollX === "number" ? window.scrollX : 0;
    const scrollY = typeof window.scrollY === "number"
      ? window.scrollY
      : ((document.documentElement && document.documentElement.scrollTop) || (document.body && document.body.scrollTop) || 0);
    postToParent({type: "interplan:scroll", scrollX: scrollX, scrollY: scrollY});
  }

  function scheduleScrollReport(){
    if(scrollReportTimer) return;
    scrollReportTimer = setTimeout(function(){
      scrollReportTimer = null;
      reportScrollPosition();
    }, 100);
  }

  document.addEventListener("input", markControlDirty, true);
  document.addEventListener("change", markControlDirty, true);

  document.addEventListener("mousemove", function(event){
    if(!annotate || modalOpen) return hideAnnotationHoverOutline();
    const rawTarget = event.target && event.target.nodeType === 1 ? event.target : (event.target ? event.target.parentElement : null);
    if(!rawTarget || isOverlayElement(rawTarget)) return hideAnnotationHoverOutline();
    const actionEl = rawTarget.closest ? rawTarget.closest("[data-interplan-action]") : null;
    if(actionEl) return hideAnnotationHoverOutline();
    const el = pickAnnotationTarget(rawTarget);
    updateAnnotationHoverOutline(el);
  }, true);

  document.addEventListener("mouseleave", function(){
    hideAnnotationHoverOutline();
  }, true);

  document.addEventListener("scroll", function(){
    if(hoveredAnnotationTarget) updateAnnotationHoverOutline(hoveredAnnotationTarget);
    scheduleScrollReport();
  }, true);

  document.addEventListener("mouseup", function(){ captureSelectionSoon(); }, true);
  document.addEventListener("dblclick", function(){ captureSelectionSoon(); }, true);
  document.addEventListener("keyup", function(){ captureSelectionSoon(); }, true);

  document.addEventListener("click", function(event){
    const rawTarget = event.target && event.target.nodeType === 1 ? event.target : (event.target ? event.target.parentElement : null);
    if(!rawTarget || isOverlayElement(rawTarget)) return;

    // Always allow [data-interplan-action] buttons to queue their structured action
    const actionEl = rawTarget.closest ? rawTarget.closest("[data-interplan-action]") : null;
    if(actionEl){
      const action = (actionEl.getAttribute("data-interplan-action") || "").trim();
      if(!action) return;
      event.preventDefault();
      event.stopPropagation();
      const label = normalizeSpace(
        actionEl.getAttribute("data-interplan-label") ||
        actionEl.getAttribute("aria-label") ||
        actionEl.innerText ||
        actionEl.textContent ||
        action,
        140
      );
      const customPrompt = normalizeSpace(actionEl.getAttribute("data-interplan-prompt") || "", 500);
      const promptText = customPrompt || ("Action: " + label);
      const qk = (actionEl.getAttribute("data-interplan-queue-key") || ("action:" + action)).trim();
      queuePrompt({
        tag: "action",
        queueKey: qk,
        action: action,
        label: label,
        prompt: promptText,
        selector: selectorFor(actionEl),
        target: {kind: "action", tag: actionEl.tagName.toLowerCase(), action: action, label: label, selector: selectorFor(actionEl)}
      });
      return;
    }

    if(!annotate || modalOpen) return;

    // Cmd+click (macOS) / Ctrl+click (non-macOS) on http/https links opens in a new tab
    const link = rawTarget.closest ? rawTarget.closest("a[href]") : null;
    const followMod = IS_MAC ? event.metaKey : event.ctrlKey;
    if(link && followMod){
      event.preventDefault();
      event.stopPropagation();
      event.stopImmediatePropagation();
      const rawHref = link.getAttribute("href") || "";
      try {
        const base = (typeof window.location !== "undefined" && window.location && window.location.href) ? window.location.href : "http://localhost/";
        const resolved = new URL(link.href || rawHref, base);
        if(resolved.protocol === "http:" || resolved.protocol === "https:"){
          window.open(resolved.href, "_blank", "noopener,noreferrer");
        }
      } catch {}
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

    const cell = rawTarget.closest ? rawTarget.closest("td,th") : null;
    const picked = pickAnnotationTarget(rawTarget);
    const el = cell && (!picked || !picked.matches || !picked.matches("[data-review-id],[data-testid],[data-id]")) ? cell : picked;
    if(!el) return;
    event.preventDefault();
    event.stopPropagation();
    event.stopImmediatePropagation();
    const target = {
      kind: "element",
      tag: el.tagName.toLowerCase(),
      selector: selectorFor(el),
      text: textFor(el)
    };
    if(cell){
      const tableMeta = extractTableTargetMeta(cell);
      if(tableMeta.table_column) target.table_column = tableMeta.table_column;
      if(tableMeta.table_row) target.table_row = tableMeta.table_row;
    }
    if(pendingElementClickTimer) clearTimeout(pendingElementClickTimer);
    pendingElementClickTimer = setTimeout(function(){
      pendingElementClickTimer = null;
      if(!annotate || modalOpen || suppressNextClick) return;
      if(maybeCaptureSelection()) return;
      postToParent({type: "interplan:openAnnotation", target: target});
    }, 250);
  }, true);

  document.addEventListener("keydown", function(event){
    if((event.metaKey || event.ctrlKey) && !event.altKey && String(event.key || "").toLowerCase() === "i"){
      event.preventDefault();
      event.stopPropagation();
      postToParent({type: "interplan:toggleAnnotate"});
    }
  }, true);

  window.addEventListener("message", function(event){
    if(event.source !== window.parent) return;
    const data = event.data;
    if(!data || typeof data !== "object") return;
    if(data.type === "interplan:requestInit"){
      if(typeof data.modalOpen === "boolean") modalOpen = data.modalOpen;
      if(typeof data.annotate === "boolean"){
        if(data.userToggled || !exploreDefault){
          applyAnnotateState(data.annotate);
        } else {
          applyAnnotateState(false);
        }
      }
      initReport();
    } else if(data.type === "interplan:setAnnotate"){
      applyAnnotateState(!!data.annotate);
    } else if(data.type === "interplan:modalState"){
      modalOpen = !!data.open;
      if(modalOpen) hideAnnotationHoverOutline();
    } else if(data.type === "interplan:restoreScroll"){
      const sx = typeof data.scrollX === "number" && Number.isFinite(data.scrollX) ? data.scrollX : 0;
      const sy = typeof data.scrollY === "number" && Number.isFinite(data.scrollY) ? data.scrollY : 0;
      try {
        if(typeof window.scrollTo === "function") window.scrollTo(sx, sy);
        if(document.documentElement) document.documentElement.scrollTop = sy;
        if(document.body) document.body.scrollTop = sy;
      } catch {}
    } else if(data.type === "interplan:collectRequest"){
      const inputs = collectStructuredInputs();
      const fingerprints = inputs.map(function(item){
        return {queueKey: item.queueKey, fingerprint: inputFingerprint(item)};
      });
      postToParent({
        type: "interplan:collectResponse",
        requestId: data.requestId || "",
        domSnapshot: buildDomSnapshot(),
        inputs: inputs,
        fingerprints: fingerprints
      });
    } else if(data.type === "interplan:commitInputs"){
      commitStructuredInputs(data.fingerprints);
    } else if(data.type === "interplan:revealRevision"){
      revealRevision(data);
    } else if(data.type === "interplan:flashSelector" && typeof data.selector === "string" && data.selector){
      try {
        const el = document.querySelector(data.selector);
        if(el){
          if(typeof el.scrollIntoView === "function"){
            el.scrollIntoView({behavior: "smooth", block: "center", inline: "nearest"});
          }
          flashElementHighlight(el, "#2563eb", "solid");
        }
      } catch {}
    }
  });

  window.interplan = {
    key: key,
    queuePrompt: queuePrompt,
    setDocumentMeta: setDocumentMeta,
    buildDomSnapshot: buildDomSnapshot,
    collectStructuredInputs: collectStructuredInputs,
    commitStructuredInputs: commitStructuredInputs,
    discoverRevisions: discoverRevisions,
    revealRevision: revealRevision,
    extractTableTargetMeta: extractTableTargetMeta
  };

  function initReport(){
    applyAnnotateState(annotate);
    reportDocumentMeta();
    discoverRevisions();
    if(exploreDefault){
      postToParent({type: "interplan:config", annotateDefault: "off", exploreDefault: true});
    }
    postToParent({type: "interplan:ready", exploreDefault: exploreDefault});
  }

  if(document.readyState === "loading"){
    document.addEventListener("DOMContentLoaded", initReport, {once: true});
  } else {
    initReport();
  }
})();
