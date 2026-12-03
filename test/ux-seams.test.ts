import assert from "node:assert/strict";
import { cp, mkdir, mkdtemp, readFile, rm, stat, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { checkEntry } from "../src/cli.ts";
import { checkPitchOutput, createPitch } from "../src/presets/pitch.ts";
import { checkSlidesOutput } from "../src/presets/slides.ts";

const pitchFixture = fileURLToPath(new URL("fixtures/pitch", import.meta.url));
const repoRoot = fileURLToPath(new URL("..", import.meta.url));

async function tempDir(t: test.TestContext, prefix: string): Promise<string> {
  const dir = await mkdtemp(path.join(os.tmpdir(), prefix));
  t.after(() => rm(dir, { force: true, recursive: true }));
  return dir;
}

test("README showcase embeds clickable screenshot images and omits README.zh-CN.md", async () => {
  const readme = await readFile(path.join(repoRoot, "README.md"), "utf8");
  for (const [label, file, host] of [
    ["Lathe pitch", "docs/showcase/pitch.png", "https://lathe-ai-native-pitch.samzong.workers.dev/"],
    ["Blueprint briefing", "docs/showcase/briefing.png", "https://blueprint-session-briefing.samzong.workers.dev/"],
    ["Mosoo archive", "docs/showcase/archive.png", "https://mosoo-product-inquiry.samzong.workers.dev/"],
  ]) {
    assert.ok(readme.includes(`[![${label}](${file})](${host})`), `missing ${file}`);
    assert.ok((await stat(path.join(repoRoot, file))).isFile(), `missing file ${file}`);
  }
  await assert.rejects(stat(path.join(repoRoot, "README.zh-CN.md")), { code: "ENOENT" });
});

test("pitch inlines local images from sections.html across supported formats", async (t) => {
  const root = await tempDir(t, "blueprint-pitch-inline-");
  await cp(pitchFixture, root, { recursive: true });
  const srcDir = path.join(root, "src");
  await mkdir(path.join(srcDir, "assets"), { recursive: true });
  await writeFile(path.join(srcDir, "shot.png"), Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]));
  await writeFile(path.join(srcDir, "photo.jpg"), Buffer.from([255, 216, 255, 224]));
  await writeFile(path.join(srcDir, "photo-alt.jpeg"), Buffer.from([255, 216, 255, 225]));
  await writeFile(path.join(srcDir, "frame.webp"), Buffer.from("RIFF0000WEBP"));
  await writeFile(
    path.join(srcDir, "assets", "diagram.svg"),
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>',
  );
  const sectionsFile = path.join(srcDir, "sections.html");
  const original = await readFile(sectionsFile, "utf8");
  const images = [
    '<img src="src/shot.png" alt="png">',
    '<img src="photo.jpg?v=1" alt="jpg">',
    '<img src="src/photo-alt.jpeg" alt="jpeg">',
    '<img src="src/frame.webp" alt="webp">',
    '<img src="assets/diagram.svg" alt="svg">',
  ].join("");
  await writeFile(sectionsFile, original.replace("</section>", `${images}</section>`));

  const entry = await createPitch(root);
  const html = await readFile(entry, "utf8");
  assert.equal(await checkEntry(entry), entry);
  assert.match(html, /data:image\/png;base64,/);
  assert.match(html, /data:image\/jpeg;base64,/);
  assert.match(html, /data:image\/webp;base64,/);
  assert.match(html, /data:image\/svg\+xml;base64,/);
  for (const ref of ["src/shot.png", "photo.jpg", "photo-alt.jpeg", "frame.webp", "assets/diagram.svg"]) {
    assert.equal(html.includes(ref), false, `residual ref ${ref}`);
  }
});

test("pitch rejects unsafe paths, outside symlinks, and non-portable references", async (t) => {
  const parent = await tempDir(t, "blueprint-pitch-bounds-");
  const root = path.join(parent, "project");
  await cp(pitchFixture, root, { recursive: true });
  const srcDir = path.join(root, "src");
  const sectionsFile = path.join(srcDir, "sections.html");
  const original = await readFile(sectionsFile, "utf8");
  await writeFile(path.join(parent, "secret.png"), "secret");
  await writeFile(path.join(root, "outside-src.png"), "outside");
  await symlink(path.join(parent, "secret.png"), path.join(srcDir, "link-parent.png"));
  await symlink(path.join(root, "outside-src.png"), path.join(srcDir, "link-root.png"));
  await writeFile(path.join(srcDir, "anim.gif"), "GIF89a");

  for (const [snippet, pattern] of [
    ['<img src="../outside-src.png" alt="">', /must stay inside the project/],
    ['<img src="src/../../secret.png" alt="">', /must stay inside the project/],
    ['<img src="src/link-parent.png" alt="">', /must stay inside the project/],
    ['<img src="link-root.png" alt="">', /must stay inside the project src directory/],
    ['<img src="src/missing.png" alt="">', /missing local image/],
    ['<img src="src/anim.gif" alt="">', /must be a PNG, JPEG, SVG, or WebP file/],
    ['<a href="docs/guide.html">Guide</a>', /local URL in href is not portable/],
    ['<img srcset="src/missing.png 1x" alt="">', /srcset is not supported/],
    ['<div style="background:url(src/missing.png)"></div>', /local CSS assets are not supported/],
  ] as const) {
    await writeFile(sectionsFile, original.replace("</section>", `${snippet}</section>`));
    await assert.rejects(createPitch(root), pattern);
  }

  await writeFile(sectionsFile, original);
  const entry = await createPitch(root);
  const compiled = await readFile(entry, "utf8");
  assert.throws(
    () => checkPitchOutput(compiled.replace("</section>", '<img src="src/shot.png" alt=""></section>'), entry),
    /local URL in src is not portable/,
  );
});

