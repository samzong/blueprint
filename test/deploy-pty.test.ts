import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { deployFixture } from "./helpers/deploy-fixture.ts";

for (const action of ["confirm", "cancel"] as const) {
  test(`real deploy PTY: ${action} a discovered Artifact`, { skip: process.platform === "win32" }, async (t) => {
    const fixture = await deployFixture(fileURLToPath(new URL("../src/bin.ts", import.meta.url)));
    t.after(fixture.cleanup);
    await fixture.installPosixWrangler();
    const child = spawnSync("python3", [fileURLToPath(new URL("./helpers/deploy-pty.py", import.meta.url))], {
      encoding: "utf8",
      input: JSON.stringify({ executable: process.execPath, args: fixture.args, cwd: fixture.workspace, env: fixture.env, action }),
      timeout: 20_000,
    });
    assert.ifError(child.error);
    assert.equal(child.status, 0, child.stdout + child.stderr);
    const result = JSON.parse(child.stdout);
    assert.equal(result.prompted, true, result.output);
    assert.equal(result.status, action === "confirm" ? 0 : 1, result.output);
    if (action === "confirm") {
      await fixture.assertPublished();
    } else {
      await fixture.assertCancelled();
    }
  });
}
