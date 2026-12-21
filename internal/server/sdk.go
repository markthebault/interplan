package server

import (
	"bytes"
	"strconv"
)

func injectSDK(data []byte, key string) []byte {
	script := buildSDKScript(key)
	idx := findBodyCloseIndex(data)
	if idx < 0 {
		out := make([]byte, 0, len(data)+len(script))
		out = append(out, data...)
		out = append(out, script...)
		return out
	}
	out := make([]byte, 0, len(data)+len(script))
	out = append(out, data[:idx]...)
	out = append(out, script...)
	out = append(out, data[idx:]...)
	return out
}

// findBodyCloseIndex scans HTML bytes with a pure-Go scanner that skips
// HTML comments, <script>...</script> blocks, <style>...</style> blocks,
// and quoted tag attributes, returning the byte offset of the last real
// closing </body> tag (case-insensitive) or -1 if none is present.
func findBodyCloseIndex(data []byte) int {
	lastIdx := -1
	n := len(data)
	for i := 0; i < n; {
		lt := bytes.IndexByte(data[i:], '<')
		if lt < 0 {
			break
		}
		i += lt

		// HTML comment: <!-- ... -->
		if i+4 <= n && data[i+1] == '!' && data[i+2] == '-' && data[i+3] == '-' {
			if i+4 < n && data[i+4] == '>' {
				i += 5
				continue
			}
			if i+5 < n && data[i+4] == '-' && data[i+5] == '>' {
				i += 6
				continue
			}
			end := bytes.Index(data[i+4:], []byte("-->"))
			if end < 0 {
				break
			}
			i = i + 4 + end + 3
			continue
		}

		// Declaration or processing instruction: <!...> or <?...>
		if i+1 < n && (data[i+1] == '!' || data[i+1] == '?') {
			gt := bytes.IndexByte(data[i+2:], '>')
			if gt < 0 {
				break
			}
			i = i + 2 + gt + 1
			continue
		}

		// Closing tag: </name ...>
		if i+2 < n && data[i+1] == '/' {
			nameStart := i + 2
			j := nameStart
			for j < n && isASCIIAlphaNum(data[j]) {
				j++
			}
			tagName := data[nameStart:j]
			if len(tagName) == 0 {
				i++
				continue
			}
			k := j
			for k < n && isHTMLSpace(data[k]) {
				k++
			}
			if k < n && data[k] == '>' {
				if asciiEqualFold(tagName, "body") {
					lastIdx = i
				}
				i = k + 1
				continue
			}
			// Advance past malformed closing tag to next '>'
			gt := bytes.IndexByte(data[k:], '>')
			if gt < 0 {
				break
			}
			i = k + gt + 1
			continue
		}

		// Opening tag: <name ...>
		if i+1 < n && isASCIILetter(data[i+1]) {
			nameStart := i + 1
			j := nameStart
			for j < n && (isASCIIAlphaNum(data[j]) || data[j] == '-' || data[j] == ':') {
				j++
			}
			tagName := data[nameStart:j]
			tagEnd := scanTagEnd(data, j)
			if asciiEqualFold(tagName, "script") {
				i = scanRawTextEnd(data, tagEnd, "script")
				continue
			}
			if asciiEqualFold(tagName, "style") {
				i = scanRawTextEnd(data, tagEnd, "style")
				continue
			}
			i = tagEnd
			continue
		}

		// Stray '<' in text content
		i++
	}
	return lastIdx
}

