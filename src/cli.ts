import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { readFile, stat } from "node:fs/promises";
import { createServer } from "node:net";
import path from "node:path";
import { fileURLToPath } from "node:url";

import {
  classifyInstallWorkflowExit,
  directoryBundle,
  installFlagError,
  parseInstallFlags,
  runBundledSkillInstall,
  type InstallFlagValues,
} from "@kitup/sdk";

import { checkDocumentBasics, checkPresetOutput } from "./presets/check.ts";
import { checkPalette, type PaletteKind, type PaletteMode } from "./palette.ts";
import { deployWorker, maxWorkerNameLength } from "./deploy.ts";
import { chooseOne, type Choice } from "./interactive.ts";
import { createArchitecture, exportArchitecture } from "./presets/architecture.ts";
import { createArchive } from "./presets/archive.ts";
import { createBriefing } from "./presets/briefing.ts";
import { createPitch } from "./presets/pitch.ts";
import { createProgress } from "./presets/progress.ts";
import { createScaffold } from "./presets/scaffold.ts";
import { createSlides } from "./presets/slides.ts";
import {
  findProject,
  findProjectOrNull,
  formatProjectList,
  listProjects,
  readCompatibleProject,
  recordDeployment,
  recordProject,
  type ProjectPreset,
} from "./project.ts";
import {
  applyHtmlThemePlan,
  checkProjectThemeSnapshot,
  checkUserThemes,
  clearDefaultHtmlTheme,
  formatThemeCheck,
  formatThemeList,
  type HtmlThemePlan,
  listUserThemes,
  planHtmlCreateTheme,
  useUserTheme,
} from "./themes.ts";

export { formatProjectList };

export type ParsedArgs = {
  account?: string;
  clear?: boolean;
  command?: string;
  deployed?: boolean;
  format?: "png" | "svg";
  installFlags?: InstallFlagValues;
  json?: boolean;
  name?: string;
  noTheme?: boolean;
  mode?: PaletteMode;
  kind?: PaletteKind;
  surface?: string;
  output?: string;
  port: number;
  preset?: string;
  project?: string;
  protect?: boolean;
  root?: string;
  subcommand?: string;
  target?: string;
  theme?: string;
};

const usage = `blueprint — agent-native web scaffolding

Usage:
  blueprint <command> [options]

Commands:
  create <preset> [directory]  Create a project from a preset
  check [target]                Validate generated output
  theme <subcommand>            Manage local user themes
  palette check <hex,...>       Screen chart colors numerically
  preview [target]              Preview locally
  export [target]               Export an architecture SVG or PNG
  deploy [target]               Publish to Cloudflare Workers
  list                          List managed projects
  skill install                 Install the bundled Agent Skill
  help [command]                Show help

Presets:
  architecture, pitch, briefing, archive, slides, progress
  html, prototype-lite, prototype-full, dossier

Global options:
  -v, --version  Show version
  -h, --help     Show help

Run 'blueprint <command> --help' for command options.`;

