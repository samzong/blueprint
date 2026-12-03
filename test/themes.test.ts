import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import { checkEntry, main } from "../src/cli.ts";
import { readProject } from "../src/project.ts";

async function withConfigDir<T>(run: (configDir: string) => Promise<T>): Promise<T> {
  const configDir = await mkdtemp(path.join(os.tmpdir(), "blueprint-theme-config-"));
  const previous = process.env.BLUEPRINT_CONFIG_DIR;
  process.env.BLUEPRINT_CONFIG_DIR = configDir;
  try {
    return await run(configDir);
  } finally {
    if (previous === undefined) delete process.env.BLUEPRINT_CONFIG_DIR;
    else process.env.BLUEPRINT_CONFIG_DIR = previous;
    await rm(configDir, { force: true, recursive: true });
  }
}

async function captureMain(argv: string[]): Promise<{ code: number; stdout: string }> {
  const originalWrite = process.stdout.write;
  let stdout = "";
  process.stdout.write = ((chunk: string | Uint8Array) => {
    stdout += chunk.toString();
    return true;
  }) as typeof process.stdout.write;
  try {
    const code = await main(argv);
    return { code, stdout };
  } finally {
    process.stdout.write = originalWrite;
  }
}

async function writeTheme(
  configDir: string,
  id: string,
  files: Record<string, string | Buffer>,
): Promise<string> {
  const dir = path.join(configDir, "themes", id);
  await mkdir(dir, { recursive: true });
  for (const [relativePath, content] of Object.entries(files)) {
    const target = path.join(dir, ...relativePath.split("/"));
    await mkdir(path.dirname(target), { recursive: true });
    await writeFile(target, content);
  }
  return dir;
}

test("supports a STYLE.md-only theme lifecycle, default config, and clear", async () => {
  const workspace = await mkdtemp(path.join(os.tmpdir(), "blueprint-theme-lifecycle-"));
  try {
    await withConfigDir(async (configDir) => {
      const emptyList = await captureMain(["theme", "list", "--json"]);
      assert.equal(emptyList.code, 0);
      assert.equal(emptyList.stdout, "[]\n");

      const styleBody = "# Minimal Theme\n\n```css\n:root {\n  --bg: #f6f6f4;\n  --fg: #1d1f21;\n}\n```\n";
      await writeTheme(configDir, "nordic-paper", { "STYLE.md": styleBody });

      const checkOne = await captureMain(["theme", "check", "nordic-paper", "--json"]);
      assert.equal(checkOne.code, 0);
      const checkJson = JSON.parse(checkOne.stdout) as {
        pass: boolean;
        themes: Array<{
          hasBrandAssets: boolean;
          hasThemeJson: boolean;
          id: string;
          preset: string;
          sha256: string;
          valid: boolean;
        }>;
      };
      assert.equal(checkJson.pass, true);
      assert.equal(checkJson.themes.length, 1);
      assert.equal(checkJson.themes[0].id, "nordic-paper");
      assert.equal(checkJson.themes[0].preset, "html");
      assert.equal(checkJson.themes[0].hasThemeJson, false);
      assert.equal(checkJson.themes[0].hasBrandAssets, false);
      assert.match(checkJson.themes[0].sha256, /^[a-f0-9]{64}$/);
      assert.equal(checkJson.themes[0].valid, true);

      const useRes = await captureMain(["theme", "use", "nordic-paper"]);
      assert.equal(useRes.code, 0);
      assert.match(useRes.stdout, /Default user theme set to nordic-paper/);

      const configJson = JSON.parse(await readFile(path.join(configDir, "config.json"), "utf8")) as {
        defaults?: { html?: string };
      };
      assert.deepEqual(configJson, { defaults: { html: "nordic-paper" } });

      const listRes = await captureMain(["theme", "list", "--json"]);
      assert.equal(listRes.code, 0);
      const listed = JSON.parse(listRes.stdout) as Array<{ default: boolean; id: string; sha256: string; valid: boolean }>;
      assert.equal(listed.length, 1);
      assert.equal(listed[0].default, true);
      assert.equal(listed[0].sha256, checkJson.themes[0].sha256);
      assert.equal(listed[0].valid, true);

      const project = path.join(workspace, "report");
      const createRes = await captureMain(["create", "html", project]);
      assert.equal(createRes.code, 0);
      assert.match(createRes.stdout, /^Using theme: nordic-paper\n/);

      const snapshotStyle = await readFile(path.join(project, ".blueprint", "theme", "STYLE.md"), "utf8");
      assert.equal(snapshotStyle, styleBody);
      const manifest = await readProject(project);
      assert.deepEqual(manifest.theme, { id: "nordic-paper", sha256: checkJson.themes[0].sha256 });
      assert.equal(await checkEntry(project), path.join(project, "index.html"));

      const clearRes = await captureMain(["theme", "use", "--clear"]);
      assert.equal(clearRes.code, 0);
      assert.match(clearRes.stdout, /Cleared default user theme/);

      const plainProject = path.join(workspace, "plain");
      const plainCreate = await captureMain(["create", "html", plainProject]);
      assert.equal(plainCreate.code, 0);
      assert.doesNotMatch(plainCreate.stdout, /Using theme:/);
      const plainManifest = await readProject(plainProject);
      assert.equal(plainManifest.theme, undefined);
      await assert.rejects(readFile(path.join(plainProject, ".blueprint", "theme", "STYLE.md")));
    });
  } finally {
    await rm(workspace, { force: true, recursive: true });
  }
});

