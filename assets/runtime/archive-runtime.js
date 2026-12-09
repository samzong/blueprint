function requireElement(id) {
  const element = document.getElementById(id);
  if (!element) throw new Error(`archive: missing #${id}`);
  return element;
}

function requireInput(id) {
  const element = document.getElementById(id);
  if (!(element instanceof HTMLInputElement)) throw new Error(`archive: missing #${id}`);
  return element;
}

const documents = ARCHIVE.documents;
const documentsByPath = new Map(
  documents.map((archiveDocument) => [archiveDocument.path, archiveDocument]),
);
const docsEl = requireElement("docs");
const contentEl = requireElement("content");
const metaEl = requireElement("meta");
const filterEl = requireInput("filter");
const countEl = requireElement("doc-count");
const downloadEl = requireElement("download");
const copyDocEl = requireElement("copy-doc");
const copyAgentEl = requireElement("copy-agent-url");
const llmsIndexEl = requireElement("llms-index");
const llmsFullEl = requireElement("llms-full");
const agentEl = requireElement("agent");
const narrowScreen = window.matchMedia("(max-width: 820px)");
const crcTable = new Uint32Array(256);
const collapsedGroups = new Set();
const docTree = buildTree(documents);
const searchIndex = documents.map((archiveDocument, order) => ({
  document: archiveDocument,
  order,
  titleLower: (archiveDocument.title || "").toLowerCase(),
  pathLower: (archiveDocument.path || "").toLowerCase(),
  contentPlain: (archiveDocument.content || "").replace(/\s+/g, " ").trim(),
  contentLower: (archiveDocument.content || "").replace(/\s+/g, " ").trim().toLowerCase(),
  headings: (archiveDocument.headings || []).map((heading) => ({
    id: heading.id || "",
    level: heading.level || 2,
    text: heading.text || "",
    textLower: (heading.text || "").toLowerCase(),
  })),
}));

let activePath = documents[0].path;
let mermaidModule = null;

for (let n = 0; n < crcTable.length; n += 1) {
  let c = n;
  for (let k = 0; k < 8; k += 1) {
    c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  }
  crcTable[n] = c >>> 0;
}

function slugFromDocPath(documentPath) {
  if (documentPath === "README.md") return "";
  return documentPath.replace(/\/README\.md$/i, "").replace(/\.md$/i, "");
}

function docPathFromSlug(slug) {
  const normalized = slug.replace(/^\/+|\/+$/g, "").replace(/\.md$/i, "");
  if (!normalized) return documents[0].path;
  const direct = `${normalized}.md`;
  if (documentsByPath.has(direct)) return direct;
  const readme = `${normalized}/README.md`;
  return documentsByPath.has(readme) ? readme : "";
}

function parseLocationHash() {
  const raw = location.hash || "";
  if (!raw || raw === "#" || raw === "#/") {
    return { path: documents[0].path, anchor: "" };
  }
  if (raw.startsWith("#/")) {
    const rest = raw.slice(2);
    const anchorIdx = rest.indexOf("#");
    const rawSlug = anchorIdx >= 0 ? rest.slice(0, anchorIdx) : rest;
    const rawAnchor = anchorIdx >= 0 ? rest.slice(anchorIdx + 1) : "";
    try {
      const slug = decodeURIComponent(rawSlug);
      const anchor = rawAnchor ? decodeURIComponent(rawAnchor) : "";
      return { path: docPathFromSlug(slug) || documents[0].path, anchor };
    } catch {
      return { path: documents[0].path, anchor: "" };
    }
  }
  const bare = raw.slice(1);
  try {
    const decoded = decodeURIComponent(bare);
    if (decoded && document.getElementById(decoded)) {
      return { path: activePath, anchor: decoded };
    }
    const matched = docPathFromSlug(decoded);
    if (matched) return { path: matched, anchor: "" };
  } catch {}
  return { path: activePath, anchor: "" };
}

