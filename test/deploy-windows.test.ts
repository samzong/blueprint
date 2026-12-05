import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import path from "node:path";
import test from "node:test";
import { deployFixture, fakeWrangler } from "./helpers/deploy-fixture.ts";

for (const manager of ["npm", "pnpm", "yarn"] as const) {
  test(`native Windows deploy through the ${manager} global shim`, { skip: process.platform !== "win32" }, async (t) => {
    const fixture = await deployFixture();
    t.after(fixture.cleanup);
    const source = path.join(fixture.root, "fake-wrangler");
    await mkdir(path.join(source, "bin"), { recursive: true });
    await writeFile(path.join(source, "package.json"), JSON.stringify({ name: "wrangler", version: "4.105.0", bin: { wrangler: "bin/wrangler.js" } }));
    await writeFile(path.join(source, "bin", "wrangler.js"), `#!/usr/bin/env node\n${fakeWrangler}`);
    const global = path.join(fixture.root, "global");
    const npm = path.join(path.dirname(process.execPath), "node_modules", "npm", "bin", "npm-cli.js");
    const packed = spawnSync(process.execPath, [npm, "pack", "--ignore-scripts", "--json", "--pack-destination", fixture.root], {
      cwd: source, encoding: "utf8", timeout: 60_000,
    });
    assert.ifError(packed.error);
    assert.equal(packed.status, 0, packed.stdout + packed.stderr);
    const tarball = path.join(fixture.root, JSON.parse(packed.stdout)[0].filename);
    const installer = manager === "npm" ? npm : manager === "pnpm" ? process.env.BLUEPRINT_TEST_PNPM_CLI : process.env.BLUEPRINT_TEST_YARN_CLI;
    assert.ok(installer, `Missing ${manager} CLI for native shim generation`);
    const args = manager === "npm"
      ? ["install", "--global", "--prefix", global, "--ignore-scripts", "--no-audit", "--no-fund", tarball]
      : manager === "pnpm"
        ? ["add", "--global", "--global-dir", global, "--global-bin-dir", fixture.bin, "--offline", "--ignore-scripts", tarball]
        : ["global", "add", `file:${tarball}`, "--prefix", global, "--global-folder", path.join(global, "data"), "--offline", "--ignore-scripts", "--no-progress"];
    const installEnv = Object.fromEntries(Object.entries(process.env).filter(([key]) => key.toLowerCase() !== "path"));
    const installed = spawnSync(process.execPath, [installer, ...args], {
      encoding: "utf8", timeout: 60_000,
      env: { ...installEnv, PATH: fixture.bin + path.delimiter + process.env.PATH, npm_config_update_notifier: "false" },
      cwd: fixture.workspace,
    });
    assert.ifError(installed.error);
    assert.equal(installed.status, 0, installed.stdout + installed.stderr);
    fixture.env.PATH = manager === "npm" ? global : manager === "yarn" ? path.join(global, "bin") : fixture.bin;
    const deployed = spawnSync(process.execPath, [...fixture.args, fixture.artifact], {
      cwd: fixture.workspace, env: fixture.env, encoding: "utf8", timeout: 20_000,
    });
    assert.ifError(deployed.error);
    assert.equal(deployed.status, 0, deployed.stdout + deployed.stderr);
    await fixture.assertPublished();
  });
}
