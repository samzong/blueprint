import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdir, mkdtemp, readFile, realpath, rm, stat, symlink, truncate, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { main, preview } from "../src/cli.ts";
import { maxStaticAssetBytes } from "../src/deploy.ts";
import { recordProject } from "../src/project.ts";

async function withMockWrangler(
  run: (context: { directory: string; log: string; stateDir: string }) => Promise<void>,
): Promise<void> {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-unmanaged-wrangler-"));
  const bin = path.join(directory, "bin");
  const log = path.join(directory, "args.json");
  const stateDir = path.join(directory, "state");
  await mkdir(bin);
  await writeFile(
    path.join(bin, "wrangler"),
    `#!/usr/bin/env node
import { appendFileSync, existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
const args = process.argv.slice(2);
appendFileSync(process.env.BLUEPRINT_TEST_LOG + ".calls", JSON.stringify(args) + "\\n");
if (args[0] === "--version") {
  console.log("wrangler 4.105.0");
} else if (args[0] === "whoami") {
  console.log(JSON.stringify({
    loggedIn: true,
    accounts: JSON.parse(process.env.BLUEPRINT_TEST_ACCOUNTS),
  }));
} else {
  const assets = args.indexOf("--assets") >= 0 ? args[args.indexOf("--assets") + 1] : process.cwd();
  const configPath = join(process.cwd(), "wrangler.jsonc");
  const assetsDir = configPath && existsSync(configPath)
    ? join(process.cwd(), JSON.parse(readFileSync(configPath, "utf8")).assets.directory)
    : assets;
  const listFiles = (dir, prefix = "") => {
    const out = [];
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const rel = prefix ? prefix + "/" + entry.name : entry.name;
      if (entry.isDirectory()) out.push(...listFiles(join(dir, entry.name), rel));
      else out.push(rel);
    }
    return out.sort();
  };
  writeFileSync(process.env.BLUEPRINT_TEST_LOG, JSON.stringify({
    args,
    files: listFiles(assetsDir),
  }));
  writeFileSync(
    process.env.WRANGLER_OUTPUT_FILE_PATH,
    JSON.stringify({ type: "deploy", targets: ["https://blueprint-demo.example"] }) + "\\n",
  );
}
`,
    { mode: 0o755 },
  );

  const originalPath = process.env.PATH;
  const originalAccounts = process.env.BLUEPRINT_TEST_ACCOUNTS;
  const originalCloudflareAccountId = process.env.CLOUDFLARE_ACCOUNT_ID;
  const originalStateDir = process.env.BLUEPRINT_STATE_DIR;
  const originalLog = process.env.BLUEPRINT_TEST_LOG;
  const originalFetch = globalThis.fetch;

  process.env.PATH = `${bin}${path.delimiter}${originalPath ?? ""}`;
  process.env.BLUEPRINT_TEST_ACCOUNTS = JSON.stringify([{ id: "account-1", name: "personal" }]);
  process.env.BLUEPRINT_STATE_DIR = stateDir;
  process.env.BLUEPRINT_TEST_LOG = log;
  delete process.env.CLOUDFLARE_ACCOUNT_ID;
  globalThis.fetch = async () => new Response("ok", { status: 200 });

  try {
    await run({ directory, log, stateDir });
  } finally {
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    if (originalAccounts === undefined) delete process.env.BLUEPRINT_TEST_ACCOUNTS;
    else process.env.BLUEPRINT_TEST_ACCOUNTS = originalAccounts;
    if (originalCloudflareAccountId === undefined) delete process.env.CLOUDFLARE_ACCOUNT_ID;
    else process.env.CLOUDFLARE_ACCOUNT_ID = originalCloudflareAccountId;
    if (originalStateDir === undefined) delete process.env.BLUEPRINT_STATE_DIR;
    else process.env.BLUEPRINT_STATE_DIR = originalStateDir;
    if (originalLog === undefined) delete process.env.BLUEPRINT_TEST_LOG;
    else process.env.BLUEPRINT_TEST_LOG = originalLog;
    globalThis.fetch = originalFetch;
    await rm(directory, { force: true, recursive: true });
  }
}

