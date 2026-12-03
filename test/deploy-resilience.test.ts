import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { chmod, mkdir, mkdtemp, readFile, realpath, rm, utimes, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { main } from "../src/cli.ts";
import { readDeploymentCredentials } from "../src/credentials.ts";
import { resolveDeployPlan } from "../src/deploy-plan.ts";
import * as wrangler from "../src/deploy-wrangler.ts";
import { availablePort } from "../src/preview.ts";
import { recordProject } from "../src/project.ts";

const html = "<!doctype html><html><head><title>Site</title></head><body>Ready</body></html>";
const fakeWrangler = `#!${process.execPath}
import { appendFileSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
const args = process.argv.slice(2);
appendFileSync(process.env.BLUEPRINT_TEST_CALLS, JSON.stringify(args) + "\\n");
if (args[0] === "--version") console.log("4.105.0");
else if (args[0] === "whoami") {
  if (process.env.BLUEPRINT_TEST_WHOAMI) {
    console.error(process.env.BLUEPRINT_TEST_WHOAMI);
    if (process.env.BLUEPRINT_TEST_LOGGED_OUT) console.log('{"loggedIn":false}');
    process.exit(1);
  }
  console.log(JSON.stringify({ loggedIn: true, accounts: [{ id: "test-account", name: "test" }] }));
} else if (args[0] === "secret") process.stdin.resume();
else {
  const config = args.includes("--assets") ? null : JSON.parse(readFileSync(join(process.cwd(), "wrangler.jsonc"), "utf8"));
  writeFileSync(process.env.BLUEPRINT_TEST_PACKAGE, JSON.stringify({ config }));
  writeFileSync(process.env.WRANGLER_OUTPUT_FILE_PATH, JSON.stringify({ type: "deploy", targets: ["https://resilience.example"] }) + "\\n");
}
`;

async function capture(action: () => Promise<unknown>): Promise<string> {
  const write = process.stdout.write;
  let output = "";
  process.stdout.write = ((chunk: string | Uint8Array) => { output += chunk.toString(); return true; }) as typeof write;
  try { await action(); return output; } finally { process.stdout.write = write; }
}

test("deployment resilience at the CLI boundary", async (t) => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-resilience-"));
  const originalEnv = { ...process.env };
  const originalCwd = process.cwd();
  const originalFetch = globalThis.fetch;
  const preload = path.join(directory, "offline.mjs");
  await writeFile(preload, 'globalThis.fetch = async () => { throw new Error("TLS interception"); };');
  const bin = path.join(directory, "bin");
  await mkdir(bin);
  const executable = path.join(bin, "wrangler");
  await writeFile(executable, fakeWrangler);
  await chmod(executable, 0o755);
  process.env.PATH = bin;
  process.env.BLUEPRINT_STATE_DIR = path.join(directory, "state");
  process.env.BLUEPRINT_TEST_CALLS = path.join(directory, "calls");
  process.env.BLUEPRINT_TEST_PACKAGE = path.join(directory, "package");
  delete process.env.CLOUDFLARE_ACCOUNT_ID;
  t.after(async () => {
    process.chdir(originalCwd);
    globalThis.fetch = originalFetch;
    for (const key of Object.keys(process.env)) if (!(key in originalEnv)) delete process.env[key];
    Object.assign(process.env, originalEnv);
    await rm(directory, { recursive: true, force: true });
  });

  await t.test("records protected publication before verification fails and reuses it on the next deploy", async () => {
    const site = path.join(directory, "protected-site");
    await mkdir(site);
    await writeFile(path.join(site, "index.html"), html);
    for (const flags of [["--protect"], [], ["--rotate-credentials"], ["--public"]]) {
      const child = spawn(process.execPath, ["--import", preload, path.join(originalCwd, "src/bin.ts"), "deploy", site, ...flags], {
        stdio: ["ignore", "pipe", "pipe"],
      });
      let publishedOutput = "";
      let errors = "";
      child.stdout.on("data", (chunk) => { publishedOutput += chunk.toString(); });
      child.stderr.on("data", (chunk) => { errors += chunk.toString(); });
      assert.equal((await once(child, "close"))[0], 1);
      assert.match(errors, /published .*expected response/);
      const manifest = JSON.parse(await readFile(path.join(site, ".blueprint.json"), "utf8"));
      const stored = await readDeploymentCredentials("test-account", "protected-site");
      assert.equal(manifest.deployment.protected, !flags.includes("--public"));
      assert.equal((publishedOutput.match(/Published /g) ?? []).length, 1);
      if (flags.includes("--public")) assert.equal(stored, undefined);
      else {
        assert.ok(stored);
        assert.equal(publishedOutput.includes(stored.password), flags.length > 0);
        globalThis.fetch = async (_url, init) => new Response("ok", { status: new Headers(init?.headers).has("Authorization") ? 200 : 401 });
        const repeated = await capture(() => main(["deploy", site]));
        assert.ok(JSON.parse(await readFile(process.env.BLUEPRINT_TEST_PACKAGE!, "utf8")).config);
        assert.deepEqual(await readDeploymentCredentials("test-account", "protected-site"), stored);
        assert.equal(repeated.includes(stored.password), false);
      }
    }
  });

  await t.test("skips Wrangler 3 in PATH and reaches a later executable or a trusted local install", async () => {
    const later = path.join(directory, "later");
    const project = path.join(directory, "project");
    const local = path.join(project, "node_modules", ".bin", "wrangler");
    await mkdir(later);
    await mkdir(path.dirname(local), { recursive: true });
    await writeFile(path.join(project, "package.json"), "{}");
    await writeFile(executable, fakeWrangler.replace("4.105.0", "3.99.0"));
    await writeFile(path.join(later, "wrangler"), fakeWrangler);
    await chmod(path.join(later, "wrangler"), 0o755);
    await writeFile(local, fakeWrangler);
    await chmod(local, 0o755);
    process.env.PATH = [bin, later].join(path.delimiter);
    try {
      assert.equal((await wrangler.resolveWrangler()).file, path.join(later, "wrangler"));
      process.env.PATH = bin;
      process.chdir(project);
      assert.equal((await wrangler.resolveWrangler()).file, await realpath(local));
    } finally {
      process.chdir(originalCwd);
      process.env.PATH = bin;
      await writeFile(executable, fakeWrangler);
    }
  });

  await t.test("retains whoami diagnostics and removes bearer and token values", async () => {
    try {
      process.env.BLUEPRINT_TEST_WHOAMI = '\nProxy TLS failure, Bearer "example-secret" token example-token\nsecond line';
      await assert.rejects(wrangler.resolveDeployAccount(), (error: Error) => {
        assert.match(error.message, /Proxy TLS failure/);
        assert.doesNotMatch(error.message, /example-secret|example-token|second line/);
        return true;
      });
      process.env.BLUEPRINT_TEST_LOGGED_OUT = "1";
      await assert.rejects(wrangler.resolveDeployAccount(), (error: Error) => {
        assert.match(error.message, /Wrangler is not authenticated/);
        assert.doesNotMatch(error.message, /Proxy TLS/);
        return true;
      });
    } finally {
      delete process.env.BLUEPRINT_TEST_WHOAMI;
      delete process.env.BLUEPRINT_TEST_LOGGED_OUT;
    }
  });

  for (const preset of ["dossier", "prototype-full"] as const) {
    await t.test(`rejects stale ${preset} builds and accepts fresh builds`, async () => {
      const root = path.join(directory, preset);
      await mkdir(path.join(root, "dist"), { recursive: true });
      await mkdir(path.join(root, "src", "nested"), { recursive: true });
      await writeFile(path.join(root, "index.html"), html);
      await writeFile(path.join(root, "package.json"), "{}");
      await writeFile(path.join(root, "src", "nested", "entry.ts"), "export {};");
      const built = path.join(root, "dist", "index.html");
      await writeFile(built, html);
      await recordProject(root, preset, path.join(root, "index.html"), "0.2.0");
      const now = Date.now() / 1000;
      for (const relative of ["index.html", "package.json", "src/nested/entry.ts"]) {
        const source = path.join(root, relative);
        await utimes(source, now - 10, now - 10);
        await utimes(built, now - 20, now - 20);
        for (const target of [root, path.dirname(built), built]) {
          await assert.rejects(resolveDeployPlan(target, {}), /dist\/ is out of date with source files/);
        }
        await utimes(source, now - 30, now - 30);
      }
      await utimes(built, now, now);
      for (const ignored of ["src/.hidden", "src/node_modules/cache"]) {
        await mkdir(path.dirname(path.join(root, ignored)), { recursive: true });
        await writeFile(path.join(root, ignored), "ignored");
        await utimes(path.join(root, ignored), now + 30, now + 30);
      }
      assert.equal((await resolveDeployPlan(root, {})).entry, built);
    });
  }
});

