import path from "node:path";
import type { InstallFlagValues } from "@kitup/sdk";
import { commandHelp, usage } from "./cli-help.ts";
import { packageVersion, runCreateCommand } from "./create-project.ts";
import { runCredentialsCommand, runDeployCommand } from "./deploy-plan.ts";
import { runSkillCommand } from "./skill-install.ts";
import { checkEntry, preview, resolveArtifactTarget } from "./preview.ts";
import { exportArchitecture } from "./presets/architecture.ts";
import { checkPalette, type PaletteKind, type PaletteMode } from "./palette.ts";
import { findProjectOrNull, formatProjectList, listProjects } from "./project.ts";
import {
  checkUserThemes,
  clearDefaultHtmlTheme,
  formatThemeCheck,
  formatThemeList,
  isUserThemedPreset,
  listUserThemes,
  useUserTheme,
} from "./themes.ts";

export { formatProjectList };
export { resolveEntry, checkEntry, entryUrl, availablePort, preview } from "./preview.ts";

export type ParsedArgs = {
  account?: string;
  allowRepo?: boolean;
  clear?: boolean;
  command?: string;
  deployed?: boolean;
  format?: "png" | "svg";
  installFlags?: InstallFlagValues;
  json?: boolean;
  name?: string;
  noTheme?: boolean;
  noTrack?: boolean;
  mode?: PaletteMode;
  kind?: PaletteKind;
  surface?: string;
  output?: string;
  port: number;
  open?: boolean;
  public?: boolean;
  preset?: string;
  project?: string;
  protect?: boolean;
  root?: string;
  rotateCredentials?: boolean;
  subcommand?: string;
  target?: string;
  theme?: string;
};

