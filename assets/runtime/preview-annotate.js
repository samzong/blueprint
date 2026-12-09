function mountPreviewAnnotator(styleText, makeInspector) {
  if (window.__bpAnnotateInit) return;
  if (/[?&]print-pdf(?:&|=|$)/i.test(location.search)) return;
  if (!document.documentElement) return;
  window.__bpAnnotateInit = true;

  const scriptEl = document.currentScript;
  const targetLabel = (scriptEl && scriptEl.getAttribute("data-bp-target")) || "";
  const inspector = makeInspector(targetLabel);
  const storageKey = "__bp_annotations_v1:" + location.pathname;

  const host = document.createElement("div");
  host.setAttribute("data-blueprint-preview-ui", "true");
  host.style.cssText = "position:fixed;left:0;top:0;width:0;height:0;overflow:visible;pointer-events:none;z-index:2147483647;";
  document.documentElement.appendChild(host);
  const shadow = host.attachShadow({ mode: "closed" });

  const style = document.createElement("style");
  style.textContent = styleText;
  shadow.appendChild(style);

  const layer = document.createElement("div");
  layer.className = "bp-layer";
  shadow.appendChild(layer);

  const hoverBox = document.createElement("div");
  hoverBox.className = "bp-hover";
  const hoverTag = document.createElement("div");
  hoverTag.className = "bp-hover-tag";
  const dragBox = document.createElement("div");
  dragBox.className = "bp-drag";
  const pinsLayer = document.createElement("div");
  pinsLayer.className = "bp-pins";

  const dock = document.createElement("div");
  dock.className = "bp-dock";
  dock.setAttribute("role", "toolbar");
  dock.setAttribute("aria-label", "Preview annotations");

  const grip = document.createElement("button");
  grip.type = "button";
  grip.className = "bp-grip";
  grip.setAttribute("aria-label", "Move annotation toolbar");
  grip.title = "Drag to move";
  grip.textContent = "::";

  const toggleBtn = document.createElement("button");
  toggleBtn.type = "button";
  toggleBtn.className = "bp-btn";
  toggleBtn.textContent = "Annotate";
  toggleBtn.title = "Toggle annotation mode (Alt+A)";

  const copyBtn = document.createElement("button");
  copyBtn.type = "button";
  copyBtn.className = "bp-btn bp-btn-copy";
  copyBtn.hidden = true;

  const clearBtn = document.createElement("button");
  clearBtn.type = "button";
  clearBtn.className = "bp-btn bp-btn-clear";
  clearBtn.textContent = "Clear";
  clearBtn.hidden = true;

  dock.append(grip, toggleBtn, copyBtn, clearBtn);

  const composer = document.createElement("div");
  composer.className = "bp-composer";
  composer.setAttribute("role", "dialog");
  composer.setAttribute("aria-label", "Annotation note");

  const compHead = document.createElement("div");
  compHead.className = "bp-composer-head";
  const compTarget = document.createElement("div");
  compTarget.className = "bp-composer-target";
  compHead.appendChild(compTarget);

  const textarea = document.createElement("textarea");
  textarea.className = "bp-textarea";
  textarea.placeholder = "What should change here?";
  textarea.setAttribute("aria-label", "Annotation note");

  const compHint = document.createElement("div");
  compHint.className = "bp-composer-hint";
  compHint.textContent = "Enter to save · Shift+Enter for newline · Esc to cancel";

  const compActions = document.createElement("div");
  compActions.className = "bp-composer-actions";

  const deleteBtn = document.createElement("button");
  deleteBtn.type = "button";
  deleteBtn.className = "bp-btn bp-btn-danger";
  deleteBtn.textContent = "Delete";

  const cancelBtn = document.createElement("button");
  cancelBtn.type = "button";
  cancelBtn.className = "bp-btn";
  cancelBtn.textContent = "Cancel";

  const saveBtn = document.createElement("button");
  saveBtn.type = "button";
  saveBtn.className = "bp-btn bp-btn-save";
  saveBtn.textContent = "Save";

  compActions.append(deleteBtn, cancelBtn, saveBtn);
  composer.append(compHead, textarea, compHint, compActions);
  layer.append(hoverBox, hoverTag, dragBox, pinsLayer, composer, dock);

  let active = false;
  let notes = loadNotes();
  let draft = null;
  let editingId = null;
  let dragState = null;
  let dockDrag = null;
  let copyTimer = null;
  let rafScheduled = false;

  function loadNotes() {
    try {
      const raw = sessionStorage.getItem(storageKey);
      const parsed = raw ? JSON.parse(raw) : [];
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }

  function saveNotes() {
    try {
      if (notes.length === 0) sessionStorage.removeItem(storageKey);
      else sessionStorage.setItem(storageKey, JSON.stringify(notes));
    } catch {}
  }

  function pickElement(x, y) {
    const stack = document.elementsFromPoint(x, y);
    for (const el of stack) {
      if (!el || el === host) continue;
      if (el.closest && el.closest("[data-blueprint-preview-ui]")) continue;
      if (el === document.documentElement || el === document.body) continue;
      return el;
    }
    return document.body;
  }

  function updateHover(el) {
    if (!active || !el || composer.style.display === "block") {
      hoverBox.style.display = "none";
      hoverTag.style.display = "none";
      return;
    }
    const r = el.getBoundingClientRect();
    if (r.width <= 0 && r.height <= 0) {
      hoverBox.style.display = "none";
      hoverTag.style.display = "none";
      return;
    }
    hoverBox.style.display = "block";
    hoverBox.style.left = r.left + "px";
    hoverBox.style.top = r.top + "px";
    hoverBox.style.width = r.width + "px";
    hoverBox.style.height = r.height + "px";

    hoverTag.textContent = inspector.buildSelector(el);
    hoverTag.style.display = "block";
    const tagTop = r.top >= 26 ? r.top - 24 : Math.min(window.innerHeight - 26, r.bottom + 4);
    hoverTag.style.left = Math.max(8, Math.min(window.innerWidth - 220, r.left)) + "px";
    hoverTag.style.top = tagTop + "px";
  }

  function updateDock() {
    toggleBtn.textContent = active ? "Done" : "Annotate";
    toggleBtn.classList.toggle("bp-btn-active", active);
    toggleBtn.setAttribute("aria-pressed", active ? "true" : "false");
    const count = notes.length;
    copyBtn.hidden = count === 0;
    clearBtn.hidden = count === 0;
    if (!copyTimer) copyBtn.textContent = "Copy (" + count + ")";
    document.documentElement.style.cursor = active ? "crosshair" : "";
  }

  function isElementVisible(el) {
    for (let cur = el; cur && cur.nodeType === 1; cur = cur.parentElement) {
      const cs = getComputedStyle(cur);
      if (cs.display === "none" || cs.visibility === "hidden" || Number(cs.opacity) === 0) return false;
      if (cur.localName === "section" && (cur.classList.contains("past") || cur.classList.contains("future"))) return false;
    }
    return true;
  }

  function resolveNoteRect(item) {
    if (item.kind === "element" && item.selector) {
      try {
        const el = document.querySelector(item.selector);
        if (el) {
          if (!isElementVisible(el)) return null;
          const r = el.getBoundingClientRect();
          if (r.width > 0 || r.height > 0) {
            return { left: r.left, top: r.top, width: r.width, height: r.height };
          }
        }
      } catch {}
    }
    const pb = item.pageBox || item.bbox || { x: 24, y: 24, w: 0, h: 0 };
    return { left: pb.x - window.scrollX, top: pb.y - window.scrollY, width: pb.w || 0, height: pb.h || 0 };
  }

  function renderPins() {
    pinsLayer.textContent = "";
    const currentSlide = inspector.detectSlideContext(document.body);
    notes.forEach((item, index) => {
      if (currentSlide && item.slide && item.slide !== currentSlide) return;
      const rect = resolveNoteRect(item);
      if (!rect) return;
      if (item.kind === "region" && rect.width > 0 && rect.height > 0) {
        const box = document.createElement("div");
        box.className = "bp-region-box";
        box.style.left = rect.left + "px";
        box.style.top = rect.top + "px";
        box.style.width = rect.width + "px";
        box.style.height = rect.height + "px";
        pinsLayer.appendChild(box);
      }
      const pin = document.createElement("button");
      pin.type = "button";
      pin.className = "bp-pin";
      pin.textContent = String(index + 1);
      pin.title = "#" + (index + 1) + ": " + item.note;
      pin.setAttribute("aria-label", "Edit annotation " + (index + 1));
      const rawX = item.kind === "region" ? rect.left : rect.left + rect.width;
      const rawY = rect.top;
      const pinX = Math.max(14, Math.min(window.innerWidth - 14, rawX));
      const pinY = Math.max(14, Math.min(window.innerHeight - 14, rawY));
      pin.style.left = pinX + "px";
      pin.style.top = pinY + "px";
      pin.addEventListener("click", ev => {
        ev.stopPropagation();
        openComposer(item, item.id, { x: pinX, y: pinY });
      });
      pinsLayer.appendChild(pin);
    });
  }

  function scheduleRenderPins() {
    if (rafScheduled) return;
    rafScheduled = true;
    requestAnimationFrame(() => {
      rafScheduled = false;
      renderPins();
    });
  }

  function openComposer(data, existingId, anchor) {
    draft = data;
    editingId = existingId || null;
    hoverBox.style.display = "none";
    hoverTag.style.display = "none";
    const num = editingId ? notes.findIndex(n => n.id === editingId) + 1 : notes.length + 1;
    compTarget.textContent = "#" + num + " · " + (data.kind === "region" ? "Region " + data.bbox.w + "x" + data.bbox.h : data.selector);
    textarea.value = editingId ? (data.note || "") : "";
    deleteBtn.hidden = !editingId;
    composer.style.display = "block";

    const compRect = composer.getBoundingClientRect();
    const width = compRect.width || 312;
    const height = compRect.height || 180;
    const maxLeft = Math.max(12, window.innerWidth - width - 12);
    const maxTop = Math.max(12, window.innerHeight - height - 12);
    const ax = anchor ? anchor.x : (data.bbox ? data.bbox.x : 24);
    const ay = anchor ? anchor.y : (data.bbox ? data.bbox.y + data.bbox.h + 8 : 24);
    const clampedAy = Math.max(12, Math.min(window.innerHeight - 12, ay));
    const left = Math.max(12, Math.min(maxLeft, ax));
    let top = clampedAy + 10;
    if (top > maxTop) top = clampedAy - height - 12;
    top = Math.max(12, Math.min(maxTop, top));
    composer.style.left = left + "px";
    composer.style.top = top + "px";
    textarea.focus();
    textarea.setSelectionRange(textarea.value.length, textarea.value.length);
  }

  function closeComposer() {
    composer.style.display = "none";
    draft = null;
    editingId = null;
  }

  function commitComposer() {
    const text = textarea.value.trim();
    if (!text) {
      textarea.focus();
      return;
    }
    if (editingId) {
      const idx = notes.findIndex(n => n.id === editingId);
      if (idx >= 0) notes[idx] = Object.assign({}, notes[idx], { note: text });
    } else if (draft) {
      notes.push(Object.assign({ id: "bp-" + Date.now() + "-" + Math.random().toString(36).slice(2, 7) }, draft, { note: text }));
    }
    saveNotes();
    closeComposer();
    updateDock();
    renderPins();
  }

  function deleteCurrentNote() {
    if (!editingId) return;
    notes = notes.filter(n => n.id !== editingId);
    saveNotes();
    closeComposer();
    updateDock();
    renderPins();
  }

  async function copyToClipboard(text) {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch {}
    }
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.cssText = "position:fixed;left:-9999px;top:0;opacity:0;";
    shadow.appendChild(ta);
    ta.focus({ preventScroll: true });
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {}
    ta.remove();
    return ok;
  }

  function setActive(next) {
    active = Boolean(next);
    if (!active) {
      hoverBox.style.display = "none";
      hoverTag.style.display = "none";
      dragBox.style.display = "none";
      dragState = null;
    }
    updateDock();
  }

  toggleBtn.addEventListener("click", () => {
    closeComposer();
    setActive(!active);
  });

  clearBtn.addEventListener("click", () => {
    notes = [];
    saveNotes();
    closeComposer();
    updateDock();
    renderPins();
  });

  copyBtn.addEventListener("click", async () => {
    if (!notes.length) return;
    const ok = await copyToClipboard(inspector.formatMarkdown(notes));
    if (copyTimer) clearTimeout(copyTimer);
    copyBtn.textContent = ok ? "Copied!" : "Copy failed";
    copyTimer = setTimeout(() => {
      copyTimer = null;
      updateDock();
    }, 1600);
  });

  saveBtn.addEventListener("click", commitComposer);
  cancelBtn.addEventListener("click", closeComposer);
  deleteBtn.addEventListener("click", deleteCurrentNote);

  for (const type of ["keydown", "keyup", "keypress"]) {
    composer.addEventListener(type, ev => {
      ev.stopPropagation();
    });
  }

  textarea.addEventListener("keydown", ev => {
    ev.stopPropagation();
    if (ev.key === "Escape") {
      ev.preventDefault();
      closeComposer();
      return;
    }
    if (ev.key === "Enter" && !ev.shiftKey && !ev.isComposing && ev.keyCode !== 229) {
      ev.preventDefault();
      commitComposer();
    }
  });

  grip.addEventListener("pointerdown", ev => {
    if (ev.button !== 0) return;
    ev.preventDefault();
    const r = dock.getBoundingClientRect();
    dockDrag = { offsetX: ev.clientX - r.left, offsetY: ev.clientY - r.top, width: r.width, height: r.height };
    dock.style.right = "auto";
    dock.style.bottom = "auto";
    dock.style.left = r.left + "px";
    dock.style.top = r.top + "px";
    grip.setPointerCapture(ev.pointerId);
  });

  grip.addEventListener("pointermove", ev => {
    if (!dockDrag) return;
    dock.style.left = Math.max(8, Math.min(window.innerWidth - dockDrag.width - 8, ev.clientX - dockDrag.offsetX)) + "px";
    dock.style.top = Math.max(8, Math.min(window.innerHeight - dockDrag.height - 8, ev.clientY - dockDrag.offsetY)) + "px";
  });

  grip.addEventListener("pointerup", () => {
    dockDrag = null;
  });
  grip.addEventListener("pointercancel", () => {
    dockDrag = null;
  });
  grip.addEventListener("lostpointercapture", () => {
    dockDrag = null;
  });

  const isOwnEvent = ev => ev.target === host;
  const isEditableTarget = el => Boolean(el && el.nodeType === 1 && (el.isContentEditable || /^(input|textarea|select)$/i.test(el.localName || "")));

  window.addEventListener("pointermove", ev => {
    if (!active || composer.style.display === "block") return;
    if (dragState) {
      const dx = ev.clientX - dragState.startX;
      const dy = ev.clientY - dragState.startY;
      if (Math.hypot(dx, dy) > 14) {
        dragState.dragging = true;
        hoverBox.style.display = "none";
        hoverTag.style.display = "none";
        dragBox.style.display = "block";
        dragBox.style.left = Math.min(dragState.startX, ev.clientX) + "px";
        dragBox.style.top = Math.min(dragState.startY, ev.clientY) + "px";
        dragBox.style.width = Math.abs(dx) + "px";
        dragBox.style.height = Math.abs(dy) + "px";
      }
      return;
    }
    if (isOwnEvent(ev)) {
      hoverBox.style.display = "none";
      hoverTag.style.display = "none";
      return;
    }
    updateHover(pickElement(ev.clientX, ev.clientY));
  }, true);

  window.addEventListener("pointerdown", ev => {
    if (!active || ev.button !== 0 || isOwnEvent(ev)) return;
    if (composer.style.display === "block") {
      closeComposer();
      return;
    }
    ev.preventDefault();
    ev.stopImmediatePropagation();
    dragState = { startX: ev.clientX, startY: ev.clientY, target: pickElement(ev.clientX, ev.clientY), dragging: false };
  }, true);

  window.addEventListener("pointerup", ev => {
    if (!active || !dragState) return;
    const state = dragState;
    dragState = null;
    dragBox.style.display = "none";
    ev.preventDefault();
    ev.stopImmediatePropagation();
    if (state.dragging) {
      const left = Math.min(state.startX, ev.clientX);
      const top = Math.min(state.startY, ev.clientY);
      const width = Math.abs(ev.clientX - state.startX);
      const height = Math.abs(ev.clientY - state.startY);
      if (width > 14 && height > 14) {
        openComposer(inspector.inspectRegion(left, top, width, height), null, { x: left, y: top + height });
        return;
      }
    }
    const target = state.target || pickElement(ev.clientX, ev.clientY);
    if (target) {
      const rect = target.getBoundingClientRect();
      const anchorY = rect.bottom <= window.innerHeight && rect.bottom >= 0 ? rect.bottom : ev.clientY;
      openComposer(inspector.inspectElement(target), null, { x: ev.clientX, y: anchorY });
    }
  }, true);

  function cancelDrag() {
    if (!dragState) return;
    dragState = null;
    dragBox.style.display = "none";
  }
  window.addEventListener("pointercancel", cancelDrag, true);
  window.addEventListener("blur", cancelDrag);

  window.addEventListener("click", ev => {
    if (!active || isOwnEvent(ev)) return;
    ev.preventDefault();
    ev.stopImmediatePropagation();
  }, true);

  window.addEventListener("keydown", ev => {
    if (ev.key === "Escape") {
      if (composer.style.display === "block") {
        ev.preventDefault();
        closeComposer();
      } else if (active) {
        ev.preventDefault();
        setActive(false);
      }
      return;
    }
    if (ev.altKey && !ev.ctrlKey && !ev.metaKey && (ev.code === "KeyA" || (ev.key && ev.key.toLowerCase() === "a"))) {
      if (composer.style.display === "block" || isEditableTarget(ev.target)) return;
      ev.preventDefault();
      setActive(!active);
    }
  }, true);

  window.addEventListener("scroll", scheduleRenderPins, true);
  window.addEventListener("resize", () => {
    if (dock.style.left) {
      const r = dock.getBoundingClientRect();
      dock.style.left = Math.max(8, Math.min(window.innerWidth - r.width - 8, r.left)) + "px";
      dock.style.top = Math.max(8, Math.min(window.innerHeight - r.height - 8, r.top)) + "px";
    }
    scheduleRenderPins();
  });
  window.addEventListener("hashchange", scheduleRenderPins);
  document.addEventListener("slidechanged", scheduleRenderPins);
  document.addEventListener("overviewshown", scheduleRenderPins);
  document.addEventListener("overviewhidden", scheduleRenderPins);

  updateDock();
  renderPins();
}