test("local Wrangler permissions allow only Linux private groups", async () => {
  const permissions: typeof wrangler.trustedLocalPermissions = (info, platform, uid, groups, users) =>
    wrangler.trustedLocalPermissions(info, platform, uid, groups, users ?? (async () => "alice:x:1000:1000::/home/alice:/bin/sh\n"), undefined, async () => true);
  const info = { uid: 1000, gid: 1000, mode: 0o775 };
  assert.equal(await permissions(info, "linux", 1000, async () => "alice:x:1000:\n"), true);
  for (const [entry, platform, uid, groups] of [
    [info, "darwin", 1000, "alice:x:1000:"],
    [info, "linux", 1000, "alice:x:1000:bob"],
    [info, "linux", 1000, ""],
    [info, "linux", 1000, "invalid:1000:"],
    [{ ...info, gid: 20 }, "linux", 1000, "staff:x:20:"],
    [{ ...info, uid: 1001 }, "linux", 1000, "alice:x:1000:"],
    [{ ...info, mode: 0o777 }, "linux", 1000, "alice:x:1000:"],
  ] as const) assert.equal(await permissions(entry, platform, uid, async () => groups), false);
  for (const users of ["alice:x:1000:1000::/home/alice:/bin/sh\nbob:x:1001:1000::/home/bob:/bin/sh\n", "", "invalid"]) {
    assert.equal(await permissions(info, "linux", 1000, async () => "alice:x:1000:", async () => users), false);
  }
  assert.equal(await permissions(info, "linux", 1000, async () => "alice:x:1000:", async () => { throw new Error("unreadable"); }), false);
  assert.equal(await permissions(info, "linux", 1000, async () => { throw new Error("unreadable"); }), false);
});