const commandHelp: Record<string, string> = {
  palette: `Usage:
  blueprint palette check <hex,...> --mode <light|dark> [options]

Options:
  --kind <kind>     categorical (default), sequential, diverging, status, mark, text
  --surface <hex>   Opaque surface (default: white/light or #111827/dark)
  --json            Print complete numeric results
  -h, --help         Show help

Categorical/status: all pairs, normal + Machado 2009 protan/deutan/tritan.
Heuristic distance policy: OKLab >= 0.08; WCAG contrast: marks >= 3:1, text >= 4.5:1.
Sequential: adjacent stops + monotonic lightness; diverging: all pairs + arms.
Tritan simulation approximates tritanomaly, not tritanopia.
PASS means numeric screening only, not accessibility conformance.`,
  create: `Usage:
  blueprint create <preset> [directory] [options]

Presets:
  architecture, pitch, briefing, archive, slides, progress
    Build one HTML file from source content
  html
    Create a standalone HTML artifact
  prototype-lite
    Create a single-file React prototype
  prototype-full, dossier
    Create a Vite project

Options:
  --output <file>  Output path for compiled presets
  --theme <id>     Apply a local user theme to an html project
  --no-theme       Create an html project without a user theme
  -h, --help       Show this help`,
  theme: `Usage:
  blueprint theme <subcommand> [options]

Subcommands:
  list [--json]        List local user themes
  check [id] [--json]  Validate one theme or all user themes
  use <id>             Set the default html theme
  use --clear          Clear the default html theme

Options:
  --json               Print JSON for list or check
  --clear              Clear the default html theme
  -h, --help           Show this help`,
  export: `Usage:
  blueprint export [target] [options]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>   Artifact name when target is omitted
  --format <format>  svg or png (default: svg)
  --output <file>    Export path (default: architecture.<format>)
  -h, --help         Show this help`,
  check: `Usage:
  blueprint check [target]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>  Artifact name when target is omitted
  -h, --help        Show this help`,
  preview: `Usage:
  blueprint preview [target] [options]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>  Artifact name when target is omitted
  --root <path>     Additional filesystem root
  --port <port>     Local port (default: auto-selected)
  -h, --help        Show this help`,
  deploy: `Usage:
  blueprint deploy [target] [options]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>          Artifact name when target is omitted
  --name <name>             Worker name (default: recorded or derived)
  --account <name-or-id>    Cloudflare account
  --protect                 Gate the site behind HTTP basic auth; prints the generated password
  -h, --help                Show this help`,
  list: `Usage:
  blueprint list [options]

Options:
  --root <path>  Scan root (default: .)
  --deployed     Show only deployed projects
  --json         Print JSON
  -h, --help     Show this help`,
  skill: `Usage:
  blueprint skill install [options]

Options:
  --scope <user|project>  Installation scope
  --agent <id>            Target agent; repeatable
  --dry-run               Preview changes
  -y, --yes               Skip confirmation
  --force                 Replace conflicting installation
  -h, --help              Show this help`,
};

