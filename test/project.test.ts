import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import { formatProjectList, main, parseArgs } from "../src/cli.ts";
import {
  findProject,
  listProjects,
  readProject,
  recordDeployment,
  recordProject,
} from "../src/project.ts";

test("lists projects nested under dot-prefixed directories", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-list-"));
  const project = path.join(directory, ".local", "demo");
  const entry = path.join(project, "index.html");
  await mkdir(project, { recursive: true });
  await writeFile(entry, "<html><head></head><body>demo</body></html>");
  await mkdir(path.join(directory, "node_modules", "skipped"), { recursive: true });
  await writeFile(path.join(directory, "node_modules", "skipped", ".blueprint.json"), "{}");

  try {
    await recordProject(project, "briefing", entry, "0.1.0");
    assert.deepEqual(
      (await listProjects(directory)).map((summary) => summary.path),
      [project],
    );
  } finally {
    await rm(directory, { force: true, recursive: true });
  }
});

test("records project identity and its latest deployment", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-project-"));
  const project = path.join(directory, "demo");
  const entry = path.join(project, "index.html");
  await mkdir(project);
  await writeFile(entry, "<html><head></head><body>demo</body></html>");

  try {
    const created = await recordProject(project, "briefing", entry, "0.1.0");
    assert.equal(created.name, "demo");
    assert.equal(created.entry, "index.html");
    assert.equal(created.deployment, null);

    const found = await findProject(entry);
    assert.equal(found.root, project);
    assert.equal(found.manifest.projectId, created.projectId);

    await recordDeployment(project, {
      account: "personal",
      provider: "cloudflare-workers",
      url: "https://repo-demo.example.workers.dev",
      workerName: "repo-demo",
    });
    const rebuilt = await recordProject(project, "briefing", entry, "9.9.9");
    assert.equal(rebuilt.projectId, created.projectId);
    assert.equal(rebuilt.createdWith, "0.1.0");
    assert.equal(rebuilt.deployment?.workerName, "repo-demo");

    const listed = await listProjects(directory);
    assert.equal(listed.length, 1);
    assert.match(listed[0].updatedAt ?? "", /^\d{4}-\d{2}-\d{2}T/);
    assert.deepEqual(listed, [
      {
        createdWith: "0.1.0",
        deployed: true,
        entry: "index.html",
        name: "demo",
        path: project,
        preset: "briefing",
        projectId: created.projectId,
        protected: false,
        theme: null,
        updatedAt: listed[0].updatedAt,
        url: "https://repo-demo.example.workers.dev",
      },
    ]);
    assert.deepEqual(await readProject(project), rebuilt);
  } finally {
    await rm(directory, { force: true, recursive: true });
  }
});

test("parses project listing", () => {
  assert.deepEqual(parseArgs(["list"]), {
    command: "list",
    deployed: false,
    json: false,
    port: 0,
    root: undefined,
    target: ".",
  });
  assert.deepEqual(parseArgs(["list", "--root", "projects", "--json"]), {
    command: "list",
    deployed: false,
    json: true,
    port: 0,
    root: "projects",
    target: ".",
  });
  assert.equal(parseArgs(["list", "--deployed"]).deployed, true);
  assert.throws(() => parseArgs(["list", "all"]), /does not accept positional arguments/);
});

