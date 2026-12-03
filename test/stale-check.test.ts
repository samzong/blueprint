import assert from "node:assert/strict";
import { cp, mkdtemp, readFile, rm, stat, utimes, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import { checkEntry, main } from "../src/cli.ts";
import { checkExternalHtml } from "../src/presets/check.ts";

for (const preset of ["pitch", "briefing", "slides", "archive", "progress"]) {
  test(`${preset} check rejects stale sources without compiling`, async (t) => {
    const root = await mkdtemp(path.join(os.tmpdir(), `blueprint-stale-${preset}-`));
    t.after(() => rm(root, { recursive: true, force: true }));
    if (preset !== "progress") await cp(new URL(`fixtures/${preset}`, import.meta.url), root, { recursive: true });
    await main(["create", preset, root]);
    const entry = path.join(root, "index.html");
    const prior = await readFile(entry, "utf8");
    const entryStat = await stat(entry);
    const source = path.join(root, "src", `${preset}.json`);
    const config = JSON.parse(await readFile(source, "utf8"));
    config.title = "Edited source title";
    await writeFile(source, JSON.stringify(config));
    await utimes(source, 1, 1);
    await assert.rejects(checkEntry(root), /out of date/);
    assert.equal(await readFile(entry, "utf8"), prior);
    assert.equal((await stat(entry)).mtimeMs, entryStat.mtimeMs);
    await main(["create", preset, root]);
    assert.equal(await checkEntry(root), entry);
    assert.match(await readFile(entry, "utf8"), /<html[^>]*data-blueprint-source-sha256="[a-f0-9]{64}"/);
  });
}

test("external HTML rejects hidden deployment paths even with local assets", () => {
  for (const raw of [".blueprint/theme/assets/mark.svg", "assets/../.git/logo.svg", "/.blueprint/logo.svg", "%2eblueprint/logo.svg", ".git/../assets/logo.svg", "assets\\\\.blueprint\\\\logo.svg"]) {
    assert.throws(() => checkExternalHtml("index.html", `<html><body><img src="${raw}"></body></html>`, { allowLocalAssets: true }), /hidden path .*excluded from deployment/);
  }
  assert.deepEqual(checkExternalHtml("index.html", '<img src="assets/logo.svg">', { allowLocalAssets: true }), ["assets/logo.svg"]);
});


test("source digest covers images, CSS, locale HTML, and project moves", async (t) => {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-source-files-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await cp(new URL("fixtures/slides", import.meta.url), root, { recursive: true });
  const configFile = path.join(root, "src/slides.json");
  const config = JSON.parse(await readFile(configFile, "utf8"));
  const localeFile = path.join(root, "src/locales/zh-CN.html");
  const original = await readFile(localeFile, "utf8");
  await writeFile(path.join(root, "src/mark.svg"), '<svg xmlns="http://www.w3.org/2000/svg"/>');
  await writeFile(localeFile, original.replace("</section>", '<img src="mark.svg" alt="Mark"></section>'));
  await writeFile(path.join(root, "src/locales/en.html"), await readFile(localeFile));
  config.locales.push({ lang: "en", label: "EN", source: "locales/en.html" });
  await writeFile(configFile, JSON.stringify(config));
  await writeFile(path.join(root, "src/style.css"), "h1 { color: red; }");
  await main(["create", "slides", root]);
  for (const [filename, content] of [
    ["src/mark.svg", '<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>'],
    ["src/style.css", "h1 { color: blue; }"],
    ["src/locales/en.html", (await readFile(localeFile, "utf8")).replace("Mark", "Updated mark")],
  ]) {
    await writeFile(path.join(root, filename!), content!);
    await utimes(path.join(root, filename!), 1, 1);
    await assert.rejects(checkEntry(root), /out of date/);
    await main(["create", "slides", root]);
  }
  const moved = `${root}-moved`;
  t.after(() => rm(moved, { recursive: true, force: true }));
  await cp(root, moved, { recursive: true });
  await checkEntry(moved);
  const digest = (await readFile(path.join(root, "index.html"), "utf8")).match(/data-blueprint-source-sha256="([a-f0-9]+)"/)?.[1];
  await main(["create", "slides", moved]);
  assert.match(await readFile(path.join(moved, "index.html"), "utf8"), new RegExp(`data-blueprint-source-sha256="${digest}"`));
});

test("legacy outputs use source timestamps and standalone outputs remain valid", async (t) => {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-legacy-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await cp(new URL("fixtures/pitch", import.meta.url), root, { recursive: true });
  await main(["create", "pitch", root]);
  const entry = path.join(root, "index.html");
  await writeFile(entry, (await readFile(entry, "utf8")).replace(/ data-blueprint-source-sha256="[^"]*"/, ""));
  const source = path.join(root, "src/pitch.json");
  await utimes(entry, 10, 10);
  await utimes(source, 20, 20);
  await assert.rejects(checkEntry(root), /out of date/);
  await utimes(entry, 2147483647, 2147483647);
  await checkEntry(root);
  await rm(path.join(root, "src"), { recursive: true });
  await checkEntry(root);
});