test("Linux private groups require a path without extended POSIX ACL entries", async () => {
  const info = { uid: 1000, gid: 1000, mode: 0o775 };
  const groups = async () => "alice:x:1000:\n";
  const users = async () => "alice:x:1000:1000::/home/alice:/bin/sh\n";
  assert.equal(await wrangler.trustedLocalPermissions(info, "linux", 1000, groups, users), false);
  for (const allowed of [false, true]) {
    let inspected = "";
    assert.equal(await wrangler.trustedLocalPermissions(info, "linux", 1000, groups, users, "/project/wrangler", async (target) => {
      inspected = target ?? "";
      return allowed;
    }), allowed);
    assert.equal(inspected, "/project/wrangler");
    assert.equal(await wrangler.trustedLocalPermissions(info, "linux", 1000, groups, users, undefined, async () => allowed), allowed);
  }
});

test("local Wrangler ACL inspection uses getfacl or GNU ls metadata", async (t) => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-acl-"));
  const originalPath = process.env.PATH;
  const target = path.join(directory, "local wrangler");
  const calls = path.join(directory, "calls");
  const getfacl = path.join(directory, "getfacl");
  const ls = path.join(directory, "ls");
  const install = async (filename: string, output: string, code = 0) => {
    await writeFile(filename, `#!${process.execPath}\nimport { appendFileSync } from "node:fs";\nappendFileSync(${JSON.stringify(calls)}, JSON.stringify([process.argv.slice(2), process.env.LC_ALL]) + "\\n");\nprocess.stdout.write(${JSON.stringify(output)});\nprocess.exit(${code});\n`);
    await chmod(filename, 0o755);
  };
  const allowed = () => wrangler.trustedLocalPermissions(
    { uid: 1000, gid: 1000, mode: 0o775 }, "linux", 1000,
    async () => "alice:x:1000:\n", async () => "alice:x:1000:1000::/home/alice:/bin/sh\n", target,
  );
  process.env.PATH = directory;
  t.after(async () => {
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    await rm(directory, { recursive: true, force: true });
  });
  await install(getfacl, "\n");
  assert.equal(await allowed(), true);
  const initialCalls = await readFile(calls, "utf8").catch(() => "");
  await install(getfacl, "user:1001:rwx\n");
  assert.equal(await allowed(), false);
  assert.deepEqual(JSON.parse(initialCalls.trim()), [["--skip-base", "--absolute-names", "--", target], "C"]);
  await install(getfacl, "", 1);
  assert.equal(await allowed(), false);
  await rm(getfacl);
  for (const mode of ["drwxrwxr-x", "-rwxrwxr-x.", "drwxrwxr-x+", "invalid"]) {
    await writeFile(ls, `#!${process.execPath}\nimport { appendFileSync } from "node:fs";\nappendFileSync(${JSON.stringify(calls)}, JSON.stringify([process.argv.slice(2), process.env.LC_ALL]) + "\\n");\nconsole.log(process.argv[2] === "--version" ? "ls (GNU coreutils) 9.4" : ${JSON.stringify(`  ${mode} 1 alice alice 0 Jan 1 00:00 local wrangler`)});\n`);
    await chmod(ls, 0o755);
    assert.equal(await allowed(), ["drwxrwxr-x", "-rwxrwxr-x."].includes(mode));
  }
  const metadataCalls = (await readFile(calls, "utf8")).trim().split("\n").map((line) => JSON.parse(line));
  assert.deepEqual(metadataCalls.slice(-2), [[["--version"], "C"], [["-ld", "--", target], "C"]]);
  await install(ls, "BSD ls\n");
  assert.equal(await allowed(), false);
  await install(ls, "GNU coreutils", 1);
  assert.equal(await allowed(), false);
  await rm(ls);
  assert.equal(await allowed(), false);
});

