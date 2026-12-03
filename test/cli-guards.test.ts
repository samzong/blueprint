import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { parseArgs } from "../src/cli.ts";
import { runCreateCommand } from "../src/create-project.ts";

async function tempDir(t: test.TestContext): Promise<string> {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-cli-guards-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  return root;
}

test("rejects option tokens where a CLI option requires a value", () => {
  for (const [command, option] of [["create", "--output"], ["export", "--output"], ["preview", "--root"], ["list", "--root"], ["skill", "--scope"], ["skill", "--agent"]]) {
    for (const value of ["-foo", "--help"]) {
      assert.throws(() => parseArgs([command, option, value]), Error, `${command} ${option} ${value}`);
    }
  }
  assert.equal(parseArgs(["preview", "--root", "-"]).root, "-");
  assert.equal(parseArgs(["create", "html", "--output", "-"]).output, "-");
  assert.deepEqual(parseArgs(["skill", "install", "--agent", "*"]).installFlags?.agents, ["*"]);
});

test("refuses html adoption at a Git directory or worktree root without writing files", async (t) => {
  for (const marker of ["directory", "file"]) {
    const root = await tempDir(t);
    if (marker === "directory") await mkdir(path.join(root, ".git"));
    else await writeFile(path.join(root, ".git"), "gitdir: /unused/worktree\n");
    const html = '<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Example</title></head><body><h1>Example</h1></body></html>';
    await writeFile(path.join(root, "index.html"), html);
    await assert.rejects(runCreateCommand({ preset: "html", target: root }), Error);
    assert.deepEqual((await readdir(root)).sort(), [".git", "index.html"]);
    assert.equal(await readFile(path.join(root, "index.html"), "utf8"), html);
  }
});

test("supports --flag=value for value options and rejects inline values on boolean flags", () => {
  assert.deepEqual(parseArgs(["preview", "demo/index.html", "--root=demo", "--port=4175"]), {
    command: "preview",
    port: 4175,
    project: undefined,
    root: "demo",
    target: "demo/index.html",
  });
  assert.deepEqual(parseArgs(["deploy", "dist", "--name=my-worker", "--account=personal"]), {
    account: "personal",
    allowRepo: false,
    command: "deploy",
    name: "my-worker",
    noTrack: false,
    port: 0,
    project: undefined,
    protect: false,
    rotateCredentials: false,
    target: "dist",
  });
  assert.equal(parseArgs(["create", "prototype-lite", "demo", "--theme=acme"]).theme, "acme");
  assert.deepEqual(
    parseArgs(["palette", "check", "#111,#eee", "--mode=light", "--kind=categorical", "--surface=#ffffff"]),
    {
      command: "palette",
      json: false,
      kind: "categorical",
      mode: "light",
      port: 0,
      surface: "#ffffff",
      target: "#111,#eee",
    },
  );
  assert.deepEqual(parseArgs(["skill", "install", "--scope=project", "--agent=cursor", "--agent=*"]).installFlags, {
    agents: ["cursor", "*"],
    dryRun: false,
    force: false,
    scope: "project",
    scopeSet: true,
    yes: false,
  });
  assert.deepEqual(parseArgs(["export", "demo", "--format=png", "--output=-"]), {
    command: "export",
    format: "png",
    output: "-",
    port: 0,
    project: undefined,
    target: "demo",
  });
  assert.deepEqual(parseArgs(["credentials", "--project=demo", "--account=acc-1", "--json"]), {
    account: "acc-1",
    command: "credentials",
    json: true,
    name: undefined,
    port: 0,
    project: "demo",
    target: undefined,
  });

  for (const argv of [
    ["preview", "demo", "--open=true"],
    ["deploy", "demo", "--protect=1"],
    ["list", "--json=true"],
    ["create", "html", "demo", "--no-theme=1"],
    ["skill", "install", "--yes=true"],
  ]) {
    assert.throws(() => parseArgs(argv), /does not take a value/, argv.join(" "));
  }
  assert.throws(() => parseArgs(["deploy", "demo", "--name="]), /--name requires a Worker name/);
  assert.throws(() => parseArgs(["list", "--port=4175"]), /unknown option: --port=4175/);
});
