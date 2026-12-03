import { createHash } from "node:crypto";
import { lstat, readdir, readFile, realpath } from "node:fs/promises";
import path from "node:path";

import { parseObject } from "./presets/shared.ts";
import {
  checkPaletteContrasts,
  extractStyleCssVariables,
  type ModePalette,
  type PaletteSlotMode,
  parseModePalette,
  type ThemeContrastPair,
  type ThemeContrastReport,
} from "./theme-palette.ts";

export type { ModePalette, PaletteSlotMode, ThemeContrastPair, ThemeContrastReport };

export type ThemeMode = "light" | "dark" | "both";
export type UserThemedPreset = "html" | "prototype-lite" | "prototype-full";

export function isUserThemedPreset(value: string): value is UserThemedPreset {
  return value === "html" || value === "prototype-lite" || value === "prototype-full";
}

export type ThemeMetadata = {
  brand?: {
    logo?: string;
    name?: string;
    tagline?: string;
  };
  description?: string;
  mode?: ThemeMode;
  palettes?: {
    dark?: ModePalette;
    light?: ModePalette;
  };
  preset: UserThemedPreset;
};

export type ValidatedTheme = {
  brandAssets: string[];
  contrast?: ThemeContrastReport;
  directory: string;
  files: Array<{ content: Buffer; relativePath: string }>;
  hasBrandAssets: boolean;
  hasThemeJson: boolean;
  id: string;
  metadata: ThemeMetadata;
  sha256: string;
};

export type ThemeCheckEntry = {
  contrast?: ThemeContrastReport;
  description?: string;
  failures: string[];
  hasBrandAssets: boolean;
  hasThemeJson: boolean;
  id: string;
  mode?: ThemeMode;
  preset: UserThemedPreset | null;
  sha256: string | null;
  valid: boolean;
};

export type EvaluatedTheme = {
  check: ThemeCheckEntry;
  validated?: ValidatedTheme;
};

const maxStyleBytes = 256 * 1024;
const maxThemeJsonBytes = 256 * 1024;
const themeIdPattern = /^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$/;
const reservedThemeIds = new Set(["dify-x", "paper-mint", "briefing", "win98-web", "html-workbench", "default", "none"]);
const allowedLogoExtensions = new Set([".svg", ".png", ".jpg", ".jpeg", ".webp"]);
const topLevelMetadataKeys = new Set(["preset", "mode", "description", "palettes", "brand"]);
const brandKeys = new Set(["name", "tagline", "logo"]);
const utf8Decoder = new TextDecoder("utf-8", { fatal: true });

export function errorCode(error: unknown): string | undefined {
  return typeof error === "object" && error !== null && "code" in error && typeof error.code === "string"
    ? error.code
    : undefined;
}

export function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function nonEmptyString(value: unknown, label: string, filename: string): string {
  if (typeof value !== "string" || value.trim() === "") {
    throw new Error(`${filename}: ${label} must be a non-empty string`);
  }
  return value.trim();
}

export function decodeUtf8(buffer: Buffer, filename: string): string {
  try {
    return utf8Decoder.decode(buffer);
  } catch {
    throw new Error(`${filename}: must be valid UTF-8`);
  }
}

export function isValidThemeId(id: string): boolean {
  return themeIdPattern.test(id) && !reservedThemeIds.has(id);
}

export function assertValidThemeId(id: string): string {
  if (!themeIdPattern.test(id)) {
    throw new Error(`${id}: invalid theme id; use 1 to 64 lowercase letters, digits, or hyphens`);
  }
  if (reservedThemeIds.has(id)) {
    throw new Error(`${id}: theme id is reserved`);
  }
  return id;
}

function isWithinDirectory(rootReal: string, candidateReal: string): boolean {
  const relative = path.relative(rootReal, candidateReal);
  return relative !== "" && relative !== ".." && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative);
}

