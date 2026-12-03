import { spawnSync } from "node:child_process";
import { lstat, readdir, readFile } from "node:fs/promises";
import path from "node:path";
import { assertSafeSiteDirectory } from "./deploy.ts";
import { checkDocumentBasics, checkExternalHtml, checkPresetOutput } from "./presets/check.ts";
import { createArchitecture } from "./presets/architecture.ts";
import { createArchive } from "./presets/archive.ts";
import { createBriefing } from "./presets/briefing.ts";
import { createPitch } from "./presets/pitch.ts";
import { createProgress } from "./presets/progress.ts";
import { createScaffold } from "./presets/scaffold.ts";
import { createSlides } from "./presets/slides.ts";
import { readCompatibleProject, recordProject, type ProjectManifest, type ProjectPreset } from "./project.ts";
import { applyHtmlThemePlan, isUserThemedPreset, planHtmlCreateTheme, type HtmlThemePlan } from "./themes.ts";

export type CreateCommandOptions = {
  target?: string;
  preset?: string;
  output?: string;
  noTheme?: boolean;
  theme?: string;
};

const compiledSources: Partial<Record<ProjectPreset, readonly string[]>> = {
  architecture: ["src/diagram.svg"],
  pitch: ["src/pitch.json", "src/sections.html"],
  briefing: ["src/briefing.json", "src/slides.html"],
  slides: ["src/slides.json"],
  archive: ["src/archive.json", "src/docs/"],
};

async function checkCompiledSources(preset: ProjectPreset, target: string): Promise<void> {
  const missing: string[] = [];
  for (const source of compiledSources[preset] ?? []) {
    try {
      await lstat(path.resolve(target, source));
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      missing.push(source);
    }
  }
  if (missing.length > 0) {
    throw new Error(
      `${preset} compiles authored source files. Missing inputs in ${JSON.stringify(path.resolve(target))}: ${missing.join(", ")}.\n` +
      (preset === "slides" ? "Slides require src/slides.json and slide HTML (src/slides.html or the configured locale HTML).\n" : "") +
      `Write the source files first, or ask your coding agent with the installed Blueprint Skill to create them.\n` +
      `Empty-directory starter presets are html, prototype-lite, prototype-full, progress, and dossier.`,
    );
  }
}

export async function packageVersion(): Promise<string> {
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

async function checkCreatedEntry(entry: string, preset: ProjectPreset, projectRoot: string): Promise<void> {
  const html = await readFile(entry, "utf8");
  checkDocumentBasics(entry, html);
  await checkPresetOutput(preset, entry, html, projectRoot);
}

export async function runCreateCommand(args: CreateCommandOptions): Promise<number> {
  const target = args.target ?? ".";
  let entry: string;
  let preset: ProjectPreset;
  let htmlThemePlan: HtmlThemePlan | undefined;
  let existingProject: ProjectManifest | undefined;
  let validateAsExternal = false;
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
    existingProject = await readCompatibleProject(target, args.preset);
    await checkCompiledSources(args.preset, target);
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
    if (isUserThemedPreset(preset) && existingProject) {
      htmlThemePlan = await planHtmlCreateTheme({
        existingTheme: existingProject.theme,
        hasExistingProject: true,
        noTheme: args.noTheme,
        themeId: args.theme,
      });
      entry = path.resolve(target, existingProject.entry);
      validateAsExternal = preset === "html";
    } else if (preset === "html") {
      const resolvedTarget = path.resolve(target);
      let existingEntries: string[] = [];
      try {
        existingEntries = await readdir(resolvedTarget);
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      }
      const adoptingExternal = existingEntries.length > 0;
      if (adoptingExternal) {
        const gitEntry = await lstat(path.join(resolvedTarget, ".git")).catch((error: NodeJS.ErrnoException) => {
          if (error.code !== "ENOENT") throw error;
          return undefined;
        });
        if (gitEntry) {
          throw new Error(`${resolvedTarget}: refusing to adopt a Git repository root as an html Artifact; pass a dedicated subdirectory`);
        }
        await assertSafeSiteDirectory(resolvedTarget);
        validateAsExternal = true;
      }
      htmlThemePlan = await planHtmlCreateTheme({
        existingTheme: undefined,
        hasExistingProject: false,
        noTheme: Boolean(args.noTheme || (adoptingExternal && args.theme === undefined)),
        themeId: args.theme,
      });
      entry = await createScaffold(preset, target);
    } else if (isUserThemedPreset(preset)) {
      htmlThemePlan = await planHtmlCreateTheme({
        existingTheme: undefined,
        hasExistingProject: false,
        noTheme: Boolean(args.noTheme),
        themeId: args.theme,
      });
      entry = await createScaffold(preset, target);
    } else {
      entry = await createScaffold(preset, target);
    }
  } else {
    throw new Error("unknown preset");
  }

  if (validateAsExternal) {
    checkExternalHtml(entry, await readFile(entry, "utf8"), { allowLocalAssets: true });
  } else {
    await checkCreatedEntry(entry, preset, path.resolve(target));
    if (isUserThemedPreset(preset)) {
      checkExternalHtml(entry, await readFile(entry, "utf8"), { allowLocalAssets: true });
    }
  }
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
  process.stdout.write(`Created ${entry}\n`);
  const resolvedTarget = path.resolve(target);
  if (preset === "prototype-full" || preset === "dossier") {
    process.stdout.write(`Install dependencies: pnpm --dir ${JSON.stringify(resolvedTarget)} install\n`);
  }
  process.stdout.write(`Preview with: blueprint preview ${JSON.stringify(entry)}\n`);
  if (resolvedTarget.split(path.sep).includes(".local")) {
    const ignored = spawnSync("git", ["check-ignore", "-q", resolvedTarget], { cwd: path.dirname(resolvedTarget) });
    if (ignored.status === 1) {
      process.stderr.write("Note: .local/ is not ignored by Git in this repository. Add .local/ to .gitignore before committing.\n");
    }
  }
  return 0;
}
