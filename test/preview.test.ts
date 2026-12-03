import assert from "node:assert/strict";
import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import { request } from "node:http";
import path from "node:path";
import os from "node:os";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { availablePort } from "../src/preview.ts";

const binEntry = fileURLToPath(new URL("../src/bin.ts", import.meta.url));
const html = '<!doctype html><html><head><title>Preview</title></head><body>ready</body></html>';

async function fixture(t: test.TestContext) {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-preview-test-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const site = path.join(root, "site");
  const bin = path.join(root, "bin");
  await mkdir(site);
  await mkdir(bin);
  await writeFile(path.join(site, "index.html"), html);
  return { root, site, bin };
}

async function start(t: test.TestContext, args: string[], env: NodeJS.ProcessEnv) {
  const child = spawn(process.execPath, [binEntry, "preview", ...args], {
    env: { ...process.env, ...env }, stdio: ["ignore", "pipe", "pipe"],
  });
  let stdout = "";
  let stderr = "";
  child.stdout.on("data", (chunk) => { stdout += chunk; });
  child.stderr.on("data", (chunk) => { stderr += chunk; });
  t.after(async () => {
    if (child.exitCode !== null || child.signalCode !== null) return;
    const exited = once(child, "exit", { signal: AbortSignal.timeout(1500) });
    child.kill("SIGTERM");
    try { await exited; } catch { child.kill("SIGKILL"); }
  });
  const ready = await new Promise<string>((resolve, reject) => {
    const timeout = setTimeout(() => reject(new Error(`preview did not start: ${stderr}`)), 5000);
    child.stdout.on("data", () => {
      const url = /Open (http:\/\/[^\s]+)/.exec(stdout)?.[1];
      if (url) { clearTimeout(timeout); resolve(url); }
    });
    child.once("exit", (code) => { clearTimeout(timeout); reject(new Error(`preview exited ${code}: ${stderr}`)); });
  });
  await waitFor(async () => { try { await http(ready); return true; } catch { return false; } }, "HTTP server did not listen");
  return { child, url: ready, output: () => ({ stdout, stderr }) };
}

async function stop(child: ChildProcess, signal: NodeJS.Signals) {
  const exited = once(child, "exit", { signal: AbortSignal.timeout(3000) });
  child.kill(signal);
  const [code, exitSignal] = await exited;
  assert.equal(code, 0);
  assert.equal(exitSignal, null);
}

async function http(url: string, pathname = "/", method = "GET", headers?: Record<string, string>) {
  return await new Promise<{ status: number; headers: Record<string, unknown>; body: string }>((resolve, reject) => {
    const req = request(new URL(url).origin, { path: pathname, method, headers }, (res) => {
      let body = "";
      res.setEncoding("utf8");
      res.on("data", (chunk) => { body += chunk; });
      res.on("end", () => resolve({ status: res.statusCode!, headers: res.headers, body }));
    });
    req.setTimeout(1000, () => req.destroy(new Error("ETIMEDOUT")));
    req.on("error", reject);
    req.end();
  });
}

test("previews without gofs and shuts down on either signal", { timeout: 15000 }, async (t) => {
  const { site, bin } = await fixture(t);
  for (const signal of ["SIGINT", "SIGTERM"] as const) {
    const run = await start(t, [site, "--port", String(await availablePort())], { PATH: bin });
    assert.equal((await http(run.url)).body, html);
    assert.equal((run.output().stdout.match(/Open /g) ?? []).length, 1);
    await stop(run.child, signal);
  }
});

