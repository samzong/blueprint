import assert from "node:assert/strict";
import { chmod, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { recordProject } from "../../src/project.ts";

export const cli = fileURLToPath(new URL("../../dist/bin.js", import.meta.url));
export const deploymentUrl = "https://deployment.invalid";

export const fakeWrangler = `
const { appendFileSync, writeFileSync } = require("node:fs");
const args = process.argv.slice(2);
appendFileSync(process.env.BLUEPRINT_TEST_CALLS, JSON.stringify(args) + "\\n");
if (args[0] === "--version") {
  console.log("4.105.0");
} else if (args[0] === "whoami") {
  console.log(JSON.stringify({ loggedIn: true, accounts: [{ id: "test-account", name: "test" }] }));
} else if (args[0] === "deploy") {
  writeFileSync(process.env.WRANGLER_OUTPUT_FILE_PATH, JSON.stringify({ type: "deploy", targets: ["${deploymentUrl}"] }) + "\\n");
} else {
  process.exit(2);
}
`;

export async function deployFixture(entry = cli) {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint deploy "));
  const workspace = path.join(root, "workspace");
  const artifact = path.join(workspace, ".local", "demo");
  const bin = path.join(root, "bin");
  const calls = path.join(root, "calls.ndjson");
  const fetches = path.join(root, "fetches.ndjson");
  const preload = path.join(root, "offline.mjs");
  await mkdir(artifact, { recursive: true });
  await mkdir(bin);
  await writeFile(calls, "");
  await writeFile(fetches, "");
  await writeFile(path.join(artifact, "index.html"), "<!doctype html><html><head><title>Site</title></head><body>Ready</body></html>");
  await recordProject(artifact, "html", path.join(artifact, "index.html"), "0.3.0");
  const manifest = path.join(artifact, ".blueprint.json");
  const before = await readFile(manifest, "utf8");
  await writeFile(preload, `
import { appendFileSync } from "node:fs";
globalThis.fetch = async (url) => {
  if (String(url) !== "${deploymentUrl}") throw new Error("Unexpected network request");
  appendFileSync(process.env.BLUEPRINT_TEST_FETCHES, JSON.stringify(String(url)) + "\\n");
  return new Response("Ready");
};
`);
  const env: NodeJS.ProcessEnv = {};
  for (const key of ["SystemRoot", "SYSTEMROOT", "COMSPEC", "TEMP", "TMP"]) {
    if (process.env[key]) env[key] = process.env[key];
  }
  Object.assign(env, {
    PATH: bin,
    HOME: root,
    USERPROFILE: root,
    APPDATA: path.join(root, "appdata"),
    LOCALAPPDATA: path.join(root, "localappdata"),
    XDG_CONFIG_HOME: path.join(root, "config"),
    BLUEPRINT_STATE_DIR: path.join(root, "state"),
    BLUEPRINT_TEST_CALLS: calls,
    BLUEPRINT_TEST_FETCHES: fetches,
    TERM: "xterm-256color",
    FORCE_COLOR: "0",
  });
  return {
    root, workspace, artifact, bin, calls, fetches, preload, manifest, before, env,
    args: ["--import", pathToFileURL(preload).href, entry, "deploy"],
    async installPosixWrangler() {
      const executable = path.join(bin, "wrangler");
      await writeFile(executable, `#!${process.execPath}\n${fakeWrangler}`);
      await chmod(executable, 0o755);
    },
    async assertPublished() {
      const invocations = (await readFile(calls, "utf8")).trim().split("\n").map((line) => JSON.parse(line) as string[]);
      assert.deepEqual(invocations.map((args) => args[0]), ["--version", "whoami", "deploy"]);
      const deployment = JSON.parse(await readFile(manifest, "utf8")).deployment;
      assert.equal(deployment.url, deploymentUrl);
      assert.equal(deployment.workerName, "demo");
      assert.deepEqual((await readFile(fetches, "utf8")).trim().split("\n").map((line) => JSON.parse(line)), [deploymentUrl]);
    },
    async assertCancelled() {
      assert.equal(await readFile(calls, "utf8"), "");
      assert.equal(await readFile(fetches, "utf8"), "");
      assert.equal(await readFile(manifest, "utf8"), before);
    },
    cleanup: () => rm(root, { recursive: true, force: true }),
  };
}
