import assert from "node:assert/strict";
import { cp, mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { checkEntry, main } from "../src/cli.ts";
import { createArchive } from "../src/presets/archive.ts";

test("archive groups nested paths, emits agent files, and links sources", async () => {
  const fixture = fileURLToPath(new URL("fixtures/archive", import.meta.url));
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-tree-"));
  await cp(fixture, directory, { recursive: true });
  await writeFile(
    path.join(directory, "src", "archive.json"),
    JSON.stringify({ lang: "en", sourceUrl: "https://example.com/docs", title: "Archive" }),
  );

  const entry = await createArchive(directory);
  const generated = await readFile(entry, "utf8");
  const index = await readFile(path.join(directory, "llms.txt"), "utf8");
  const full = await readFile(path.join(directory, "llms-full.txt"), "utf8");

  assert.equal(await checkEntry(entry), entry);
  assert.match(generated, /id="agent"/);
  assert.match(generated, /id="copy-doc"/);
  assert.match(generated, /id="llms-full"/);
  assert.match(generated, /"sourceUrl":"https:\/\/example\.com\/docs\/"/);
  assert.ok(generated.includes('href="https://example.com/docs/"'));
  assert.ok(generated.includes("new URL(\"llms-full.txt\", location.href)"));
  assert.doesNotMatch(generated, /fetch\(/);

  assert.ok(index.startsWith("# Archive\n"));
  assert.ok(index.includes("> 2 documents"));
  assert.ok(index.includes("- `README.md` — Blueprint Docs"));
  assert.ok(index.includes("- `guides/01-guide.md` — User Guide"));
  assert.ok(index.includes("- `guides/01-guide.md` — User Guide — https://example.com/docs/guides/01-guide.md"));

  assert.ok(full.startsWith("# Archive\n"));
  assert.ok(full.includes("=== guides/01-guide.md · User Guide ==="));
  assert.ok(full.includes("path: README.md"));
  assert.ok(full.includes("source: https://example.com/docs/README.md"));
  assert.ok(full.includes("This is the landing document."));
});

test("archive rejects a source URL that is not http(s)", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-source-"));
  await mkdir(path.join(directory, "src", "docs"), { recursive: true });
  await writeFile(
    path.join(directory, "src", "archive.json"),
    JSON.stringify({ sourceUrl: "javascript:alert(1)", title: "Archive" }),
  );
  await writeFile(path.join(directory, "src", "docs", "README.md"), "# Archive\n");

  await assert.rejects(() => createArchive(directory), /sourceUrl must be an http\(s\) URL/);
});

test("archive builds and prunes nested navigation without losing collapsed groups", async () => {
  const fixture = fileURLToPath(new URL("fixtures/archive", import.meta.url));
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-nav-"));
  const generated = await readFile(await createArchive(fixture, path.join(directory, "index.html")), "utf8");
  const start = generated.indexOf("function buildTree(");
  const end = generated.indexOf("function flashLabel(", start);
  assert.ok(start >= 0 && end > start);
  const run = new Function(`
    const collapsedGroups = new Set();
    const activePath = "README.md";
    const loadDoc = () => {};
    class Element {
      children = [];
      listeners = {};
      isConnected = true;
      open = false;
      append(child) { this.children.push(child); }
      setAttribute() {}
      addEventListener(event, listener) { this.listeners[event] = listener; }
      toggle(open) { this.open = open; this.listeners.toggle(); }
    }
    const document = { createElement: () => new Element() };
    ${generated.slice(start, end)}
    const tree = buildTree([
      { path: "guides/nested/install.md", title: "Install" },
      { path: "guides/start.md", title: "Start" },
      { path: "README.md", title: "Home" },
      { path: "reference/api.md", title: "API" },
    ]);
    const initial = new Element();
    renderTree(tree, initial, false);
    const group = initial.children[1];
    group.toggle(false);
    const filtered = new Element();
    renderTree(pruneTree(tree, "INSTALL".toLowerCase()), filtered, true);
    const filteringOpen = filtered.children[0].open;
    filtered.children[0].toggle(true);
    const restored = new Element();
    renderTree(tree, restored, false);
    group.isConnected = false;
    group.toggle(true);
    const afterStaleEvent = new Element();
    renderTree(tree, afterStaleEvent, false);
    const shape = (nodes) => nodes.map(node => node.kind === "document"
      ? node.document.path : { path: node.path, children: shape(node.children) });
    return {
      tree: shape(tree),
      pruned: shape(pruneTree(tree, "install")),
      noMatches: pruneTree(tree, "missing").length,
      filteringOpen,
      restoredOpen: restored.children[1].open,
      afterStaleEventOpen: afterStaleEvent.children[1].open,
    };
  `);
  assert.deepEqual(run(), {
    tree: ["README.md", { path: "guides", children: ["guides/start.md", {
      path: "guides/nested", children: ["guides/nested/install.md"],
    }] }, { path: "reference", children: ["reference/api.md"] }],
    pruned: [{ path: "guides", children: [{
      path: "guides/nested", children: ["guides/nested/install.md"],
    }] }],
    noMatches: 0,
    filteringOpen: true,
    restoredOpen: false,
    afterStaleEventOpen: false,
  });
});

test("archive searches document content and accepts missing content", async () => {
  const runtime = await readFile(new URL("../src/presets/archive-runtime.js", import.meta.url), "utf8");
  const run = new Function(`${runtime.slice(runtime.indexOf("function buildTree("), runtime.indexOf("function renderTree("))}
    const tree = buildTree([
      { path: "guide.md", title: "Guide", content: "Unique body phrase" },
      { path: "old.md", title: "Old" }
    ]);
    return { body: pruneTree(tree, "body").map(node => node.document.path), missing: pruneTree(tree, "undefined") };`);
  assert.deepEqual(run(), { body: ["guide.md"], missing: [] });
});

async function renderMarkdown(markdown: string, activePath = "guides/nested/start.md") {
  const runtime = await readFile(new URL("../src/presets/archive-runtime.js", import.meta.url), "utf8");
  return new Function("markdown", "activePath", `
    const documents = ["README.md", "guides/nested/next.md", "guides/intro.md", "my docs/start.md", "my docs/next.md",
      "%E6%8C%87%E5%8D%97/start.md", "%E6%8C%87%E5%8D%97/next.md", "start.md"].map(path => ({path: decodeURIComponent(path)}));
    const documentsByPath = new Map(documents.map(doc => [doc.path, doc]));
    ${runtime.slice(runtime.indexOf("function slugFromDocPath("), runtime.indexOf("function docPathFromLocation("))}
    ${runtime.slice(runtime.indexOf("function escapeHtml("), runtime.indexOf("function crc32("))}
    ${runtime.slice(runtime.indexOf("function markdownLink("), runtime.indexOf("async function renderMermaidDiagrams("))}
    return markdownToHtml(markdown);
  `)(markdown, activePath) as string;
}

test("archive hides leading YAML frontmatter and renders Markdown blocks", async () => {
  for (const newline of ["\n", "\r\n"]) {
    assert.equal(await renderMarkdown(["---", "title: Hidden", "---", "# Visible"].join(newline)), "<h1>Visible</h1>");
  }
  assert.equal(await renderMarkdown("Before\n---\n***\n___\n*italic* **bold** ~~gone~~\n\n* item"),
    "<p>Before</p>\n<hr>\n<hr>\n<hr>\n<p><em>italic</em> <strong>bold</strong> <del>gone</del></p>\n<ul>\n<li>item</li>\n</ul>");
  assert.equal(await renderMarkdown("`*literal* ~~code~~ [link](https://example.com)`"),
    "<p><code>*literal* ~~code~~ [link](https://example.com)</code></p>");
});

test("archive resolves nested Markdown links with fragments", async () => {
  assert.equal(await renderMarkdown("[Next](./next.md#details) [Intro](../intro.md) [Home](../../README.md)"),
    '<p><a href="#/guides/nested/next#details">Next</a> <a href="#/guides/intro">Intro</a> <a href="#/">Home</a></p>');
});

test("archive resolves encoded paths and same-page fragments", async () => {
  for (const folder of ["my docs", decodeURIComponent("%E6%8C%87%E5%8D%97")]) {
    const slug = encodeURIComponent(folder);
    assert.equal(await renderMarkdown("[Next](./next.md) [Same](start.md) [Below](#usage)", `${folder}/start.md`),
      `<p><a href="#/${slug}/next">Next</a> <a href="#/${slug}/start">Same</a> <a href="#/${slug}/start#usage">Below</a></p>`);
  }
});

test("archive keeps inline link labels", async () => {
  assert.equal(await renderMarkdown("[`code`](../intro.md) [**bold**](https://example.com)"),
    '<p><a href="#/guides/intro"><code>code</code></a> <a href="https://example.com" target="_blank" rel="noreferrer"><strong>bold</strong></a></p>');
});

test("archive preserves the body after empty frontmatter", async () => {
  assert.equal(await renderMarkdown("---\n---\n# Title\n\nbody\n\n---\n\nafter"),
    "<h1>Title</h1>\n<p>body</p>\n<hr>\n<p>after</p>");
});

test("archive renders malformed links as text", async () => {
  for (const url of ["/\\", "\\\\a b", "\\\\host:99999/p"]) {
    assert.equal(await renderMarkdown(`Before [bad](${url}) after`), "<p>Before bad after</p>");
  }
});

test("archive renders safe images and rejects unsafe image URLs", async () => {
  for (const url of ["https://example.com/a.png", "http://example.com/a.png", "data:image/png;base64,aGVsbG8="]) {
    assert.equal(await renderMarkdown(`![Diagram](${url})`), `<p><img src="${url}" alt="Diagram" loading="lazy"></p>`);
  }
  for (const url of ["./arch.png", "javascript:alert%281%29", "data:text/html;base64,PHNjcmlwdD4=", "data:image/svg+xml;base64,PHN2Zz4=", "file:///tmp/a.png"]) {
    assert.equal(await renderMarkdown(`![Diagram](${url})`), "<p>[Image: Diagram]</p>");
  }
  const escaped = await renderMarkdown('![<b>"alt](https://example.com/"onerror="bad) [bad](javascript:alert%281%29)');
  assert.match(escaped, /alt="&lt;b&gt;&quot;alt"/);
  assert.doesNotMatch(escaped, /src="[^"]*"onerror|<b>|<a /);
});


test("archive titles ignore frontmatter and fenced code", async (t) => {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-title-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await cp(new URL("fixtures/archive", import.meta.url), root, { recursive: true });
  const source = ["---", "# Metadata", "---", "```sh", "# Code comment", "```", "~~~python", "# More code", "~~~", "# Actual title"].join("\n");
  await writeFile(path.join(root, "src/docs/README.md"), source);
  await createArchive(root);
  assert.match(await readFile(path.join(root, "llms.txt"), "utf8"), /`README.md` — Actual title/);
});

test("archive includes safe Markdown links and rejects escaping symbolic links", async (t) => {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-links-"));
  const outside = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-outside-"));
  t.after(() => Promise.all([root, outside].map(dir => rm(dir, { recursive: true, force: true }))));
  await cp(new URL("fixtures/archive", import.meta.url), root, { recursive: true });
  await writeFile(path.join(root, "linked.md"), "# Linked document\n");
  await symlink(path.join(root, "linked.md"), path.join(root, "src/docs/linked.md"));
  await mkdir(path.join(root, "shared"));
  await writeFile(path.join(root, "shared/start.md"), "# Shared document\n");
  await symlink(path.join(root, "shared"), path.join(root, "src/docs/shared"));
  await symlink(path.join(root, "src/docs"), path.join(root, "shared/loop"));
  await createArchive(root);
  const index = await readFile(path.join(root, "llms.txt"), "utf8");
  assert.match(index, /`linked.md` — Linked document/);
  assert.match(index, /`shared\/start.md` — Shared document/);
  assert.doesNotMatch(index, /loop\//);
  await writeFile(path.join(outside, "secret.md"), "# Outside\n");
  await symlink(path.join(outside, "secret.md"), path.join(root, "src/docs/escape.md"));
  await assert.rejects(createArchive(root), /symbolic link points outside the project directory/);
});

test("archive rejects symbolic links to hidden or excluded project content", async (t) => {
  for (const target of [".env", ".blueprint/theme/private.md", "shared/.git/config.md", "node_modules/private.md"]) {
    await t.test(target, async (t) => {
      const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-archive-hidden-"));
      t.after(() => rm(root, { recursive: true, force: true }));
      await cp(new URL("fixtures/archive", import.meta.url), root, { recursive: true });
      await main(["create", "archive", root]);
      const entry = path.join(root, "index.html");
      const prior = await readFile(entry, "utf8");
      await mkdir(path.dirname(path.join(root, target)), { recursive: true });
      await writeFile(path.join(root, target), "# Private content\nSynthetic private marker\n");
      const source = target === ".env" ? path.join(root, target) : path.dirname(path.join(root, target));
      await symlink(source, path.join(root, "src/docs/linked.md"));
      await assert.rejects(createArchive(root), /symbolic link points to a hidden or excluded path/);
      await assert.rejects(checkEntry(root), /symbolic link points to a hidden or excluded path/);
      assert.equal(await readFile(entry, "utf8"), prior);
    });
  }
});
