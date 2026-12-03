import { fileURLToPath } from "node:url";
import {
  classifyInstallWorkflowExit,
  directoryBundle,
  installFlagError,
  parseInstallFlags,
  runBundledSkillInstall,
  type InstallFlagValues,
} from "@kitup/sdk";

const commonAgents = "claude-code, codex, cursor, antigravity, gemini-cli, github-copilot, opencode, windsurf, '*'";

export function inferCurrentAgent(env: NodeJS.ProcessEnv): string | undefined {
  const agents = [
    env.ANTIGRAVITY_CLI ? "antigravity-cli" : env.ANTIGRAVITY_AGENT ? "antigravity" : undefined,
    env.CLAUDECODE ? "claude-code" : undefined,
    env.CODEX_SANDBOX || env.CODEX_CI || env.CODEX_THREAD_ID ? "codex" : undefined,
    env.OPENCODE ? "opencode" : undefined,
    env.GEMINI_CLI ? "gemini-cli" : undefined,
    env.CURSOR_TRACE_ID || env.CURSOR_AGENT ? "cursor" : undefined,
  ].filter((agent) => agent !== undefined);
  return agents.length === 1 ? agents[0] : undefined;
}

type InstallRuntime = {
  env?: NodeJS.ProcessEnv;
  isTTY?: boolean;
  home?: string;
  cwd?: string;
  stdout?: { write(chunk: string): unknown };
  stderr?: { write(chunk: string): unknown };
};

export async function runSkillCommand(values: InstallFlagValues, runtime: InstallRuntime = {}): Promise<number> {
  const flags = parseInstallFlags(values);
  const flagError = installFlagError(flags.errors);
  if (flagError) throw flagError;

  const stdout = runtime.stdout ?? process.stdout;
  const stderr = runtime.stderr ?? process.stderr;
  const isTTY = runtime.isTTY ?? Boolean(process.stdin.isTTY);
  const currentAgent = values.agents?.length ? undefined : inferCurrentAgent(runtime.env ?? process.env);
  if (!isTTY && !flags.dryRun && !flags.yes && !values.agents?.length && !currentAgent) {
    stderr.write(
      `No agent was selected in this non-interactive shell. Pass --yes to install for detected agents, or --agent <id> --yes.\nAgent IDs: ${commonAgents}\n`,
    );
    return 1;
  }

  if (flags.agents?.includes("*") && !flags.dryRun && (flags.scope === "project" || !isTTY) && !flags.yes) {
    stderr.write(
      "--agent '*' creates 50+ host directories in the selected scope.\n" +
      "For project repositories, select a specific host with --agent <id>.\n" +
      "To install for all hosts, pass --yes explicitly.\n",
    );
    return 1;
  }

  const workflow = await runBundledSkillInstall({
    appId: "blueprint",
    skillBundle: directoryBundle(fileURLToPath(new URL("../skill/blueprint", import.meta.url))),
    scope: flags.scope,
    agents: flags.agents,
    force: flags.force,
    yes: Boolean(flags.yes || flags.dryRun),
    dryRun: flags.dryRun,
    scopeSet: flags.scopeSet,
    promptScope: isTTY,
    defaultScope: "user",
    currentAgent,
    stdinTTY: isTTY,
    home: runtime.home,
    cwd: runtime.cwd,
    output: stdout,
  });
  if (workflow.plan.conflicts.length > 0) {
    for (const conflict of workflow.plan.conflicts) {
      stderr.write(`Skill conflict at ${conflict.targetDir}: ${conflict.reason}\n`);
    }
    stderr.write("Pass --force to replace conflicting installations.\n");
  }
  const exit = classifyInstallWorkflowExit(workflow);
  if (!exit.ok) {
    for (const error of workflow.selection.errors) {
      stderr.write(`Skill installation failed: ${error.reason}${error.agent ? ` (${error.agent})` : ""}\n`);
    }
    stderr.write(`${exit.message}\n`);
    if (
      workflow.selection.errors.some(
        (error) =>
          error.reason === "no-detected-hosts" ||
          error.reason === "unknown-host" ||
          error.reason === "agent-selection-required",
      )
    ) {
      stderr.write(`Pass --agent <id> to select an agent.\nAgent IDs: ${commonAgents}\n`);
    }
    return 1;
  }
  const { installed, updated } = workflow.report;
  if (!workflow.dryRun && (installed.length > 0 || updated.length > 0)) {
    stdout.write("Start a new agent session if your host loads skills at startup.\n");
  }
  if (installed.length === 0 && updated.length === 0 && workflow.plan.skipped.length > 0) {
    stdout.write(`Skill blueprint is already up to date (${workflow.plan.skipped.map((target) => target.targetDir).join(", ")}).\n`);
  }
  return 0;
}