test("serves read-only HTTP assets and rejects unsafe paths", { timeout: 10000 }, async (t) => {
  const { root, site, bin } = await fixture(t);
  const types: Record<string, string> = {
    html: "text/html; charset=utf-8", htm: "text/html; charset=utf-8", css: "text/css; charset=utf-8", js: "text/javascript; charset=utf-8",
    mjs: "text/javascript; charset=utf-8", json: "application/json; charset=utf-8", svg: "image/svg+xml",
    png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", gif: "image/gif", webp: "image/webp",
    ico: "image/x-icon", woff: "font/woff", woff2: "font/woff2", ttf: "font/ttf",
    txt: "text/plain; charset=utf-8", xml: "application/xml; charset=utf-8", wasm: "application/wasm",
    map: "application/json; charset=utf-8", unknown: "application/octet-stream",
  };
  await mkdir(path.join(site, "nested"));
  await writeFile(path.join(site, "nested", "index.html"), html);
  await writeFile(path.join(root, "secret.txt"), "private");
  for (const extension of Object.keys(types)) await writeFile(path.join(site, `asset.${extension}`), "asset");
  await symlink(path.join(root, "secret.txt"), path.join(site, "linked.txt"));
  await symlink(path.join(site, "nested"), path.join(site, "linked-directory"));
  await symlink(path.join(site, "asset.txt"), path.join(site, "internal-link.txt"));
  const run = await start(t, [site], { PATH: bin });
  const external = Object.values(os.networkInterfaces()).flat().find((address) => address?.family === "IPv4" && !address.internal);
  if (external) {
    const remote = new URL(run.url);
    remote.hostname = external.address;
    await assert.rejects(http(remote.href), /ECONNREFUSED|EHOSTUNREACH|ETIMEDOUT/);
  }
  assert.equal((await http(run.url, "/nested/")).body, html);
  assert.equal((await http(run.url, "/nested")).body, html);
  assert.equal((await http(run.url, "/?query=1#hash")).body, html);
  const head = await http(run.url, "/", "HEAD");
  assert.equal(head.status, 200);
  assert.equal(head.body, "");
  assert.equal(head.headers["content-length"], String(Buffer.byteLength(html)));
  const post = await http(run.url, "/", "POST");
  assert.equal(post.status, 405);
  assert.equal(post.headers.allow, "GET, HEAD");
  for (const [extension, expected] of Object.entries(types)) {
    const response = await http(run.url, `/asset.${extension}`);
    assert.equal(response.status, 200);
    assert.equal(response.headers["content-type"], expected);
    assert.equal(response.body, "asset");
  }
  for (const unsafe of ["/../secret.txt", "/%2e%2e/secret.txt", "/linked.txt", "/linked-directory/index.html", "/internal-link.txt"]) {
    const response = await http(run.url, unsafe);
    assert.ok([403, 404].includes(response.status), `${unsafe}: ${response.status}`);
    assert.doesNotMatch(response.body, /private|asset/);
  }
  for (const invalid of ["/%GG", "/%00secret"]) assert.equal((await http(run.url, invalid)).status, 400);
  const port = new URL(run.url).port;
  for (const host of [`attacker.example:${port}`, `127.0.0.1:${Number(port) + 1}`, `localhost.attacker.example:${port}`]) {
    assert.equal((await http(run.url, "/asset.txt", "GET", { Host: host })).status, 421);
  }
  assert.equal((await http(run.url, "/asset.txt", "GET", { Host: `localhost:${port}` })).status, 200);
  assert.equal((await http(run.url, "/missing")).status, 404);
  await stop(run.child, "SIGTERM");
});

test("blocks broad roots and gives a safe hint for a loose HTML file", { timeout: 10000 }, async (t) => {
  const { root, bin } = await fixture(t);
  const home = path.join(root, "home");
  const downloads = path.join(home, "Downloads");
  await mkdir(downloads, { recursive: true });
  const entry = path.join(downloads, "index.html");
  await writeFile(entry, html.replace("</head>", '<link rel="stylesheet" href="local.css"></head>'));
  for (const args of [[entry, "--root", downloads], [downloads]]) {
    const rejected = spawn(process.execPath, [binEntry, "preview", ...args], {
      env: { ...process.env, HOME: home, USERPROFILE: home, PATH: bin }, stdio: ["ignore", "pipe", "pipe"],
    });
    t.after(() => { if (rejected.exitCode === null) rejected.kill("SIGKILL"); });
    let stderr = "";
    rejected.stderr.on("data", (chunk) => { stderr += chunk; });
    assert.equal((await once(rejected, "exit", { signal: AbortSignal.timeout(3000) }))[0], 1);
    assert.match(stderr, /broad system or personal directories/);
  }
  const run = await start(t, [entry], { HOME: home, USERPROFILE: home, PATH: bin });
  assert.match(run.output().stderr, /dedicated folder/);
  assert.doesNotMatch(run.output().stderr, /--root/);
  assert.equal((await http(run.url, new URL(run.url).pathname)).status, 200);
  await stop(run.child, "SIGINT");

  const loose = path.join(downloads, "report.html");
  await writeFile(loose, html.replace("</head>", '<link rel="stylesheet" href="local.css"></head>'));
  const looseRun = await start(t, [loose], { HOME: home, USERPROFILE: home, PATH: bin });
  assert.match(looseRun.output().stderr, /dedicated folder/);
  assert.match(looseRun.output().stderr, /rename it to index\.html/);
  assert.doesNotMatch(looseRun.output().stderr, /--root/);
  await stop(looseRun.child, "SIGINT");

  const safeFolder = path.join(root, "safe-folder");
  await mkdir(safeFolder);
  const safeLoose = path.join(safeFolder, "report.html");
  await writeFile(safeLoose, html.replace("</head>", '<link rel="stylesheet" href="local.css"></head>'));
  const safeRun = await start(t, [safeLoose], { HOME: home, USERPROFILE: home, PATH: bin });
  assert.match(safeRun.output().stderr, /^Single-file preview isolates report\.html.*Pass --root /);
  assert.match(safeRun.output().stderr, /rename report\.html to index\.html/);
  await stop(safeRun.child, "SIGINT");
});

