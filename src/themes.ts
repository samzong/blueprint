import { randomUUID } from "node:crypto";
import { copyFile, lstat, mkdir, readdir, readFile, rename, rm, rmdir, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { parseObject } from "./presets/shared.ts";
import {
  assertValidThemeId,
  decodeUtf8,
  errorCode,
  evaluateThemeDirectory,
  isObject,
  isValidThemeId,
  type ThemeCheckEntry,
  type ThemeMode,
  type ValidatedTheme,
  validateThemeDirectory,
} from "./theme-validation.ts";

export {
  assertValidThemeId,
  isValidThemeId,
  validateThemeDirectory,
  type ModePalette,
  type PaletteSlotMode,
  type ThemeCheckEntry,
  type ThemeContrastPair,
  type ThemeContrastReport,
  type ThemeMetadata,
  type ThemeMode,
  type ValidatedTheme,
} from "./theme-validation.ts";

export type ThemeListEntry = {
  default: boolean;
  description: string | null;
  error?: string;
  hasBrandAssets: boolean;
  hasThemeJson: boolean;
  id: string;
  mode: ThemeMode | null;
  preset: "html" | null;
  sha256: string | null;
  valid: boolean;
};

export type ThemeCheckReport = {
  pass: boolean;
  themes: ThemeCheckEntry[];
};

export type UserConfig = {
  defaults?: {
    html?: string;
  };
};

export type HtmlThemePlan = {
  announcedThemeId?: string;
  existingHtml: boolean;
  preservedThemeId?: string;
  removeSnapshot: boolean;
  themeRecord?: { id: string; sha256: string } | null;
  validatedTheme?: ValidatedTheme;
};

export function configRootDir(): string {
  const override = process.env.BLUEPRINT_CONFIG_DIR?.trim();
  if (override) return path.resolve(override);
  const xdgConfigHome = process.env.XDG_CONFIG_HOME?.trim();
  if (xdgConfigHome) return path.join(path.resolve(xdgConfigHome), "blueprint");
  return path.join(os.homedir(), ".config", "blueprint");
}

export function themesRootDir(): string {
  return path.join(configRootDir(), "themes");
}

export function userConfigFile(): string {
  return path.join(configRootDir(), "config.json");
}

async function assertNoSymlinkPath(baseDir: string, relativePath: string, label: string): Promise<void> {
  const segments = relativePath.split(path.sep).filter(Boolean);
  let current = baseDir;
  for (const segment of segments) {
    current = path.join(current, segment);
    const currentStat = await lstat(current);
    if (currentStat.isSymbolicLink()) {
      throw new Error(`${label}: symbolic links are not allowed (${current})`);
    }
  }
}

export async function readUserConfig(): Promise<UserConfig> {
  const filename = userConfigFile();
  let configStat;
  try {
    configStat = await lstat(filename);
  } catch (error) {
    if (errorCode(error) === "ENOENT") return {};
    throw error;
  }
  if (configStat.isSymbolicLink()) {
    throw new Error(`${filename}: configuration file must not be a symbolic link`);
  }
  if (!configStat.isFile()) {
    throw new Error(`${filename}: expected a regular file`);
  }

  const raw = decodeUtf8(await readFile(filename), filename);
  let parsed: Record<string, unknown>;
  try {
    parsed = parseObject(raw, filename);
  } catch (error) {
    if (error instanceof SyntaxError) throw new Error(`${filename}: invalid JSON`);
    throw error;
  }

  if (parsed.defaults === undefined) return {};
  if (!isObject(parsed.defaults)) {
    throw new Error(`${filename}: defaults must be an object`);
  }
  if (
    parsed.defaults.html !== undefined &&
    (typeof parsed.defaults.html !== "string" || parsed.defaults.html.trim() === "")
  ) {
    throw new Error(`${filename}: defaults.html must be a non-empty string`);
  }

  return {
    defaults: {
      ...(typeof parsed.defaults.html === "string" ? { html: parsed.defaults.html } : {}),
    },
  };
}

async function writeUserConfig(config: UserConfig): Promise<void> {
  const dir = configRootDir();
  const filename = userConfigFile();
  try {
    const dirStat = await lstat(dir);
    if (dirStat.isSymbolicLink()) {
      throw new Error(`${dir}: configuration directory must not be a symbolic link`);
    }
  } catch (error) {
    if (errorCode(error) !== "ENOENT") throw error;
  }
  await mkdir(dir, { recursive: true });
  try {
    const existingStat = await lstat(filename);
    if (existingStat.isSymbolicLink()) {
      throw new Error(`${filename}: configuration file must not be a symbolic link`);
    }
  } catch (error) {
    if (errorCode(error) !== "ENOENT") throw error;
  }

  const content = `${JSON.stringify(config, null, 2)}\n`;
  try {
    if ((await readFile(filename, "utf8")) === content) return;
  } catch (error) {
    if (errorCode(error) !== "ENOENT") throw error;
  }

  const temporary = `${filename}.${process.pid}.${randomUUID()}.tmp`;
  try {
    await writeFile(temporary, content, { flag: "wx" });
    await rename(temporary, filename);
  } finally {
    await rm(temporary, { force: true });
  }
}

async function listThemeEntryNames(): Promise<string[]> {
  const root = themesRootDir();
  let rootStat;
  try {
    rootStat = await lstat(root);
  } catch (error) {
    if (errorCode(error) === "ENOENT") return [];
    throw error;
  }
  if (rootStat.isSymbolicLink()) {
    throw new Error(`${root}: themes directory must not be a symbolic link`);
  }
  if (!rootStat.isDirectory()) {
    throw new Error(`${root}: expected a directory`);
  }

  const entries = await readdir(root);
  const names: string[] = [];
  for (const name of entries) {
    if (name === ".DS_Store") {
      const dsStat = await lstat(path.join(root, name)).catch(() => null);
      if (dsStat?.isFile() && !dsStat.isSymbolicLink()) continue;
    }
    names.push(name);
  }
  return names.sort((left, right) => (left < right ? -1 : left > right ? 1 : 0));
}

export async function listUserThemes(): Promise<ThemeListEntry[]> {
  const config = await readUserConfig();
  const defaultId = config.defaults?.html;
  const names = await listThemeEntryNames();
  const items: ThemeListEntry[] = [];

  for (const id of names) {
    const { check } = await evaluateThemeDirectory(path.join(themesRootDir(), id), id);
    items.push({
      default: id === defaultId,
      description: check.description ?? null,
      ...(check.failures.length > 0 ? { error: check.failures.join("; ") } : {}),
      hasBrandAssets: check.hasBrandAssets,
      hasThemeJson: check.hasThemeJson,
      id: check.id,
      mode: check.mode ?? null,
      preset: check.preset,
      sha256: check.sha256,
      valid: check.valid,
    });
  }

  return items;
}

export async function checkUserThemes(id?: string): Promise<ThemeCheckReport> {
  if (id !== undefined) {
    const { check } = await evaluateThemeDirectory(path.join(themesRootDir(), id), id);
    return {
      pass: check.valid,
      themes: [check],
    };
  }

  const names = await listThemeEntryNames();
  const evaluated = await Promise.all(
    names.map((name) => evaluateThemeDirectory(path.join(themesRootDir(), name), name)),
  );
  const themes = evaluated.map((entry) => entry.check);
  return {
    pass: themes.every((entry) => entry.valid),
    themes,
  };
}

export async function useUserTheme(id: string): Promise<ValidatedTheme> {
  const validated = await validateThemeDirectory(path.join(themesRootDir(), assertValidThemeId(id)), id);
  const current = await readUserConfig();
  await writeUserConfig({
    ...current,
    defaults: {
      ...current.defaults,
      html: validated.id,
    },
  });
  return validated;
}

export async function clearDefaultHtmlTheme(): Promise<void> {
  const current = await readUserConfig();
  if (!current.defaults || current.defaults.html === undefined) return;
  const nextDefaults = { ...current.defaults };
  delete nextDefaults.html;
  const nextConfig: UserConfig = Object.keys(nextDefaults).length > 0 ? { ...current, defaults: nextDefaults } : {};
  await writeUserConfig(nextConfig);
}

export async function loadTrustedUserTheme(id: string): Promise<ValidatedTheme> {
  assertValidThemeId(id);
  return await validateThemeDirectory(path.join(themesRootDir(), id), id);
}

export async function getDefaultHtmlThemeId(): Promise<string | undefined> {
  const config = await readUserConfig();
  return config.defaults?.html;
}

export function projectThemeDirectory(projectRoot: string): string {
  return path.join(path.resolve(projectRoot), ".blueprint", "theme");
}

export async function applyProjectThemeSnapshot(projectRoot: string, theme: ValidatedTheme): Promise<void> {
  const resolvedRoot = path.resolve(projectRoot);
  const blueprintDir = path.join(resolvedRoot, ".blueprint");
  await assertNoSymlinkPath(resolvedRoot, ".blueprint", resolvedRoot).catch((error) => {
    if (errorCode(error) !== "ENOENT") throw error;
  });
  await mkdir(blueprintDir, { recursive: true });
  const targetDir = projectThemeDirectory(resolvedRoot);
  await assertNoSymlinkPath(resolvedRoot, path.join(".blueprint", "theme"), resolvedRoot).catch((error) => {
    if (errorCode(error) !== "ENOENT") throw error;
  });

  const stagingDir = path.join(blueprintDir, `.theme-tmp-${process.pid}-${randomUUID()}`);
  try {
    await mkdir(stagingDir, { recursive: true });
    for (const file of theme.files) {
      const source = path.join(theme.directory, ...file.relativePath.split("/"));
      const destination = path.join(stagingDir, ...file.relativePath.split("/"));
      await mkdir(path.dirname(destination), { recursive: true });
      await copyFile(source, destination);
    }
    await rm(targetDir, { force: true, recursive: true });
    await rename(stagingDir, targetDir);
  } finally {
    await rm(stagingDir, { force: true, recursive: true });
  }
}

export async function removeProjectThemeSnapshot(projectRoot: string): Promise<void> {
  const resolvedRoot = path.resolve(projectRoot);
  const blueprintDir = path.join(resolvedRoot, ".blueprint");
  const targetDir = projectThemeDirectory(resolvedRoot);
  await assertNoSymlinkPath(resolvedRoot, ".blueprint", resolvedRoot).catch((error) => {
    if (errorCode(error) !== "ENOENT") throw error;
  });
  await assertNoSymlinkPath(resolvedRoot, path.join(".blueprint", "theme"), resolvedRoot).catch((error) => {
    if (errorCode(error) !== "ENOENT") throw error;
  });
  await rm(targetDir, { force: true, recursive: true });
  try {
    await rmdir(blueprintDir);
  } catch (error) {
    const code = errorCode(error);
    if (code !== "ENOENT" && code !== "ENOTEMPTY") throw error;
  }
}

export async function checkProjectThemeSnapshot(projectRoot: string, themeId: string): Promise<ValidatedTheme> {
  const resolvedRoot = path.resolve(projectRoot);
  await assertNoSymlinkPath(resolvedRoot, ".blueprint", resolvedRoot);
  return await validateThemeDirectory(projectThemeDirectory(resolvedRoot), themeId);
}

export async function planHtmlCreateTheme(options: {
  existingTheme?: { id: string; sha256: string } | null;
  hasExistingProject: boolean;
  noTheme?: boolean;
  themeId?: string;
}): Promise<HtmlThemePlan> {
  if (options.noTheme) {
    return {
      existingHtml: options.hasExistingProject,
      removeSnapshot: options.hasExistingProject,
      ...(options.hasExistingProject ? { themeRecord: null } : {}),
    };
  }
  if (options.themeId !== undefined) {
    const validatedTheme = await loadTrustedUserTheme(options.themeId);
    return {
      announcedThemeId: validatedTheme.id,
      existingHtml: options.hasExistingProject,
      removeSnapshot: false,
      themeRecord: { id: validatedTheme.id, sha256: validatedTheme.sha256 },
      validatedTheme,
    };
  }
  if (options.hasExistingProject) {
    return {
      announcedThemeId: options.existingTheme?.id,
      existingHtml: true,
      preservedThemeId: options.existingTheme?.id,
      removeSnapshot: false,
    };
  }
  const defaultThemeId = await getDefaultHtmlThemeId();
  if (defaultThemeId === undefined) {
    return { existingHtml: false, removeSnapshot: false };
  }
  let validatedTheme: ValidatedTheme;
  try {
    validatedTheme = await loadTrustedUserTheme(defaultThemeId);
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    throw new Error(`${message}; run "blueprint theme use --clear" or pass --no-theme`);
  }
  return {
    announcedThemeId: validatedTheme.id,
    existingHtml: false,
    removeSnapshot: false,
    themeRecord: { id: validatedTheme.id, sha256: validatedTheme.sha256 },
    validatedTheme,
  };
}

export async function applyHtmlThemePlan(projectRoot: string, plan: HtmlThemePlan): Promise<void> {
  if (plan.validatedTheme) {
    await applyProjectThemeSnapshot(projectRoot, plan.validatedTheme);
    await checkProjectThemeSnapshot(projectRoot, plan.validatedTheme.id);
  } else if (plan.removeSnapshot) {
    await removeProjectThemeSnapshot(projectRoot);
  } else if (plan.preservedThemeId) {
    await checkProjectThemeSnapshot(projectRoot, plan.preservedThemeId);
  }
}

export function formatThemeList(themes: ThemeListEntry[], color = false): string {
  const paint = (code: number, value: string) => (color ? `\u001b[${code}m${value}\u001b[0m` : value);
  const label = (value: string) => paint(2, value.padEnd(10));
  if (themes.length === 0) {
    return `${paint(2, "No user themes found")}\n`;
  }

  return `${themes
    .map((theme) => {
      const icon = theme.valid ? paint(32, "●") : paint(31, "×");
      const status = theme.valid ? paint(32, "valid") : paint(31, "invalid");
      const defaultTag = theme.default ? `  ${paint(36, "[default]")}` : "";
      const lines = [
        `${icon} ${paint(1, theme.id)}  ${status}${defaultTag}`,
        `  ├─ ${label("preset")} ${theme.preset ?? "-"}`,
        `  ├─ ${label("theme.json")} ${theme.hasThemeJson ? "yes" : "no"}`,
        `  ├─ ${label("brand")} ${theme.hasBrandAssets ? "yes" : "no"}`,
      ];
      if (theme.sha256) {
        lines.push(`  ├─ ${label("sha256")} ${theme.sha256}`);
      }
      if (theme.error) {
        lines.push(`  └─ ${label("error")} ${theme.error}`);
      } else {
        lines[lines.length - 1] = lines[lines.length - 1].replace("├─", "└─");
      }
      return lines.join("\n");
    })
    .join("\n\n")}\n`;
}

export function formatThemeCheck(report: ThemeCheckReport): string {
  if (report.themes.length === 0) {
    return "No user themes found\n";
  }

  return `${report.themes
    .map((theme) => {
      const lines = [
        `${theme.valid ? "PASS" : "FAIL"} ${theme.id} (${theme.preset ?? "unknown"}, theme.json: ${
          theme.hasThemeJson ? "yes" : "no"
        }, brand: ${theme.hasBrandAssets ? "yes" : "no"})`,
      ];
      if (theme.contrast) {
        for (const pair of theme.contrast.pairs) {
          lines.push(
            `  ${pair.pass ? "PASS" : "FAIL"} ${pair.mode} ${pair.role}.${pair.token} (${pair.color}) on ${pair.surface} (${pair.surfaceColor}) contrast=${pair.contrast.toFixed(3)}:1 (min ${pair.required}:1)`,
          );
        }
      }
      for (const failure of theme.failures) {
        if (theme.contrast?.failures.includes(failure)) continue;
        lines.push(`  FAIL ${failure}`);
      }
      return lines.join("\n");
    })
    .join("\n")}\n`;
}