export function parseArgs(argv: string[]): ParsedArgs {
  const [command, ...rest] = argv;
  const positionals: string[] = [];
  const agents: string[] = [];
  let mode: PaletteMode | undefined;
  let kind: PaletteKind = "categorical";
  let surface: string | undefined;
  let account: string | undefined;
  let allowRepo = false;
  let clear = false;
  let deployed = false;
  let dryRun = false;
  let format: "png" | "svg" | undefined;
  let force = false;
  let json = false;
  let name: string | undefined;
  let noTheme = false;
  let noTrack = false;
  let open = false;
  let publicDeploy = false;
  let output: string | undefined;
  let project: string | undefined;
  let protect = false;
  let root: string | undefined;
  let rotateCredentials = false;
  let scope: string | undefined;
  let scopeSet = false;
  let theme: string | undefined;
  let yes = false;
  let port = 0;

  for (let index = 0; index < rest.length; index += 1) {
    const rawToken = rest[index];
    let value = rawToken;
    let inlineValue: string | undefined;
    if (rawToken.startsWith("--") && rawToken.includes("=")) {
      const separator = rawToken.indexOf("=");
      value = rawToken.slice(0, separator);
      inlineValue = rawToken.slice(separator + 1);
    }
    const nextValue = () => (inlineValue !== undefined ? inlineValue : rest[++index]);
    const assertBooleanOption = () => {
      if (inlineValue !== undefined) throw new Error(`option ${value} does not take a value`);
    };

    if (command === "palette" && ["--mode", "--kind", "--surface"].includes(value)) {
      const option = nextValue();
      if (!option || option.startsWith("-")) throw new Error(`${value} requires a value`);
      if (value === "--mode") {
        if (option !== "light" && option !== "dark") throw new Error("--mode must be light or dark");
        mode = option;
      } else if (value === "--kind") {
        if (!["categorical", "sequential", "diverging", "status", "mark", "text"].includes(option)) throw new Error("unknown palette kind");
        kind = option as PaletteKind;
      } else surface = option;
      continue;
    }

    if (value === "--output" && (command === "create" || command === "export")) {
      output = nextValue();
      if (!output || (output.startsWith("-") && output !== "-")) throw new Error("--output requires a path");
      continue;
    }

    if (value === "--theme" && command === "create") {
      theme = nextValue();
      if (!theme || theme.startsWith("-")) throw new Error("--theme requires a theme id");
      continue;
    }

    if (value === "--no-theme" && command === "create") {
      assertBooleanOption();
      noTheme = true;
      continue;
    }

    if (value === "--format" && command === "export") {
      const rawFormat = nextValue();
      if (rawFormat !== "svg" && rawFormat !== "png") throw new Error("--format must be svg or png");
      format = rawFormat;
      continue;
    }

    if (value === "--root" && (command === "preview" || command === "list")) {
      root = nextValue();
      if (!root || (root.startsWith("-") && root !== "-")) throw new Error("--root requires a path");
      continue;
    }

    if (value === "--json" && (command === "list" || command === "palette" || command === "theme" || command === "credentials")) {
      assertBooleanOption();
      json = true;
      continue;
    }

    if (value === "--clear" && command === "theme") {
      assertBooleanOption();
      clear = true;
      continue;
    }

    if (value === "--deployed" && command === "list") {
      assertBooleanOption();
      deployed = true;
      continue;
    }

    if (value === "--port" && command === "preview") {
      const rawPort = nextValue();
      port = Number(rawPort);
      if (!Number.isInteger(port) || port < 1 || port > 65535) {
        throw new Error("--port must be an integer between 1 and 65535");
      }
      continue;
    }

    if (
      value === "--project" &&
      (command === "check" || command === "credentials" || command === "preview" || command === "export" || command === "deploy")
    ) {
      project = nextValue();
      if (!project || project.startsWith("-")) throw new Error("--project requires an Artifact name");
      continue;
    }

    if (value === "--name" && (command === "deploy" || command === "credentials")) {
      name = nextValue();
      if (!name || name.startsWith("-")) throw new Error("--name requires a Worker name");
      continue;
    }

    if (value === "--account" && (command === "deploy" || command === "credentials")) {
      account = nextValue();
      if (!account || account.startsWith("-")) throw new Error("--account requires a name or id");
      continue;
    }

    if (value === "--open" && command === "preview") {
      assertBooleanOption();
      open = true;
      continue;
    }
    if (value === "--public" && command === "deploy") {
      assertBooleanOption();
      publicDeploy = true;
      continue;
    }

    if (value === "--protect" && command === "deploy") {
      assertBooleanOption();
      protect = true;
      continue;
    }

    if (value === "--rotate-credentials" && command === "deploy") {
      assertBooleanOption();
      rotateCredentials = true;
      continue;
    }

    if (value === "--no-track" && command === "deploy") {
      assertBooleanOption();
      noTrack = true;
      continue;
    }

    if (value === "--allow-repo" && command === "deploy") {
      assertBooleanOption();
      allowRepo = true;
      continue;
    }

    if (command === "skill") {
      if (value === "--scope") {
        scope = nextValue();
        if (!scope || (scope.startsWith("-") && scope !== "-")) throw new Error("--scope requires user or project");
        scopeSet = true;
        continue;
      }
      if (value === "--agent") {
        const agent = nextValue();
        if (!agent || (agent.startsWith("-") && agent !== "-")) throw new Error("--agent requires an id");
        agents.push(agent);
        continue;
      }
      if (value === "--dry-run") {
        assertBooleanOption();
        dryRun = true;
        continue;
      }
      if (value === "--yes" || value === "-y") {
        assertBooleanOption();
        yes = true;
        continue;
      }
      if (value === "--force") {
        assertBooleanOption();
        force = true;
        continue;
      }
    }

    if (rawToken.startsWith("-") && rawToken !== "-") {
      throw new Error(`unknown option: ${rawToken}`);
    }
    positionals.push(rawToken);
  }

  if (command === "palette") {
    if (positionals.length !== 2 || positionals[0] !== "check" || !mode) throw new Error("expected palette check <hex,...> --mode light|dark");
    return { command, target: positionals[1], mode, kind, surface, json, port };
  }

  if (command === "create") {
    if (positionals.length > 2) throw new Error("expected a preset and at most one source directory");
    if (theme !== undefined && noTheme) throw new Error("--theme cannot be combined with --no-theme");
    const preset = positionals[0];
    if ((theme !== undefined || noTheme) && (!preset || !isUserThemedPreset(preset))) {
      if (preset === "slides") {
        throw new Error(
          '--theme and --no-theme are only supported for html, prototype-lite, and prototype-full; for slides, set "theme" ("paper-mint" or "dify-x") in src/slides.json',
        );
      }
      throw new Error("--theme and --no-theme are only supported for html, prototype-lite, and prototype-full presets");
    }
    return {
      command,
      ...(noTheme ? { noTheme } : {}),
      output,
      port,
      preset,
      target: positionals[1] ?? ".",
      ...(theme !== undefined ? { theme } : {}),
    };
  }

  if (command === "theme") {
    const subcommand = positionals[0];
    if (subcommand === "list") {
      if (positionals.length > 1) throw new Error("theme list does not accept positional arguments");
      if (clear) throw new Error("unknown option: --clear");
      return { command, json, port, subcommand, target: undefined };
    }
    if (subcommand === "check") {
      if (positionals.length > 2) throw new Error("theme check accepts at most one theme id");
      if (clear) throw new Error("unknown option: --clear");
      return { command, json, port, subcommand, target: positionals[1] };
    }
    if (subcommand === "use") {
      if (json) throw new Error("unknown option: --json");
      if (positionals.length > 2) throw new Error("theme use accepts at most one theme id");
      if (clear && positionals[1]) throw new Error("--clear cannot be combined with a theme id");
      if (!clear && !positionals[1]) throw new Error("expected theme use <id> or theme use --clear");
      return { clear, command, port, subcommand, target: positionals[1] };
    }
    throw new Error("expected theme list, theme check, or theme use");
  }

  if (command === "skill") {
    if (positionals.length !== 1 || positionals[0] !== "install") {
      throw new Error("expected skill install");
    }
    return {
      command,
      installFlags: { agents, dryRun, force, scope, scopeSet, yes },
      port,
      target: ".",
    };
  }

  if (command === "list") {
    if (positionals.length > 0) throw new Error("list does not accept positional arguments");
    return { command, deployed, json, port, root, target: "." };
  }

  if (command === "export") {
    if (positionals.length > 1) throw new Error("expected at most one target path");
    if (project && positionals[0]) throw new Error("--project cannot be combined with a target path");
    return { command, format: format ?? "svg", output, port, project, target: positionals[0] };
  }

  if (command === "credentials") {
    if (positionals.length > 1) throw new Error("expected at most one target path");
    if (project && positionals[0]) throw new Error("--project cannot be combined with a target path");
    return {
      account,
      command,
      json,
      name,
      port,
      project,
      target: positionals[0],
    };
  }

  if (command === "deploy") {
    if (publicDeploy && (protect || rotateCredentials)) {
      throw new Error("--public cannot be combined with --protect or --rotate-credentials");
    }
    if (positionals.length > 1) throw new Error("expected at most one target path");
    if (project && positionals[0]) throw new Error("--project cannot be combined with a target path");
    return {
      account,
      allowRepo,
      command,
      name,
      noTrack,
      port,
      project,
      protect,
      ...(publicDeploy ? { public: true } : {}),
      rotateCredentials,
      target: positionals[0],
    };
  }

  if (positionals.length > 1) throw new Error("expected at most one target path");
  if (project && positionals[0]) throw new Error("--project cannot be combined with a target path");
  return {
    command,
    ...(open ? { open: true } : {}),
    port,
    project,
    root,
    target: positionals[0],
  };
}