export function parseArgs(argv: string[]): ParsedArgs {
  const [command, ...rest] = argv;
  const positionals: string[] = [];
  const agents: string[] = [];
  let mode: PaletteMode | undefined;
  let kind: PaletteKind = "categorical";
  let surface: string | undefined;
  let account: string | undefined;
  let clear = false;
  let deployed = false;
  let dryRun = false;
  let format: "png" | "svg" | undefined;
  let force = false;
  let json = false;
  let name: string | undefined;
  let noTheme = false;
  let output: string | undefined;
  let project: string | undefined;
  let protect = false;
  let root: string | undefined;
  let scope: string | undefined;
  let scopeSet = false;
  let theme: string | undefined;
  let yes = false;
  let port = 0;

  for (let index = 0; index < rest.length; index += 1) {
    const value = rest[index];

    if (command === "palette" && ["--mode", "--kind", "--surface"].includes(value)) {
      const option = rest[++index];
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
      output = rest[++index];
      if (!output) throw new Error("--output requires a path");
      continue;
    }

    if (value === "--theme" && command === "create") {
      theme = rest[++index];
      if (!theme || theme.startsWith("-")) throw new Error("--theme requires a theme id");
      continue;
    }

    if (value === "--no-theme" && command === "create") {
      noTheme = true;
      continue;
    }

    if (value === "--format" && command === "export") {
      const rawFormat = rest[++index];
      if (rawFormat !== "svg" && rawFormat !== "png") throw new Error("--format must be svg or png");
      format = rawFormat;
      continue;
    }

    if (value === "--root" && (command === "preview" || command === "list")) {
      root = rest[++index];
      if (!root || root.startsWith("--")) throw new Error("--root requires a path");
      continue;
    }

    if (value === "--json" && (command === "list" || command === "palette" || command === "theme")) {
      json = true;
      continue;
    }

    if (value === "--clear" && command === "theme") {
      clear = true;
      continue;
    }

    if (value === "--deployed" && command === "list") {
      deployed = true;
      continue;
    }

    if (value === "--port" && command === "preview") {
      const rawPort = rest[++index];
      port = Number(rawPort);
      if (!Number.isInteger(port) || port < 1 || port > 65535) {
        throw new Error("--port must be an integer between 1 and 65535");
      }
      continue;
    }

    if (
      value === "--project" &&
      (command === "check" || command === "preview" || command === "export" || command === "deploy")
    ) {
      project = rest[++index];
      if (!project || project.startsWith("-")) throw new Error("--project requires an Artifact name");
      continue;
    }

    if (value === "--name" && command === "deploy") {
      name = rest[++index];
      if (!name || name.startsWith("-")) throw new Error("--name requires a Worker name");
      continue;
    }

    if (value === "--account" && command === "deploy") {
      account = rest[++index];
      if (!account || account.startsWith("-")) throw new Error("--account requires a name or id");
      continue;
    }

    if (value === "--protect" && command === "deploy") {
      protect = true;
      continue;
    }

    if (command === "skill") {
      if (value === "--scope") {
        scope = rest[++index];
        if (!scope) throw new Error("--scope requires user or project");
        scopeSet = true;
        continue;
      }
      if (value === "--agent") {
        const agent = rest[++index];
        if (!agent) throw new Error("--agent requires an id");
        agents.push(agent);
        continue;
      }
      if (value === "--dry-run") {
        dryRun = true;
        continue;
      }
      if (value === "--yes" || value === "-y") {
        yes = true;
        continue;
      }
      if (value === "--force") {
        force = true;
        continue;
      }
    }

    if (value.startsWith("--") || (command === "skill" && value.startsWith("-"))) {
      throw new Error(`unknown option: ${value}`);
    }
    positionals.push(value);
  }

  if (command === "palette") {
    if (positionals.length !== 2 || positionals[0] !== "check" || !mode) throw new Error("expected palette check <hex,...> --mode light|dark");
    return { command, target: positionals[1], mode, kind, surface, json, port };
  }

  if (command === "create") {
    if (positionals.length > 2) throw new Error("expected a preset and at most one source directory");
    if (theme !== undefined && noTheme) throw new Error("--theme cannot be combined with --no-theme");
    const preset = positionals[0];
    if ((theme !== undefined || noTheme) && preset !== "html") {
      throw new Error("--theme and --no-theme are only supported for the html preset");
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

  if (command === "deploy") {
    if (positionals.length > 1) throw new Error("expected at most one target path");
    if (project && positionals[0]) throw new Error("--project cannot be combined with a target path");
    return {
      account,
      command,
      name,
      port,
      project,
      protect,
      target: positionals[0],
    };
  }

  if (positionals.length > 1) throw new Error("expected at most one target path");
  if (project && positionals[0]) throw new Error("--project cannot be combined with a target path");
  return {
    command,
    port,
    project,
    root,
    target: positionals[0],
  };
}

export async function resolveEntry(target: string): Promise<string> {
  const absoluteTarget = path.resolve(target);
  const targetStat = await stat(absoluteTarget);
  if (!targetStat.isDirectory()) return absoluteTarget;

  const project = await findProjectOrNull(absoluteTarget);
  return project?.root === absoluteTarget
    ? path.resolve(project.root, project.manifest.entry)
    : path.join(absoluteTarget, "index.html");
}

async function checkCreatedEntry(entry: string, preset: ProjectPreset, projectRoot: string): Promise<void> {
  const html = await readFile(entry, "utf8");
  checkDocumentBasics(entry, html);
  await checkPresetOutput(preset, entry, html, projectRoot);
}

export async function checkEntry(target: string): Promise<string> {
  const targetProject = await findProjectOrNull(target);
  const entry = await resolveEntry(target);
  const html = await readFile(entry, "utf8");
  checkDocumentBasics(entry, html);

  const project = targetProject ?? (await findProjectOrNull(entry));
  if (project && path.resolve(project.root, project.manifest.entry) === entry) {
    await checkPresetOutput(project.manifest.preset, entry, html, project.root);
    if (project.manifest.preset === "html" && project.manifest.theme) {
      await checkProjectThemeSnapshot(project.root, project.manifest.theme.id);
    }
  }

  return entry;
}

export function entryUrl(entry: string, root: string, port: number): string {
  const relative = path.relative(root, entry);
  if (relative === ".." || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative)) {
    throw new Error(`entry must be inside preview root: ${root}`);
  }

  const pathname = relative.split(path.sep).map(encodeURIComponent).join("/");
  return `http://127.0.0.1:${port}/${pathname}`;
}

export async function availablePort(): Promise<number> {
  const server = createServer();
  server.unref();
  return await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      if (!address || typeof address === "string") {
        server.close();
        reject(new Error("failed to allocate a preview port"));
        return;
      }
      server.close((error) => (error ? reject(error) : resolve(address.port)));
    });
  });
}

