import assert from "node:assert/strict";
import test from "node:test";
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { inferCurrentAgent, runSkillCommand } from "../src/skill-install.ts";
import { parseArgs } from "../src/cli.ts";

test("parses preview browser opening and explicit public deployment", () => {
  assert.equal(parseArgs(["preview", "--open"]).open, true);
  assert.equal(parseArgs(["deploy", "--public"]).public, true);
  for (const flag of ["--protect", "--rotate-credentials"]) {
    assert.throws(() => parseArgs(["deploy", "--public", flag]), /--public cannot be combined/);
  }
});

test("rejects unknown single-dash options for every command", () => {
  for (const command of ["create", "check", "preview", "deploy", "export", "list", "theme", "palette", "skill"]) {
    assert.throws(() => parseArgs([command, "-x"]), /unknown option: -x/);
  }
});

test("infers an agent only from an unambiguous host environment", () => {
  const hosts = {
    ANTIGRAVITY_CLI: "antigravity-cli",
    ANTIGRAVITY_AGENT: "antigravity",
    CLAUDECODE: "claude-code",
    CODEX_SANDBOX: "codex",
    CODEX_CI: "codex",
    CODEX_THREAD_ID: "codex",
    OPENCODE: "opencode",
    GEMINI_CLI: "gemini-cli",
    CURSOR_TRACE_ID: "cursor",
    CURSOR_AGENT: "cursor",
  };
  for (const [key, agent] of Object.entries(hosts)) {
    assert.equal(inferCurrentAgent({ [key]: "1" }), agent);
  }
  assert.equal(inferCurrentAgent({}), undefined);
  assert.equal(inferCurrentAgent({ CLAUDECODE: "1", CODEX_CI: "1" }), undefined);
});