test("reports missing index.html and lists HTML files when previewing an unmanaged directory", { timeout: 10000 }, async (t) => {
  const { root, bin } = await fixture(t);
  const folder = path.join(root, "bundle");
  await mkdir(folder);
  await writeFile(path.join(folder, ".secret.html"), html);
  const emptyRun = spawn(process.execPath, [binEntry, "preview", folder], {
    env: { ...process.env, PATH: bin }, stdio: ["ignore", "pipe", "pipe"],
  });
  t.after(() => { if (emptyRun.exitCode === null) emptyRun.kill("SIGKILL"); });
  let emptyErr = "";
  emptyRun.stderr.on("data", (chunk) => { emptyErr += chunk; });
  assert.equal((await once(emptyRun, "exit", { signal: AbortSignal.timeout(3000) }))[0], 1);
  assert.match(emptyErr, /directory preview requires index\.html/);
  assert.doesNotMatch(emptyErr, /\.secret\.html/);
  assert.doesNotMatch(emptyErr, /ENOENT/);

  await writeFile(path.join(folder, "report.html"), html);
  await writeFile(path.join(folder, "notes.html"), html);
  const listRun = spawn(process.execPath, [binEntry, "preview", folder], {
    env: { ...process.env, PATH: bin }, stdio: ["ignore", "pipe", "pipe"],
  });
  t.after(() => { if (listRun.exitCode === null) listRun.kill("SIGKILL"); });
  let listErr = "";
  listRun.stderr.on("data", (chunk) => { listErr += chunk; });
  assert.equal((await once(listRun, "exit", { signal: AbortSignal.timeout(3000) }))[0], 1);
  assert.match(listErr, /directory preview requires index\.html/);
  assert.match(listErr, /notes\.html, report\.html/);
  assert.doesNotMatch(listErr, /\.secret\.html/);
  assert.match(listErr, /blueprint preview <file> --root/);
  assert.doesNotMatch(listErr, /ENOENT/);

  const home = path.join(root, "home");
  const downloads = path.join(home, "Downloads");
  await mkdir(downloads, { recursive: true });
  await writeFile(path.join(downloads, "private.html"), html);
  const blockedRoot = spawn(process.execPath, [binEntry, "preview", downloads, "--root", downloads], {
    env: { ...process.env, HOME: home, USERPROFILE: home, PATH: bin }, stdio: ["ignore", "pipe", "pipe"],
  });
  t.after(() => { if (blockedRoot.exitCode === null) blockedRoot.kill("SIGKILL"); });
  let blockedErr = "";
  blockedRoot.stderr.on("data", (chunk) => { blockedErr += chunk; });
  assert.equal((await once(blockedRoot, "exit", { signal: AbortSignal.timeout(3000) }))[0], 1);
  assert.match(blockedErr, /broad system or personal directories/);
  assert.doesNotMatch(blockedErr, /private\.html/);
});