test("isolates unmanaged single-file preview without exposing parent directory", async () => {
  const parent = await mkdtemp(path.join(os.tmpdir(), "blueprint-preview-isolated-"));
  const downloads = path.join(parent, "downloads");
  const bin = path.join(parent, "bin");
  const capture = path.join(parent, "gofs-capture.json");
  const entry = path.join(downloads, "artifact.html");
  const sibling = path.join(downloads, "secret.txt");
  const originalPath = process.env.PATH;
  const originalCapture = process.env.BLUEPRINT_PREVIEW_CAPTURE;
  const originalStderrWrite = process.stderr.write;
  let stderr = "";

  await mkdir(downloads);
  await mkdir(bin);
  await writeFile(sibling, "private sibling");
  await writeFile(
    entry,
    '<!doctype html><title>External</title><link rel="stylesheet" href="local.css"><p>Hello {{user}}</p>',
  );
  await writeFile(
    path.join(bin, "gofs"),
    `#!${process.execPath}
const fs = require("node:fs");
const args = process.argv.slice(2);
const mount = args[args.indexOf("-d") + 1];
const root = mount.split(":")[1];
fs.writeFileSync(process.env.BLUEPRINT_PREVIEW_CAPTURE, JSON.stringify({
  args,
  files: fs.readdirSync(root),
  root,
}));
`,
    { mode: 0o755 },
  );

  process.env.PATH = `${bin}${path.delimiter}${originalPath ?? ""}`;
  process.env.BLUEPRINT_PREVIEW_CAPTURE = capture;
  process.stderr.write = ((chunk: string | Uint8Array) => {
    stderr += chunk.toString();
    return true;
  }) as typeof process.stderr.write;

  try {
    assert.equal(await preview(entry, undefined, 43181), 0);
    const captured: { args: string[]; files: string[]; root: string } = JSON.parse(
      await readFile(capture, "utf8"),
    );
    assert.notEqual(captured.root, await realpath(downloads));
    assert.notEqual(captured.root, downloads);
    assert.deepEqual(captured.files, ["artifact.html"]);
    assert.match(stderr, /local\.css/);
    assert.match(stderr, /--root/);
    await assert.rejects(stat(captured.root), { code: "ENOENT" });

    stderr = "";
    assert.equal(await preview(entry, downloads, 43182), 0);
    const explicitRootCapture: { files: string[]; root: string } = JSON.parse(
      await readFile(capture, "utf8"),
    );
    assert.equal(explicitRootCapture.root, path.resolve(downloads));
    assert.ok(explicitRootCapture.files.includes("secret.txt"));
    assert.equal(stderr, "");

    const managedHtml = path.join(parent, "managed-html");
    assert.equal(await main(["create", "html", managedHtml]), 0);
    assert.equal(await preview(path.join(managedHtml, "index.html"), undefined, 43183), 0);
    const managedCapture: { root: string } = JSON.parse(await readFile(capture, "utf8"));
    assert.equal(managedCapture.root, path.resolve(managedHtml));
  } finally {
    process.stderr.write = originalStderrWrite;
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    if (originalCapture === undefined) delete process.env.BLUEPRINT_PREVIEW_CAPTURE;
    else process.env.BLUEPRINT_PREVIEW_CAPTURE = originalCapture;
    await rm(parent, { force: true, recursive: true });
  }
});