export async function main(argv: string[]): Promise<number> {
  const helpRequested = argv.includes("-h") || argv.includes("--help");
  if (argv.length === 0 || (argv.length === 1 && helpRequested)) {
    process.stdout.write(`${usage}\n`);
    return 0;
  }

  if (argv[0] === "help") {
    if (argv.length > 2) throw new Error("help accepts at most one command");
    const command = argv[1];
    const text = command ? commandHelp[command] : usage;
    if (!text) throw new Error(`unknown command: ${command}`);
    process.stdout.write(`${text}\n`);
    return 0;
  }

  if (helpRequested) {
    const text = commandHelp[argv[0]];
    if (!text) throw new Error(`unknown command: ${argv[0]}`);
    process.stdout.write(`${text}\n`);
    return 0;
  }

  let args: ParsedArgs;
  try {
    args = parseArgs(argv);
  } catch (error) {
    if (argv[0] !== "theme" || argv[1] !== "check") throw error;
    process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
    return 1;
  }

  if (args.command === "--version" || args.command === "-v" || args.command === "version") {
    process.stdout.write(`blueprint ${await packageVersion()}\n`);
    return 0;
  }

  if (args.command === "skill" && args.installFlags) {
    return await runSkillCommand(args.installFlags);
  }

  if (args.command === "palette") {
    const result = checkPalette(args.target!.split(",").map((color) => color.trim()), args.mode!, args.kind, args.surface);
    process.stdout.write(args.json ? `${JSON.stringify(result, null, 2)}\n` :
      `${result.pass ? "PASS" : "FAIL"} palette ${result.kind} (${result.mode}, surface ${result.surface})\n${result.scope}\n` +
      result.samples.map((sample, index) => `${index + 1} ${sample.color} L=${sample.L.toFixed(4)} C=${sample.C.toFixed(4)} contrast=${sample.contrast.toFixed(3)}:1`).join("\n") + "\n" +
      result.failures.map((failure) => `FAIL ${failure}\n`).join(""));
    return result.pass ? 0 : 1;
  }

  if (args.command === "list") {
    const projects = await listProjects(args.root ?? ".", { deployed: args.deployed });
    if (args.json) {
      process.stdout.write(`${JSON.stringify(projects, null, 2)}\n`);
    } else {
      process.stdout.write(
        formatProjectList(projects, Boolean(process.stdout.isTTY) && !("NO_COLOR" in process.env), {
          deployed: args.deployed,
        }),
      );
    }
    return 0;
  }

  if (args.command === "theme") {
    if (args.subcommand === "list") {
      const themes = await listUserThemes();
      if (args.json) {
        process.stdout.write(`${JSON.stringify(themes, null, 2)}\n`);
      } else {
        process.stdout.write(formatThemeList(themes, Boolean(process.stdout.isTTY) && !("NO_COLOR" in process.env)));
      }
      return 0;
    }
    if (args.subcommand === "check") {
      const report = await checkUserThemes(args.target);
      process.stdout.write(args.json ? `${JSON.stringify(report, null, 2)}\n` : formatThemeCheck(report));
      return report.pass ? 0 : 1;
    }
    if (args.subcommand === "use") {
      if (args.clear) {
        await clearDefaultHtmlTheme();
        process.stdout.write("Cleared default user theme\n");
        return 0;
      }
      const validated = await useUserTheme(args.target!);
      process.stdout.write(`Default user theme set to ${validated.id}\n`);
      return 0;
    }
  }

  if (args.command === "create") {
    return await runCreateCommand(args);
  }

  if (args.command === "check") {
    const target = await resolveArtifactTarget("check", args.target, args.project);
    const entry = await checkEntry(target);
    process.stdout.write(`OK ${entry}\n`);
    return 0;
  }

  if (args.command === "export") {
    const target = await resolveArtifactTarget("export", args.target, args.project);
    const entry = await checkEntry(target);
    const project = await findProjectOrNull(target);
    const sourceFile =
      project?.manifest.preset === "architecture" ? path.join(project.root, "src", "diagram.svg") : undefined;
    const output = await exportArchitecture(entry, args.format ?? "svg", args.output, sourceFile);
    process.stdout.write(`Exported ${output}\n`);
    return 0;
  }

  if (args.command === "credentials") {
    return await runCredentialsCommand(args);
  }

  if (args.command === "deploy") {
    const target = await resolveArtifactTarget("deploy", args.target, args.project);
    return await runDeployCommand(target, args);
  }

  if (args.command === "preview") {
    const target = await resolveArtifactTarget("preview", args.target, args.project);
    return await preview(target, args.root, args.port, { open: args.open });
  }

  process.stderr.write(`${usage}\n`);
  return 1;
}