test("validates optional theme.json contrast, CSS drift, preset scope, and brand logo", async () => {
  const workspace = await mkdtemp(path.join(os.tmpdir(), "blueprint-theme-json-"));
  try {
    await withConfigDir(async (configDir) => {
      const dualStyle = [
        "# Dual Mode",
        "",
        "```css",
        ':root, [data-theme="light"] {',
        "  --bg: #fff;",
        "  --fg: #111111;",
        "  --accent: #0558b8;",
        "}",
        '[data-theme="dark"] {',
        "  --bg: #161719;",
        "  --fg: #f1f1f2;",
        "  --accent: #58a6ff;",
        "}",
        "@media (prefers-color-scheme: dark) {",
        '  :root:not([data-theme="light"]) {',
        "    --bg: #161719;",
        "    --fg: #f1f1f2;",
        "    --accent: #58a6ff;",
        "  }",
        "}",
        "```",
        "",
      ].join("\n");

      const validThemeJson = {
        brand: { logo: "assets/mark.svg", name: "Acme", tagline: "Systems" },
        description: "Dual-mode palette",
        mode: "both",
        palettes: {
          dark: {
            marks: { accent: "#58a6ff" },
            surfaces: { bg: "#161719" },
            text: { fg: "#f1f1f2" },
          },
          light: {
            marks: { accent: "#0558b8" },
            surfaces: { bg: "#ffffff" },
            text: { fg: "#111111" },
          },
        },
        preset: "html",
      };

      await writeTheme(configDir, "acme-brand", {
        "STYLE.md": dualStyle,
        "assets/mark.svg": '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/></svg>',
        "theme.json": JSON.stringify(validThemeJson, null, 2),
      });

      const okRes = await captureMain(["theme", "check", "acme-brand", "--json"]);
      assert.equal(okRes.code, 0);
      const okData = JSON.parse(okRes.stdout) as {
        pass: boolean;
        themes: Array<{ contrast: { pairs: unknown[]; pass: boolean }; hasBrandAssets: boolean; hasThemeJson: boolean }>;
      };
      assert.equal(okData.pass, true);
      assert.equal(okData.themes[0].hasThemeJson, true);
      assert.equal(okData.themes[0].hasBrandAssets, true);
      assert.equal(okData.themes[0].contrast.pass, true);
      assert.equal(okData.themes[0].contrast.pairs.length, 4);

      const project = path.join(workspace, "branded");
      const createRes = await captureMain(["create", "html", project, "--theme", "acme-brand"]);
      assert.equal(createRes.code, 0);
      assert.match(
        await readFile(path.join(project, ".blueprint", "theme", "assets", "mark.svg"), "utf8"),
        /<svg/,
      );

      await writeTheme(configDir, "low-text", {
        "STYLE.md": "```css\n:root {\n  --bg: #ffffff;\n  --fg: #999999;\n}\n```\n",
        "theme.json": JSON.stringify({
          palettes: {
            light: {
              surfaces: { bg: "#ffffff" },
              text: { fg: "#999999" },
            },
          },
        }),
      });
      const lowTextRes = await captureMain(["theme", "check", "low-text", "--json"]);
      assert.equal(lowTextRes.code, 1);
      assert.match(lowTextRes.stdout, /< 4\.5:1/);

      await writeTheme(configDir, "low-mark", {
        "STYLE.md": "```css\n:root {\n  --bg: #ffffff;\n  --fg: #111111;\n  --accent: #cccccc;\n}\n```\n",
        "theme.json": JSON.stringify({
          palettes: {
            light: {
              marks: { accent: "#cccccc" },
              surfaces: { bg: "#ffffff" },
              text: { fg: "#111111" },
            },
          },
        }),
      });
      const lowMarkRes = await captureMain(["theme", "check", "low-mark", "--json"]);
      assert.equal(lowMarkRes.code, 1);
      assert.match(lowMarkRes.stdout, /< 3:1/);

      await writeTheme(configDir, "drift-dark", {
        "STYLE.md": dualStyle.replaceAll("--fg: #f1f1f2;", "--fg: #d0d0d0;"),
        "theme.json": JSON.stringify({
          palettes: validThemeJson.palettes,
        }),
      });
      const driftRes = await captureMain(["theme", "check", "drift-dark", "--json"]);
      assert.equal(driftRes.code, 1);
      assert.match(driftRes.stdout, /--fg is #f1f1f2 in theme\.json but #d0d0d0 in STYLE\.md/);

      await writeTheme(configDir, "drift-internal", {
        "STYLE.md": dualStyle.replace("--fg: #f1f1f2;", "--fg: #d0d0d0;"),
        "theme.json": JSON.stringify({
          palettes: validThemeJson.palettes,
        }),
      });
      const internalDriftRes = await captureMain(["theme", "check", "drift-internal", "--json"]);
      assert.equal(internalDriftRes.code, 1);
      assert.match(internalDriftRes.stdout, /conflicting values for --fg in dark CSS/);

      await writeTheme(configDir, "wrong-preset", {
        "STYLE.md": "# Slides theme\n",
        "theme.json": JSON.stringify({ preset: "slides" }),
      });
      const presetRes = await captureMain(["theme", "check", "wrong-preset", "--json"]);
      assert.equal(presetRes.code, 1);
      const presetData = JSON.parse(presetRes.stdout) as {
        pass: boolean;
        themes: Array<{ failures: string[]; preset: string | null; valid: boolean }>;
      };
      assert.equal(presetData.pass, false);
      assert.equal(presetData.themes[0].valid, false);
      assert.equal(presetData.themes[0].preset, null);
      assert.match(presetData.themes[0].failures[0], /only html, prototype-lite, and prototype-full presets/);

      for (const protoPreset of ["prototype-lite", "prototype-full"] as const) {
        const themeId = `proto-${protoPreset}`;
        await writeTheme(configDir, themeId, {
          "STYLE.md": "# Prototype Brand\n",
          "theme.json": JSON.stringify({ preset: protoPreset }),
        });
        const protoCheck = await captureMain(["theme", "check", themeId, "--json"]);
        assert.equal(protoCheck.code, 0);
        const protoJson = JSON.parse(protoCheck.stdout) as { pass: boolean; themes: Array<{ preset: string; valid: boolean }> };
        assert.equal(protoJson.pass, true);
        assert.equal(protoJson.themes[0].preset, protoPreset);
        assert.equal(protoJson.themes[0].valid, true);
      }

      await writeTheme(configDir, "bad-logo-ext", {
        "STYLE.md": "# Theme\n",
        "logo.txt": "not an image",
        "theme.json": JSON.stringify({ brand: { logo: "logo.txt" } }),
      });
      assert.equal((await captureMain(["theme", "check", "bad-logo-ext"])).code, 1);

      await writeTheme(configDir, "escape-logo", {
        "STYLE.md": "# Theme\n",
        "theme.json": JSON.stringify({ brand: { logo: "../outside.svg" } }),
      });
      assert.equal((await captureMain(["theme", "check", "escape-logo"])).code, 1);
    });
  } finally {
    await rm(workspace, { force: true, recursive: true });
  }
});

test("enforces theme trust boundaries, id restrictions, symlinks, UTF-8, and size limits", async () => {
  const outside = await mkdtemp(path.join(os.tmpdir(), "blueprint-theme-outside-"));
  const repoProject = path.join(outside, "repo-project");
  try {
    await withConfigDir(async (configDir) => {
      await mkdir(path.join(configDir, "themes"), { recursive: true });
      await writeFile(path.join(outside, "secret.md"), "# Secret\n");

      for (const badId of [
        "dify-x",
        "paper-mint",
        "briefing",
        "win98-web",
        "html-workbench",
        "default",
        "none",
        "Upper",
        "-leading",
        "trailing-",
        "a/b",
        "../escape",
        "a".repeat(65),
      ]) {
        const res = await captureMain(["theme", "check", badId, "--json"]);
        assert.equal(res.code, 1, badId);
        await assert.rejects(main(["theme", "use", badId]));
      }

      const symlinkTheme = path.join(configDir, "themes", "linked-dir");
      const realTarget = path.join(outside, "real-theme");
      await mkdir(realTarget, { recursive: true });
      await writeFile(path.join(realTarget, "STYLE.md"), "# Linked\n");
      await symlink(realTarget, symlinkTheme);
      const linkDirCheck = await captureMain(["theme", "check", "linked-dir", "--json"]);
      assert.equal(linkDirCheck.code, 1);
      assert.match(linkDirCheck.stdout, /symbolic link/);

      const fileLinkDir = path.join(configDir, "themes", "linked-style");
      await mkdir(fileLinkDir, { recursive: true });
      await symlink(path.join(outside, "secret.md"), path.join(fileLinkDir, "STYLE.md"));
      const linkFileCheck = await captureMain(["theme", "check", "linked-style", "--json"]);
      assert.equal(linkFileCheck.code, 1);
      assert.match(linkFileCheck.stdout, /symbolic link/);

      await writeTheme(configDir, "empty-style", { "STYLE.md": "   \n  " });
      assert.equal((await captureMain(["theme", "check", "empty-style"])).code, 1);

      await writeTheme(configDir, "bad-utf8", { "STYLE.md": Buffer.from([0xff, 0xfe, 0xfd]) });
      assert.equal((await captureMain(["theme", "check", "bad-utf8"])).code, 1);

      await writeTheme(configDir, "too-large", { "STYLE.md": "a".repeat(256 * 1024 + 1) });
      assert.equal((await captureMain(["theme", "check", "too-large"])).code, 1);

      await writeTheme(configDir, "missing-style", { "theme.json": "{}" });
      assert.equal((await captureMain(["theme", "check", "missing-style"])).code, 1);

      const allCheck = await captureMain(["theme", "check"]);
      assert.equal(allCheck.code, 1);

      await assert.rejects(main(["theme", "use", "empty-style"]));
      await assert.rejects(readFile(path.join(configDir, "config.json")));

      await mkdir(path.join(repoProject, ".blueprint", "themes", "repo-local"), { recursive: true });
      await writeFile(path.join(repoProject, ".blueprint", "themes", "repo-local", "STYLE.md"), "# Untrusted\n");
      const listOutput = await captureMain(["theme", "list", "--json"]);
      assert.doesNotMatch(listOutput.stdout, /repo-local/);
      await assert.rejects(
        main(["create", "html", path.join(outside, "new-site"), "--theme", "repo-local"]),
        /not found/,
      );

      const linkedThemesRoot = await mkdtemp(path.join(os.tmpdir(), "blueprint-linked-themes-root-"));
      try {
        await symlink(path.join(repoProject, ".blueprint", "themes"), path.join(linkedThemesRoot, "themes"));
        const savedConfigDir = process.env.BLUEPRINT_CONFIG_DIR;
        process.env.BLUEPRINT_CONFIG_DIR = linkedThemesRoot;
        try {
          await assert.rejects(main(["theme", "list", "--json"]), /symbolic link/);
          const linkedCheck = await captureMain(["theme", "check", "repo-local", "--json"]);
          assert.equal(linkedCheck.code, 1);
          assert.match(linkedCheck.stdout, /symbolic link/);
          await assert.rejects(main(["theme", "use", "repo-local"]), /symbolic link/);
          await assert.rejects(
            main(["create", "html", path.join(outside, "linked-root-site"), "--theme", "repo-local"]),
            /symbolic link/,
          );
        } finally {
          process.env.BLUEPRINT_CONFIG_DIR = savedConfigDir;
        }
      } finally {
        await rm(linkedThemesRoot, { force: true, recursive: true });
      }
    });
  } finally {
    await rm(outside, { force: true, recursive: true });
  }
});


test("theme mode requires matching declared palettes", async () => {
  const { validateThemeDirectory } = await import("../src/theme-validation.ts");
  const palette = { surfaces: { bg: "#ffffff" }, text: { fg: "#000000" } };
  await withConfigDir(async (configDir) => {
    const dir = await writeTheme(configDir, "mode-test", { "STYLE.md": "# Theme" });
    const metadata = path.join(dir, "theme.json");
    for (const [mode, palettes] of [
      ["both", { light: palette }], ["both", { dark: palette }],
      ["light", { dark: palette }], ["dark", { light: palette }],
    ]) {
      await writeFile(metadata, JSON.stringify({ preset: "html", mode, palettes }));
      await assert.rejects(validateThemeDirectory(dir, "mode-test"), /requires palettes\./);
    }
    for (const mode of ["both", "light", "dark"]) {
      await writeFile(metadata, JSON.stringify({ preset: "html", mode }));
      await validateThemeDirectory(dir, "mode-test");
      await writeFile(metadata, JSON.stringify({ preset: "html", mode, palettes: { light: palette, dark: palette } }));
      await validateThemeDirectory(dir, "mode-test");
    }
  });
});