test("lists only deployed projects when --deployed is set", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-list-deployed-"));
  const live = path.join(directory, "live");
  const draft = path.join(directory, "draft");
  const broken = path.join(directory, "broken");
  const liveEntry = path.join(live, "index.html");
  const draftEntry = path.join(draft, "index.html");
  await mkdir(live, { recursive: true });
  await mkdir(draft, { recursive: true });
  await mkdir(broken, { recursive: true });
  await writeFile(liveEntry, "<html><head></head><body>live</body></html>");
  await writeFile(draftEntry, "<html><head></head><body>draft</body></html>");
  await writeFile(path.join(broken, ".blueprint.json"), "{}");

  const capture = async (argv: string[]) => {
    const originalWrite = process.stdout.write;
    let output = "";
    process.stdout.write = ((chunk: string | Uint8Array) => {
      output += chunk.toString();
      return true;
    }) as typeof process.stdout.write;
    try {
      const code = await main(argv);
      return { code, output };
    } finally {
      process.stdout.write = originalWrite;
    }
  };

  try {
    await recordProject(live, "briefing", liveEntry, "0.2.0");
    await recordDeployment(live, {
      account: "personal",
      provider: "cloudflare-workers",
      url: "https://live.example.workers.dev",
      workerName: "live",
    });
    await recordProject(draft, "html", draftEntry, "0.2.0");

    const jsonResult = await capture(["list", "--root", directory, "--deployed", "--json"]);
    assert.equal(jsonResult.code, 0);
    const parsed: Array<{ name?: string; deployed: boolean }> = JSON.parse(jsonResult.output);
    assert.equal(parsed.length, 1);
    assert.equal(parsed[0].name, "live");
    assert.equal(parsed[0].deployed, true);

    const textResult = await capture(["list", "--root", directory, "--deployed"]);
    assert.equal(textResult.code, 0);
    assert.match(textResult.output, /● live  deployed/);
    assert.doesNotMatch(textResult.output, /\bdraft\b/);
    assert.doesNotMatch(textResult.output, /\binvalid\b/);

    const emptyTextResult = await capture(["list", "--root", draft, "--deployed"]);
    assert.equal(emptyTextResult.code, 0);
    assert.equal(emptyTextResult.output, "No deployed blueprint projects found\n");

    const emptyJsonResult = await capture(["list", "--root", draft, "--deployed", "--json"]);
    assert.equal(emptyJsonResult.code, 0);
    assert.equal(emptyJsonResult.output, "[]\n");
  } finally {
    await rm(directory, { force: true, recursive: true });
  }
});

test("formats project lists without forcing long fields onto one line", () => {
  assert.equal(
    formatProjectList([
      {
        createdWith: "0.1.3",
        deployed: true,
        entry: "index.html",
        name: "tokener-demo-day",
        path: "/Users/x/git/lg/ai-gateway/.local/tokener-demo-day-blueprint",
        preset: "briefing",
        projectId: "project-id",
        url: "https://ai-gateway-tokener-demo-day.samzong.workers.dev",
      },
    ]),
    "● tokener-demo-day  deployed\n" +
      "  ├─ preset   briefing\n" +
      "  ├─ version  0.1.3\n" +
      "  ├─ local    /Users/x/git/lg/ai-gateway/.local/tokener-demo-day-blueprint\n" +
      "  └─ remote   https://ai-gateway-tokener-demo-day.samzong.workers.dev\n",
  );
  assert.equal(
    formatProjectList([
      {
        createdWith: "0.2.0",
        deployed: true,
        entry: "index.html",
        name: "pitch-deck",
        path: "/tmp/pitch-deck",
        preset: "prototype-lite",
        projectId: "project-id-2",
        protected: true,
        theme: "acme",
        updatedAt: "2026-12-02T22:15:09.000Z",
        url: "https://pitch-deck.example.workers.dev",
      },
    ]),
    "● pitch-deck  deployed (protected)\n" +
      "  ├─ preset   prototype-lite\n" +
      "  ├─ theme    acme\n" +
      "  ├─ version  0.2.0\n" +
      "  ├─ updated  2026-12-02 22:15Z\n" +
      "  ├─ local    /tmp/pitch-deck\n" +
      "  └─ remote   https://pitch-deck.example.workers.dev\n",
  );
});

test("recordDeployment strips credentials while readProject parses legacy credentials", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-project-creds-"));
  const entry = path.join(directory, "index.html");
  await writeFile(entry, "<html><head></head><body>demo</body></html>");

  try {
    await recordProject(directory, "html", entry, "0.2.0");
    await recordDeployment(directory, {
      account: "personal",
      credentials: { password: "legacy-secret", username: "viewer" },
      protected: true,
      provider: "cloudflare-workers",
      url: "https://demo.example.workers.dev",
      workerName: "demo",
    });
    const written = JSON.parse(await readFile(path.join(directory, ".blueprint.json"), "utf8")) as {
      deployment: Record<string, unknown>;
    };
    assert.equal(written.deployment.protected, true);
    assert.equal("credentials" in written.deployment, false);

    written.deployment.credentials = { password: "old-password", username: "viewer" };
    await writeFile(path.join(directory, ".blueprint.json"), `${JSON.stringify(written, null, 2)}\n`);
    const legacy = await readProject(directory);
    assert.deepEqual(legacy.deployment?.credentials, { password: "old-password", username: "viewer" });
  } finally {
    await rm(directory, { force: true, recursive: true });
  }
});