export async function preview(target: string, rootOption: string | undefined, port: number): Promise<number> {
  const entry = await checkEntry(target);
  const project = await findProjectOrNull(entry);
  const viteProject =
    project &&
    path.resolve(project.root, project.manifest.entry) === entry &&
    (project.manifest.preset === "prototype-full" || project.manifest.preset === "dossier")
      ? project
      : null;
  if (viteProject && rootOption) throw new Error(`${viteProject.manifest.preset}: --root is not supported`);

  const root = viteProject?.root ?? path.resolve(rootOption ?? path.dirname(entry));
  const rootStat = await stat(root);
  if (!rootStat.isDirectory()) throw new Error(`preview root is not a directory: ${root}`);

  if (viteProject) {
    try {
      await stat(path.join(root, "node_modules", "vite"));
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code === "ENOENT") {
        throw new Error(
          `${viteProject.manifest.preset}: dependencies are missing; run pnpm install --ignore-workspace in ${root}`,
        );
      }
      throw error;
    }
  }

  port ||= await availablePort();
  const url = entryUrl(entry, root, port);
  const child = viteProject
    ? spawn("pnpm", ["--reporter=silent", "--ignore-workspace", "dev", "--port", String(port), "--strictPort"], {
        cwd: root,
        stdio: "inherit",
      })
    : spawn("gofs", ["--host", "127.0.0.1", "--port", String(port), "-d", `/:${root}:ro:blueprint`], {
        stdio: "inherit",
      });

  return await new Promise((resolve, reject) => {
    let interrupted = false;
    const stop = (signal: NodeJS.Signals) => {
      interrupted = true;
      if (!child.killed) child.kill(signal);
    };
    const stopOnInterrupt = () => stop("SIGINT");
    const stopOnTerminate = () => stop("SIGTERM");
    const cleanup = () => {
      process.off("SIGINT", stopOnInterrupt);
      process.off("SIGTERM", stopOnTerminate);
    };

    process.once("SIGINT", stopOnInterrupt);
    process.once("SIGTERM", stopOnTerminate);
    if (!viteProject) child.once("spawn", () => process.stdout.write(`Open ${url}\n`));
    child.once("error", (error) => {
      cleanup();
      reject(
        (error as NodeJS.ErrnoException).code === "ENOENT"
          ? new Error(
              viteProject
                ? `pnpm is required to preview ${viteProject.manifest.preset} projects`
                : "gofs is required; install with brew install gofs",
            )
          : error,
      );
    });
    child.once("exit", (code, signal) => {
      cleanup();
      if (interrupted || signal === "SIGINT" || signal === "SIGTERM") return resolve(0);
      if (signal) return resolve(128);
      resolve(code ?? 1);
    });
  });
}

async function packageVersion(): Promise<string> {
  const metadata: unknown = JSON.parse(await readFile(new URL("../package.json", import.meta.url), "utf8"));
  if (
    typeof metadata !== "object" ||
    metadata === null ||
    !("version" in metadata) ||
    typeof metadata.version !== "string"
  ) {
    throw new Error("package.json: missing version");
  }
  return metadata.version;
}


type ManagedCommand = "check" | "deploy" | "export" | "preview";

async function targetForProject(root: string, preset: ProjectPreset, command: ManagedCommand): Promise<string> {
  if (command !== "deploy" || (preset !== "prototype-full" && preset !== "dossier")) return root;

  const target = path.join(root, "dist");
  try {
    if (!(await stat(path.join(target, "index.html"))).isFile()) throw new Error("not a file");
  } catch {
    throw new Error(`${preset}: run pnpm build and deploy ${target}`);
  }
  return target;
}

async function resolveArtifactTarget(
  command: ManagedCommand,
  target: string | undefined,
  preferredName: string | undefined,
): Promise<string> {
  if (!target || preferredName) return await selectManagedTarget(command, preferredName);

  try {
    await stat(target);
    return target;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT" || path.basename(target) !== target) throw error;
  }
  return await selectManagedTarget(command, target);
}