async function verifyThemeDirectoryTree(themeDir: string): Promise<{ rootReal: string }> {
  let rootStat;
  try {
    rootStat = await lstat(themeDir);
  } catch (error) {
    if (errorCode(error) === "ENOENT") {
      throw new Error(`${themeDir}: theme directory not found`);
    }
    throw error;
  }

  if (rootStat.isSymbolicLink()) {
    throw new Error(`${themeDir}: theme directory must not be a symbolic link`);
  }
  if (!rootStat.isDirectory()) {
    throw new Error(`${themeDir}: expected a directory`);
  }

  const rootReal = await realpath(themeDir);
  const pending = [themeDir];
  while (pending.length > 0) {
    const current = pending.shift()!;
    const entries = await readdir(current);
    entries.sort((left, right) => (left < right ? -1 : left > right ? 1 : 0));

    for (const entry of entries) {
      const entryPath = path.join(current, entry);
      const entryStat = await lstat(entryPath);
      if (entryStat.isSymbolicLink()) {
        throw new Error(`${entryPath}: symbolic links are not allowed inside a theme directory`);
      }
      if (!entryStat.isDirectory() && !entryStat.isFile()) {
        throw new Error(`${entryPath}: unsupported file type inside a theme directory`);
      }
      const entryReal = await realpath(entryPath);
      if (!isWithinDirectory(rootReal, entryReal)) {
        throw new Error(`${entryPath}: file must stay inside ${themeDir}`);
      }
      if (entryStat.isDirectory()) {
        pending.push(entryPath);
      }
    }
  }

  return { rootReal };
}

function normalizeLogoRelativePath(rawLogo: string, filename: string): string {
  const trimmed = rawLogo.trim();
  if (!trimmed) throw new Error(`${filename}: brand.logo must be a non-empty relative path`);
  if (path.isAbsolute(trimmed) || trimmed.startsWith("/") || trimmed.includes("\\")) {
    throw new Error(`${filename}: brand.logo must be a relative path inside the theme directory`);
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(trimmed)) {
    throw new Error(`${filename}: brand.logo must be a local file path inside the theme directory`);
  }
  const normalized = path.posix.normalize(trimmed);
  if (normalized === "." || normalized === ".." || normalized.startsWith("../") || normalized.startsWith("/")) {
    throw new Error(`${filename}: brand.logo must stay inside the theme directory`);
  }
  const segments = normalized.split("/");
  if (segments.some((segment) => segment === "" || segment === "." || segment === ".." || segment.startsWith("."))) {
    throw new Error(`${filename}: brand.logo must be a visible file path inside the theme directory`);
  }
  const extension = path.posix.extname(normalized).toLowerCase();
  if (!allowedLogoExtensions.has(extension)) {
    throw new Error(
      `${filename}: brand.logo must use .svg, .png, .jpg, .jpeg, or .webp (${extension || "none"})`,
    );
  }
  return normalized;
}

