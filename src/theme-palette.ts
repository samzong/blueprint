import { contrast, linearize, palettePolicy, parseHex } from "./palette.ts";

export type PaletteSlotMode = "light" | "dark";

export type ModePalette = {
  marks?: Record<string, string>;
  surfaces: Record<string, string>;
  text: Record<string, string>;
};

export type ThemeContrastPair = {
  color: string;
  contrast: number;
  mode: PaletteSlotMode;
  pass: boolean;
  required: number;
  role: "mark" | "text";
  surface: string;
  surfaceColor: string;
  token: string;
};

export type ThemeContrastReport = {
  failures: string[];
  pairs: ThemeContrastPair[];
  pass: boolean;
};

type StyleCssMode = "default" | "light" | "dark";
export type StyleCssVariables = Record<StyleCssMode, Map<string, string>>;

const tokenKeyPattern = /^[a-z0-9][a-z0-9_-]*$/i;
const paletteGroupKeys = new Set(["surfaces", "text", "marks"]);

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function normalizeHex(hex: string): string {
  parseHex(hex);
  if (hex.length === 4) {
    return `#${hex[1]}${hex[1]}${hex[2]}${hex[2]}${hex[3]}${hex[3]}`.toLowerCase();
  }
  return hex.toLowerCase();
}

function stripNotPseudo(selector: string): string {
  let result = "";
  let index = 0;
  while (index < selector.length) {
    if (selector.slice(index, index + 5).toLowerCase() === ":not(") {
      index += 5;
      let depth = 1;
      while (index < selector.length && depth > 0) {
        if (selector[index] === "(") depth += 1;
        else if (selector[index] === ")") depth -= 1;
        index += 1;
      }
      continue;
    }
    result += selector[index];
    index += 1;
  }
  return result;
}