test("cleans up isolated single-file preview temp directory on SIGTERM", async () => {
  const parent = await mkdtemp(path.join(os.tmpdir(), "blueprint-preview-sigterm-"));
  const downloads = path.join(parent, "downloads");
  const bin = path.join(parent, "bin");
  const capture = path.join(parent, "gofs-capture.json");
  const entry = path.join(downloads, "artifact.html");

  await mkdir(downloads);
  await mkdir(bin);
  await writeFile(entry, "<p>Isolated</p>");
  await writeFile(
    path.join(bin, "gofs"),
    `#!${process.execPath}
const fs = require("node:fs");
const args = process.argv.slice(2);
const root = args[args.indexOf("-d") + 1].split(":")[1];
fs.writeFileSync(process.env.BLUEPRINT_PREVIEW_CAPTURE, JSON.stringify({ root }));
process.stdout.write("GOFS_READY\\n");
setInterval(() => {}, 1000);
`,
    { mode: 0o755 },
  );

  const binEntry = fileURLToPath(new URL("../src/bin.ts", import.meta.url));
  const child = spawn(process.execPath, [binEntry, "preview", entry, "--port", "43184"], {
    env: {
      ...process.env,
      BLUEPRINT_PREVIEW_CAPTURE: capture,
      PATH: `${bin}${path.delimiter}${process.env.PATH ?? ""}`,
    },
    stdio: ["ignore", "pipe", "pipe"],
  });

  try {
    await new Promise<void>((resolve, reject) => {
      let stdout = "";
      child.stdout.on("data", (chunk: Buffer) => {
        stdout += chunk.toString();
        if (stdout.includes("Open http://127.0.0.1:43184/artifact.html") && stdout.includes("GOFS_READY")) {
          resolve();
        }
      });
      child.once("error", reject);
      child.once("exit", (code) => reject(new Error(`preview exited prematurely with ${code}`)));
    });
    const { root } = JSON.parse(await readFile(capture, "utf8")) as { root: string };
    assert.ok((await stat(root)).isDirectory());
    child.kill("SIGTERM");
    const code = await new Promise<number | null>((resolve) => {
      child.once("exit", (exitCode) => resolve(exitCode));
    });
    assert.equal(code, 0);
    await assert.rejects(stat(root), { code: "ENOENT" });
  } finally {
    if (!child.killed) child.kill("SIGKILL");
    await rm(parent, { force: true, recursive: true });
  }
});

test("rejects file:// URLs during unmanaged preview while allowing template markers and optional tags", async () => {
  const parent = await mkdtemp(path.join(os.tmpdir(), "blueprint-preview-external-"));
  const bin = path.join(parent, "bin");
  await mkdir(bin);
  await writeFile(path.join(bin, "gofs"), `#!${process.execPath}\n`, { mode: 0o755 });

  const originalPath = process.env.PATH;
  process.env.PATH = `${bin}${path.delimiter}${originalPath ?? ""}`;

  try {
    const fileUrlHtml = path.join(parent, "file-url.html");
    await writeFile(fileUrlHtml, '<img srcset="file:///tmp/a.png 1x">');
    await assert.rejects(preview(fileUrlHtml, undefined, 43185), /contains file:\/\/ URLs/);

    const okHtml = path.join(parent, "minimal.html");
    await writeFile(okHtml, "<!doctype html><title>Hi</title><p>{{name}}</p>");
    assert.equal(await preview(okHtml, undefined, 43186), 0);
  } finally {
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    await rm(parent, { force: true, recursive: true });
  }
});

test("adopts an existing directory containing index.html via create html without modifying files", async () => {
  const parent = await mkdtemp(path.join(os.tmpdir(), "blueprint-adopt-html-"));
  const existing = path.join(parent, "exported");
  const missingIndex = path.join(parent, "no-index");
  const entry = path.join(existing, "index.html");
  const style = path.join(existing, "style.css");
  const originalHtml = '<!doctype html><title>Keynote</title><link rel="stylesheet" href="style.css"><p>{{slide}}</p>';
  const originalCss = "body { color: #111; }";

  await mkdir(existing);
  await writeFile(entry, originalHtml);
  await writeFile(style, originalCss);
  await mkdir(missingIndex);
  await writeFile(path.join(missingIndex, "notes.txt"), "not html");

  try {
    assert.equal(await main(["create", "html", existing]), 0);
    assert.equal(await readFile(entry, "utf8"), originalHtml);
    assert.equal(await readFile(style, "utf8"), originalCss);
    const manifest = JSON.parse(await readFile(path.join(existing, ".blueprint.json"), "utf8")) as {
      entry: string;
      preset: string;
    };
    assert.equal(manifest.preset, "html");
    assert.equal(manifest.entry, "index.html");

    await assert.rejects(
      main(["create", "html", missingIndex]),
      /output directory must be empty or contain index\.html/,
    );
    await assert.rejects(
      main(["create", "html", os.tmpdir()]),
      /broad system or personal directories/,
    );
  } finally {
    await rm(parent, { force: true, recursive: true });
  }
});

