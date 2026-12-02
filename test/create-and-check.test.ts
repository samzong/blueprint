import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { cp, mkdir, mkdtemp, readFile, rm, stat, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { main } from "../src/cli.ts";

const bin = fileURLToPath(new URL("../src/bin.ts", import.meta.url));
const sources = {
  architecture: ["src/diagram.svg"],
  pitch: ["src/pitch.json", "src/sections.html"],
  briefing: ["src/briefing.json", "src/slides.html"],
  slides: ["src/slides.json"],
  archive: ["src/archive.json", "src/docs/"],
};

async function temporary(t: test.TestContext): Promise<string> {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-create-check-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  return root;
}

function create(preset: string, root: string) {
  return spawnSync(process.execPath, [bin, "create", preset, root], { encoding: "utf8" });
}

for (const [preset, inputs] of Object.entries(sources)) {
  test(`${preset} reports missing authored sources before compilation`, async (t) => {
    const root = await temporary(t);
    const result = create(preset, root);
    assert.equal(result.status, 1);
    assert.match(result.stderr, new RegExp(`${preset} compiles authored source files`));
    for (const input of inputs) assert.ok(result.stderr.includes(input), result.stderr);
    assert.match(result.stderr, /installed Blueprint Skill/);
    assert.doesNotMatch(result.stderr, /blueprint create html/);
    assert.match(result.stderr, /html, prototype-lite, prototype-full, progress, and dossier/);
    assert.doesNotMatch(result.stderr, /ENOENT/);
    await assert.rejects(stat(path.join(root, ".blueprint.json")), { code: "ENOENT" });
  });
}

test("compiled source preflight preserves existing validation errors", async (t) => {
  const root = await temporary(t);
  await mkdir(path.join(root, "src"));
  await writeFile(path.join(root, "src", "slides.json"), "{");
  await assert.rejects(main(["create", "slides", root]), SyntaxError);
  const architecture = path.join(root, "architecture");
  await cp(new URL("fixtures/architecture/", import.meta.url), architecture, { recursive: true });
  const outside = path.join(root, "outside.html");
  await writeFile(outside, "Prior output");
  await symlink(outside, path.join(architecture, "index.html"));
  await assert.rejects(main(["create", "architecture", architecture]), /symbolic link/);
});

for (const theme of [undefined, "missing", "", 42]) {
  test(`slides lists available themes for ${JSON.stringify(theme)}`, async (t) => {
    const root = await temporary(t);
    await mkdir(path.join(root, "src"));
    await writeFile(path.join(root, "src", "slides.json"), JSON.stringify({ title: "Slides", theme }));
    const result = create("slides", root);
    assert.equal(result.status, 1);
    assert.match(result.stderr, /available themes: paper-mint, dify-x/);
    if (theme === "missing") assert.match(result.stderr, /unknown theme "missing"/);
  });
}

test("pitch rejects oversized output before creating or replacing an entry", async (t) => {
  const root = await temporary(t);
  await cp(new URL("fixtures/pitch/", import.meta.url), root, { recursive: true });
  const sectionsFile = path.join(root, "src", "sections.html");
  const sections = await readFile(sectionsFile, "utf8");
  await writeFile(sectionsFile, sections.replace("</h1>", `</h1><p>${"oversized ".repeat(500)}</p>`));
  const entry = path.join(root, "index.html");
  await assert.rejects(main(["create", "pitch", root]), /exceeds the viewport content budget/);
  await assert.rejects(stat(entry), { code: "ENOENT" });
  await writeFile(sectionsFile, sections);
  await main(["create", "pitch", root]);
  const prior = await readFile(entry, "utf8");
  const manifest = await readFile(path.join(root, ".blueprint.json"), "utf8");
  await writeFile(sectionsFile, sections.replace("</h1>", `</h1><p>${"oversized ".repeat(500)}</p>`));
  await assert.rejects(main(["create", "pitch", root]), /exceeds the viewport content budget/);
  assert.equal(await readFile(entry, "utf8"), prior);
  assert.equal(await readFile(path.join(root, ".blueprint.json"), "utf8"), manifest);
});

for (const source of ["sections.html", "style.css"]) {
  test(`pitch preserves the prior entry when ${source} fails document validation`, async (t) => {
    const root = await temporary(t);
    await cp(new URL("fixtures/pitch/", import.meta.url), root, { recursive: true });
    await main(["create", "pitch", root]);
    const entry = path.join(root, "index.html");
    const prior = await readFile(entry, "utf8");
    const manifest = await readFile(path.join(root, ".blueprint.json"), "utf8");
    const sourceFile = path.join(root, "src", source);
    const original = await readFile(sourceFile, "utf8");
    await writeFile(sourceFile, source === "sections.html"
      ? original.replace("</h1>", "</h1><p>{{TODO}}</p>")
      : `${original}\nbody { background-image: url(file:///etc/hosts); }`);
    await assert.rejects(main(["create", "pitch", root]), /contains unresolved template markers|contains file:\/\/ URLs/);
    assert.equal(await readFile(entry, "utf8"), prior);
    assert.equal(await readFile(path.join(root, ".blueprint.json"), "utf8"), manifest);
  });
}

for (const preset of ["dossier", "prototype-full"]) {
  test(`${preset} prints dependency installation before preview`, async (t) => {
    const root = path.join(await temporary(t), "project with spaces");
    const result = create(preset, root);
    assert.equal(result.status, 0, result.stderr);
    assert.ok(result.stdout.includes(`Created ${path.join(root, "index.html")}`));
    const install = `Install dependencies: pnpm --dir ${JSON.stringify(root)} install`;
    const preview = `Preview with: blueprint preview ${JSON.stringify(path.join(root, "index.html"))}`;
    assert.ok(result.stdout.includes(install), result.stdout);
    assert.ok(result.stdout.indexOf(install) < result.stdout.indexOf(preview), result.stdout);
  });
}

test("create warns only about unignored .local targets in a Git repository", async (t) => {
  const root = await temporary(t);
  assert.equal(spawnSync("git", ["init", root]).status, 0);
  assert.equal(spawnSync("git", ["-C", root, "config", "core.excludesFile", "/dev/null"]).status, 0);
  const hint = "Note: .local/ is not ignored by Git in this repository. Add .local/ to .gitignore before committing.";
  const unignored = create("progress", path.join(root, ".local", "unignored"));
  assert.equal(unignored.status, 0, unignored.stderr);
  assert.equal(unignored.stderr.trim(), hint);
  await writeFile(path.join(root, ".gitignore"), ".local/\n");
  const ignored = create("progress", path.join(root, ".local", "ignored"));
  assert.equal(ignored.status, 0, ignored.stderr);
  assert.equal(ignored.stderr, "");
  const ordinary = create("progress", path.join(root, "ordinary"));
  assert.equal(ordinary.status, 0, ordinary.stderr);
  assert.equal(ordinary.stderr, "");
  const outside = create("progress", path.join(await temporary(t), ".local", "outside"));
  assert.equal(outside.status, 0, outside.stderr);
  assert.equal(outside.stderr, "");
});

test("slides reports missing src/slides.html or locale source without raw ENOENT", async (t) => {
  const root = await temporary(t);
  const srcDir = path.join(root, "src");
  await mkdir(srcDir);
  await writeFile(path.join(srcDir, "slides.json"), JSON.stringify({ title: "Deck", theme: "dify-x" }));
  const missingDefault = create("slides", root);
  assert.equal(missingDefault.status, 1);
  assert.match(missingDefault.stderr, /missing slide source slides\.html in /);
  assert.doesNotMatch(missingDefault.stderr, /ENOENT/);

  await writeFile(
    path.join(srcDir, "slides.json"),
    JSON.stringify({
      title: "Deck",
      lang: "en",
      theme: "dify-x",
      locales: [{ lang: "en", label: "EN", source: "locales/en.html" }],
    }),
  );
  const missingLocale = create("slides", root);
  assert.equal(missingLocale.status, 1);
  assert.match(missingLocale.stderr, /missing slide source locales\/en\.html in /);
  assert.doesNotMatch(missingLocale.stderr, /ENOENT/);

  await writeFile(
    path.join(srcDir, "slides.json"),
    JSON.stringify({
      title: "Deck",
      lang: "en",
      theme: "dify-x",
      locales: [{ lang: "en", label: "EN", source: "locales/%2e%2e%2f%2e%2e%2fmissing-outside.html" }],
    }),
  );
  const encodedTraversal = create("slides", root);
  assert.equal(encodedTraversal.status, 1);
  assert.match(encodedTraversal.stderr, /locale source must stay inside the project src directory/);
  assert.doesNotMatch(encodedTraversal.stderr, /missing slide source/);
});