async function waitFor(check: () => Promise<boolean>, message: string): Promise<void> {
  const deadline = Date.now() + 10000;
  while (Date.now() < deadline) {
    if (await check()) return;
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  assert.fail(message);
}

test("opens the browser once and keeps serving if the browser fails", { timeout: 45000 }, async (t) => {
  const { root, site, bin } = await fixture(t);
  const capture = path.join(root, "opened.txt");
  const launcher = path.join(bin, process.platform === "darwin" ? "open" : "xdg-open");
  await writeFile(launcher, `#!${process.execPath}\nrequire("node:fs").appendFileSync(process.env.PREVIEW_OPEN_CAPTURE, process.argv[2] + "\\n");\nprocess.exit(Number(process.env.PREVIEW_OPEN_EXIT || 0));\n`, { mode: 0o755 });
  for (const exit of ["0", "1"]) {
    await writeFile(capture, "");
    const run = await start(t, [site, "--open"], { PATH: bin, PREVIEW_OPEN_CAPTURE: capture, PREVIEW_OPEN_EXIT: exit });
    await waitFor(async () => (await readFile(capture, "utf8")).length > 0, "browser was not opened");
    assert.equal(await readFile(capture, "utf8"), `${run.url}\n`);
    if (exit === "1") await waitFor(async () => /Could not open the browser/.test(run.output().stderr), "missing browser warning");
    assert.equal((await http(run.url)).status, 200);
    await stop(run.child, "SIGTERM");
  }
  await rm(launcher);
  const run = await start(t, [site, "--open"], { PATH: bin });
  await waitFor(async () => /Could not open the browser/.test(run.output().stderr), "missing browser ENOENT warning");
  assert.equal((await http(run.url)).status, 200);
  await stop(run.child, "SIGTERM");
});

test("opens gofs and Vite URLs after the servers listen", { timeout: 45000 }, async (t) => {
  const { root, site, bin } = await fixture(t);
  const capture = path.join(root, "opened.txt");
  const script = `#!${process.execPath}
const http = require("node:http");
const args = process.argv.slice(2);
const port = Number(args[args.indexOf("--port") + 1]);
setTimeout(() => http.createServer((req, res) => res.end("server ready")).listen(port, "127.0.0.1"), 150);
process.on("SIGINT", () => process.exit(0));
process.on("SIGTERM", () => process.exit(0));
`;
  await writeFile(path.join(bin, "gofs"), script, { mode: 0o755 });
  await writeFile(path.join(bin, "pnpm"), script, { mode: 0o755 });
  await writeFile(path.join(bin, process.platform === "darwin" ? "open" : "xdg-open"), `#!${process.execPath}\nfetch(process.argv[2]).then(() => require("node:fs").appendFileSync(process.env.PREVIEW_OPEN_CAPTURE, process.argv[2] + "\\n"));\n`, { mode: 0o755 });
  const { createScaffold } = await import("../src/presets/scaffold.ts");
  const { recordProject } = await import("../src/project.ts");
  const vite = path.join(root, "vite");
  const entry = await createScaffold("dossier", vite);
  await recordProject(vite, "dossier", entry, "0.1.0");
  await mkdir(path.join(vite, "node_modules", "vite"), { recursive: true });
  for (const target of [site, vite]) {
    await writeFile(capture, "");
    const run = await start(t, [target, "--open"], { PATH: bin, PREVIEW_OPEN_CAPTURE: capture });
    assert.equal((await http(run.url)).body, "server ready");
    await waitFor(async () => (await readFile(capture, "utf8")).length > 0, "browser was not opened");
    assert.equal(await readFile(capture, "utf8"), `${run.url}\n`);
    assert.equal((run.output().stdout.match(/Open /g) ?? []).length, 1);
    if (target === vite) assert.equal(new URL(run.url).pathname, "/");
    await stop(run.child, "SIGINT");
  }
  await rm(path.join(bin, "pnpm"));
  const missing = spawn(process.execPath, [binEntry, "preview", vite], { env: { ...process.env, PATH: bin } });
  t.after(() => { if (missing.exitCode === null) missing.kill("SIGKILL"); });
  let stderr = "";
  missing.stderr.on("data", (chunk) => { stderr += chunk; });
  assert.equal((await once(missing, "exit", { signal: AbortSignal.timeout(3000) }))[0], 1);
  assert.match(stderr, /corepack enable or install pnpm/);
});
