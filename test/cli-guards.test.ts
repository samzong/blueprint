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
    await assert.rejects(runCreateCommand({ preset: "html", target: root }), /refusing to adopt a Git repository root/);
    assert.deepEqual((await readdir(root)).sort(), [".git", "index.html"]);
    assert.equal(await readFile(path.join(root, "index.html"), "utf8"), html);
  }
});

test("explains both slide inputs when create slides runs in an empty directory", async (t) => {
  const root = await tempDir(t);
  await assert.rejects(runCreateCommand({ preset: "slides", target: root }), (error: Error) => {
    assert.ok(error.message.includes("src/slides.json"));
    assert.ok(error.message.includes("src/slides.html"));
    assert.match(error.message, /locale HTML/);
    return true;
  });
  assert.deepEqual(await readdir(root), []);
});