function parseThemeMetadata(raw: string, filename: string): ThemeMetadata {
  let parsed: Record<string, unknown>;
  try {
    parsed = parseObject(raw, filename);
  } catch (error) {
    if (error instanceof SyntaxError) throw new Error(`${filename}: invalid JSON`);
    throw error;
  }

  for (const key of Object.keys(parsed)) {
    if (!topLevelMetadataKeys.has(key)) {
      throw new Error(`${filename}: unknown field "${key}"`);
    }
  }

  let preset: UserThemedPreset = "html";
  if (parsed.preset !== undefined) {
    if (typeof parsed.preset !== "string") {
      throw new Error(`${filename}: preset must be html, prototype-lite, or prototype-full`);
    }
    if (!isUserThemedPreset(parsed.preset)) {
      throw new Error(
        `${filename}: user themes support only html, prototype-lite, and prototype-full presets, not "${parsed.preset}"`,
      );
    }
    preset = parsed.preset;
  }

  let mode: ThemeMode | undefined;
  if (parsed.mode !== undefined) {
    if (parsed.mode !== "light" && parsed.mode !== "dark" && parsed.mode !== "both") {
      throw new Error(`${filename}: mode must be light, dark, or both`);
    }
    mode = parsed.mode;
  }

  const description =
    parsed.description === undefined ? undefined : nonEmptyString(parsed.description, "description", filename);

  let palettes: ThemeMetadata["palettes"];
  if (parsed.palettes !== undefined) {
    if (!isObject(parsed.palettes)) {
      throw new Error(`${filename}: palettes must be an object`);
    }
    for (const key of Object.keys(parsed.palettes)) {
      if (key !== "light" && key !== "dark") {
        throw new Error(`${filename}: unknown palette mode "${key}"; use light or dark`);
      }
    }
    if (parsed.palettes.light === undefined && parsed.palettes.dark === undefined) {
      throw new Error(`${filename}: palettes requires light or dark`);
    }
    palettes = {
      ...(parsed.palettes.light !== undefined ? { light: parseModePalette(parsed.palettes.light, "light", filename) } : {}),
      ...(parsed.palettes.dark !== undefined ? { dark: parseModePalette(parsed.palettes.dark, "dark", filename) } : {}),
    };
  }

  if (mode && palettes) {
    for (const required of mode === "both" ? ["light", "dark"] as const : [mode]) {
      if (!palettes[required]) throw new Error(`${filename}: mode "${mode}" requires palettes.${required}`);
    }
  }

  let brand: ThemeMetadata["brand"];
  if (parsed.brand !== undefined) {
    if (!isObject(parsed.brand)) {
      throw new Error(`${filename}: brand must be an object`);
    }
    for (const key of Object.keys(parsed.brand)) {
      if (!brandKeys.has(key)) {
        throw new Error(`${filename}: unknown field "${key}" in brand`);
      }
    }
    brand = {
      ...(parsed.brand.name !== undefined ? { name: nonEmptyString(parsed.brand.name, "brand.name", filename) } : {}),
      ...(parsed.brand.tagline !== undefined
        ? { tagline: nonEmptyString(parsed.brand.tagline, "brand.tagline", filename) }
        : {}),
      ...(parsed.brand.logo !== undefined
        ? { logo: normalizeLogoRelativePath(nonEmptyString(parsed.brand.logo, "brand.logo", filename), filename) }
        : {}),
    };
  }

  return {
    ...(brand ? { brand } : {}),
    ...(description ? { description } : {}),
    ...(mode ? { mode } : {}),
    ...(palettes ? { palettes } : {}),
    preset,
  };
}

function computeThemeSha256(files: Array<{ content: Buffer; relativePath: string }>): string {
  const hash = createHash("sha256");
  const sorted = [...files].sort((left, right) =>
    left.relativePath < right.relativePath ? -1 : left.relativePath > right.relativePath ? 1 : 0,
  );
  for (const file of sorted) {
    hash.update(file.relativePath);
    hash.update("\0");
    hash.update(String(file.content.byteLength));
    hash.update("\0");
    hash.update(file.content);
    hash.update("\0");
  }
  return hash.digest("hex");
}

async function readControlledFile(
  filePath: string,
  maxBytes: number | null,
  missingMessage: string | null,
  label: string,
): Promise<Buffer | null> {
  let fileStat;
  try {
    fileStat = await lstat(filePath);
  } catch (error) {
    if (errorCode(error) === "ENOENT") {
      if (missingMessage === null) return null;
      throw new Error(missingMessage);
    }
    throw error;
  }
  if (fileStat.isSymbolicLink()) {
    throw new Error(`${filePath}: ${label} must not be a symbolic link`);
  }
  if (!fileStat.isFile()) {
    throw new Error(`${filePath}: ${label} must be a regular file`);
  }
  if (maxBytes !== null && fileStat.size > maxBytes) {
    throw new Error(`${filePath}: ${label} exceeds the ${maxBytes} byte limit`);
  }
  const buffer = await readFile(filePath);
  if (maxBytes !== null && buffer.byteLength > maxBytes) {
    throw new Error(`${filePath}: ${label} exceeds the ${maxBytes} byte limit`);
  }
  return buffer;
}

