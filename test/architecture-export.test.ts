import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import { createArchitecture, exportArchitecture } from "../src/presets/architecture.ts";
import type { ResvgRenderOptions } from "@resvg/resvg-js";

async function exportWithFonts(fonts: Record<string, [string, boolean][]>, text: string | null = "Label", platform: NodeJS.Platform = "linux") {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-fonts-"));
  const warnings: string[] = [];
  let renderOptions: ResvgRenderOptions | undefined;
  try {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>Fonts</title><desc>Font export</desc>${text === null ? "" : `<text x="10" y="20">${text}</text>`}</svg>`;
    const entry = path.join(directory, "index.html");
    await writeFile(entry, `<html>${svg}</html>`);
    const output = await exportArchitecture(entry, "png", undefined, undefined, {
      platform,
      homeDirectory: "/home/test",
      readDirectory: async (dir: string) => {
        if (!fonts[dir]) throw Object.assign(new Error("Missing directory"), { code: "ENOENT" });
        return fonts[dir].map(([name, isDirectory]) => ({ name, isDirectory: () => isDirectory, isFile: () => !isDirectory }));
      },
      renderPng: (_svg: string, options: ResvgRenderOptions) => {
        renderOptions = options;
        return new Uint8Array([137, 80, 78, 71]);
      },
      warn: (message: string) => warnings.push(message),
    });
    assert.deepEqual([...await readFile(output)], [137, 80, 78, 71]);
    return { warnings, renderOptions };
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
}

test("architecture uses Windows font directories on WSL2", async () => {
  const result = await exportWithFonts({ "/mnt/c/Windows/Fonts": [["arial.ttf", false]] });
  assert.deepEqual(result.renderOptions?.font, { loadSystemFonts: true, fontDirs: ["/mnt/c/Windows/Fonts"] });
  assert.deepEqual(result.warnings, []);
});

test("architecture warns for text without Linux fonts", async () => {
  const result = await exportWithFonts({});
  assert.equal(result.warnings.length, 1);
  assert.match(result.warnings[0], /fonts-noto-cjk.*fonts-dejavu.*--format svg/);
  assert.deepEqual((await exportWithFonts({}, "   ")).warnings, []);
  assert.deepEqual((await exportWithFonts({}, null)).warnings, []);
  assert.equal((await exportWithFonts({ "/mnt/c/Windows/Fonts": [] })).warnings.length, 1);
  assert.deepEqual((await exportWithFonts({}, "Label", "darwin")).warnings, []);
});

test("architecture finds nested system and user font files", async () => {
  for (const root of ["/usr/share/fonts", "/usr/local/share/fonts", "/home/test/.local/share/fonts", "/home/test/.fonts"]) {
    for (const extension of ["ttf", "otf", "ttc"]) {
      const result = await exportWithFonts({
        [root]: [["nested", true]],
        [`${root}/nested`]: [[`font.${extension}`, false]],
      });
      assert.deepEqual(result.warnings, []);
      assert.equal(result.renderOptions?.font?.fontDirs, undefined);
    }
  }
});

test("architecture keeps the real PNG and SVG export entrypoints", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-real-export-"));
  try {
    const entry = await createArchitecture(new URL("fixtures/architecture", import.meta.url).pathname, path.join(directory, "index.html"));
    const png = await exportArchitecture(entry, "png");
    assert.deepEqual([...await readFile(png)].slice(0, 8), [137, 80, 78, 71, 13, 10, 26, 10]);
    const svg = await exportArchitecture(entry, "svg");
    assert.match(await readFile(svg, "utf8"), /<svg/);
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
});