function classifySelectorMode(selector: string, inheritedMedia: StyleCssMode): StyleCssMode {
  const cleaned = stripNotPseudo(selector).toLowerCase();
  const hasDark = /data-theme\s*=\s*["']?dark["']?|\.dark\b/.test(cleaned);
  const hasLight = /data-theme\s*=\s*["']?light["']?|\.light\b/.test(cleaned);
  if (hasDark && !hasLight) return "dark";
  if (hasLight && !hasDark) return "light";
  return inheritedMedia;
}

function parseMediaMode(prelude: string): StyleCssMode {
  const lower = prelude.toLowerCase();
  const dark = /prefers-color-scheme\s*:\s*dark/.test(lower);
  const light = /prefers-color-scheme\s*:\s*light/.test(lower);
  if (dark && !light) return "dark";
  if (light && !dark) return "light";
  return "default";
}

function recordCssDeclarations(
  declarations: string,
  mode: StyleCssMode,
  variables: StyleCssVariables,
  conflicts: string[],
): void {
  const target = variables[mode];
  for (const match of declarations.matchAll(/--([a-z0-9_-]+)\s*:\s*([^;}\n]+)/gi)) {
    const key = match[1];
    const rawValue = match[2].replace(/\s*!important\s*$/i, "").trim();
    if (!rawValue.startsWith("#")) continue;
    let normalized: string;
    try {
      normalized = normalizeHex(rawValue);
    } catch {
      continue;
    }
    const previous = target.get(key);
    if (previous !== undefined && previous !== normalized) {
      conflicts.push(`STYLE.md defines conflicting values for --${key} in ${mode} CSS (${previous} vs ${normalized})`);
    }
    target.set(key, normalized);
  }
}

export function extractStyleCssVariables(markdown: string): { conflicts: string[]; variables: StyleCssVariables } {
  const variables: StyleCssVariables = {
    dark: new Map(),
    default: new Map(),
    light: new Map(),
  };
  const conflicts: string[] = [];

  for (const blockMatch of markdown.matchAll(/```[ \t]*css\b[^\n]*\r?\n([\s\S]*?)```/gi)) {
    const css = blockMatch[1].replace(/\/\*[\s\S]*?\*\//g, "");
    const stack: Array<{ header: string; isAtRule: boolean; mediaMode: StyleCssMode; startBody: number }> = [];
    let bufferStart = 0;

    for (let index = 0; index < css.length; index += 1) {
      const char = css[index];
      if (char === "{") {
        const header = css.slice(bufferStart, index).trim();
        const parentMedia = stack.length > 0 ? stack[stack.length - 1].mediaMode : "default";
        const isAtRule = header.startsWith("@");
        const mediaMode = isAtRule && /^@media\b/i.test(header) ? parseMediaMode(header) : parentMedia;
        stack.push({ header, isAtRule, mediaMode, startBody: index + 1 });
        bufferStart = index + 1;
      } else if (char === "}") {
        const frame = stack.pop();
        if (frame && !frame.isAtRule) {
          const body = css.slice(frame.startBody, index);
          const mode = classifySelectorMode(frame.header, frame.mediaMode);
          recordCssDeclarations(body, mode, variables, conflicts);
        }
        bufferStart = index + 1;
      } else if (char === ";" && stack.length === 0) {
        const statement = css.slice(bufferStart, index).trim();
        if (statement.startsWith("--")) {
          recordCssDeclarations(statement, "default", variables, conflicts);
        }
        bufferStart = index + 1;
      }
    }
  }

  return { conflicts, variables };
}

function parsePaletteGroup(
  value: unknown,
  label: string,
  required: boolean,
  filename: string,
): Record<string, string> {
  if (value === undefined) {
    if (required) throw new Error(`${filename}: ${label} is required`);
    return {};
  }
  if (!isObject(value)) {
    throw new Error(`${filename}: ${label} must be an object`);
  }
  const entries = Object.entries(value);
  if (required && entries.length === 0) {
    throw new Error(`${filename}: ${label} must contain at least one color token`);
  }
  const parsed: Record<string, string> = {};
  for (const [key, rawColor] of entries) {
    if (!tokenKeyPattern.test(key)) {
      throw new Error(`${filename}: invalid token name "${key}" in ${label}`);
    }
    if (typeof rawColor !== "string") {
      throw new Error(`${filename}: ${label}.${key} must be a hex color string`);
    }
    parsed[key] = normalizeHex(rawColor.trim());
  }
  return parsed;
}

export function parseModePalette(value: unknown, mode: PaletteSlotMode, filename: string): ModePalette {
  if (!isObject(value)) {
    throw new Error(`${filename}: palettes.${mode} must be an object`);
  }
  for (const key of Object.keys(value)) {
    if (!paletteGroupKeys.has(key)) {
      throw new Error(`${filename}: unknown field "${key}" in palettes.${mode}`);
    }
  }
  const surfaces = parsePaletteGroup(value.surfaces, `palettes.${mode}.surfaces`, true, filename);
  const text = parsePaletteGroup(value.text, `palettes.${mode}.text`, true, filename);
  const marks =
    value.marks === undefined ? undefined : parsePaletteGroup(value.marks, `palettes.${mode}.marks`, false, filename);
  return {
    ...(marks ? { marks } : {}),
    surfaces,
    text,
  };
}

export function checkPaletteContrasts(
  palettes: { dark?: ModePalette; light?: ModePalette },
  styleVariables: StyleCssVariables,
  styleConflicts: string[],
  filename: string,
): ThemeContrastReport {
  const pairs: ThemeContrastPair[] = [];
  const failures: string[] = [...styleConflicts];

  for (const mode of ["light", "dark"] as const) {
    const palette = palettes[mode];
    if (!palette) continue;

    const surfaceEntries = Object.entries(palette.surfaces);
    const textEntries = Object.entries(palette.text);
    const markEntries = Object.entries(palette.marks ?? {});

    for (const [surfaceKey, surfaceHex] of surfaceEntries) {
      const surfaceRgb = linearize(parseHex(surfaceHex));
      for (const [textKey, textHex] of textEntries) {
        const ratio = contrast(linearize(parseHex(textHex)), surfaceRgb);
        const pass = ratio >= palettePolicy.textContrast;
        pairs.push({
          color: textHex,
          contrast: ratio,
          mode,
          pass,
          required: palettePolicy.textContrast,
          role: "text",
          surface: surfaceKey,
          surfaceColor: surfaceHex,
          token: textKey,
        });
        if (!pass) {
          failures.push(
            `${mode} text.${textKey} (${textHex}) on surfaces.${surfaceKey} (${surfaceHex}) contrast ${ratio.toFixed(3)} < ${palettePolicy.textContrast}:1`,
          );
        }
      }
      for (const [markKey, markHex] of markEntries) {
        const ratio = contrast(linearize(parseHex(markHex)), surfaceRgb);
        const pass = ratio >= palettePolicy.markContrast;
        pairs.push({
          color: markHex,
          contrast: ratio,
          mode,
          pass,
          required: palettePolicy.markContrast,
          role: "mark",
          surface: surfaceKey,
          surfaceColor: surfaceHex,
          token: markKey,
        });
        if (!pass) {
          failures.push(
            `${mode} marks.${markKey} (${markHex}) on surfaces.${surfaceKey} (${surfaceHex}) contrast ${ratio.toFixed(3)} < ${palettePolicy.markContrast}:1`,
          );
        }
      }
    }

    const modeTokens = new Map<string, string>([...surfaceEntries, ...textEntries, ...markEntries]);
    for (const [tokenKey, jsonHex] of modeTokens) {
      const cssHex = styleVariables[mode].get(tokenKey) ?? styleVariables.default.get(tokenKey);
      if (cssHex !== undefined && cssHex !== jsonHex) {
        failures.push(
          `${filename}: ${mode} token --${tokenKey} is ${jsonHex} in theme.json but ${cssHex} in STYLE.md`,
        );
      }
    }
  }

  return {
    failures,
    pairs,
    pass: failures.length === 0,
  };
}