test("deploys unmanaged single HTML file without inheriting ancestor manifest or writing .blueprint.json", async () => {
  await withMockWrangler(async ({ directory, log }) => {
    const repo = path.join(directory, "my-repo");
    const sub = path.join(repo, "exports");
    await mkdir(path.join(repo, ".git"), { recursive: true });
    await mkdir(sub, { recursive: true });
    await writeFile(path.join(repo, "index.html"), "<html><head></head><body>root</body></html>");
    await recordProject(repo, "html", path.join(repo, "index.html"), "0.2.0");
    const ancestorManifestBefore = await readFile(path.join(repo, ".blueprint.json"), "utf8");

    const standalone = path.join(sub, "Claude Artifact.html");
    await writeFile(standalone, "<!doctype html><title>Artifact</title><p>Template {{value}}</p>");
    await writeFile(path.join(sub, "secret.txt"), "do not upload");

    assert.equal(await main(["deploy", standalone]), 0);
    const deployment = JSON.parse(await readFile(log, "utf8")) as { args: string[]; files: string[] };
    assert.deepEqual(deployment.files, ["index.html"]);
    assert.equal(deployment.args[deployment.args.indexOf("--name") + 1], "my-repo-claude-artifact");
    assert.equal(await readFile(path.join(repo, ".blueprint.json"), "utf8"), ancestorManifestBefore);
    await assert.rejects(stat(path.join(sub, ".blueprint.json")), { code: "ENOENT" });

    const outside = path.join(directory, "Standalone Page.html");
    await writeFile(outside, "<p>Outside git</p>");
    assert.equal(await main(["deploy", outside]), 0);
    const outsideDeploy = JSON.parse(await readFile(log, "utf8")) as { args: string[] };
    assert.equal(outsideDeploy.args[outsideDeploy.args.indexOf("--name") + 1], "standalone-page");

    const fileUrlPage = path.join(sub, "file-url.html");
    await writeFile(fileUrlPage, '<img srcset="file:///etc/passwd 1x">');
    await assert.rejects(main(["deploy", fileUrlPage]), /contains file:\/\/ URLs/);

    const cssFileUrlPage = path.join(sub, "css-file.html");
    await writeFile(cssFileUrlPage, "<style>body{background:url(file:///tmp/bg.png)}</style>");
    await assert.rejects(main(["deploy", cssFileUrlPage]), /contains file:\/\/ URLs/);

    for (const bypassHtml of [
      '<style>@import"file:///etc/passwd";</style>',
      '<style>body{background:url(/*c*/"file:///etc/shadow")}</style>',
      '<style>body{background:url("\\66ile:///etc/passwd")}</style>',
      '<style>body{background-image:image-set("file:///etc/passwd" 1x)}</style>',
    ]) {
      const bypassPage = path.join(sub, "css-bypass.html");
      await writeFile(bypassPage, bypassHtml);
      await assert.rejects(main(["deploy", bypassPage]), /contains file:\/\/ URLs/);
    }

    const localRefPage = path.join(sub, "missing-assets.html");
    await writeFile(
      localRefPage,
      '<link rel="stylesheet" href="app.css"><img srcset="hero.png 1x"><div style="background:url(bg.png)"></div><style>@import"tokens.css";.b{background-image:image-set("hd.png" 2x)}</style>',
    );
    await assert.rejects(
      main(["deploy", localRefPage]),
      (error: Error) =>
        /local relative assets \(app\.css, hero\.png, bg\.png, tokens\.css, hd\.png\) cannot upload with a single HTML file\. Move the HTML file \(renamed to index\.html\) and its relative assets into a dedicated folder, then run blueprint deploy <folder>\./.test(error.message) &&
        !error.message.includes(".."),
    );
  });
});