test("slides capacity accepts 15-20 line code slides while rejecting 45+ line code walls", () => {
  const wrapSlide = (body: string) =>
    `<html data-blueprint-preset="slides" data-blueprint-theme="dify-x"><body><div class="reveal"><div class="slides"><section><div class="slide-shell"><div class="slide-header"><div class="eyebrow">Pipeline</div><h2>Compile once into a portable bundle</h2><p class="lede">Validate semantic inputs and inline every local image before writing output.</p></div>${body}</div></section></div></div><script>Reveal.initialize({plugins:[RevealNotes]})</script></body></html>`;

  const tsLines = [
    "export async function compileDeck(root: string): Promise<string> {",
    "  const sourceDir = path.join(root, 'src');",
    "  const configPath = path.join(sourceDir, 'slides.json');",
    "  const rawConfig = await readFile(configPath, 'utf8');",
    "  const config = parseConfig(rawConfig, configPath);",
    "  const themeCss = await readFile(themePath(config.theme), 'utf8');",
    "  const customCss = await optionalFile(path.join(sourceDir, 'style.css'));",
    "  assertPortableCss(customCss, 'style.css');",
    "  const locales = await Promise.all(config.locales.map((item) => compileLocale(item, sourceDir)));",
    "  assertMatchingTopologies(locales, configPath);",
    "  const html = renderSlidesDocument({ config, locales, themeCss, customCss });",
    "  const entry = path.join(root, 'index.html');",
    "  checkSlidesOutput(html, entry);",
    "  await writeFile(entry, html);",
    "  return entry;",
    "}",
    "const output = await compileDeck(process.cwd());",
    "process.stdout.write(output + '\\n');",
  ];
  const twentyLines = [...tsLines, "const verified = checkEntry(output);", "export { verified };"].join("\n");
  assert.equal(twentyLines.split("\n").length, 20);
  const realisticSlide = wrapSlide(
    `<div class="split wide-right"><div class="panel"><h3>Checks</h3><ul><li>Validate markup</li><li>Inline local assets</li><li>Verify deck topology</li></ul></div><pre><code>${twentyLines}</code></pre></div>`,
  );
  assert.doesNotThrow(() => checkSlidesOutput(realisticSlide, "code-20.html"));

  const denseWall = Array.from(
    { length: 46 },
    (_, index) => `const stage${index} = await compileStage(sourceDir, config.locales[${index % 3}], options.strict);`,
  ).join("\n");
  assert.throws(
    () => checkSlidesOutput(wrapSlide(`<pre><code>${denseWall}</code></pre>`), "wall-dense.html"),
    /exceeds the viewport content budget .* and is likely to be clipped/,
  );

  const sparseWall = Array.from({ length: 46 }, (_, index) => `  k${index}: 1,`).join("\n");
  assert.throws(
    () => checkSlidesOutput(wrapSlide(`<pre><code>${sparseWall}</code></pre>`), "wall-sparse.html"),
    /exceeds the viewport content budget .* and is likely to be clipped/,
  );
});

test("dify-x dark slides remap semantic CSS tokens and guard chrome for overview and print-pdf", async () => {
  const css = await readFile(path.join(repoRoot, "src", "presets", "slides-dify-x.css"), "utf8");
  const darkBlock = css.match(/\.reveal \.slides section\.dark\s*\{([^}]*)\}/)?.[1];
  assert.ok(darkBlock, "missing .reveal .slides section.dark rule");
  for (const token of ["--ink:", "--muted:", "--soft:", "--line:", "--surface:", "--surface-alt:", "--dify-blue:", "--dify-blue-deep:", "--positive:", "--caution:", "--danger:"]) {
    assert.ok(darkBlock.includes(token), `missing dark token ${token}`);
  }
  assert.match(css, /html:not\(\.print-pdf\)\s+body:has\(\.reveal:not\(\.overview\)\s+\.slides\s+section\.present\.dark\)/);
  assert.doesNotMatch(css, /body:has\(\.reveal\s+\.slides\s+section\.present\.dark\)/);
});
