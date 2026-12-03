import { readFile } from "node:fs/promises";
import path from "node:path";

import { computePresetSourceHash, sourceNewerThanEntry } from "./source-hash.ts";

import { parse, type DefaultTreeAdapterMap } from "parse5";

import type { ProjectPreset } from "../project.ts";
import { checkArchitectureOutput } from "./architecture.ts";
import { checkArchiveOutput } from "./archive.ts";
import { checkBriefingOutput } from "./briefing.ts";
import { checkPitchOutput } from "./pitch.ts";
import { parseProgress } from "./progress-schema.ts";
import { checkScaffoldOutput } from "./scaffold.ts";
import { checkSlidesOutput } from "./slides.ts";
import { urlAttributes } from "./shared.ts";

const cssFileUrl = /(?:url\(|@import\s*)\s*['"]?\s*file:/i;
const templateMarker = /\{\{[^}]+\}\}/;
const portableBase = "https://blueprint.invalid/";

function isFileUrl(value: string): boolean {
  const trimmed = value.trim();
  if (/^file:/i.test(trimmed)) return true;
  return URL.canParse(trimmed, portableBase) && new URL(trimmed, portableBase).protocol === "file:";
}

function isRelativeLocalAsset(value: string): boolean {
  const trimmed = value.trim();
  if (
    !trimmed ||
    trimmed.startsWith("#") ||
    trimmed.startsWith("?") ||
    trimmed === "/" ||
    trimmed.startsWith("//") ||
    /^[a-z][a-z0-9+.-]*:/i.test(trimmed)
  ) {
    return false;
  }
  try {
    const parsed = new URL(trimmed, portableBase);
    return parsed.origin === "https://blueprint.invalid" && parsed.pathname !== "/";
  } catch {
    return false;
  }
}

function parseSrcsetUrls(srcset: string): string[] {
  const urls: string[] = [];
  let index = 0;
  const length = srcset.length;
  while (index < length) {
    while (index < length && /[\s,]/.test(srcset[index])) index += 1;
    if (index >= length) break;
    const start = index;
    if (srcset.slice(index, index + 5).toLowerCase() === "data:") {
      while (index < length && !/\s/.test(srcset[index])) index += 1;
      let candidate = srcset.slice(start, index);
      if (candidate.endsWith(",") && index < length) {
        candidate = candidate.slice(0, -1);
        index -= 1;
      }
      urls.push(candidate);
      while (index < length && srcset[index] !== ",") index += 1;
      if (index < length && srcset[index] === ",") index += 1;
      continue;
    }
    while (index < length && !/[\s,]/.test(srcset[index])) index += 1;
    const candidate = srcset.slice(start, index);
    if (candidate) urls.push(candidate);
    if (index < length && srcset[index] === ",") {
      index += 1;
      continue;
    }
    while (index < length && srcset[index] !== ",") index += 1;
    if (index < length && srcset[index] === ",") index += 1;
  }
  return urls;
}

function stripCssComments(css: string): string {
  return css.replace(/"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|\/\*[\s\S]*?\*\//g, (token) =>
    token.startsWith("/*") ? " " : token,
  );
}

function decodeCssString(value: string): string {
  return value.replace(
    /\\([0-9a-fA-F]{1,6})\s?|\\([^\r\n\f])/g,
    (_, hex: string | undefined, char: string | undefined) => {
      if (hex) {
        const code = Number.parseInt(hex, 16);
        if (code === 0 || code > 0x10ffff || (code >= 0xd800 && code <= 0xdfff)) return "\ufffd";
        return String.fromCodePoint(code);
      }
      return char ?? "";
    },
  );
}

function extractImageSetUrls(cleanCss: string): string[] {
  const urls: string[] = [];
  const pattern = /(?:-webkit-)?image-set\s*\(/gi;
  for (const match of cleanCss.matchAll(pattern)) {
    let index = (match.index ?? 0) + match[0].length;
    let depth = 1;
    let quote = "";
    let stringStart = -1;
    let topLevelQuote = false;
    while (index < cleanCss.length && depth > 0) {
      const ch = cleanCss[index];
      if (quote) {
        if (ch === "\\") {
          index += 2;
          continue;
        }
        if (ch === quote) {
          if (topLevelQuote) {
            const value = decodeCssString(cleanCss.slice(stringStart, index)).trim();
            if (value) urls.push(value);
          }
          quote = "";
          topLevelQuote = false;
        }
        index += 1;
        continue;
      }
      if (ch === '"' || ch === "'") {
        quote = ch;
        stringStart = index + 1;
        topLevelQuote = depth === 1;
      } else if (ch === "(") {
        depth += 1;
      } else if (ch === ")") {
        depth -= 1;
      }
      index += 1;
    }
  }
  return urls;
}

function extractCssUrls(css: string): { hasRawFileUrl: boolean; urls: string[] } {
  const cleanCss = stripCssComments(css);
  const hasRawFileUrl = cssFileUrl.test(cleanCss);
  const urls: string[] = [];
  for (const match of cleanCss.matchAll(/url\(\s*(?:(["'])((?:\\[\s\S]|(?!\1)[^\\])*)\1|([^)"']+))\s*\)/gi)) {
    const raw = match[2] ?? match[3] ?? "";
    const value = decodeCssString(raw).trim();
    if (value) urls.push(value);
  }
  for (const match of cleanCss.matchAll(/@import\s*(["'])((?:\\[\s\S]|(?!\1)[^\\])*)\1/gi)) {
    const value = decodeCssString(match[2] ?? "").trim();
    if (value) urls.push(value);
  }
  urls.push(...extractImageSetUrls(cleanCss));
  return { hasRawFileUrl, urls };
}

export function inspectExternalHtml(html: string): { hasFileUrl: boolean; localAssets: string[] } {
  let hasFileUrl = false;
  const localAssets = new Set<string>();
  const recordUrl = (value: string) => {
    if (isFileUrl(value)) hasFileUrl = true;
    else if (isRelativeLocalAsset(value)) localAssets.add(value.trim());
  };
  const recordCss = (css: string) => {
    const extracted = extractCssUrls(css);
    if (extracted.hasRawFileUrl) hasFileUrl = true;
    for (const value of extracted.urls) recordUrl(value);
  };

  const nodes: Array<{ node: DefaultTreeAdapterMap["node"]; rawTextTag: string }> = parse(html).childNodes.map(
    (node) => ({ node, rawTextTag: "" }),
  );
  for (const current of nodes) {
    const { node } = current;
    if ("tagName" in node) {
      for (const attribute of node.attrs) {
        if (urlAttributes.includes(attribute.name)) {
          recordUrl(attribute.value);
        } else if (attribute.name === "srcset" || attribute.name === "imagesrcset") {
          for (const candidate of parseSrcsetUrls(attribute.value)) recordUrl(candidate);
        } else if (attribute.name === "style") {
          recordCss(attribute.value);
        }
      }
      const rawTextTag =
        node.tagName === "script" || node.tagName === "style" ? node.tagName : current.rawTextTag;
      nodes.push(...node.childNodes.map((child) => ({ node: child, rawTextTag })));
      if ("content" in node) {
        nodes.push(...node.content.childNodes.map((child) => ({ node: child, rawTextTag })));
      }
    } else if ("value" in node && current.rawTextTag === "style") {
      recordCss(node.value);
    }
  }

  return { hasFileUrl, localAssets: [...localAssets] };
}

export function checkExternalHtml(
  entry: string,
  html: string,
  options: { allowLocalAssets: boolean },
): string[] {
  const { hasFileUrl, localAssets } = inspectExternalHtml(html);
  if (hasFileUrl) throw new Error(`${entry}: contains file:// URLs`);
  for (const raw of localAssets) {
    let pathname = raw.split(/[?#]/, 1)[0]!;
    try { pathname = decodeURIComponent(pathname); } catch {}
    if (pathname.replaceAll("\\", "/").split("/").some(segment => segment === ".blueprint" || segment === ".git")) {
      throw new Error(`${entry}: hidden path "${raw}" is excluded from deployment; inline the asset or copy it into a visible folder such as assets/`);
    }
  }
  if (!options.allowLocalAssets && localAssets.length > 0) {
    throw new Error(
      `${entry}: local relative assets (${localAssets.join(", ")}) cannot upload with a single HTML file. Move the HTML file (renamed to index.html) and its relative assets into a dedicated folder, then run blueprint deploy <folder>.`,
    );
  }
  return localAssets;
}

export function checkDocumentBasics(entry: string, html: string): void {
  let fileUrl = false;
  let unresolvedMarker = false;
  const nodes: Array<{ node: DefaultTreeAdapterMap["node"]; rawTextTag: string }> = parse(html, { sourceCodeLocationInfo: true }).childNodes.map(
    (node) => ({ node, rawTextTag: "" }),
  );
  for (const current of nodes) {
    const { node } = current;
    if ("tagName" in node) {
      for (const attribute of node.attrs) {
        if (
          urlAttributes.includes(attribute.name) &&
          URL.canParse(attribute.value, "https://blueprint.invalid") &&
          new URL(attribute.value, "https://blueprint.invalid").protocol === "file:"
        ) {
          fileUrl = true;
        }
        if (attribute.name === "style") {
          const cssUrls = extractCssUrls(attribute.value);
          if (cssUrls.hasRawFileUrl || cssUrls.urls.some(isFileUrl)) fileUrl = true;
        }
        const location = node.sourceCodeLocation?.attrs?.[attribute.prefix ? `${attribute.prefix}:${attribute.name}` : attribute.name];
        if (templateMarker.test(location ? html.slice(location.startOffset, location.endOffset) : attribute.value)) unresolvedMarker = true;
      }
      const rawTextTag =
        node.tagName === "script" || node.tagName === "style" ? node.tagName : current.rawTextTag;
      nodes.push(...node.childNodes.map((child) => ({ node: child, rawTextTag })));
      if ("content" in node) {
        nodes.push(...node.content.childNodes.map((child) => ({ node: child, rawTextTag })));
      }
    } else if ("value" in node) {
      if (current.rawTextTag === "style") {
        const cssUrls = extractCssUrls(node.value);
        if (cssUrls.hasRawFileUrl || cssUrls.urls.some(isFileUrl)) fileUrl = true;
      }
      const location = node.sourceCodeLocation;
      if (current.rawTextTag !== "script" && templateMarker.test(location ? html.slice(location.startOffset, location.endOffset) : node.value)) unresolvedMarker = true;
    }
  }

  const errors = [
    !/<html(?:\s|>)/i.test(html) && "missing <html>",
    !/<head(?:\s|>)/i.test(html) && "missing <head>",
    !/<body(?:\s|>)/i.test(html) && "missing <body>",
    unresolvedMarker && "contains unresolved template markers",
    fileUrl && "contains file:// URLs",
  ].filter(Boolean);

  if (errors.length > 0) throw new Error(`${entry}: ${errors.join(", ")}`);
}

export async function checkPresetOutput(
  preset: ProjectPreset,
  entry: string,
  html: string,
  projectRoot: string,
): Promise<void> {
  switch (preset) {
    case "architecture": {
      const sourceFile = path.join(projectRoot, "src", "diagram.svg");
      checkArchitectureOutput(html, entry, { filename: sourceFile, raw: await readFile(sourceFile, "utf8") });
      break;
    }
    case "pitch":
      checkPitchOutput(html, entry);
      break;
    case "briefing":
      checkBriefingOutput(html, entry);
      break;
    case "archive":
      checkArchiveOutput(html, entry);
      break;
    case "slides":
      checkSlidesOutput(html, entry);
      break;
    case "progress": {
      const root = parse(html).childNodes.find((node) => node.nodeName === "html");
      if (!root || !("attrs" in root) || !root.attrs.some((attr) => attr.name === "data-blueprint-preset" && attr.value === "progress")) {
        throw new Error(`${entry}: missing data-blueprint-preset="progress"`);
      }
      const sourceFile = path.join(projectRoot, "src", "progress.json");
      parseProgress(await readFile(sourceFile, "utf8"), sourceFile);
      break;
    }
    case "prototype-lite":
    case "prototype-full":
    case "dossier":
      await checkScaffoldOutput(html, entry, preset, projectRoot);
      break;
  }
  const sourceHash = await computePresetSourceHash(preset, projectRoot);
  if (sourceHash === undefined) return;
  const root = parse(html).childNodes.find(node => node.nodeName === "html");
  const compiledHash = root && "attrs" in root
    ? root.attrs.find(attr => attr.name === "data-blueprint-source-sha256")?.value
    : undefined;
  if (compiledHash !== undefined ? compiledHash !== sourceHash : await sourceNewerThanEntry(preset, projectRoot, entry)) {
    throw new Error(`${entry}: compiled output is out of date with src/; run blueprint create ${preset} ${projectRoot}`);
  }
}