test("deploys unmanaged static directories with safety boundaries, filtering, and --no-track", async () => {
  await withMockWrangler(async ({ directory, log }) => {
    const fakeHome = path.join(directory, "home");
    const downloads = path.join(fakeHome, "Downloads");
    const desktop = path.join(fakeHome, "Desktop");
    const documents = path.join(fakeHome, "Documents");
    for (const dir of [downloads, desktop, documents]) {
      await mkdir(dir, { recursive: true });
      await writeFile(path.join(dir, "index.html"), "<p>broad</p>");
    }
    const originalHome = process.env.HOME;
    process.env.HOME = fakeHome;
    try {
      for (const dangerous of [fakeHome, downloads, desktop, documents, os.tmpdir()]) {
        await assert.rejects(
          main(["deploy", dangerous, "--name", "blocked"]),
          /broad system or personal directories/,
        );
      }
    } finally {
      if (originalHome === undefined) delete process.env.HOME;
      else process.env.HOME = originalHome;
    }

    const stateless = path.join(directory, "stateless-site");
    await mkdir(path.join(stateless, "assets"), { recursive: true });
    await mkdir(path.join(stateless, ".local"), { recursive: true });
    await mkdir(path.join(stateless, "node_modules", "pkg"), { recursive: true });
    await writeFile(path.join(stateless, "index.html"), '<!doctype html><link rel="stylesheet" href="assets/app.css"><p>{{ok}}</p>');
    await writeFile(path.join(stateless, "assets", "app.css"), "body{}");
    await writeFile(path.join(stateless, ".env"), "SECRET=1");
    await writeFile(path.join(stateless, ".DS_Store"), "junk");
    await writeFile(path.join(stateless, ".local", "notes.txt"), "private");
    await writeFile(path.join(stateless, "node_modules", "pkg", "index.js"), "ignored");

    assert.equal(await main(["deploy", stateless, "--no-track"]), 0);
    const statelessDeploy = JSON.parse(await readFile(log, "utf8")) as { args: string[]; files: string[] };
    assert.deepEqual(statelessDeploy.files, ["assets/app.css", "index.html"]);
    assert.equal(statelessDeploy.args[statelessDeploy.args.indexOf("--name") + 1], "stateless-site");
    await assert.rejects(stat(path.join(stateless, ".blueprint.json")), { code: "ENOENT" });

    const tracked = path.join(directory, "tracked-site");
    await mkdir(tracked);
    await writeFile(path.join(tracked, "index.html"), "<p>Tracked {{v1}}</p>");
    assert.equal(await main(["deploy", tracked]), 0);
    const trackedManifest = JSON.parse(await readFile(path.join(tracked, ".blueprint.json"), "utf8")) as {
      deployment: { url: string; workerName: string };
      preset: string;
    };
    assert.equal(trackedManifest.preset, "html");
    assert.equal(trackedManifest.deployment.workerName, "tracked-site");
    assert.equal(await main(["deploy", tracked]), 0);

    const repoSite = path.join(directory, "repo-site");
    await mkdir(path.join(repoSite, ".git"), { recursive: true });
    await writeFile(path.join(repoSite, "index.html"), "<p>Repo root</p>");
    await assert.rejects(main(["deploy", repoSite]), /contains \.git; pass --allow-repo/);
    assert.equal(await main(["deploy", repoSite, "--no-track"]), 0);
    await assert.rejects(stat(path.join(repoSite, ".blueprint.json")), { code: "ENOENT" });
    assert.equal(await main(["deploy", repoSite, "--allow-repo"]), 0);
    const repoManifest = JSON.parse(await readFile(path.join(repoSite, ".blueprint.json"), "utf8")) as {
      deployment: { workerName: string };
      preset: string;
    };
    assert.equal(repoManifest.preset, "html");
    assert.equal(repoManifest.deployment.workerName, "repo-site");

    const symlinkSite = path.join(directory, "symlink-site");
    await mkdir(symlinkSite);
    await writeFile(path.join(symlinkSite, "index.html"), "<p>Link</p>");
    await symlink("/etc/hosts", path.join(symlinkSite, "leak.txt"));
    await assert.rejects(main(["deploy", symlinkSite, "--no-track"]), /symbolic links are not publishable/);

    const sizeSite = path.join(directory, "size-site");
    await mkdir(sizeSite);
    await writeFile(path.join(sizeSite, "index.html"), "<p>Size</p>");
    const bigAsset = path.join(sizeSite, "bundle.bin");
    await writeFile(bigAsset, "");
    await truncate(bigAsset, maxStaticAssetBytes);
    assert.equal(await main(["deploy", sizeSite, "--no-track"]), 0);
    await truncate(bigAsset, maxStaticAssetBytes + 1);
    await assert.rejects(
      main(["deploy", sizeSite, "--no-track"]),
      /exceeds Cloudflare Workers Static Assets 25 MiB limit/,
    );
  });
});