async function selectManagedTarget(command: ManagedCommand, preferredName?: string): Promise<string> {
  if (!preferredName) {
    const current = await findProjectOrNull(".");
    if (current) return await targetForProject(current.root, current.manifest.preset, command);
  }

  const projects = (await listProjects(".")).sort(
    (left, right) => (left.name ?? left.path).localeCompare(right.name ?? right.path) || left.path.localeCompare(right.path),
  );
  if (projects.length === 0) {
    throw new Error(`no Artifacts found under ${path.resolve(".")}; pass a target path`);
  }

  const rows = await Promise.all(
    projects.map(async (project) => {
      let disabled = project.error;
      let target = project.path;
      if (!disabled && project.name && project.preset) {
        try {
          target = await targetForProject(project.path, project.preset, command);
        } catch (error) {
          disabled = error instanceof Error ? error.message : String(error);
        }
      } else if (!disabled) {
        disabled = "invalid project manifest";
      }

      const relative = path.relative(process.cwd(), project.path) || ".";
      const choice: Choice<string> = {
        description: `${project.preset ?? "invalid"} | ${relative}`,
        disabled,
        name: project.name ?? path.basename(project.path),
        value: target,
      };
      return { choice, project, target };
    }),
  );
  const candidates = preferredName ? rows.filter((row) => row.project.name === preferredName) : rows;
  if (preferredName && candidates.length === 0) {
    throw new Error(`no Artifact named ${preferredName} under ${path.resolve(".")}`);
  }
  const available = candidates.filter((row) => !row.choice.disabled);
  const unavailable = candidates.filter((row) => row.choice.disabled);
  if (available.length === 1) return available[0].target;
  if (available.length === 0) {
    throw new Error(
      `no usable Artifacts found under ${path.resolve(".")}: ${candidates
        .map((row) => `${row.choice.name}: ${row.choice.disabled}`)
        .join("; ")}`,
    );
  }

  return await chooseOne(
    `Select an Artifact to ${command}`,
    [...available, ...unavailable].map((row) => row.choice),
    `multiple Artifacts available; pass an Artifact name, target path, or --project <name>: ${available
      .map((row) => `${row.choice.name} (${row.project.path})`)
      .join(", ")}`,
  );
}

