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
  const drawioRegistry = new Map();
  let drawioAutoSeq = 0;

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
      const selector = "h1,h2,h3,h4,header,nav,main,aside,footer,section,article,[data-review-id],[data-interplan-drawio],.mxgraph,[data-testid],[data-id],[aria-label],[role],[id]";
      const nodes = root.querySelectorAll(selector);
      const landmarks = new Set(["header", "nav", "main", "aside", "footer", "section", "article"]);
      for(const el of nodes){
        if(!isVisibleElement(el, visCache)) continue;
        const tag = el.tagName.toLowerCase();
        let desc = tag;
        if(el.id) desc += "#" + el.id;
        for(const attr of ["data-review-id", "data-interplan-drawio", "data-testid", "data-id", "role", "aria-label"]){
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
    const drawioCtrl = rawTarget.closest ? rawTarget.closest("[data-interplan-drawio-ui]") : null;
    if(drawioCtrl) return hideAnnotationHoverOutline();
    const drawioCellHover = rawTarget.closest ? rawTarget.closest("[data-drawio-cell-id]") : null;
    if(drawioCellHover){
      updateAnnotationHoverOutline(drawioCellHover);
      return;
    }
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

    // Always allow embedded draw.io toolbar controls (zoom, page tabs, Edit in draw.io) even in annotate mode
    const drawioUi = rawTarget.closest ? rawTarget.closest("[data-interplan-drawio-ui]") : null;
    if(drawioUi){
      return;
    }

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
    const drawioCellEl = rawTarget.closest ? rawTarget.closest("[data-drawio-cell-id]") : null;
    if(drawioCellEl){
      const diagramId = (drawioCellEl.getAttribute("data-drawio-diagram-id") || "").trim();
      const cellId = (drawioCellEl.getAttribute("data-drawio-cell-id") || "").trim();
      const cellLabel = (drawioCellEl.getAttribute("data-drawio-label") || "").trim();
      const container = drawioCellEl.closest ? drawioCellEl.closest("[data-interplan-drawio], .mxgraph") : null;
      event.preventDefault();
      event.stopPropagation();
      event.stopImmediatePropagation();
      const drawioTarget = {
        kind: "drawio-cell",
        tag: "g",
        diagram_id: diagramId,
        cell_id: cellId,
        label: cellLabel || ("Cell " + cellId),
        selector: container ? selectorFor(container) : selectorFor(drawioCellEl),
        text: cellLabel || ("Cell " + cellId)
      };
      if(pendingElementClickTimer) clearTimeout(pendingElementClickTimer);
      pendingElementClickTimer = setTimeout(function(){
        pendingElementClickTimer = null;
        if(!annotate || modalOpen || suppressNextClick) return;
        if(maybeCaptureSelection()) return;
        postToParent({type: "interplan:openAnnotation", target: drawioTarget});
      }, 200);
      return;
    }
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
    } else if(data.type === "interplan:drawioSrcLoaded" && typeof data.diagramId === "string"){
      handleDrawioSrcLoaded(data.diagramId, data.xml || "", data.error || "");
    } else if(data.type === "interplan:updateDrawioXml" && typeof data.diagramId === "string" && typeof data.xml === "string"){
      updateDrawioDiagramXml(data.diagramId, data.xml);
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

  // ---- Embedded draw.io Diagram Parser & Offline SVG Renderer ----

  function ensureDrawioStyles(){
    if(typeof document === "undefined" || typeof document.createElement !== "function") return;
    if(document.getElementById("interplan-drawio-styles")) return;
    const st = document.createElement("style");
    st.id = "interplan-drawio-styles";
    st.setAttribute("data-interplan-overlay", "true");
    st.textContent =
      ".interplan-drawio-frame{border:1px solid #cbd5e1;border-radius:12px;background:#fff;overflow:hidden;margin:12px 0;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif}" +
      ".interplan-drawio-bar{display:flex;align-items:center;gap:8px;flex-wrap:wrap;padding:8px 12px;background:#f8fafc;border-bottom:1px solid #e2e8f0;font-size:12px;color:#334155}" +
      ".interplan-drawio-title{font-weight:700;color:#0f172a;margin-right:auto;display:inline-flex;align-items:center;gap:6px}" +
      ".interplan-drawio-badge{font-size:10px;font-weight:700;text-transform:uppercase;letter-spacing:.04em;color:#1e40af;background:#dbeafe;border:1px solid #bfdbfe;border-radius:999px;padding:1px 7px}" +
      ".interplan-drawio-tabs{display:inline-flex;gap:4px;flex-wrap:wrap}" +
      ".interplan-drawio-btn{padding:4px 8px;border:1px solid #cbd5e1;background:#fff;color:#1e293b;border-radius:6px;font:600 12px/1.2 system-ui,sans-serif;cursor:pointer}" +
      ".interplan-drawio-btn:hover{background:#f1f5f9}" +
      ".interplan-drawio-btn.active{background:#1e40af;border-color:#1e40af;color:#fff}" +
      ".interplan-drawio-btn.primary{background:#2563eb;border-color:#2563eb;color:#fff}" +
      ".interplan-drawio-btn.primary:hover{background:#1d4ed8}" +
      ".interplan-drawio-viewport{position:relative;overflow:auto;background:#fff;padding:12px;min-height:140px;display:flex;justify-content:center;align-items:flex-start}" +
      ".interplan-drawio-viewport svg{display:block;max-width:none;height:auto;transition:transform .12s ease;transform-origin:top center}" +
      ".interplan-drawio-error{padding:16px;font-size:13px;color:#991b1b;background:#fef2f2;border-radius:8px}";
    if(document.head && typeof document.head.appendChild === "function"){
      document.head.appendChild(st);
    } else if(document.documentElement && typeof document.documentElement.appendChild === "function"){
      document.documentElement.appendChild(st);
    }
  }

  function parseDrawioStyle(styleStr){
    const map = {};
    const parts = String(styleStr || "").split(";");
    for(const raw of parts){
      const part = raw.trim();
      if(!part) continue;
      const eq = part.indexOf("=");
      if(eq < 0){
        if(!map._shape) map._shape = part;
        map[part] = "1";
      } else {
        const k = part.slice(0, eq).trim();
        const v = part.slice(eq + 1).trim();
        if(k) map[k] = v;
      }
    }
    return map;
  }

  function stripHtmlLabelLines(raw){
    let s = String(raw || "");
    if(!s) return [];
    s = s.replace(/<\s*br\s*\/?>/gi, "\n")
      .replace(/<\/\s*(div|p|li|h[1-6]|tr)\s*>/gi, "\n")
      .replace(/<[^>]+>/g, "")
      .replace(/&nbsp;/gi, " ")
      .replace(/&amp;/gi, "&")
      .replace(/&lt;/gi, "<")
      .replace(/&gt;/gi, ">")
      .replace(/&quot;/gi, "\"")
      .replace(/&#39;/gi, "'");
    const lines = s.split("\n").map(function(l){ return l.replace(/\s+/g, " ").trim(); });
    while(lines.length && !lines[0]) lines.shift();
    while(lines.length && !lines[lines.length - 1]) lines.pop();
    return lines;
  }

  function wrapSvgLines(lines, maxWidth, fontSize){
    const charW = Math.max(5.5, fontSize * 0.56);
    const maxChars = Math.max(8, Math.floor((maxWidth - 14) / charW));
    const out = [];
    for(const line of lines){
      if(!line){ out.push(""); continue; }
      if(line.length <= maxChars){ out.push(line); continue; }
      const words = line.split(" ");
      let cur = "";
      for(const w of words){
        if(!cur){ cur = w; }
        else if((cur.length + 1 + w.length) <= maxChars){ cur += " " + w; }
        else { out.push(cur); cur = w; }
      }
      if(cur) out.push(cur);
    }
    return out;
  }

  function safeSvgColor(val, fallback){
    const s = String(val || "").trim();
    if(!s || s === "default" || s === "auto") return fallback;
    if(s === "none") return "none";
    if(/^#[0-9a-fA-F]{3,8}$/.test(s) || /^[a-zA-Z]{3,24}$/.test(s) || /^rgba?\([0-9.,%\s]+\)$/.test(s)){
      return s;
    }
    return fallback;
  }

  async function decompressDrawioDiagramText(rawText){
    const trimmed = String(rawText || "").trim();
    if(!trimmed) return "";
    if(trimmed.startsWith("<")) return trimmed;
    if(typeof atob !== "function" || typeof DecompressionStream !== "function"){
      return "";
    }
    try {
      const binStr = atob(trimmed);
      const bytes = new Uint8Array(binStr.length);
      for(let i = 0; i < binStr.length; i++) bytes[i] = binStr.charCodeAt(i);
      const ds = new DecompressionStream("deflate-raw");
      const writer = ds.writable.getWriter();
      writer.write(bytes);
      writer.close();
      const resp = new Response(ds.readable);
      const inflated = await resp.text();
      try {
        return decodeURIComponent(inflated);
      } catch {
        return inflated;
      }
    } catch {
      return "";
    }
  }

  function parseMxGraphModelCells(modelEl){
    const cells = [];
    if(!modelEl || typeof modelEl.getElementsByTagName !== "function") return cells;
    const rawCells = Array.from(modelEl.getElementsByTagName("mxCell"));
    for(const node of rawCells){
      const id = node.getAttribute("id") || "";
      const parent = node.getAttribute("parent") || "";
      const value = node.getAttribute("value") || "";
      const style = node.getAttribute("style") || "";
      const isVertex = node.getAttribute("vertex") === "1";
      const isEdge = node.getAttribute("edge") === "1";
      const source = node.getAttribute("source") || "";
      const target = node.getAttribute("target") || "";
      let geom = null;
      const childNodes = Array.from(node.childNodes || []);
      for(const ch of childNodes){
        if(ch.nodeType === 1 && String(ch.tagName || "").toLowerCase() === "mxgeometry"){
          geom = {
            x: parseFloat(ch.getAttribute("x") || "0") || 0,
            y: parseFloat(ch.getAttribute("y") || "0") || 0,
            width: parseFloat(ch.getAttribute("width") || "0") || 0,
            height: parseFloat(ch.getAttribute("height") || "0") || 0,
            relative: ch.getAttribute("relative") === "1",
            sourcePoint: null,
            targetPoint: null,
            points: []
          };
          const gChildren = Array.from(ch.childNodes || []);
          for(const gc of gChildren){
            if(gc.nodeType !== 1) continue;
            const gtag = String(gc.tagName || "").toLowerCase();
            if(gtag === "mxpoint"){
              const asAttr = gc.getAttribute("as") || "";
              const pt = {x: parseFloat(gc.getAttribute("x") || "0") || 0, y: parseFloat(gc.getAttribute("y") || "0") || 0};
              if(asAttr === "sourcePoint") geom.sourcePoint = pt;
              else if(asAttr === "targetPoint") geom.targetPoint = pt;
            } else if(gtag === "array" && (gc.getAttribute("as") || "") === "points"){
              for(const pc of Array.from(gc.childNodes || [])){
                if(pc.nodeType === 1 && String(pc.tagName || "").toLowerCase() === "mxpoint"){
                  geom.points.push({
                    x: parseFloat(pc.getAttribute("x") || "0") || 0,
                    y: parseFloat(pc.getAttribute("y") || "0") || 0
                  });
                }
              }
            }
          }
          break;
        }
      }
      // Also support <object label="..." id="..."><mxCell .../></object> wrapper
      let finalId = id;
      let finalValue = value;
      const pNode = node.parentNode;
      if(pNode && pNode.nodeType === 1){
        const pTag = String(pNode.tagName || "").toLowerCase();
        if(pTag === "object" || pTag === "userobject"){
          if(!finalId && pNode.getAttribute("id")) finalId = pNode.getAttribute("id");
          if(!finalValue && pNode.getAttribute("label")) finalValue = pNode.getAttribute("label");
        }
      }
      cells.push({
        id: finalId,
        parent: parent,
        value: finalValue,
        style: style,
        styleMap: parseDrawioStyle(style),
        vertex: isVertex,
        edge: isEdge,
        source: source,
        target: target,
        geom: geom
      });
    }
    return cells;
  }

  async function parseDrawioPages(xmlText){
    const raw = String(xmlText || "").trim();
    if(!raw || typeof DOMParser !== "function") return [];
    const parser = new DOMParser();
    const doc = parser.parseFromString(raw, "text/xml");
    if(!doc || (doc.getElementsByTagName("parsererror") || []).length > 0){
      return [];
    }
    const pages = [];
    const diagrams = Array.from(doc.getElementsByTagName("diagram"));
    if(diagrams.length > 0){
      for(let i = 0; i < diagrams.length; i++){
        const d = diagrams[i];
        const name = (d.getAttribute("name") || ("Page " + (i + 1))).trim();
        let model = d.getElementsByTagName("mxGraphModel")[0] || null;
        if(!model){
          const inflated = await decompressDrawioDiagramText(d.textContent || "");
          if(inflated){
            const inner = parser.parseFromString(inflated, "text/xml");
            if(inner) model = inner.getElementsByTagName("mxGraphModel")[0] || null;
          }
        }
        if(model){
          pages.push({name: name, cells: parseMxGraphModelCells(model)});
        }
      }
    } else {
      const model = doc.getElementsByTagName("mxGraphModel")[0] || null;
      if(model){
        pages.push({name: "Diagram", cells: parseMxGraphModelCells(model)});
      }
    }
    return pages;
  }

  function escapeXmlAttr(str){
    return String(str || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function rectBorderPoint(box, towardX, towardY){
    const cx = box.x + box.width / 2;
    const cy = box.y + box.height / 2;
    const dx = towardX - cx;
    const dy = towardY - cy;
    if(Math.abs(dx) < 0.001 && Math.abs(dy) < 0.001) return {x: cx, y: cy};
    const hw = Math.max(1, box.width / 2);
    const hh = Math.max(1, box.height / 2);
    const tx = Math.abs(dx) > 0.001 ? hw / Math.abs(dx) : Infinity;
    const ty = Math.abs(dy) > 0.001 ? hh / Math.abs(dy) : Infinity;
    const t = Math.min(tx, ty);
    return {x: cx + dx * t, y: cy + dy * t};
  }

  function renderDrawioPageToSvgString(page, diagramId){
    const rawCells = Array.isArray(page && page.cells) ? page.cells : [];
    const cells = rawCells.map(function(c){
      if(!c || typeof c !== "object") return c;
      if(c.styleMap && typeof c.styleMap === "object") return c;
      return Object.assign({}, c, {styleMap: typeof c.style === "string" ? parseDrawioStyle(c.style) : (c.style && typeof c.style === "object" ? c.style : {})});
    });
    const byId = new Map();
    for(const c of cells){
      if(c.id) byId.set(c.id, c);
    }

    // Compute absolute coordinates for vertices (recursively adding parent offsets)
    const absPos = new Map();
    function getAbsBox(cell){
      if(!cell || !cell.geom) return null;
      if(absPos.has(cell.id)) return absPos.get(cell.id);
      let x = cell.geom.x;
      let y = cell.geom.y;
      if(cell.parent && cell.parent !== "0" && cell.parent !== "1"){
        const p = byId.get(cell.parent);
        if(p && p.vertex && p.geom){
          const pb = getAbsBox(p);
          if(pb){
            x += pb.x;
            y += pb.y;
          }
        }
      }
      const box = {x: x, y: y, width: cell.geom.width, height: cell.geom.height};
      if(cell.id) absPos.set(cell.id, box);
      return box;
    }

    const edgeLabelsByParent = new Map();
    const vertices = [];
    const edges = [];
    for(const c of cells){
      if(c.vertex && c.geom){
        if(c.styleMap.edgeLabel === "1" || (c.parent && byId.get(c.parent) && byId.get(c.parent).edge)){
          if(c.parent) edgeLabelsByParent.set(c.parent, c);
          continue;
        }
        getAbsBox(c);
        vertices.push(c);
      } else if(c.edge){
        edges.push(c);
      }
    }

    // Compute bounding box
    let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
    function includePt(x, y){
      if(!Number.isFinite(x) || !Number.isFinite(y)) return;
      if(x < minX) minX = x;
      if(y < minY) minY = y;
      if(x > maxX) maxX = x;
      if(y > maxY) maxY = y;
    }
    for(const v of vertices){
      const b = absPos.get(v.id);
      if(!b) continue;
      includePt(b.x, b.y);
      includePt(b.x + b.width, b.y + b.height);
      const sm = v.styleMap || {};
      const sh = (sm.shape || sm._shape || "").toLowerCase();
      if(sm.verticalLabelPosition === "bottom" || sh.indexOf("mxgraph.aws4.") === 0 || sh.indexOf("mxgraph.gcp") === 0 || sh.indexOf("mxgraph.azure") === 0 || sh.indexOf("mxgraph.kubernetes") === 0){
        includePt(b.x - 24, b.y + b.height + 42);
        includePt(b.x + b.width + 24, b.y + b.height + 42);
      }
    }
    for(const e of edges){
      if(e.geom){
        if(e.geom.sourcePoint) includePt(e.geom.sourcePoint.x, e.geom.sourcePoint.y);
        if(e.geom.targetPoint) includePt(e.geom.targetPoint.x, e.geom.targetPoint.y);
        for(const pt of e.geom.points) includePt(pt.x, pt.y);
      }
    }
    if(!Number.isFinite(minX)){
      minX = 0; minY = 0; maxX = 480; maxY = 200;
    }
    const pad = 28;
    const vx = Math.floor(minX - pad);
    const vy = Math.floor(minY - pad);
    const vw = Math.max(240, Math.ceil(maxX - minX + pad * 2));
    const vh = Math.max(120, Math.ceil(maxY - minY + pad * 2));

    const markerPrefix = "ipd-" + String(diagramId || "d").replace(/[^a-zA-Z0-9_-]/g, "");
    const defs = [];
    const markerIds = new Map();
    function ensureArrowMarker(kind, color, isStart){
      const k = (isStart ? "s-" : "e-") + kind + "-" + color.replace(/[^a-zA-Z0-9]/g, "");
      if(markerIds.has(k)) return markerIds.get(k);
      const id = markerPrefix + "-" + k;
      markerIds.set(k, id);
      const orient = isStart ? "auto-start-reverse" : "auto";
      if(kind === "open"){
        defs.push('<marker id="' + id + '" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="' + orient + '"><path d="M 1 1 L 9 5 L 1 9" fill="none" stroke="' + escapeXmlAttr(color) + '" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></marker>');
      } else if(kind === "diamond"){
        defs.push('<marker id="' + id + '" viewBox="0 0 12 12" refX="10" refY="6" markerWidth="9" markerHeight="9" orient="' + orient + '"><path d="M 1 6 L 6 2 L 11 6 L 6 10 z" fill="' + escapeXmlAttr(color) + '"/></marker>');
      } else if(kind === "oval"){
        defs.push('<marker id="' + id + '" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="7" markerHeight="7" orient="' + orient + '"><circle cx="5" cy="5" r="3.5" fill="' + escapeXmlAttr(color) + '"/></marker>');
      } else {
        defs.push('<marker id="' + id + '" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="' + orient + '"><path d="M 0 1 L 10 5 L 0 9 z" fill="' + escapeXmlAttr(color) + '"/></marker>');
      }
      return id;
    }

    function normalizeCloudIcon(sm){
      const raw = String(sm.resIcon || sm.prIcon || sm.shape || sm._shape || "").toLowerCase();
      const prefixes = [
        {p: "mxgraph.aws4.", vendor: "aws"},
        {p: "mxgraph.gcp2.", vendor: "gcp"},
        {p: "mxgraph.gcp.", vendor: "gcp"},
        {p: "mxgraph.azure.", vendor: "azure"},
        {p: "mxgraph.kubernetes.", vendor: "k8s"}
      ];
      for(const item of prefixes){
        const idx = raw.indexOf(item.p);
        if(idx >= 0){
          return {vendor: item.vendor, key: raw.slice(idx + item.p.length).replace(/[^a-z0-9_]/g, "")};
        }
      }
      return null;
    }

    function cloudIconMeta(vendor, key){
      if(vendor === "k8s"){
        const kbg = "#326CE5";
        const kmap = {
          pod: {bg: kbg, glyph: '<polygon points="12,4 19,8 19,16 12,20 5,16 5,8" fill="none" stroke="#fff" stroke-width="1.6"/><circle cx="12" cy="12" r="2.8" fill="#fff"/>'},
          svc: {bg: kbg, glyph: '<circle cx="12" cy="7" r="2.2" fill="#fff"/><circle cx="7" cy="16.5" r="2" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="17" cy="16.5" r="2" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M11 9l-3 5.7M13 9l3 5.7" stroke="#fff" stroke-width="1.5"/>'},
          ing: {bg: kbg, glyph: '<path d="M4.5 12h10M11.5 8.5L15 12l-3.5 3.5M17.5 6v12" fill="none" stroke="#fff" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>'},
          deploy: {bg: kbg, glyph: '<rect x="5" y="5" width="6" height="6" rx="1" fill="#fff"/><rect x="13" y="5" width="6" height="6" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/><rect x="5" y="13" width="6" height="6" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/><rect x="13" y="13" width="6" height="6" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/>'},
          node: {bg: kbg, glyph: '<rect x="5" y="6" width="14" height="5" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/><rect x="5" y="13" width="14" height="5" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="8" cy="8.5" r="0.9" fill="#fff"/><circle cx="8" cy="15.5" r="0.9" fill="#fff"/>'},
          pv: {bg: kbg, glyph: '<ellipse cx="12" cy="7" rx="6" ry="2.2" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M6 7v10c0 1.2 2.7 2.2 6 2.2s6-1 6-2.2V7" fill="none" stroke="#fff" stroke-width="1.5"/>'},
          pvc: {bg: kbg, glyph: '<ellipse cx="12" cy="7" rx="6" ry="2.2" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M6 7v10c0 1.2 2.7 2.2 6 2.2s6-1 6-2.2V7" fill="none" stroke="#fff" stroke-width="1.5"/>'}
        };
        if(kmap[key]) return kmap[key];
        const ktag = (key || "k8s").replace(/^(icon|resource|labeled)_?/, "").replace(/_/g, "").slice(0, 4).toUpperCase() || "K8S";
        return {bg: kbg, glyph: '<polygon points="12,3.5 19.5,7.8 19.5,16.2 12,20.5 4.5,16.2 4.5,7.8" fill="none" stroke="#fff" stroke-width="1.4"/><text x="12" y="14.5" text-anchor="middle" fill="#fff" font-size="6.5" font-weight="700" font-family="system-ui,sans-serif">' + escapeXmlAttr(ktag) + "</text>"};
      }
      if(vendor === "gcp" || vendor === "azure"){
        const vbg = vendor === "gcp" ? "#4285F4" : "#0078D4";
        const clean = (key || vendor).replace(/^(cloud_|google_|azure_)/, "");
        if(clean.indexOf("sql") >= 0 || clean.indexOf("spanner") >= 0 || clean.indexOf("cosmos") >= 0 || clean.indexOf("database") >= 0 || clean.indexOf("bigtable") >= 0 || clean.indexOf("firestore") >= 0){
          return {bg: vbg, glyph: '<ellipse cx="12" cy="6.8" rx="6" ry="2.3" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M6 6.8v10.4c0 1.3 2.7 2.3 6 2.3s6-1 6-2.3V6.8M6 12c0 1.3 2.7 2.3 6 2.3s6-1 6-2.3" fill="none" stroke="#fff" stroke-width="1.6"/>'};
        }
        if(clean.indexOf("storage") >= 0 || clean.indexOf("blob") >= 0 || clean.indexOf("bucket") >= 0){
          return {bg: vbg, glyph: '<path d="M6.5 7.5h11l-1.3 10.5a1.5 1.5 0 0 1-1.5 1.3H9.3a1.5 1.5 0 0 1-1.5-1.3z" fill="none" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/><ellipse cx="12" cy="7.5" rx="5.5" ry="2" fill="none" stroke="#fff" stroke-width="1.5"/>'};
        }
        if(clean.indexOf("kubernetes") >= 0 || clean.indexOf("gke") >= 0 || clean.indexOf("aks") >= 0){
          return {bg: vbg, glyph: '<polygon points="12,4 19,8 19,16 12,20 5,16 5,8" fill="none" stroke="#fff" stroke-width="1.6"/><circle cx="12" cy="12" r="2.6" fill="none" stroke="#fff" stroke-width="1.5"/>'};
        }
        if(clean.indexOf("function") >= 0 || clean.indexOf("run") >= 0){
          return {bg: vbg, glyph: '<path d="M13 4.5L6.5 13h5l-1 6.5L17.5 11h-5z" fill="none" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/>'};
        }
        if(clean.indexOf("pubsub") >= 0 || clean.indexOf("service_bus") >= 0 || clean.indexOf("event") >= 0){
          return {bg: vbg, glyph: '<circle cx="12" cy="12" r="2.5" fill="#fff"/><circle cx="6" cy="7.5" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="18" cy="7.5" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="6" cy="16.5" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="18" cy="16.5" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M7.5 8.5l2.7 2M16.5 8.5l-2.7 2M7.5 15.5l2.7-2M16.5 15.5l-2.7-2" stroke="#fff" stroke-width="1.4"/>'};
        }
        const vtag = clean.replace(/_/g, "").slice(0, 3).toUpperCase() || vendor.toUpperCase();
        return {bg: vbg, glyph: '<text x="12" y="15.5" text-anchor="middle" fill="#fff" font-size="7.5" font-weight="700" font-family="system-ui,sans-serif">' + escapeXmlAttr(vtag) + "</text>"};
      }
      return awsIconMeta(key);
    }

    function awsIconMeta(key){
      const compute = "#ED7100", storage = "#3F8624", db = "#3B48CC", net = "#8C4FFF", app = "#E7157B", sec = "#DD344C", gen = "#232F3E";
      const map = {
        lambda: {bg: compute, glyph: '<path d="M9 19l5.2-10.5L12.5 5H9.5M14.2 8.5L19 19h-2.8l-3.4-7.4" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>'},
        lambda_function: {bg: compute, glyph: '<path d="M9 19l5.2-10.5L12.5 5H9.5M14.2 8.5L19 19h-2.8l-3.4-7.4" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>'},
        ec2: {bg: compute, glyph: '<rect x="7" y="7" width="10" height="10" rx="1.5" fill="none" stroke="#fff" stroke-width="1.7"/><path d="M10 4v3M14 4v3M10 17v3M14 17v3M4 10h3M4 14h3M17 10h3M17 14h3" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        ecs: {bg: compute, glyph: '<path d="M12 4.5l6.5 3.7v7.6L12 19.5l-6.5-3.7V8.2z" fill="none" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/><path d="M12 12l6.5-3.8M12 12L5.5 8.2M12 12v7.5" stroke="#fff" stroke-width="1.4"/>'},
        eks: {bg: compute, glyph: '<polygon points="12,4 19,8 19,16 12,20 5,16 5,8" fill="none" stroke="#fff" stroke-width="1.6"/><circle cx="12" cy="12" r="2.6" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M12 4v5.4M19 8l-4.7 2.7M19 16l-4.7-2.7M12 20v-5.4M5 16l4.7-2.7M5 8l4.7 2.7" stroke="#fff" stroke-width="1.2"/>'},
        fargate: {bg: compute, glyph: '<rect x="5" y="13" width="6" height="6" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/><rect x="13" y="13" width="6" height="6" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/><rect x="9" y="5" width="6" height="6" rx="1" fill="none" stroke="#fff" stroke-width="1.5"/>'},
        s3: {bg: storage, glyph: '<path d="M6.5 7.5h11l-1.3 10.5a1.5 1.5 0 0 1-1.5 1.3H9.3a1.5 1.5 0 0 1-1.5-1.3z" fill="none" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/><ellipse cx="12" cy="7.5" rx="5.5" ry="2" fill="none" stroke="#fff" stroke-width="1.5"/>'},
        ecr: {bg: storage, glyph: '<rect x="5" y="6" width="14" height="12" rx="1.5" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M9 10h6M9 14h6" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        rds: {bg: db, glyph: '<ellipse cx="12" cy="6.8" rx="6" ry="2.3" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M6 6.8v10.4c0 1.3 2.7 2.3 6 2.3s6-1 6-2.3V6.8M6 12c0 1.3 2.7 2.3 6 2.3s6-1 6-2.3" fill="none" stroke="#fff" stroke-width="1.6"/>'},
        aurora: {bg: db, glyph: '<ellipse cx="12" cy="6.8" rx="6" ry="2.3" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M6 6.8v10.4c0 1.3 2.7 2.3 6 2.3s6-1 6-2.3V6.8M9 12.5l3-2.5 3 2.5" fill="none" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        dynamodb: {bg: db, glyph: '<ellipse cx="10.5" cy="7" rx="5.2" ry="2" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M5.3 7v10c0 1.1 2.3 2 5.2 2s5.2-.9 5.2-2V7" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M16.5 9.5l-2.3 4.2h2.2l-1.6 4.3 4-5.2h-2.2z" fill="#fff"/>'},
        elasticache: {bg: db, glyph: '<circle cx="12" cy="12" r="6.5" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M9.5 9.5h5M8.5 12h7M9.5 14.5h5" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        cloudfront: {bg: net, glyph: '<circle cx="12" cy="12" r="6.8" fill="none" stroke="#fff" stroke-width="1.5"/><ellipse cx="12" cy="12" rx="3.1" ry="6.8" fill="none" stroke="#fff" stroke-width="1.3"/><path d="M5.4 12h13.2M6.8 8.5h10.4M6.8 15.5h10.4" stroke="#fff" stroke-width="1.2"/>'},
        route_53: {bg: net, glyph: '<circle cx="12" cy="12" r="6.5" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M12 5.5v13M8 9.5h8M9 14.5h6" stroke="#fff" stroke-width="1.5" stroke-linecap="round"/>'},
        api_gateway: {bg: net, glyph: '<path d="M7.5 8L4.5 12l3 4M16.5 8l3 4-3 4M10.5 6.5v11M13.5 6.5v11" fill="none" stroke="#fff" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>'},
        elb: {bg: net, glyph: '<circle cx="6.5" cy="12" r="2" fill="#fff"/><circle cx="17.5" cy="7" r="1.8" fill="#fff"/><circle cx="17.5" cy="12" r="1.8" fill="#fff"/><circle cx="17.5" cy="17" r="1.8" fill="#fff"/><path d="M8.5 12h7.2M8.5 11.2L15.8 7.5M8.5 12.8l7.3 3.7" stroke="#fff" stroke-width="1.5"/>'},
        application_load_balancer: {bg: net, glyph: '<circle cx="6.5" cy="12" r="2" fill="#fff"/><circle cx="17.5" cy="7" r="1.8" fill="#fff"/><circle cx="17.5" cy="12" r="1.8" fill="#fff"/><circle cx="17.5" cy="17" r="1.8" fill="#fff"/><path d="M8.5 12h7.2M8.5 11.2L15.8 7.5M8.5 12.8l7.3 3.7" stroke="#fff" stroke-width="1.5"/>'},
        alb: {bg: net, glyph: '<circle cx="6.5" cy="12" r="2" fill="#fff"/><circle cx="17.5" cy="7" r="1.8" fill="#fff"/><circle cx="17.5" cy="12" r="1.8" fill="#fff"/><circle cx="17.5" cy="17" r="1.8" fill="#fff"/><path d="M8.5 12h7.2M8.5 11.2L15.8 7.5M8.5 12.8l7.3 3.7" stroke="#fff" stroke-width="1.5"/>'},
        sqs: {bg: app, glyph: '<rect x="5" y="7" width="3.2" height="10" rx="0.8" fill="#fff"/><rect x="10.4" y="7" width="3.2" height="10" rx="0.8" fill="#fff"/><rect x="15.8" y="7" width="3.2" height="10" rx="0.8" fill="none" stroke="#fff" stroke-width="1.5"/>'},
        sns: {bg: app, glyph: '<circle cx="7" cy="12" r="2.2" fill="#fff"/><circle cx="17" cy="6.5" r="1.8" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="17" cy="12" r="1.8" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="17" cy="17.5" r="1.8" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M9.2 11.2l6-3.8M9.2 12h6M9.2 12.8l6 3.8" stroke="#fff" stroke-width="1.4"/>'},
        eventbridge: {bg: app, glyph: '<circle cx="12" cy="12" r="2.5" fill="#fff"/><circle cx="6" cy="7" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="18" cy="7" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="6" cy="17" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><circle cx="18" cy="17" r="1.6" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M7.4 8l2.8 2.4M16.6 8l-2.8 2.4M7.4 16l2.8-2.4M16.6 16l-2.8-2.4" stroke="#fff" stroke-width="1.4"/>'},
        step_functions: {bg: app, glyph: '<rect x="9.5" y="4.5" width="5" height="3.5" rx="0.8" fill="#fff"/><rect x="4.5" y="15.5" width="5" height="3.5" rx="0.8" fill="none" stroke="#fff" stroke-width="1.4"/><rect x="14.5" y="15.5" width="5" height="3.5" rx="0.8" fill="none" stroke="#fff" stroke-width="1.4"/><path d="M12 8v3.5M7 15.5v-4h10v4" fill="none" stroke="#fff" stroke-width="1.5"/>'},
        cloudwatch: {bg: app, glyph: '<path d="M4.5 12s3-5 7.5-5 7.5 5 7.5 5-3 5-7.5 5-7.5-5-7.5-5z" fill="none" stroke="#fff" stroke-width="1.6"/><circle cx="12" cy="12" r="2.3" fill="#fff"/>'},
        waf: {bg: sec, glyph: '<path d="M12 4.5l6.5 2.5v4.8c0 3.7-2.6 6.4-6.5 7.7-3.9-1.3-6.5-4-6.5-7.7V7z" fill="none" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/><path d="M8.5 11.5h7M12 8.5v6" stroke="#fff" stroke-width="1.5" stroke-linecap="round"/>'},
        cognito: {bg: sec, glyph: '<circle cx="12" cy="8.5" r="2.8" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M6.8 18c.6-2.9 2.6-4.5 5.2-4.5s4.6 1.6 5.2 4.5" fill="none" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        iam: {bg: sec, glyph: '<circle cx="9.2" cy="12" r="3" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M12.2 12h7.3M16.5 12v2.6M19 12v2" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        kms: {bg: sec, glyph: '<rect x="6.5" y="11" width="11" height="8" rx="1.5" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M9 11V8.5a3 3 0 0 1 6 0V11" fill="none" stroke="#fff" stroke-width="1.6"/>'},
        secrets_manager: {bg: sec, glyph: '<rect x="6.5" y="11" width="11" height="8" rx="1.5" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M9 11V8.5a3 3 0 0 1 6 0V11" fill="none" stroke="#fff" stroke-width="1.6"/>'},
        kinesis: {bg: net, glyph: '<path d="M4.5 8c4 0 5 4 15 4M4.5 12h15M4.5 16c4 0 5-4 15-4" fill="none" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        codepipeline: {bg: gen, glyph: '<circle cx="6.5" cy="12" r="2" fill="#fff"/><circle cx="12" cy="12" r="2" fill="#fff"/><circle cx="17.5" cy="12" r="2" fill="#fff"/><path d="M8.5 12h1.5M14 12h1.5" stroke="#fff" stroke-width="1.8"/>'},
        codebuild: {bg: gen, glyph: '<path d="M7 16l4-8 4 8M8.5 13.2h5" fill="none" stroke="#fff" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>'},
        users: {bg: gen, glyph: '<circle cx="9.5" cy="9" r="2.4" fill="none" stroke="#fff" stroke-width="1.5"/><path d="M5 17.5c.5-2.4 2.1-3.8 4.5-3.8s4 1.4 4.5 3.8" fill="none" stroke="#fff" stroke-width="1.5" stroke-linecap="round"/><circle cx="15.5" cy="9.5" r="1.9" fill="none" stroke="#fff" stroke-width="1.4"/><path d="M15.5 13.7c1.8 0 3.1 1.1 3.6 3.2" fill="none" stroke="#fff" stroke-width="1.4" stroke-linecap="round"/>'},
        user: {bg: gen, glyph: '<circle cx="12" cy="8.5" r="2.8" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M6.8 18c.6-2.9 2.6-4.5 5.2-4.5s4.6 1.6 5.2 4.5" fill="none" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'},
        client: {bg: gen, glyph: '<rect x="5" y="6" width="14" height="9.5" rx="1.4" fill="none" stroke="#fff" stroke-width="1.6"/><path d="M3.5 18h17" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>'}
      };
      if(map[key]) return map[key];
      const tag = (key || "aws").replace(/_/g, "").slice(0, 3).toUpperCase();
      return {bg: gen, glyph: '<text x="12" y="15.5" text-anchor="middle" fill="#fff" font-size="7.5" font-weight="700" font-family="system-ui,sans-serif">' + escapeXmlAttr(tag) + "</text>"};
    }

    function safeImageHref(raw){
      const s = String(raw || "").trim();
      if(/^data:image\/(svg\+xml|png|jpeg|webp);/i.test(s) && s.length < 200000) return s;
      return "";
    }

    const parts = [];
    // Render vertices first (containers/parents appear earlier in mxGraphModel)
    for(const v of vertices){
      const b = absPos.get(v.id);
      if(!b) continue;
      const sm = v.styleMap;
      const isTextOnly = sm.text === "1" || sm._shape === "text";
      const fill = safeSvgColor(sm.fillColor, isTextOnly ? "none" : "#ffffff");
      const stroke = safeSvgColor(sm.strokeColor, isTextOnly ? "none" : "#334155");
      const strokeW = Math.max(0.5, parseFloat(sm.strokeWidth || "1.5") || 1.5);
      const dashed = sm.dashed === "1" ? ' stroke-dasharray="6 4"' : "";
      const opVal = sm.opacity !== undefined ? parseFloat(sm.opacity) : NaN;
      const opacity = Number.isFinite(opVal) ? (' opacity="' + Math.max(0, Math.min(1, opVal / 100)) + '"') : "";
      const fontColor = safeSvgColor(sm.fontColor, "#0f172a");
      const fontSize = Math.max(9, Math.min(36, parseFloat(sm.fontSize || "13") || 13));
      const fontStyleBits = parseInt(sm.fontStyle || "0", 10) || 0;
      const fontWeight = (fontStyleBits & 1) ? "700" : (sm.swimlane === "1" ? "700" : "500");
      const fontStyleCss = (fontStyleBits & 2) ? ' font-style="italic"' : "";
      const shape = (sm.shape || sm._shape || "").toLowerCase();
      const lines = stripHtmlLabelLines(v.value);
      const labelPlain = lines.join(" ").slice(0, 140);

      const isAwsGroup = shape === "mxgraph.aws4.group" || !!sm.grIcon;
      const cloudIcon = !isAwsGroup ? normalizeCloudIcon(sm) : null;
      const awsKey = cloudIcon ? cloudIcon.key : "";
      const imgHref = (shape === "image" || sm.image) ? safeImageHref(sm.image) : "";

      let shapeMarkup = "";
      if(isTextOnly){
        shapeMarkup = '<rect x="' + b.x + '" y="' + b.y + '" width="' + b.width + '" height="' + b.height + '" fill="transparent" stroke="none"/>';
      } else if(isAwsGroup){
        const gr = String(sm.grIcon || "").toLowerCase();
        let gColor = stroke !== "none" ? stroke : "#232F3E";
        let gDash = dashed;
        let gFill = fill !== "#ffffff" ? fill : "none";
        let gBadge = "AWS";
        if(gr.indexOf("vpc") >= 0){ gColor = stroke !== "#334155" ? stroke : "#8C4FFF"; gBadge = "VPC"; }
        else if(gr.indexOf("public_subnet") >= 0){ gColor = stroke !== "#334155" ? stroke : "#3F8624"; gFill = fill !== "#ffffff" ? fill : "#F2F8F0"; gBadge = "PUB"; }
        else if(gr.indexOf("private_subnet") >= 0){ gColor = stroke !== "#334155" ? stroke : "#007CBC"; gFill = fill !== "#ffffff" ? fill : "#EBF6FC"; gBadge = "PRV"; }
        else if(gr.indexOf("availability_zone") >= 0){ gColor = stroke !== "#334155" ? stroke : "#007CBC"; gDash = ' stroke-dasharray="6 4"'; gBadge = "AZ"; }
        else if(gr.indexOf("region") >= 0){ gColor = stroke !== "#334155" ? stroke : "#007CBC"; gDash = ' stroke-dasharray="6 4"'; gBadge = "REG"; }
        else if(gr.indexOf("security") >= 0){ gColor = stroke !== "#334155" ? stroke : "#DD344C"; gDash = ' stroke-dasharray="4 3"'; gBadge = "SG"; }
        else if(gr.indexOf("auto_scaling") >= 0){ gColor = stroke !== "#334155" ? stroke : "#ED7100"; gDash = ' stroke-dasharray="5 3"'; gBadge = "ASG"; }
        shapeMarkup = '<rect x="' + b.x + '" y="' + b.y + '" width="' + b.width + '" height="' + b.height + '" rx="6" fill="' + escapeXmlAttr(gFill) + '" stroke="' + escapeXmlAttr(gColor) + '" stroke-width="' + Math.max(1.5, strokeW) + '"' + gDash + '/>' +
          '<rect x="' + b.x + '" y="' + b.y + '" width="34" height="24" rx="4" fill="' + escapeXmlAttr(gColor) + '"/>' +
          '<text x="' + (b.x + 17) + '" y="' + (b.y + 15.5) + '" text-anchor="middle" fill="#fff" font-size="9.5" font-weight="700" font-family="system-ui,sans-serif">' + escapeXmlAttr(gBadge) + "</text>";
      } else if(cloudIcon){
        const meta = cloudIconMeta(cloudIcon.vendor, cloudIcon.key);
        const tileBg = (sm.fillColor && sm.fillColor !== "none" && sm.fillColor.toLowerCase() !== "#ffffff") ? safeSvgColor(sm.fillColor, meta.bg) : meta.bg;
        const iconSize = Math.min(b.width, b.height);
        const ix = b.x + (b.width - iconSize) / 2;
        const iy = b.y + (b.height - iconSize) / 2;
        const scale = (iconSize * 0.78) / 24;
        const gx = ix + (iconSize - 24 * scale) / 2;
        const gy = iy + (iconSize - 24 * scale) / 2;
        shapeMarkup = '<rect x="' + ix.toFixed(1) + '" y="' + iy.toFixed(1) + '" width="' + iconSize.toFixed(1) + '" height="' + iconSize.toFixed(1) + '" rx="8" fill="' + escapeXmlAttr(tileBg) + '" stroke="#ffffff" stroke-width="1.5"/>' +
          '<g transform="translate(' + gx.toFixed(1) + "," + gy.toFixed(1) + ") scale(" + scale.toFixed(3) + ')">' + meta.glyph + "</g>";
      } else if(imgHref){
        shapeMarkup = '<image href="' + escapeXmlAttr(imgHref) + '" x="' + b.x + '" y="' + b.y + '" width="' + b.width + '" height="' + b.height + '" preserveAspectRatio="xMidYMid meet"/>';
      } else if(shape === "cloud" || sm.cloud === "1"){
        const x = b.x, y = b.y, w = b.width, h = b.height;
        const dPath = "M " + (x + w * 0.25) + " " + (y + h * 0.28) +
          " C " + (x + w * 0.05) + " " + (y + h * 0.28) + " " + (x + w * 0.02) + " " + (y + h * 0.56) + " " + (x + w * 0.16) + " " + (y + h * 0.68) +
          " C " + (x + w * 0.08) + " " + (y + h * 0.88) + " " + (x + w * 0.34) + " " + (y + h * 0.96) + " " + (x + w * 0.48) + " " + (y + h * 0.85) +
          " C " + (x + w * 0.62) + " " + (y + h * 0.98) + " " + (x + w * 0.88) + " " + (y + h * 0.88) + " " + (x + w * 0.84) + " " + (y + h * 0.68) +
          " C " + (x + w * 0.98) + " " + (y + h * 0.56) + " " + (x + w * 0.94) + " " + (y + h * 0.24) + " " + (x + w * 0.74) + " " + (y + h * 0.24) +
          " C " + (x + w * 0.68) + " " + (y + h * 0.04) + " " + (x + w * 0.34) + " " + (y + h * 0.04) + " " + (x + w * 0.25) + " " + (y + h * 0.28) + " Z";
        shapeMarkup = '<path d="' + dPath + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>';
      } else if(shape === "ellipse" || sm.ellipse === "1"){
        shapeMarkup = '<ellipse cx="' + (b.x + b.width / 2) + '" cy="' + (b.y + b.height / 2) + '" rx="' + (b.width / 2) + '" ry="' + (b.height / 2) + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>';
      } else if(shape === "rhombus" || shape === "diamond" || sm.rhombus === "1"){
        const cx = b.x + b.width / 2, cy = b.y + b.height / 2;
        const pts = cx + "," + b.y + " " + (b.x + b.width) + "," + cy + " " + cx + "," + (b.y + b.height) + " " + b.x + "," + cy;
        shapeMarkup = '<polygon points="' + pts + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>';
      } else if(shape === "cylinder" || shape === "cylinder3" || sm.cylinder === "1"){
        const ry = Math.min(12, b.height * 0.2);
        const rx = b.width / 2;
        const x1 = b.x, x2 = b.x + b.width, y1 = b.y + ry, y2 = b.y + b.height - ry;
        const dPath = "M " + x1 + " " + y1 + " A " + rx + " " + ry + " 0 0 1 " + x2 + " " + y1 +
          " L " + x2 + " " + y2 + " A " + rx + " " + ry + " 0 0 1 " + x1 + " " + y2 + " Z";
        const topArc = "M " + x1 + " " + y1 + " A " + rx + " " + ry + " 0 0 0 " + x2 + " " + y1;
        shapeMarkup = '<path d="' + dPath + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>' +
          '<path d="' + topArc + '" fill="none" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"/>';
      } else if(shape === "hexagon" || sm.hexagon === "1"){
        const inset = Math.min(20, b.width * 0.22);
        const cy = b.y + b.height / 2;
        const pts = (b.x + inset) + "," + b.y + " " + (b.x + b.width - inset) + "," + b.y + " " + (b.x + b.width) + "," + cy + " " +
          (b.x + b.width - inset) + "," + (b.y + b.height) + " " + (b.x + inset) + "," + (b.y + b.height) + " " + b.x + "," + cy;
        shapeMarkup = '<polygon points="' + pts + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>';
      } else if(shape === "parallelogram" || sm.parallelogram === "1"){
        const slant = Math.min(20, b.width * 0.18);
        const pts = (b.x + slant) + "," + b.y + " " + (b.x + b.width) + "," + b.y + " " + (b.x + b.width - slant) + "," + (b.y + b.height) + " " + b.x + "," + (b.y + b.height);
        shapeMarkup = '<polygon points="' + pts + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>';
      } else if(shape === "swimlane" || sm.swimlane === "1"){
        const startSize = Math.min(b.height, parseFloat(sm.startSize || "28") || 28);
        const rx = sm.rounded === "1" ? 8 : 2;
        shapeMarkup = '<rect x="' + b.x + '" y="' + b.y + '" width="' + b.width + '" height="' + b.height + '" rx="' + rx + '" fill="#ffffff" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>' +
          '<rect x="' + b.x + '" y="' + b.y + '" width="' + b.width + '" height="' + startSize + '" rx="' + rx + '" fill="' + escapeXmlAttr(fill === "#ffffff" ? "#f1f5f9" : fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"/>';
      } else if(shape === "note" || sm.note === "1"){
        const fold = Math.min(16, b.width * 0.2, b.height * 0.25);
        const x1 = b.x, y1 = b.y, x2 = b.x + b.width, y2 = b.y + b.height;
        const dPath = "M " + x1 + " " + y1 + " L " + (x2 - fold) + " " + y1 + " L " + x2 + " " + (y1 + fold) + " L " + x2 + " " + y2 + " L " + x1 + " " + y2 + " Z";
        const foldPath = "M " + (x2 - fold) + " " + y1 + " L " + (x2 - fold) + " " + (y1 + fold) + " L " + x2 + " " + (y1 + fold);
        shapeMarkup = '<path d="' + dPath + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>' +
          '<path d="' + foldPath + '" fill="none" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"/>';
      } else {
        const rx = sm.rounded === "1" ? Math.min(12, b.height * 0.22, parseFloat(sm.arcSize || "8") || 8) : 2;
        shapeMarkup = '<rect x="' + b.x + '" y="' + b.y + '" width="' + b.width + '" height="' + b.height + '" rx="' + rx + '" fill="' + escapeXmlAttr(fill) + '" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '"' + dashed + '/>';
      }

      let textMarkup = "";
      if(lines.length > 0){
        const isBottomLabel = sm.verticalLabelPosition === "bottom" || !!awsKey;
        const wrapW = isBottomLabel ? Math.max(115, b.width + 44) : Math.max(40, b.width);
        const wrapped = wrapSvgLines(lines, wrapW, fontSize);
        const lineHeight = fontSize * 1.28;
        const isSwim = shape === "swimlane" || sm.swimlane === "1";
        const isCyl = shape === "cylinder" || shape === "cylinder3" || sm.cylinder === "1";
        const cylTop = isCyl ? Math.min(20, b.height * 0.32) : 0;
        const startSize = isSwim ? Math.min(b.height, parseFloat(sm.startSize || "28") || 28) : (b.height - cylTop);
        const align = isAwsGroup ? "left" : (isBottomLabel ? "center" : (sm.align || "center").toLowerCase());
        const anchor = align === "left" ? "start" : (align === "right" ? "end" : "middle");
        const tx = isAwsGroup ? (b.x + 42) : (align === "left" ? (b.x + 10) : (align === "right" ? (b.x + b.width - 10) : (b.x + b.width / 2)));
        const totalH = wrapped.length * lineHeight;
        let tyStart = b.y + cylTop + (startSize - totalH) / 2 + fontSize * 0.85;
        if(isAwsGroup) tyStart = b.y + 16;
        else if(isBottomLabel) tyStart = b.y + b.height + 6 + fontSize * 0.85;
        else if(!isSwim && sm.verticalAlign === "top") tyStart = b.y + 8 + fontSize * 0.85;
        else if(!isSwim && sm.verticalAlign === "bottom") tyStart = b.y + b.height - totalH - 6 + fontSize * 0.85;
        const labelWeight = isAwsGroup ? "700" : (isBottomLabel ? "600" : fontWeight);
        const tspans = wrapped.map(function(ln, idx){
          return '<tspan x="' + tx + '" y="' + (tyStart + idx * lineHeight).toFixed(1) + '">' + escapeXmlAttr(ln) + "</tspan>";
        }).join("");
        textMarkup = '<text text-anchor="' + anchor + '" fill="' + escapeXmlAttr(fontColor) + '" font-size="' + fontSize + '" font-weight="' + labelWeight + '"' + fontStyleCss + ' font-family="system-ui,-apple-system,Segoe UI,Roboto,sans-serif">' + tspans + "</text>";
      }

      parts.push('<g data-drawio-diagram-id="' + escapeXmlAttr(diagramId) + '" data-drawio-cell-id="' + escapeXmlAttr(v.id) + '" data-drawio-label="' + escapeXmlAttr(labelPlain) + '"' + opacity + ">" + shapeMarkup + textMarkup + "</g>");
    }

    // Render edges
    for(const e of edges){
      const sm = e.styleMap;
      const stroke = safeSvgColor(sm.strokeColor, "#475569");
      const strokeW = Math.max(1, parseFloat(sm.strokeWidth || "1.6") || 1.6);
      const dashed = sm.dashed === "1" ? ' stroke-dasharray="6 4"' : "";
      const srcBox = e.source ? absPos.get(e.source) : null;
      const tgtBox = e.target ? absPos.get(e.target) : null;
      const midPts = (e.geom && Array.isArray(e.geom.points)) ? e.geom.points.slice() : [];

      let startPt = e.geom && e.geom.sourcePoint ? {x: e.geom.sourcePoint.x, y: e.geom.sourcePoint.y} : null;
      let endPt = e.geom && e.geom.targetPoint ? {x: e.geom.targetPoint.x, y: e.geom.targetPoint.y} : null;

      if(srcBox && !startPt){
        const ex = parseFloat(sm.exitX), ey = parseFloat(sm.exitY);
        if(Number.isFinite(ex) && Number.isFinite(ey)){
          startPt = {x: srcBox.x + srcBox.width * ex, y: srcBox.y + srcBox.height * ey};
        } else {
          const nextRef = midPts.length ? midPts[0] : (endPt || (tgtBox ? {x: tgtBox.x + tgtBox.width / 2, y: tgtBox.y + tgtBox.height / 2} : null));
          startPt = nextRef ? rectBorderPoint(srcBox, nextRef.x, nextRef.y) : {x: srcBox.x + srcBox.width / 2, y: srcBox.y + srcBox.height / 2};
        }
      }
      if(tgtBox && !endPt){
        const nx = parseFloat(sm.entryX), ny = parseFloat(sm.entryY);
        if(Number.isFinite(nx) && Number.isFinite(ny)){
          endPt = {x: tgtBox.x + tgtBox.width * nx, y: tgtBox.y + tgtBox.height * ny};
        } else {
          const prevRef = midPts.length ? midPts[midPts.length - 1] : (startPt || (srcBox ? {x: srcBox.x + srcBox.width / 2, y: srcBox.y + srcBox.height / 2} : null));
          endPt = prevRef ? rectBorderPoint(tgtBox, prevRef.x, prevRef.y) : {x: tgtBox.x + tgtBox.width / 2, y: tgtBox.y + tgtBox.height / 2};
        }
      }
      if(!startPt || !endPt) continue;

      const pts = [startPt].concat(midPts, [endPt]);
      let pathD = "";
      const isOrtho = String(sm.edgeStyle || "").toLowerCase().indexOf("orthogonal") >= 0 || String(sm.edgeStyle || "").toLowerCase().indexOf("elbow") >= 0;
      if(pts.length === 2 && isOrtho && Math.abs(pts[0].x - pts[1].x) > 4 && Math.abs(pts[0].y - pts[1].y) > 4){
        const mx = (pts[0].x + pts[1].x) / 2;
        pathD = "M " + pts[0].x.toFixed(1) + " " + pts[0].y.toFixed(1) + " L " + mx.toFixed(1) + " " + pts[0].y.toFixed(1) + " L " + mx.toFixed(1) + " " + pts[1].y.toFixed(1) + " L " + pts[1].x.toFixed(1) + " " + pts[1].y.toFixed(1);
      } else if(sm.curved === "1" && pts.length === 3){
        pathD = "M " + pts[0].x.toFixed(1) + " " + pts[0].y.toFixed(1) + " Q " + pts[1].x.toFixed(1) + " " + pts[1].y.toFixed(1) + " " + pts[2].x.toFixed(1) + " " + pts[2].y.toFixed(1);
      } else {
        pathD = pts.map(function(p, idx){ return (idx === 0 ? "M " : "L ") + p.x.toFixed(1) + " " + p.y.toFixed(1); }).join(" ");
      }

      const endArrow = (sm.endArrow || "classic").toLowerCase();
      const startArrow = (sm.startArrow || "none").toLowerCase();
      const markerEndAttr = endArrow !== "none" ? (' marker-end="url(#' + ensureArrowMarker(endArrow, stroke, false) + ')"') : "";
      const markerStartAttr = startArrow !== "none" ? (' marker-start="url(#' + ensureArrowMarker(startArrow, stroke, true) + ')"') : "";

      const childLabelCell = edgeLabelsByParent.get(e.id);
      const rawEdgeVal = e.value || (childLabelCell ? childLabelCell.value : "");
      const labelLines = stripHtmlLabelLines(rawEdgeVal);
      const labelPlain = labelLines.join(" ").slice(0, 140);

      let labelMarkup = "";
      if(labelLines.length > 0){
        const midIdx = Math.floor(pts.length / 2);
        const pA = pts[Math.max(0, midIdx - 1)];
        const pB = pts[Math.min(pts.length - 1, midIdx)];
        const lx = (pA.x + pB.x) / 2;
        const ly = (pA.y + pB.y) / 2;
        const text = labelLines.join(" ");
        const bw = Math.max(28, text.length * 6.8 + 12);
        const bh = 20;
        labelMarkup = '<rect x="' + (lx - bw / 2).toFixed(1) + '" y="' + (ly - bh / 2).toFixed(1) + '" width="' + bw.toFixed(1) + '" height="' + bh + '" rx="4" fill="#ffffff" fill-opacity="0.92" stroke="#e2e8f0" stroke-width="1"/>' +
          '<text x="' + lx.toFixed(1) + '" y="' + (ly + 4).toFixed(1) + '" text-anchor="middle" fill="' + escapeXmlAttr(safeSvgColor(sm.fontColor, "#334155")) + '" font-size="11" font-weight="600" font-family="system-ui,-apple-system,Segoe UI,Roboto,sans-serif">' + escapeXmlAttr(text) + "</text>";
      }

      parts.push('<g data-drawio-diagram-id="' + escapeXmlAttr(diagramId) + '" data-drawio-cell-id="' + escapeXmlAttr(e.id) + '" data-drawio-label="' + escapeXmlAttr(labelPlain || "Edge") + '">' +
        '<path d="' + pathD + '" fill="none" stroke="transparent" stroke-width="12"/>' +
        '<path d="' + pathD + '" fill="none" stroke="' + escapeXmlAttr(stroke) + '" stroke-width="' + strokeW + '" stroke-linecap="round" stroke-linejoin="round"' + dashed + markerStartAttr + markerEndAttr + "/>" +
        labelMarkup + "</g>");
    }

    return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="' + vx + " " + vy + " " + vw + " " + vh + '" width="' + vw + '" height="' + vh + '" role="img" aria-label="' + escapeXmlAttr(page.name || diagramId || "draw.io diagram") + '">' +
      "<defs>" + defs.join("") + "</defs>" +
      parts.join("") +
      "</svg>";
  }

  function extractInlineDrawioXml(container){
    if(!container) return "";
    // 1. Standard draw.io .mxgraph data-mxgraph='{"xml":"..."}'
    const mxAttr = typeof container.getAttribute === "function" ? container.getAttribute("data-mxgraph") : "";
    if(mxAttr){
      try {
        const parsed = JSON.parse(mxAttr);
        if(parsed && typeof parsed.xml === "string" && parsed.xml.trim()){
          return parsed.xml.trim();
        }
      } catch {}
    }
    // 2. <script type="application/xml"> or <script type="text/xml"> or .drawio-xml inside container
    if(typeof container.querySelector === "function"){
      const scriptEl = container.querySelector('script[type="application/xml"], script[type="text/xml"], script.drawio-xml');
      if(scriptEl && scriptEl.textContent && scriptEl.textContent.trim()){
        return scriptEl.textContent.trim();
      }
      const tmplEl = container.querySelector("template");
      if(tmplEl && tmplEl.innerHTML && tmplEl.innerHTML.indexOf("<mx") >= 0){
        return tmplEl.innerHTML.trim();
      }
      const rawMx = container.querySelector("mxfile, mxGraphModel, mxgraphmodel");
      if(rawMx && rawMx.outerHTML){
        if(rawMx.style) rawMx.style.display = "none";
        return rawMx.outerHTML.trim();
      }
    }
    return "";
  }

  async function renderDrawioContainer(entry){
    if(!entry || !entry.container) return;
    ensureDrawioStyles();
    const pages = await parseDrawioPages(entry.xml);
    entry.pages = pages;
    if(entry.pageIndex >= pages.length) entry.pageIndex = 0;

    let frameEl = entry.frameEl;
    if(!frameEl){
      frameEl = document.createElement("div");
      frameEl.className = "interplan-drawio-frame";
      frameEl.setAttribute("data-interplan-drawio-rendered", "true");
      entry.container.appendChild(frameEl);
      entry.frameEl = frameEl;
    }
    frameEl.innerHTML = "";

    const bar = document.createElement("div");
    bar.className = "interplan-drawio-bar";
    bar.setAttribute("data-interplan-drawio-ui", "true");

    const titleWrap = document.createElement("span");
    titleWrap.className = "interplan-drawio-title";
    const titleText = document.createElement("span");
    titleText.textContent = entry.title || entry.id;
    titleWrap.appendChild(titleText);
    const badge = document.createElement("span");
    badge.className = "interplan-drawio-badge";
    badge.textContent = "draw.io";
    titleWrap.appendChild(badge);
    bar.appendChild(titleWrap);

    if(pages.length > 1){
      const tabs = document.createElement("div");
      tabs.className = "interplan-drawio-tabs";
      pages.forEach(function(p, idx){
        const tb = document.createElement("button");
        tb.type = "button";
        tb.className = "interplan-drawio-btn" + (idx === entry.pageIndex ? " active" : "");
        tb.textContent = p.name || ("Page " + (idx + 1));
        tb.onclick = function(){
          entry.pageIndex = idx;
          renderDrawioContainer(entry);
        };
        tabs.appendChild(tb);
      });
      bar.appendChild(tabs);
    }

    const viewport = document.createElement("div");
    viewport.className = "interplan-drawio-viewport";

    const zoomOut = document.createElement("button");
    zoomOut.type = "button";
    zoomOut.className = "interplan-drawio-btn";
    zoomOut.textContent = "−";
    zoomOut.title = "Zoom out";
    const zoomReset = document.createElement("button");
    zoomReset.type = "button";
    zoomReset.className = "interplan-drawio-btn";
    zoomReset.textContent = Math.round(entry.zoom * 100) + "%";
    zoomReset.title = "Reset zoom";
    const zoomIn = document.createElement("button");
    zoomIn.type = "button";
    zoomIn.className = "interplan-drawio-btn";
    zoomIn.textContent = "+";
    zoomIn.title = "Zoom in";

    function applyZoom(next){
      entry.zoom = Math.max(0.4, Math.min(2.5, next));
      zoomReset.textContent = Math.round(entry.zoom * 100) + "%";
      const svg = viewport.querySelector("svg");
      if(svg && svg.style){
        svg.style.transform = entry.zoom === 1 ? "" : ("scale(" + entry.zoom.toFixed(2) + ")");
      }
    }
    zoomOut.onclick = function(){ applyZoom(entry.zoom - 0.15); };
    zoomReset.onclick = function(){ applyZoom(1); };
    zoomIn.onclick = function(){ applyZoom(entry.zoom + 0.15); };
    bar.appendChild(zoomOut);
    bar.appendChild(zoomReset);
    bar.appendChild(zoomIn);

    const editBtn = document.createElement("button");
    editBtn.type = "button";
    editBtn.className = "interplan-drawio-btn primary";
    editBtn.textContent = "Edit in draw.io";
    editBtn.onclick = function(){
      postToParent({
        type: "interplan:openDrawioEditor",
        diagramId: entry.id,
        title: entry.title || entry.id,
        xml: entry.xml,
        selector: selectorFor(entry.container)
      });
    };
    bar.appendChild(editBtn);
    frameEl.appendChild(bar);

    if(!pages.length){
      const err = document.createElement("div");
      err.className = "interplan-drawio-error";
      err.textContent = entry.error || "Could not parse draw.io XML diagram.";
      viewport.appendChild(err);
    } else {
      viewport.innerHTML = renderDrawioPageToSvgString(pages[entry.pageIndex], entry.id);
      applyZoom(entry.zoom);
    }
    frameEl.appendChild(viewport);
  }

  function handleDrawioSrcLoaded(diagramId, xml, errMsg){
    const entry = drawioRegistry.get(diagramId);
    if(!entry) return;
    if(errMsg){
      entry.error = errMsg;
      entry.xml = "";
    } else {
      entry.error = "";
      entry.xml = xml;
    }
    renderDrawioContainer(entry);
  }

  function updateDrawioDiagramXml(diagramId, xml){
    const entry = drawioRegistry.get(diagramId);
    if(!entry) return;
    entry.xml = xml;
    entry.error = "";
    renderDrawioContainer(entry);
  }

  function initDrawioDiagrams(){
    if(typeof document === "undefined" || typeof document.querySelectorAll !== "function") return;
    // Auto-wrap bare <mxfile> tags pasted directly in HTML body
    const bareMxFiles = Array.from(document.querySelectorAll("mxfile"));
    for(const mx of bareMxFiles){
      if(!mx || (mx.closest && mx.closest("[data-interplan-drawio], .interplan-drawio, .mxgraph"))) continue;
      if(!mx.parentNode || typeof document.createElement !== "function") continue;
      const wrapper = document.createElement("div");
      wrapper.className = "interplan-drawio";
      const bareId = (mx.getAttribute("id") || "").trim() || ("drawio-" + (++drawioAutoSeq));
      wrapper.setAttribute("data-interplan-drawio", bareId);
      const bareTitle = (mx.getAttribute("name") || mx.getAttribute("data-title") || bareId).trim();
      if(bareTitle) wrapper.setAttribute("data-title", bareTitle);
      mx.parentNode.insertBefore(wrapper, mx);
      wrapper.appendChild(mx);
      if(mx.style) mx.style.display = "none";
    }
    const nodes = Array.from(document.querySelectorAll("[data-interplan-drawio], .interplan-drawio, .mxgraph[data-mxgraph], [data-drawio-src]"));
    for(const el of nodes){
      if(!el || el.getAttribute("data-interplan-drawio-init") === "true") continue;
      el.setAttribute("data-interplan-drawio-init", "true");
      const rawId = (el.getAttribute("data-interplan-drawio") || el.id || "").trim();
      const id = rawId || ("drawio-" + (++drawioAutoSeq));
      const title = (el.getAttribute("data-title") || el.getAttribute("aria-label") || id).trim();
      const inlineXml = extractInlineDrawioXml(el);
      const src = (el.getAttribute("data-drawio-src") || "").trim();
      const entry = {
        id: id,
        title: title,
        container: el,
        xml: inlineXml,
        src: src,
        pages: [],
        pageIndex: 0,
        zoom: 1,
        error: "",
        frameEl: null
      };
      drawioRegistry.set(id, entry);
      if(inlineXml){
        renderDrawioContainer(entry);
      } else if(src){
        postToParent({type: "interplan:fetchDrawioSrc", diagramId: id, src: src});
      }
    }
  }

  window.interplan = {
    key: key,
    queuePrompt: queuePrompt,
    setDocumentMeta: setDocumentMeta,
    buildDomSnapshot: buildDomSnapshot,
    collectStructuredInputs: collectStructuredInputs,
    commitStructuredInputs: commitStructuredInputs,
    discoverRevisions: discoverRevisions,
    revealRevision: revealRevision,
    extractTableTargetMeta: extractTableTargetMeta,
    parseDrawioPages: parseDrawioPages,
    renderDrawioPageToSvgString: renderDrawioPageToSvgString,
    initDrawioDiagrams: initDrawioDiagrams
  };

  function initReport(){
    applyAnnotateState(annotate);
    reportDocumentMeta();
    discoverRevisions();
    initDrawioDiagrams();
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