test("built-in preview hides private directories but serves ordinary dot paths", { timeout: 10000 }, async (t) => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-private-preview-"));
  const site = path.join(directory, "site");
  await mkdir(site);
  await writeFile(path.join(site, "index.html"), html);
  for (const name of [".blueprint", ".git", "nested/.git", ".GIT", ".Blueprint", "..safe", ".local/demo"]) {
    await mkdir(path.join(site, name), { recursive: true });
    await writeFile(path.join(site, name, "index.html"), html);
  }
  await recordProject(site, "html", path.join(site, "index.html"), "0.2.0");
  const secretFiles = [
    ".env",
    ".env.local",
    ".dev.vars",
    ".dev.vars.production",
    ".npmrc",
    "nested/.env",
    "nested/.blueprint.json",
  ];
  for (const file of secretFiles) {
    await mkdir(path.dirname(path.join(site, file)), { recursive: true });
    await writeFile(path.join(site, file), file.endsWith(".json") ? "{}\n" : "SECRET=1\n");
  }
  const port = await availablePort();
  const child = spawn(process.execPath, [path.resolve("src/bin.ts"), "preview", site, "--port", String(port)], {
    env: { ...process.env, PATH: directory }, stdio: ["ignore", "pipe", "pipe"],
  });
  t.after(async () => {
    if (child.exitCode === null && child.signalCode === null) {
      const exited = once(child, "exit");
      child.kill("SIGTERM");
      await exited;
    }
    await rm(directory, { recursive: true, force: true });
  });
  await new Promise<void>((resolve, reject) => {
    child.stdout.on("data", (chunk) => { if (chunk.toString().includes("Open ")) resolve(); });
    child.once("exit", (code) => reject(new Error(`preview exited ${code}`)));
  });
  for (const name of [".blueprint", ".git", "nested/.git", "%2eblueprint", "%2egit", ".GIT", ".Git", "%2EGIT", ".BLUEPRINT", ".Blueprint"]) {
    for (const method of ["GET", "HEAD"]) {
      assert.equal((await fetch(`http://127.0.0.1:${port}/${name}/index.html`, { method })).status, 404);
    }
  }
  for (const file of [".blueprint.json", ...secretFiles, "%2eblueprint.json", "%2eenv", ".Blueprint.JSON", ".ENV"]) {
    for (const method of ["GET", "HEAD"]) {
      assert.equal((await fetch(`http://127.0.0.1:${port}/${file}`, { method })).status, 404, `${method} ${file}`);
    }
  }
  for (const name of ["..safe", ".local/demo"]) {
    assert.equal((await fetch(`http://127.0.0.1:${port}/${name}/index.html`)).status, 200);
  }
});

test("reports untrusted local Wrangler path and permissions when skipped", async (t) => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-untrusted-wrangler-"));
  const project = path.join(directory, "project");
  const binDir = path.join(project, "node_modules", ".bin");
  const local = path.join(binDir, "wrangler");
  const originalPath = process.env.PATH;
  const originalCwd = process.cwd();
  await mkdir(binDir, { recursive: true });
  await writeFile(path.join(project, "package.json"), "{}");
  await writeFile(local, fakeWrangler);
  await chmod(local, 0o777);
  process.env.PATH = path.join(directory, "empty-bin");
  process.chdir(project);
  t.after(async () => {
    process.chdir(originalCwd);
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    await chmod(local, 0o755).catch(() => {});
    await rm(directory, { force: true, recursive: true });
  });
  await assert.rejects(
    wrangler.resolveWrangler(),
    (error: Error) =>
      /Wrangler 4\+/.test(error.message) &&
      error.message.includes("Skipped untrusted local Wrangler") &&
      error.message.includes("writable by group or others") &&
      error.message.includes("npm install -g wrangler"),
  );
});