export async function evaluateThemeDirectory(themeDir: string, id: string): Promise<EvaluatedTheme> {
  let hasThemeJson = false;
  let parsedMetadata = false;
  let hasBrandAssets = false;
  let metadata: ThemeMetadata = { preset: "html" };
  let contrastReport: ThemeContrastReport | undefined;

  try {
    assertValidThemeId(id);
    const { rootReal } = await verifyThemeDirectoryTree(themeDir);

    const stylePath = path.join(themeDir, "STYLE.md");
    const styleBuffer = (await readControlledFile(
      stylePath,
      maxStyleBytes,
      `${themeDir}: missing required STYLE.md`,
      "STYLE.md",
    ))!;
    const styleText = decodeUtf8(styleBuffer, stylePath);
    if (styleText.trim().length === 0) {
      throw new Error(`${stylePath}: STYLE.md must not be empty`);
    }

    const controlledFiles: Array<{ content: Buffer; relativePath: string }> = [
      { content: styleBuffer, relativePath: "STYLE.md" },
    ];
    const failures: string[] = [];

    const themeJsonPath = path.join(themeDir, "theme.json");
    const jsonBuffer = await readControlledFile(themeJsonPath, maxThemeJsonBytes, null, "theme.json");
    if (jsonBuffer !== null) {
      const jsonText = decodeUtf8(jsonBuffer, themeJsonPath);
      hasThemeJson = true;
      metadata = parseThemeMetadata(jsonText, themeJsonPath);
      parsedMetadata = true;
      hasBrandAssets = Boolean(metadata.brand?.logo);
      controlledFiles.push({ content: jsonBuffer, relativePath: "theme.json" });
    }

    if (metadata.palettes && (metadata.palettes.light || metadata.palettes.dark)) {
      const { conflicts, variables } = extractStyleCssVariables(styleText);
      contrastReport = checkPaletteContrasts(metadata.palettes, variables, conflicts, themeJsonPath);
      if (!contrastReport.pass) {
        failures.push(...contrastReport.failures);
      }
    }

    const brandAssets: string[] = [];
    if (metadata.brand?.logo) {
      const logoRelative = metadata.brand.logo;
      const logoPath = path.join(themeDir, ...logoRelative.split("/"));
      const logoBuffer = (await readControlledFile(
        logoPath,
        null,
        `${themeJsonPath}: brand.logo not found at ${logoRelative}`,
        "brand.logo",
      ))!;
      if (logoBuffer.byteLength === 0) {
        throw new Error(`${logoPath}: brand.logo must not be empty`);
      }
      const logoReal = await realpath(logoPath);
      if (!isWithinDirectory(rootReal, logoReal)) {
        throw new Error(`${logoPath}: brand.logo must stay inside ${themeDir}`);
      }
      controlledFiles.push({ content: logoBuffer, relativePath: logoRelative });
      brandAssets.push(logoRelative);
    }

    if (failures.length > 0) {
      return {
        check: {
          ...(contrastReport ? { contrast: contrastReport } : {}),
          ...(metadata.description ? { description: metadata.description } : {}),
          failures,
          hasBrandAssets,
          hasThemeJson,
          id,
          ...(metadata.mode ? { mode: metadata.mode } : {}),
          preset: metadata.preset,
          sha256: null,
          valid: false,
        },
      };
    }

    const sha256 = computeThemeSha256(controlledFiles);
    return {
      check: {
        ...(contrastReport ? { contrast: contrastReport } : {}),
        ...(metadata.description ? { description: metadata.description } : {}),
        failures: [],
        hasBrandAssets,
        hasThemeJson,
        id,
        ...(metadata.mode ? { mode: metadata.mode } : {}),
        preset: metadata.preset,
        sha256,
        valid: true,
      },
      validated: {
        brandAssets,
        ...(contrastReport ? { contrast: contrastReport } : {}),
        directory: themeDir,
        files: controlledFiles,
        hasBrandAssets,
        hasThemeJson,
        id,
        metadata,
        sha256,
      },
    };
  } catch (error) {
    return {
      check: {
        ...(contrastReport ? { contrast: contrastReport } : {}),
        ...(metadata.description ? { description: metadata.description } : {}),
        failures: [error instanceof Error ? error.message : String(error)],
        hasBrandAssets,
        hasThemeJson,
        id,
        ...(metadata.mode ? { mode: metadata.mode } : {}),
        preset: parsedMetadata ? metadata.preset : null,
        sha256: null,
        valid: false,
      },
    };
  }
}

export async function validateThemeDirectory(themeDir: string, id: string): Promise<ValidatedTheme> {
  const result = await evaluateThemeDirectory(themeDir, id);
  if (!result.validated) {
    throw new Error(result.check.failures.join("; "));
  }
  return result.validated;
}