func scanTagEnd(data []byte, start int) int {
	n := len(data)
	var quote byte
	for i := start; i < n; i++ {
		c := data[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '>' {
			return i + 1
		}
	}
	return n
}

func scanRawTextEnd(data []byte, start int, tag string) int {
	n := len(data)
	tlen := len(tag)
	for i := start; i < n; {
		lt := bytes.IndexByte(data[i:], '<')
		if lt < 0 {
			return n
		}
		i += lt
		if i+2+tlen <= n && data[i+1] == '/' && asciiEqualFold(data[i+2:i+2+tlen], tag) {
			after := i + 2 + tlen
			if after == n {
				return n
			}
			c := data[after]
			if c == '>' {
				return after + 1
			}
			if isHTMLSpace(c) || c == '/' {
				gt := bytes.IndexByte(data[after:], '>')
				if gt < 0 {
					return n
				}
				return after + gt + 1
			}
		}
		i++
	}
	return n
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIAlphaNum(b byte) bool {
	return isASCIILetter(b) || (b >= '0' && b <= '9')
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func asciiEqualFold(b []byte, lower string) bool {
	if len(b) != len(lower) {
		return false
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

func buildSDKScript(key string) []byte {
	return []byte(`<script data-interplan-sdk="true">
(function(){
  const key = ` + strconv.Quote(key) + `;
  const MAX_TITLE_LEN = 120;
  const MAX_ICON_LEN = 8192;
  const MAX_SNAPSHOT_LEN = 12000;
  const MAX_REVISIONS = 6;
  const rawAnnotateDefault = (document.documentElement && document.documentElement.getAttribute("data-interplan-annotate") || "").trim().toLowerCase();
  const exploreDefault = rawAnnotateDefault === "off";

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

  function selectorFor(el){
    if(!el || !el.tagName) return "";
    if(el.id && document.querySelectorAll("#" + cssEscape(el.id)).length === 1){
      return "#" + cssEscape(el.id);
    }
    for(const attr of ["data-review-id", "data-testid", "data-id", "data-interplan-action", "name"]){
      const val = el.getAttribute(attr);
      if(val){
        const safe = val.replace(/\\/g, "\\\\").replace(/"/g, "\\\"");
        const sel = el.tagName.toLowerCase() + "[" + attr + "=\"" + safe + "\"]";
        if(document.querySelectorAll(sel).length === 1) return sel;
      }
    }
    const parts = [];
    let node = el;
    while(node && node.nodeType === 1 && node !== document.documentElement){
      const tag = node.tagName.toLowerCase();
      let index = 1;
      let sib = node;
      while((sib = sib.previousElementSibling)){
        if(sib.tagName.toLowerCase() === tag) index++;
      }
      parts.unshift(tag + ":nth-of-type(" + index + ")");
      node = node.parentElement;
      if(parts.length >= 6) break;
    }
    return parts.join(" > ");
  }

  function isVisibleElement(el){
    if(!el || el.nodeType !== 1) return false;
    const tag = el.tagName.toLowerCase();
    if(tag === "script" || tag === "style" || tag === "noscript" || tag === "template" || tag === "meta" || tag === "link" || tag === "head" || tag === "title"){
      return false;
    }
    if(el.closest && el.closest("script,style,noscript,template")) return false;
    if(el.hidden) return false;
    if(typeof window.getComputedStyle === "function"){
      const cs = window.getComputedStyle(el);
      if(cs){
        if(cs.display === "none" || cs.visibility === "hidden" || parseFloat(cs.opacity) === 0){
          return false;
        }
      }
      let parent = el.parentElement;
      while(parent && parent !== document.documentElement){
        if(parent.hidden) return false;
        const pcs = window.getComputedStyle(parent);
        if(pcs && (pcs.display === "none" || parseFloat(pcs.opacity) === 0)){
          return false;
        }
        parent = parent.parentElement;
      }
    }
    return true;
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
    if(prompt.send === true) normalized.send = true;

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
    const iconEl = document.querySelector('link[rel~="icon"]');
    const rawIcon = iconEl ? (iconEl.getAttribute("href") || "") : "";
    const icon = sanitizeIcon(rawIcon);
    const payload = {type: "interplan:meta", title: title};
    if(icon) payload.icon = icon;
    postToParent(payload);
  }

  function directTextFor(el){
    let out = "";
    for(const child of el.childNodes){
      if(child.nodeType === 3) out += " " + (child.nodeValue || "");
    }
    return normalizeSpace(out, 140);
  }

  function buildDomSnapshot(){
    const lines = [];
    const title = normalizeSpace(document.title || "", MAX_TITLE_LEN);
    if(title) lines.push("title: " + title);

    const root = document.body || document.documentElement;
    if(root){
      const selector = "h1,h2,h3,h4,header,nav,main,aside,footer,section,article,[data-review-id],[data-testid],[data-id],[aria-label],[role],[id]";
      const nodes = root.querySelectorAll(selector);
      const landmarks = new Set(["header", "nav", "main", "aside", "footer", "section", "article"]);
      for(const el of nodes){
        if(!isVisibleElement(el)) continue;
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
          if(!text){
            const heading = el.querySelector(":scope > h1, :scope > h2, :scope > h3, :scope > h4");
            if(heading && isVisibleElement(heading)) text = normalizeSpace(heading.innerText || heading.textContent || "", 120);
          }
        } else {
          text = normalizeSpace(el.innerText || el.textContent || "", 160);
        }
        if(text) desc += " " + text;
        if(desc === tag && landmarks.has(tag)) continue;
        lines.push(desc);
      }
    }

    const joined = lines.join("\n");
    if(joined.length <= MAX_SNAPSHOT_LEN) return joined;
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
    if(el.id){
      const lbl = document.querySelector('label[for="' + cssEscape(el.id) + '"]');
      if(lbl){
        const txt = normalizeSpace(lbl.innerText || lbl.textContent || "", 140);
        if(txt) return txt;
      }
    }
    const wrapLabel = el.closest ? el.closest("label") : null;
    if(wrapLabel){
      const clone = wrapLabel.cloneNode(true);
      clone.querySelectorAll("input,textarea,select").forEach(n => n.remove());
      const txt = normalizeSpace(clone.innerText || clone.textContent || "", 140);
      if(txt) return txt;
    }
    const aria = el.getAttribute("aria-label");
    if(aria && aria.trim()) return normalizeSpace(aria, 140);
    const labelledBy = el.getAttribute("aria-labelledby");
    if(labelledBy){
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
    if(fs){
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

  function collectStructuredInputs(){
    const root = document.body || document.documentElement;
    if(!root) return [];
    const controls = Array.from(root.querySelectorAll("input,textarea,select"));
    const byKey = new Map();
    const seenRadioNames = new Set();
    const seenCheckboxNames = new Set();
    const skipTypes = new Set(["password", "file", "hidden", "submit", "button", "reset", "image"]);

    for(const el of controls){
      if(el.disabled || !isVisibleElement(el)) continue;
      const tag = el.tagName.toLowerCase();
      if(tag === "input"){
        const type = (el.getAttribute("type") || "text").trim().toLowerCase();
        if(skipTypes.has(type)) continue;

        if(type === "radio"){
          const name = el.getAttribute("name") || "";
          if(name){
            if(seenRadioNames.has(name)) continue;
            seenRadioNames.add(name);
            const radios = controls.filter(c =>
              c.tagName.toLowerCase() === "input" &&
              (c.getAttribute("type") || "").toLowerCase() === "radio" &&
              c.getAttribute("name") === name &&
              !c.disabled && isVisibleElement(c)
            );
            const checked = radios.find(r => r.checked);
            if(!checked) continue;
            const gLabel = groupLabelFor(checked, name);
            const optLabel = labelForControl(checked);
            const val = checked.value && checked.value !== "on" ? checked.value : (optLabel || "selected");
            const display = optLabel && optLabel !== gLabel ? optLabel : val;
            const qk = queueKeyForControl(checked);
            const sel = selectorFor(checked);
            byKey.set(qk, {
              tag: "input",
              queueKey: qk,
              queue_key: qk,
              label: gLabel,
              prompt: gLabel ? (gLabel + ": " + display) : display,
              value: val,
              selector: sel,
              target: {kind: "input", tag: "input", type: "radio", name: name, label: gLabel, selector: sel}
            });
          } else if(el.checked){
            const lbl = labelForControl(el);
            const val = el.value && el.value !== "on" ? el.value : true;
            const qk = queueKeyForControl(el);
            const sel = selectorFor(el);
            byKey.set(qk, {
              tag: "input",
              queueKey: qk,
              queue_key: qk,
              label: lbl,
              prompt: lbl ? (lbl + ": " + String(val)) : String(val),
              value: val,
              selector: sel,
              target: {kind: "input", tag: "input", type: "radio", label: lbl, selector: sel}
            });
          }
          continue;
        }

        if(type === "checkbox"){
          const name = el.getAttribute("name") || "";
          const groupBoxes = name ? controls.filter(c =>
            c.tagName.toLowerCase() === "input" &&
            (c.getAttribute("type") || "").toLowerCase() === "checkbox" &&
            c.getAttribute("name") === name &&
            !c.disabled && isVisibleElement(c)
          ) : [];
          if(name && groupBoxes.length > 1){
            if(seenCheckboxNames.has(name)) continue;
            seenCheckboxNames.add(name);
            const checked = groupBoxes.filter(b => b.checked);
            if(checked.length === 0) continue;
            const gLabel = groupLabelFor(checked[0], name);
            const vals = checked.map(b => b.value && b.value !== "on" ? b.value : (labelForControl(b) || "checked"));
            const qk = queueKeyForControl(checked[0]);
            const sel = selectorFor(checked[0]);
            byKey.set(qk, {
              tag: "input",
              queueKey: qk,
              queue_key: qk,
              label: gLabel,
              prompt: gLabel ? (gLabel + ": " + vals.join(", ")) : vals.join(", "),
              value: vals,
              selector: sel,
              target: {kind: "input", tag: "input", type: "checkbox", name: name, label: gLabel, selector: sel}
            });
          } else if(el.checked){
            const lbl = labelForControl(el);
            const val = el.value && el.value !== "on" ? el.value : true;
            const display = typeof val === "boolean" ? "checked" : String(val);
            const qk = queueKeyForControl(el);
            const sel = selectorFor(el);
            byKey.set(qk, {
              tag: "input",
              queueKey: qk,
              queue_key: qk,
              label: lbl,
              prompt: lbl ? (lbl + ": " + display) : display,
              value: val,
              selector: sel,
              target: {kind: "input", tag: "input", type: "checkbox", name: name, label: lbl, selector: sel}
            });
          }
          continue;
        }

        const rawVal = String(el.value || "").trim();
        if(!rawVal) continue;
        if((type === "range" || type === "color") && el.value === el.defaultValue && !el.hasAttribute("data-interplan-question") && !el.hasAttribute("data-interplan-queue-key")){
          continue;
        }
        const lbl = labelForControl(el);
        const qk = queueKeyForControl(el);
        const sel = selectorFor(el);
        byKey.set(qk, {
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
        const rawVal = String(el.value || "").trim();
        if(!rawVal) continue;
        const lbl = labelForControl(el);
        const qk = queueKeyForControl(el);
        const sel = selectorFor(el);
        byKey.set(qk, {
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
        const lbl = labelForControl(el);
        const qk = queueKeyForControl(el);
        const sel = selectorFor(el);
        if(el.multiple){
          const selected = Array.from(el.selectedOptions || []).filter(o => String(o.value || "").trim() !== "");
          if(selected.length === 0) continue;
          const vals = selected.map(o => o.value);
          const displays = selected.map(o => normalizeSpace(o.textContent || o.value, 80));
          byKey.set(qk, {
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
          byKey.set(qk, {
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
    const script = document.querySelector('script[type="application/json"][data-interplan-revisions]');
    const blocks = Array.from(document.querySelectorAll("[data-interplan-revision]"));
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
    const prevOutline = el.style.outline;
    const prevOffset = el.style.outlineOffset;
    const prevShadow = el.style.boxShadow;
    const prevTransition = el.style.transition;
    const strokeColor = color || "#2563eb";
    const strokeStyle = borderStyle || "solid";
    el.style.transition = "outline-color 180ms ease, box-shadow 180ms ease";
    el.style.outline = "3px " + strokeStyle + " " + strokeColor;
    el.style.outlineOffset = "3px";
    el.style.boxShadow = "0 0 0 6px rgba(37, 99, 235, 0.18)";
    setTimeout(function(){
      el.style.outline = prevOutline;
      el.style.outlineOffset = prevOffset;
      el.style.boxShadow = prevShadow;
      el.style.transition = prevTransition;
    }, 1500);
  }

  function revealRevision(msg){
    const revId = typeof msg.revisionId === "string" ? msg.revisionId.trim() : "";
    let matches = [];
    if(revId){
      matches = Array.from(document.querySelectorAll('[data-interplan-revision="' + cssEscape(revId) + '"]'));
    }
    if(matches.length === 0){
      matches = Array.from(document.querySelectorAll("[data-interplan-revision]"));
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

  document.addEventListener("click", function(event){
    const actionEl = event.target && event.target.closest ? event.target.closest("[data-interplan-action]") : null;
    if(!actionEl) return;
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
    const sendNow = actionEl.getAttribute("data-interplan-send") === "true";
    queuePrompt({
      tag: "action",
      queueKey: qk,
      action: action,
      label: label,
      prompt: promptText,
      selector: selectorFor(actionEl),
      target: {kind: "action", tag: actionEl.tagName.toLowerCase(), action: action, label: label, selector: selectorFor(actionEl)},
      send: sendNow
    });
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
    if(data.type === "interplan:revealRevision"){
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
    discoverRevisions: discoverRevisions
  };

  function initReport(){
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
</script>`)
}