function formatHash(documentPath, anchor) {
  const slug = slugFromDocPath(documentPath);
  const base = slug ? `#/${encodeURIComponent(slug).replaceAll("%2F", "/")}` : "#/";
  return anchor ? `${base}#${encodeURIComponent(anchor)}` : base;
}

function updateLocation(documentPath, anchor, replace) {
  const next = formatHash(documentPath, anchor);
  if (location.hash === next) return;
  history[replace ? "replaceState" : "pushState"]({}, "", next);
}

function crc32(bytes) {
  let crc = 0xffffffff;
  for (const byte of bytes) {
    crc = crcTable[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function writeUint16(view, offset, value) {
  view.setUint16(offset, value, true);
}

function writeUint32(view, offset, value) {
  view.setUint32(offset, value, true);
}

function makeZip(files) {
  const encoder = new TextEncoder();
  const localParts = [];
  const centralParts = [];
  const now = new Date();
  const year = Math.max(1980, now.getFullYear());
  const stamp = {
    date: ((year - 1980) << 9) | ((now.getMonth() + 1) << 5) | now.getDate(),
    time: (now.getHours() << 11) | (now.getMinutes() << 5) | (now.getSeconds() >> 1),
  };
  let offset = 0;
  let centralSize = 0;

  for (const file of files) {
    const nameBytes = encoder.encode(file.name);
    const dataBytes = encoder.encode(file.content);
    const crc = crc32(dataBytes);
    const localHeader = new Uint8Array(30 + nameBytes.length);
    const localView = new DataView(localHeader.buffer);

    writeUint32(localView, 0, 0x04034b50);
    writeUint16(localView, 4, 20);
    writeUint16(localView, 6, 0x0800);
    writeUint16(localView, 8, 0);
    writeUint16(localView, 10, stamp.time);
    writeUint16(localView, 12, stamp.date);
    writeUint32(localView, 14, crc);
    writeUint32(localView, 18, dataBytes.length);
    writeUint32(localView, 22, dataBytes.length);
    writeUint16(localView, 26, nameBytes.length);
    writeUint16(localView, 28, 0);
    localHeader.set(nameBytes, 30);

    const centralHeader = new Uint8Array(46 + nameBytes.length);
    const centralView = new DataView(centralHeader.buffer);
    writeUint32(centralView, 0, 0x02014b50);
    writeUint16(centralView, 4, 20);
    writeUint16(centralView, 6, 20);
    writeUint16(centralView, 8, 0x0800);
    writeUint16(centralView, 10, 0);
    writeUint16(centralView, 12, stamp.time);
    writeUint16(centralView, 14, stamp.date);
    writeUint32(centralView, 16, crc);
    writeUint32(centralView, 20, dataBytes.length);
    writeUint32(centralView, 24, dataBytes.length);
    writeUint16(centralView, 28, nameBytes.length);
    writeUint16(centralView, 30, 0);
    writeUint16(centralView, 32, 0);
    writeUint16(centralView, 34, 0);
    writeUint16(centralView, 36, 0);
    writeUint32(centralView, 38, 0);
    writeUint32(centralView, 42, offset);
    centralHeader.set(nameBytes, 46);

    localParts.push(localHeader, dataBytes);
    centralParts.push(centralHeader);
    offset += localHeader.length + dataBytes.length;
    centralSize += centralHeader.length;
  }

  const end = new Uint8Array(22);
  const endView = new DataView(end.buffer);
  writeUint32(endView, 0, 0x06054b50);
  writeUint16(endView, 4, 0);
  writeUint16(endView, 6, 0);
  writeUint16(endView, 8, files.length);
  writeUint16(endView, 10, files.length);
  writeUint32(endView, 12, centralSize);
  writeUint32(endView, 16, offset);
  writeUint16(endView, 20, 0);
  return new Blob([...localParts, ...centralParts, end], { type: "application/zip" });
}

function downloadAllDocs() {
  const url = URL.createObjectURL(
    makeZip(
      documents.map((archiveDocument) => ({
        name: archiveDocument.path,
        content: archiveDocument.content,
      })),
    ),
  );
  const link = document.createElement("a");
  link.href = url;
  link.download = ARCHIVE.downloadName;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function renderMermaidDiagrams() {
  const diagrams = Array.from(contentEl.querySelectorAll("pre.mermaid"));
  if (diagrams.length === 0) return;

  try {
    if (!mermaidModule) {
      const imported = await import("https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs");
      mermaidModule = imported.default;
      mermaidModule.initialize({ securityLevel: "strict", startOnLoad: false, theme: "default" });
    }
    await mermaidModule.run({ nodes: diagrams });
  } catch (error) {
    console.warn("Mermaid render failed", error);
  }
}

function appendHighlightedText(parent, text, queryLower) {
  if (!text) return;
  if (!queryLower) {
    parent.append(document.createTextNode(text));
    return;
  }
  const lower = text.toLowerCase();
  let cursor = 0;
  let hits = 0;
  while (cursor < text.length && hits < 4) {
    const idx = lower.indexOf(queryLower, cursor);
    if (idx < 0) break;
    if (idx > cursor) parent.append(document.createTextNode(text.slice(cursor, idx)));
    const mark = document.createElement("mark");
    mark.className = "search-hit";
    mark.textContent = text.slice(idx, idx + queryLower.length);
    parent.append(mark);
    cursor = idx + queryLower.length;
    hits += 1;
  }
  if (cursor < text.length) parent.append(document.createTextNode(text.slice(cursor)));
}

function buildContextSnippet(entry, queryLower) {
  const idx = entry.contentLower.indexOf(queryLower);
  if (idx < 0) return entry.document.snippet || "";
  const start = Math.max(0, idx - 48);
  const end = Math.min(entry.contentPlain.length, idx + queryLower.length + 96);
  const prefix = start > 0 ? "..." : "";
  const suffix = end < entry.contentPlain.length ? "..." : "";
  return `${prefix}${entry.contentPlain.slice(start, end).trim()}${suffix}`;
}

function searchDocuments(queryLower) {
  const results = [];
  for (const entry of searchIndex) {
    let score = 0;
    if (entry.titleLower === queryLower) score += 100;
    else if (entry.titleLower.startsWith(queryLower)) score += 60;
    else if (entry.titleLower.includes(queryLower)) score += 40;

    const matchedHeadings = [];
    for (const heading of entry.headings) {
      if (heading.textLower.includes(queryLower)) {
        score += 30;
        if (matchedHeadings.length < 3) matchedHeadings.push(heading);
      }
    }

    if (entry.pathLower.includes(queryLower)) score += 20;
    if (entry.contentLower.includes(queryLower)) score += 10;

    if (score > 0) {
      results.push({
        entry,
        score,
        matchedHeadings,
        snippet: buildContextSnippet(entry, queryLower),
      });
    }
  }
  results.sort((a, b) => (b.score !== a.score ? b.score - a.score : a.entry.order - b.entry.order));
  return results;
}

function renderSearchResults(results, queryLower) {
  docsEl.replaceChildren();
  countEl.textContent = `${results.length} / ${documents.length}`;
  if (results.length === 0) {
    const empty = document.createElement("div");
    empty.className = "empty";
    empty.textContent = ARCHIVE.labels.empty;
    docsEl.append(empty);
    return;
  }

  for (const item of results) {
    const archiveDocument = item.entry.document;
    const card = document.createElement("div");
    card.className = "search-result";

    const button = document.createElement("button");
    button.type = "button";
    button.className = "doc-button";
    button.setAttribute("aria-current", archiveDocument.path === activePath ? "true" : "false");
    button.title = archiveDocument.path;
    const titleSpan = document.createElement("span");
    appendHighlightedText(titleSpan, archiveDocument.title, queryLower);
    button.append(titleSpan);
    if (archiveDocument.path.includes("/")) {
      const pathSpan = document.createElement("span");
      pathSpan.className = "search-result-path";
      appendHighlightedText(pathSpan, archiveDocument.path, queryLower);
      button.append(pathSpan);
    }
    button.addEventListener("click", () => loadDoc(archiveDocument.path, false, ""));
    card.append(button);

    if (item.matchedHeadings.length > 0) {
      const headingRow = document.createElement("div");
      headingRow.className = "search-result-headings";
      for (const heading of item.matchedHeadings) {
        const chip = document.createElement("button");
        chip.type = "button";
        chip.className = "search-heading-chip";
        chip.title = heading.text;
        appendHighlightedText(chip, `# ${heading.text}`, queryLower);
        chip.addEventListener("click", () => loadDoc(archiveDocument.path, false, heading.id));
        headingRow.append(chip);
      }
      card.append(headingRow);
    }

    if (item.snippet) {
      const snippetEl = document.createElement("p");
      snippetEl.className = "search-result-snippet";
      appendHighlightedText(snippetEl, item.snippet, queryLower);
      card.append(snippetEl);
    }

    docsEl.append(card);
  }
}

function renderNav() {
  const query = filterEl.value.trim().toLowerCase();
  if (query) {
    renderSearchResults(searchDocuments(query), query);
    return;
  }
  countEl.textContent = ARCHIVE.labels.count;
  docsEl.replaceChildren();
  renderTree(docTree, docsEl, false);
}

function buildTree(list) {
  const root = [];
  const groups = new Map();

  for (const archiveDocument of list) {
    const parts = archiveDocument.path.split("/");
    let siblings = root;
    let prefix = "";
    for (const segment of parts.slice(0, -1)) {
      prefix = prefix ? `${prefix}/${segment}` : segment;
      let group = groups.get(prefix);
      if (!group) {
        group = { kind: "directory", label: segment, path: prefix, children: [] };
        groups.set(prefix, group);
        siblings.push(group);
      }
      siblings = group.children;
    }
    siblings.push({ kind: "document", document: archiveDocument });
  }

  const order = (nodes) => {
    nodes.sort((left, right) =>
      left.kind === right.kind ? 0 : left.kind === "document" ? -1 : 1,
    );
    for (const node of nodes) {
      if (node.kind === "directory") order(node.children);
    }
  };
  order(root);
  return root;
}

function renderTree(nodes, container, filtering) {
  for (const node of nodes) {
    if (node.kind === "document") {
      const archiveDocument = node.document;
      const button = document.createElement("button");
      button.type = "button";
      button.className = "doc-button";
      button.setAttribute("aria-current", archiveDocument.path === activePath ? "true" : "false");
      button.textContent = archiveDocument.title;
      button.title = archiveDocument.path;
      button.addEventListener("click", () => loadDoc(archiveDocument.path, false, ""));
      container.append(button);
      continue;
    }
    const group = document.createElement("details");
    group.className = "doc-group";
    group.open = filtering || !collapsedGroups.has(node.path);
    group.addEventListener("toggle", () => {
      if (filtering || !group.isConnected) return;
      if (group.open) collapsedGroups.delete(node.path);
      else collapsedGroups.add(node.path);
    });
    const summary = document.createElement("summary");
    summary.className = "doc-group-label";
    summary.textContent = node.label;
    summary.title = node.path;
    group.append(summary);
    const body = document.createElement("div");
    body.className = "doc-group-body";
    renderTree(node.children, body, filtering);
    group.append(body);
    container.append(group);
  }
}

function flashLabel(button, message) {
  const original = button.dataset.label ?? button.textContent ?? "";
  button.dataset.label = original;
  button.textContent = message;
  setTimeout(() => {
    button.textContent = original;
  }, 1400);
}

async function copyText(text, button) {
  try {
    await navigator.clipboard.writeText(text);
    flashLabel(button, ARCHIVE.labels.copied);
  } catch {
    flashLabel(button, ARCHIVE.labels.copyFailed);
  }
}

function scrollToAnchor(anchor) {
  if (anchor) {
    const target = document.getElementById(anchor);
    if (target) {
      target.scrollIntoView({ block: "start" });
      return;
    }
  }
  window.scrollTo(0, 0);
}

function loadDoc(documentPath, replaceUrl, anchor) {
  const archiveDocument = documentsByPath.get(documentPath) ?? documents[0];
  activePath = archiveDocument.path;
  updateLocation(archiveDocument.path, anchor || "", replaceUrl);
  renderMeta(archiveDocument);
  contentEl.innerHTML = archiveDocument.html ?? "";
  document.title = `${archiveDocument.title} · ${ARCHIVE.title}`;
  renderNav();
  scrollToAnchor(anchor || "");
  return renderMermaidDiagrams();
}

function renderMeta(archiveDocument) {
  metaEl.replaceChildren();
  const pathLabel = document.createElement("span");
  pathLabel.textContent = archiveDocument.path;
  metaEl.append(pathLabel);
  const url = ARCHIVE.sourceUrl
    ? `${ARCHIVE.sourceUrl}${archiveDocument.path.split("/").map(encodeURIComponent).join("/")}`
    : "";
  if (!url) return;
  const separator = document.createElement("span");
  separator.className = "meta-separator";
  separator.textContent = " · ";
  const source = document.createElement("a");
  source.href = url;
  source.target = "_blank";
  source.rel = "noreferrer";
  source.className = "source-link";
  source.textContent = `${ARCHIVE.labels.source} ↗`;
  metaEl.append(separator, source);
}

function syncAgentDisclosure() {
  agentEl.toggleAttribute("open", !narrowScreen.matches);
  agentEl.querySelector("summary")?.setAttribute("tabindex", narrowScreen.matches ? "0" : "-1");
}

narrowScreen.addEventListener("change", syncAgentDisclosure);
syncAgentDisclosure();

downloadEl.addEventListener("click", downloadAllDocs);
filterEl.addEventListener("input", renderNav);
filterEl.addEventListener("keydown", (event) => {
  if (event.key === "Escape") {
    if (filterEl.value) {
      filterEl.value = "";
      renderNav();
    } else {
      filterEl.blur();
    }
    return;
  }
  if (event.key === "ArrowDown") {
    const first = docsEl.querySelector(".doc-button");
    if (first instanceof HTMLElement) {
      event.preventDefault();
      first.focus();
    }
    return;
  }
  if (event.key === "Enter" && filterEl.value.trim()) {
    const first = docsEl.querySelector(".doc-button");
    if (first instanceof HTMLElement) {
      event.preventDefault();
      first.click();
    }
  }
});

docsEl.addEventListener("keydown", (event) => {
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  const buttons = Array.from(docsEl.querySelectorAll(".doc-button")).filter(
    (el) => el instanceof HTMLElement && el.offsetParent !== null,
  );
  const idx = buttons.indexOf(document.activeElement);
  if (idx < 0) return;
  event.preventDefault();
  if (event.key === "ArrowDown" && idx + 1 < buttons.length) {
    buttons[idx + 1].focus();
  } else if (event.key === "ArrowUp") {
    if (idx > 0) buttons[idx - 1].focus();
    else filterEl.focus();
  }
});

document.addEventListener("keydown", (event) => {
  const isEditable = event.target instanceof HTMLElement &&
    event.target.closest("input, textarea, select, [contenteditable]");
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
    event.preventDefault();
    filterEl.focus();
    filterEl.select();
    return;
  }
  if (!isEditable && !event.metaKey && !event.ctrlKey && !event.altKey && event.key === "/") {
    event.preventDefault();
    filterEl.focus();
    filterEl.select();
  }
});

window.addEventListener("hashchange", () => {
  const target = parseLocationHash();
  loadDoc(target.path, true, target.anchor);
});
llmsIndexEl.setAttribute("href", new URL("llms.txt", location.href).href);
llmsFullEl.setAttribute("href", new URL("llms-full.txt", location.href).href);
copyAgentEl.addEventListener("click", () =>
  copyText(new URL("llms-full.txt", location.href).href, copyAgentEl),
);
copyDocEl.addEventListener("click", () =>
  copyText(documentsByPath.get(activePath)?.content ?? "", copyDocEl),
);

const initialTarget = parseLocationHash();
loadDoc(initialTarget.path, true, initialTarget.anchor);