async function deriveWorkerName(projectRoot: string, projectName: string): Promise<string> {
  let directory = path.resolve(projectRoot);
  let repository: string | undefined;
  for (;;) {
    try {
      await stat(path.join(directory, ".git"));
      repository = path.basename(directory);
      break;
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
    }

    const parent = path.dirname(directory);
    if (parent === directory) break;
    directory = parent;
  }

  const value = (repository ? `${repository}-${projectName}` : projectName)
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  if (!value) throw new Error("cannot derive a Worker name; pass --name <name>");
  if (value.length > maxWorkerNameLength) {
    const suffix = createHash("sha256").update(value).digest("hex").slice(0, 8);
    return `${value.slice(0, maxWorkerNameLength - suffix.length - 1).replace(/-+$/g, "")}-${suffix}`;
  }
  return value;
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

  const args = parseArgs(argv);

  if (args.command === "--version" || args.command === "-v" || args.command === "version") {
    process.stdout.write(`blueprint ${await packageVersion()}\n`);
    return 0;
  }

  if (args.command === "skill" && args.installFlags) {
    const flags = parseInstallFlags(args.installFlags);
    const flagError = installFlagError(flags.errors);
    if (flagError) throw flagError;

    const workflow = await runBundledSkillInstall({
      appId: "blueprint",
      skillBundle: directoryBundle(fileURLToPath(new URL("../skill/blueprint", import.meta.url))),
      scope: flags.scope,
      agents: flags.agents,
      force: flags.force,
      yes: flags.yes,
      dryRun: flags.dryRun,
      scopeSet: flags.scopeSet,
      promptScope: true,
      defaultScope: "user",
    });
    const exit = classifyInstallWorkflowExit(workflow);
    if (!exit.ok) {
      process.stderr.write(`${exit.message}\n`);
      return 1;
    }
    return 0;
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
        process.stdout.write("Cleared default html theme\n");
        return 0;
      }
      const validated = await useUserTheme(args.target!);
      process.stdout.write(`Default html theme set to ${validated.id}\n`);
      return 0;
    }
  }

  if (args.command === "create") {
    const target = args.target ?? ".";
    let entry: string;
    let preset: ProjectPreset;
    let htmlThemePlan: HtmlThemePlan | undefined;

    if (
      args.preset === "html" ||
      args.preset === "architecture" ||
      args.preset === "pitch" ||
      args.preset === "archive" ||
      args.preset === "briefing" ||
      args.preset === "slides" ||
      args.preset === "progress" ||
      args.preset === "prototype-lite" ||
      args.preset === "prototype-full" ||
      args.preset === "dossier"
    ) {
      await readCompatibleProject(target, args.preset);
    }
    if (args.preset === "architecture") {
      preset = args.preset;
      entry = await createArchitecture(target, args.output);
    } else if (args.preset === "pitch") {
      preset = args.preset;
      entry = await createPitch(target, args.output);
    } else if (args.preset === "archive") {
      preset = args.preset;
      entry = await createArchive(target, args.output);
    } else if (args.preset === "briefing") {
      preset = args.preset;
      entry = await createBriefing(target, args.output);
    } else if (args.preset === "progress") {
      preset = args.preset;
      entry = await createProgress(target, args.output);
    } else if (args.preset === "slides") {
      preset = args.preset;
      entry = await createSlides(target, args.output);
    } else if (
      args.preset === "html" ||
      args.preset === "prototype-lite" ||
      args.preset === "prototype-full" ||
      args.preset === "dossier"
    ) {
      if (args.output) throw new Error("--output is only available for compiled presets");
      preset = args.preset;
      const existing = preset === "html" ? await readCompatibleProject(target, preset) : undefined;
      if (preset === "html") {
        htmlThemePlan = await planHtmlCreateTheme({
          existingTheme: existing?.theme,
          hasExistingProject: Boolean(existing),
          noTheme: args.noTheme,
          themeId: args.theme,
        });
      }
      entry = existing ? path.resolve(target, existing.entry) : await createScaffold(preset, target);
    } else {
      throw new Error("unknown preset");
    }

    await checkCreatedEntry(entry, preset, path.resolve(target));
    if (htmlThemePlan) {
      await applyHtmlThemePlan(target, htmlThemePlan);
    }
    await recordProject(
      target,
      preset,
      entry,
      await packageVersion(),
      htmlThemePlan && htmlThemePlan.themeRecord !== undefined ? { theme: htmlThemePlan.themeRecord } : undefined,
    );
    if (htmlThemePlan?.announcedThemeId) {
      process.stdout.write(`Using theme: ${htmlThemePlan.announcedThemeId}\n`);
    }
    process.stdout.write(`Created ${entry}\nPreview with: blueprint preview ${JSON.stringify(entry)}\n`);
    return 0;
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

  if (args.command === "deploy") {
    const target = await resolveArtifactTarget("deploy", args.target, args.project);
    const entry = await checkEntry(target);
    const project = await findProject(target);
    if (project.manifest.preset === "prototype-full" || project.manifest.preset === "dossier") {
      if (path.resolve(target) !== path.join(project.root, "dist")) {
        throw new Error(`${project.manifest.preset}: run pnpm build and deploy ${path.join(project.root, "dist")}`);
      }
    } else if (entry !== path.resolve(project.root, project.manifest.entry)) {
      throw new Error(
        `${entry}: not the entry of the project at ${project.root}; deploy ${project.manifest.entry} or the project directory`,
      );
    }

    const name =
      args.name ??
      project.manifest.deployment?.workerName ??
      (await deriveWorkerName(project.root, project.manifest.name));
    const result = await deployWorker(target, entry, {
      account: args.account ?? project.manifest.deployment?.account,
      credentials: args.protect ? project.manifest.deployment?.credentials : undefined,
      name,
      protect: args.protect,
    });
    await recordDeployment(project.root, {
      account: result.account,
      ...(result.credentials ? { credentials: result.credentials } : {}),
      ...(typeof args.protect === "boolean" ? { protected: args.protect } : {}),
      provider: "cloudflare-workers",
      url: result.url,
      workerName: name,
    });
    process.stdout.write(`Published ${result.url}\n`);
    if (result.credentials) {
      process.stdout.write(
        `Basic auth enabled; username: ${result.credentials.username}, password: ${result.credentials.password}\n`,
      );
    }
    return 0;
  }

  if (args.command === "preview") {
    const target = await resolveArtifactTarget("preview", args.target, args.project);
    return await preview(target, args.root, args.port);
  }

  process.stderr.write(`${usage}\n`);
  return 1;
}