async function installFixture(t: test.TestContext) {
  const root = await mkdtemp(path.join(os.tmpdir(), "blueprint-skill-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const home = path.join(root, "home");
  const cwd = path.join(root, "project");
  await mkdir(home);
  await mkdir(cwd);
  let stdout = "";
  let stderr = "";
  const runtime = {
    env: {} as NodeJS.ProcessEnv,
    isTTY: false,
    home,
    cwd,
    stdout: { write(chunk: string) { stdout += chunk; } },
    stderr: { write(chunk: string) { stderr += chunk; } },
  };
  return { home, cwd, runtime, output: () => ({ stdout, stderr }), clear: () => { stdout = ""; stderr = ""; } };
}

test("installs for the inferred host without prompting for scope in a non-TTY shell", async (t) => {
  const fixture = await installFixture(t);
  fixture.runtime.env = { CODEX_CI: "1" };
  assert.equal(await runSkillCommand({ dryRun: true }, fixture.runtime), 0);
  assert.doesNotMatch(fixture.output().stdout, /Start a new agent session/);
  fixture.clear();
  assert.equal(await runSkillCommand({}, fixture.runtime), 0);
  assert.match(await readFile(path.join(fixture.home, ".agents/skills/blueprint/SKILL.md"), "utf8"), /name: blueprint/);
  assert.match(fixture.output().stdout, /Start a new agent session if your host loads skills at startup\./);
  assert.equal(fixture.output().stderr, "");
  fixture.clear();
  assert.equal(await runSkillCommand({}, fixture.runtime), 0);
  assert.match(fixture.output().stdout, /Skill blueprint is already up to date/);
  assert.doesNotMatch(fixture.output().stdout, /Start a new agent session/);
});

test("keeps explicit agent and project scope choices over the inferred host", async (t) => {
  const fixture = await installFixture(t);
  fixture.runtime.env = { CLAUDECODE: "1" };
  assert.equal(await runSkillCommand({ agents: ["codex"], scope: "project", scopeSet: true, yes: true }, fixture.runtime), 0);
  assert.match(await readFile(path.join(fixture.cwd, ".agents/skills/blueprint/SKILL.md"), "utf8"), /name: blueprint/);
  await assert.rejects(readFile(path.join(fixture.home, ".claude/skills/blueprint/SKILL.md")));
});

test("explains how to choose agents when a non-TTY shell has no known host", async (t) => {
  const fixture = await installFixture(t);
  assert.equal(await runSkillCommand({}, fixture.runtime), 1);
  assert.equal(fixture.output().stdout, "");
  assert.match(fixture.output().stderr, /--yes to install for detected agents/);
  assert.match(fixture.output().stderr, /--agent <id> --yes/);
  for (const agent of ["claude-code", "codex", "cursor", "antigravity", "gemini-cli", "github-copilot", "opencode", "windsurf", "'*'"]) {
    assert.ok(fixture.output().stderr.includes(agent));
  }
  await mkdir(path.join(fixture.home, ".claude"));
  fixture.clear();
  assert.equal(await runSkillCommand({ yes: true }, fixture.runtime), 0);
  assert.match(await readFile(path.join(fixture.home, ".claude/skills/blueprint/SKILL.md"), "utf8"), /name: blueprint/);
});

test("reports conflict paths and reasons and replaces conflicts only with force", async (t) => {
  const fixture = await installFixture(t);
  const target = path.join(fixture.home, ".agents/skills/blueprint");
  await mkdir(target, { recursive: true });
  await writeFile(path.join(target, "SKILL.md"), "user-owned content");
  const flags = { agents: ["codex"], yes: true };
  assert.equal(await runSkillCommand(flags, fixture.runtime), 1);
  assert.ok(fixture.output().stderr.includes(target));
  assert.match(fixture.output().stderr, /unmanaged/);
  assert.match(fixture.output().stderr, /--force/);
  assert.equal(await readFile(path.join(target, "SKILL.md"), "utf8"), "user-owned content");
  fixture.clear();
  assert.equal(await runSkillCommand({ ...flags, force: true }, fixture.runtime), 0);
  assert.match(await readFile(path.join(target, "SKILL.md"), "utf8"), /name: blueprint/);
  assert.match(fixture.output().stdout, /Start a new agent session if your host loads skills at startup\./);
});

test("lists agent IDs when no hosts are detected or an unknown host is requested", async (t) => {
  const fixture = await installFixture(t);
  assert.equal(await runSkillCommand({ yes: true }, fixture.runtime), 1);
  assert.match(fixture.output().stderr, /no-detected-hosts/);
  assert.match(fixture.output().stderr, /Pass --agent <id>/);
  assert.match(fixture.output().stderr, /Agent IDs: claude-code, codex/);

  fixture.clear();
  assert.equal(await runSkillCommand({ agents: ["unknown-agent-id"], yes: true }, fixture.runtime), 1);
  assert.match(fixture.output().stderr, /unknown-host \(unknown-agent-id\)/);
  assert.match(fixture.output().stderr, /Pass --agent <id>/);
  assert.match(fixture.output().stderr, /Agent IDs: claude-code, codex/);
});

test("previews detected agents without confirmation in a non-TTY shell", async (t) => {
  const fixture = await installFixture(t);
  await mkdir(path.join(fixture.home, ".claude"));
  assert.equal(await runSkillCommand({ dryRun: true }, fixture.runtime), 0);
  assert.equal(fixture.output().stderr, "");
  assert.deepEqual(await readdir(path.join(fixture.home, ".claude")), []);
  assert.deepEqual(await readdir(fixture.cwd), []);
});

test("requires explicit confirmation for wildcard project or non-TTY installs while allowing dry-run previews", async (t) => {
  const fixture = await installFixture(t);
  for (const [isTTY, scope] of [[true, "project"], [false, "user"], [false, "project"]] as const) {
    fixture.runtime.isTTY = isTTY;
    fixture.clear();
    assert.equal(await runSkillCommand({ agents: ["*"], scope, scopeSet: true }, fixture.runtime), 1);
    assert.match(fixture.output().stderr, /creates 50\+ host directories/);
    assert.deepEqual(await readdir(fixture.cwd), []);
    assert.deepEqual(await readdir(fixture.home), []);
    fixture.clear();
    const dryCode = await runSkillCommand({ agents: ["*"], scope, scopeSet: true, dryRun: true }, fixture.runtime);
    assert.doesNotMatch(fixture.output().stderr, /creates 50\+ host directories/);
    assert.ok(fixture.output().stdout.length > 0);
    if (scope === "project") assert.equal(dryCode, 0);
    assert.deepEqual(await readdir(fixture.cwd), []);
    assert.deepEqual(await readdir(fixture.home), []);
  }
  fixture.runtime.isTTY = false;
  fixture.clear();
  assert.equal(await runSkillCommand({ agents: ["*"], scope: "project", scopeSet: true, yes: true, dryRun: true }, fixture.runtime), 0);
  assert.deepEqual(await readdir(fixture.cwd), []);
  assert.equal(await runSkillCommand({ agents: ["codex"], scope: "project", scopeSet: true }, fixture.runtime), 0);
  assert.match(await readFile(path.join(fixture.cwd, ".agents/skills/blueprint/SKILL.md"), "utf8"), /name: blueprint/);
});
