import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { chmod, mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { checkEntry, main, parseArgs, preview } from "../src/cli.ts";
import { resolveDeployPlan } from "../src/deploy-plan.ts";
import { readProject } from "../src/project.ts";

const repository = fileURLToPath(new URL("..", import.meta.url));

async function withConfigDir<T>(run: (configDir: string) => Promise<T>): Promise<T> {
  const configDir = await mkdtemp(path.join(os.tmpdir(), "blueprint-theme-cli-config-"));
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

test("preserves recorded html themes on repeat create, keeps snapshots self-contained, and excludes dotfiles on deploy", async () => {
  const workspace = await mkdtemp(path.join(os.tmpdir(), "blueprint-theme-snapshot-"));
  const originalPath = process.env.PATH;
  const originalAccounts = process.env.BLUEPRINT_TEST_ACCOUNTS;
  const originalLog = process.env.BLUEPRINT_TEST_LOG;
  const originalFetch = globalThis.fetch;

  try {
    await withConfigDir(async (configDir) => {
      await writeTheme(configDir, "alpha", { "STYLE.md": "# Alpha\n" });
      await writeTheme(configDir, "beta", { "STYLE.md": "# Beta\n" });
      await captureMain(["theme", "use", "alpha"]);

      const unthemedWithFlag = path.join(workspace, "no-theme-site");
      const noThemeRes = await captureMain(["create", "html", unthemedWithFlag, "--no-theme"]);
      assert.equal(noThemeRes.code, 0);
      assert.doesNotMatch(noThemeRes.stdout, /Using theme:/);
      assert.equal((await readProject(unthemedWithFlag)).theme, undefined);

      const repeatUnthemed = await captureMain(["create", "html", unthemedWithFlag]);
      assert.equal(repeatUnthemed.code, 0);
      assert.doesNotMatch(repeatUnthemed.stdout, /Using theme:/);
      assert.equal((await readProject(unthemedWithFlag)).theme, undefined);

      const overridden = path.join(workspace, "override-site");
      const overrideRes = await captureMain(["create", "html", overridden, "--theme", "beta"]);
      assert.equal(overrideRes.code, 0);
      assert.match(overrideRes.stdout, /^Using theme: beta\n/);
      const betaDigest = (await readProject(overridden)).theme?.sha256;
      assert.ok(betaDigest);

      await writeFile(path.join(overridden, "index.html"), "<html><head></head><body>custom body</body></html>");
      await captureMain(["theme", "use", "alpha"]);
      await rm(path.join(configDir, "themes", "beta"), { force: true, recursive: true });

      assert.equal(await checkEntry(overridden), path.join(overridden, "index.html"));
      const repeatThemed = await captureMain(["create", "html", overridden]);
      assert.equal(repeatThemed.code, 0);
      assert.match(repeatThemed.stdout, /^Using theme: beta\n/);
      assert.equal(
        await readFile(path.join(overridden, "index.html"), "utf8"),
        "<html><head></head><body>custom body</body></html>",
      );
      assert.deepEqual((await readProject(overridden)).theme, { id: "beta", sha256: betaDigest });

      const switchRes = await captureMain(["create", "html", overridden, "--theme", "alpha"]);
      assert.equal(switchRes.code, 0);
      assert.match(switchRes.stdout, /^Using theme: alpha\n/);
      assert.equal(await readFile(path.join(overridden, ".blueprint", "theme", "STYLE.md"), "utf8"), "# Alpha\n");
      assert.equal(
        await readFile(path.join(overridden, "index.html"), "utf8"),
        "<html><head></head><body>custom body</body></html>",
      );
      assert.equal((await readProject(overridden)).theme?.id, "alpha");

      const bin = path.join(workspace, "bin");
      const log = path.join(workspace, "deploy.json");
      await mkdir(bin);
      await writeFile(
        path.join(bin, "wrangler"),
        `#!/usr/bin/env node
import { readdirSync, writeFileSync } from "node:fs";
const args = process.argv.slice(2);
if (args[0] === "--version") console.log("wrangler 4.105.0");
else if (args[0] === "whoami") console.log(JSON.stringify({ loggedIn: true, accounts: [{ id: "acc", name: "personal" }] }));
else {
  const assets = args[args.indexOf("--assets") + 1];
  writeFileSync(process.env.BLUEPRINT_TEST_LOG, JSON.stringify({ files: readdirSync(assets) }));
  writeFileSync(process.env.WRANGLER_OUTPUT_FILE_PATH, JSON.stringify({ type: "deploy", targets: ["https://theme-demo.example"] }) + "\\n");
}
`,
      );
      await chmod(path.join(bin, "wrangler"), 0o755);
      process.env.PATH = `${bin}${path.delimiter}${originalPath}`;
      process.env.BLUEPRINT_TEST_ACCOUNTS = JSON.stringify([{ id: "acc", name: "personal" }]);
      process.env.BLUEPRINT_TEST_LOG = log;
      globalThis.fetch = async () => new Response("ok", { status: 200 });

      const deployRes = await captureMain(["deploy", overridden, "--name", "theme-demo"]);
      assert.equal(deployRes.code, 0);
      assert.deepEqual(JSON.parse(await readFile(log, "utf8")).files, ["index.html"]);

      await writeFile(path.join(overridden, ".blueprint", "theme", "STYLE.md"), "# Tampered\n");
      await assert.rejects(checkEntry(overridden), /digest mismatch/);
      await assert.rejects(main(["create", "html", overridden]), /digest mismatch/);

      await writeFile(path.join(overridden, ".blueprint", "theme", "STYLE.md"), "");
      await assert.rejects(checkEntry(overridden), /STYLE\.md must not be empty/);

      await rm(path.join(overridden, ".blueprint", "theme", "STYLE.md"));
      await assert.rejects(checkEntry(overridden), /missing required STYLE\.md/);

      const clearProjectRes = await captureMain(["create", "html", overridden, "--no-theme"]);
      assert.equal(clearProjectRes.code, 0);
      assert.doesNotMatch(clearProjectRes.stdout, /Using theme:/);
      assert.equal((await readProject(overridden)).theme, undefined);
      assert.equal(await checkEntry(overridden), path.join(overridden, "index.html"));

      const orphanDir = path.join(unthemedWithFlag, ".blueprint", "theme");
      await mkdir(orphanDir, { recursive: true });
      await symlink(path.join(configDir, "themes", "alpha", "STYLE.md"), path.join(orphanDir, "STYLE.md"));
      await assert.rejects(checkEntry(unthemedWithFlag), /unexpected theme snapshot/);
      await assert.rejects(main(["create", "html", unthemedWithFlag]), /unexpected theme snapshot/);
      await rm(path.join(unthemedWithFlag, ".blueprint"), { force: true, recursive: true });
    });
  } finally {
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    if (originalAccounts === undefined) delete process.env.BLUEPRINT_TEST_ACCOUNTS;
    else process.env.BLUEPRINT_TEST_ACCOUNTS = originalAccounts;
    if (originalLog === undefined) delete process.env.BLUEPRINT_TEST_LOG;
    else process.env.BLUEPRINT_TEST_LOG = originalLog;
    globalThis.fetch = originalFetch;
    await rm(workspace, { force: true, recursive: true });
  }
});

test("parses theme CLI flags and rejects invalid preset combinations", async () => {
  assert.deepEqual(parseArgs(["theme", "list", "--json"]), {
    command: "theme",
    json: true,
    port: 0,
    subcommand: "list",
    target: undefined,
  });
  assert.deepEqual(parseArgs(["theme", "check", "acme", "--json"]), {
    command: "theme",
    json: true,
    port: 0,
    subcommand: "check",
    target: "acme",
  });
  assert.deepEqual(parseArgs(["theme", "use", "acme"]), {
    clear: false,
    command: "theme",
    port: 0,
    subcommand: "use",
    target: "acme",
  });
  assert.deepEqual(parseArgs(["theme", "use", "--clear"]), {
    clear: true,
    command: "theme",
    port: 0,
    subcommand: "use",
    target: undefined,
  });
  assert.deepEqual(parseArgs(["create", "html", "demo", "--theme", "acme"]), {
    command: "create",
    output: undefined,
    port: 0,
    preset: "html",
    target: "demo",
    theme: "acme",
  });
  assert.deepEqual(parseArgs(["create", "html", "demo", "--no-theme"]), {
    command: "create",
    noTheme: true,
    output: undefined,
    port: 0,
    preset: "html",
    target: "demo",
  });

  assert.throws(() => parseArgs(["create", "html", "demo", "--theme", "acme", "--no-theme"]), /cannot be combined/);
  assert.throws(
    () => parseArgs(["create", "pitch", "demo", "--theme", "acme"]),
    /only supported for html, prototype-lite, and prototype-full/,
  );
  assert.throws(
    () => parseArgs(["create", "slides", "demo", "--no-theme"]),
    /src\/slides\.json/,
  );
  assert.deepEqual(parseArgs(["create", "prototype-lite", "demo", "--theme", "acme"]), {
    command: "create",
    output: undefined,
    port: 0,
    preset: "prototype-lite",
    target: "demo",
    theme: "acme",
  });
  assert.deepEqual(parseArgs(["create", "prototype-full", "demo", "--no-theme"]), {
    command: "create",
    noTheme: true,
    output: undefined,
    port: 0,
    preset: "prototype-full",
    target: "demo",
  });
  assert.throws(() => parseArgs(["theme"]), /expected theme list, theme check, or theme use/);
  assert.throws(() => parseArgs(["theme", "use"]), /expected theme use <id> or theme use --clear/);
  assert.throws(() => parseArgs(["theme", "use", "--clear", "acme"]), /--clear cannot be combined/);

  await withConfigDir(async (configDir) => {
    await writeTheme(configDir, "cli-good", { "STYLE.md": "# CLI Good\n" });
    await writeTheme(configDir, "cli-bad", { "STYLE.md": "" });

    const passRun = spawnSync(process.execPath, ["src/bin.ts", "theme", "check", "cli-good"], {
      cwd: repository,
      encoding: "utf8",
      env: process.env,
    });
    assert.equal(passRun.status, 0, passRun.stderr);
    assert.match(passRun.stdout, /^PASS cli-good/);

    const failRun = spawnSync(process.execPath, ["src/bin.ts", "theme", "check", "cli-bad"], {
      cwd: repository,
      encoding: "utf8",
      env: process.env,
    });
    assert.equal(failRun.status, 1);
    assert.match(failRun.stdout, /^FAIL cli-bad/);
  });
});

test("adopting existing HTML ignores the global default theme unless --theme is explicit", async () => {
  const workspace = await mkdtemp(path.join(os.tmpdir(), "blueprint-adopt-default-theme-"));
  const plainSite = path.join(workspace, "plain-existing");
  const themedSite = path.join(workspace, "explicit-existing");

  try {
    await withConfigDir(async (configDir) => {
      await writeTheme(configDir, "brand-default", { "STYLE.md": "# Brand Default\n" });
      assert.equal(await main(["theme", "use", "brand-default"]), 0);

      await mkdir(plainSite);
      await writeFile(path.join(plainSite, "index.html"), "<!doctype html><title>Existing</title><p>{{slot}}</p>");
      assert.equal(await main(["create", "html", plainSite]), 0);
      assert.equal((await readProject(plainSite)).theme, undefined);
      await assert.rejects(
        readFile(path.join(plainSite, ".blueprint", "theme", "STYLE.md"), "utf8"),
        { code: "ENOENT" },
      );

      await mkdir(themedSite);
      await writeFile(path.join(themedSite, "index.html"), "<!doctype html><title>Explicit</title><p>{{slot}}</p>");
      assert.equal(await main(["create", "html", themedSite, "--theme", "brand-default"]), 0);
      assert.equal((await readProject(themedSite)).theme?.id, "brand-default");
      assert.equal(
        await readFile(path.join(themedSite, ".blueprint", "theme", "STYLE.md"), "utf8"),
        "# Brand Default\n",
      );
    });
  } finally {
    await rm(workspace, { force: true, recursive: true });
  }
});

test("supports user theme snapshots on prototype-lite and prototype-full and catches hidden theme asset leaks on check", async () => {
  const workspace = await mkdtemp(path.join(os.tmpdir(), "blueprint-proto-theme-"));
  try {
    await withConfigDir(async (configDir) => {
      await writeTheme(configDir, "acme", {
        "STYLE.md": "# Acme Prototype Theme\n",
        "assets/logo.svg": '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/></svg>',
        "theme.json": JSON.stringify({ brand: { logo: "assets/logo.svg", name: "Acme" }, preset: "html" }),
      });
      await writeTheme(configDir, "alt", { "STYLE.md": "# Alt Theme\n" });
      await captureMain(["theme", "use", "acme"]);

      for (const preset of ["prototype-lite", "prototype-full"] as const) {
        const dir = path.join(workspace, `${preset}-default`);
        const res = await captureMain(["create", preset, dir]);
        assert.equal(res.code, 0);
        assert.match(res.stdout, /^Using theme: acme\n/);
        assert.equal((await readProject(dir)).theme?.id, "acme");
        assert.equal(await readFile(path.join(dir, ".blueprint", "theme", "STYLE.md"), "utf8"), "# Acme Prototype Theme\n");
        assert.equal(await checkEntry(dir), path.join(dir, "index.html"));

        const entryPath = path.join(dir, "index.html");
        const originalHtml = await readFile(entryPath, "utf8");
        const editedHtml = originalHtml.replace("</title>", " Custom</title>");
        await writeFile(entryPath, editedHtml);

        const switchRes = await captureMain(["create", preset, dir, "--theme", "alt"]);
        assert.equal(switchRes.code, 0);
        assert.match(switchRes.stdout, /^Using theme: alt\n/);
        assert.equal((await readProject(dir)).theme?.id, "alt");
        assert.equal(await readFile(entryPath, "utf8"), editedHtml);

        const clearRes = await captureMain(["create", preset, dir, "--no-theme"]);
        assert.equal(clearRes.code, 0);
        assert.equal((await readProject(dir)).theme, undefined);
        await assert.rejects(readFile(path.join(dir, ".blueprint", "theme", "STYLE.md")));
        assert.equal(await checkEntry(dir), entryPath);

        const unthemedDir = path.join(workspace, `${preset}-plain`);
        const plainRes = await captureMain(["create", preset, unthemedDir, "--no-theme"]);
        assert.equal(plainRes.code, 0);
        assert.doesNotMatch(plainRes.stdout, /Using theme:/);
        assert.equal((await readProject(unthemedDir)).theme, undefined);

        const missingThemeDir = path.join(workspace, `${preset}-missing-theme`);
        await assert.rejects(main(["create", preset, missingThemeDir, "--theme", "does-not-exist"]), /not found/);
        await assert.rejects(readFile(path.join(missingThemeDir, "index.html")), { code: "ENOENT" });
      }

      const htmlLeaky = path.join(workspace, "html-leaky");
      assert.equal((await captureMain(["create", "html", htmlLeaky, "--theme", "acme"])).code, 0);
      await writeFile(
        path.join(htmlLeaky, "index.html"),
        '<!doctype html><html><head><title>Leaky</title></head><body><img src=".blueprint/theme/assets/logo.svg" alt="logo"></body></html>',
      );
      await assert.rejects(checkEntry(htmlLeaky), /hidden path.*\.blueprint\/theme\/assets\/logo\.svg/);

      const protoLeaky = path.join(workspace, "proto-leaky");
      assert.equal((await captureMain(["create", "prototype-lite", protoLeaky, "--theme", "acme"])).code, 0);
      const protoHtml = await readFile(path.join(protoLeaky, "index.html"), "utf8");
      await writeFile(
        path.join(protoLeaky, "index.html"),
        protoHtml.replace("<body>", '<body><img src=".blueprint/theme/assets/logo.svg" alt="logo">'),
      );
      await assert.rejects(checkEntry(protoLeaky), /hidden path.*\.blueprint\/theme\/assets\/logo\.svg/);
      await assert.rejects(preview(protoLeaky, undefined, 0), /hidden path.*\.blueprint\/theme\/assets\/logo\.svg/);

      const protoFullLeaky = path.join(workspace, "proto-full-leaky");
      assert.equal((await captureMain(["create", "prototype-full", protoFullLeaky, "--theme", "acme"])).code, 0);
      await mkdir(path.join(protoFullLeaky, "dist"), { recursive: true });
      await writeFile(
        path.join(protoFullLeaky, "dist", "index.html"),
        '<!doctype html><html><head><title>Built</title></head><body><img src=".blueprint/theme/assets/logo.svg" alt="logo"></body></html>',
      );
      await assert.rejects(
        resolveDeployPlan(protoFullLeaky, {}),
        /hidden path.*\.blueprint\/theme\/assets\/logo\.svg/,
      );
    });
  } finally {
    await rm(workspace, { force: true, recursive: true });
  }
});
