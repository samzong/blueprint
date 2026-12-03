import { createRequire } from "node:module";
import { mkdir, readFile, realpath, writeFile } from "node:fs/promises";
import path from "node:path";

import { computePresetSourceHash } from "./source-hash.ts";

import { parse, parseFragment, serialize } from "parse5";

import {
  assertPortableCss,
  hasClass,
  type HtmlElement as Element,
  type HtmlNode as Node,
  inlineImage,
  insideDirectory,
  isElement,
  isWhitespace,
  language,
  localReference,
  optionalFile,
  parseObject,
  requiredString,
  urlAttributes,
  validateFragment,
  validatePresentationCapacity,
} from "./shared.ts";
import { renderSlidesDocument, type SlidesBrand, type SlidesLocale } from "./slides-document.ts";

const nodeRequire = createRequire(import.meta.url);
const externalBase = "https://blueprint.invalid/";
const revealUrlAttributes = new Set(["data-background-image", "data-background-video", "data-background-iframe"]);
const unsupportedRevealAttributes = new Set(["data-src", "data-preview-image", "data-preview-video", "data-preview-link", "data-notes"]);
const themes = {
  "paper-mint": new URL("./slides-paper-mint.css", import.meta.url),
  "dify-x": new URL("./slides-dify-x.css", import.meta.url),
} as const;
const slidesCapacityProfile = {
  budget: 240,
  consequence: "be clipped",
  ignoredClasses: new Set(["notes"]),
  repeatedClasses: new Set([
    "architecture-node",
    "card",
    "evidence-verdict",
    "flow-step",
    "ledger-row",
    "panel",
    "timeline-item",
  ]),
  repeatedClassWeights: new Map([["metric", 16]]),
  unit: "slide",
} as const;

type SlidesTheme = keyof typeof themes;
type SlidesConfig = {
  brand?: SlidesBrand;
  lang: string;
  locales: SlidesLocale[];
  theme: SlidesTheme;
  title: string;
};

function descendants(element: Element): Element[] {
  const result: Element[] = [];
  const pending: Node[] = [...element.childNodes];
  for (const node of pending) {
    if (!isElement(node)) continue;
    result.push(node);
    pending.push(...node.childNodes);
    if ("content" in node) pending.push(...node.content.childNodes);
  }
  return result;
}

function validateSectionChildren(nodes: Node[], filename: string): Element[] {
  const sections: Element[] = [];
  for (const node of nodes) {
    if (isWhitespace(node) || (!isElement(node) && !("value" in node))) continue;
    if (!isElement(node) || node.tagName !== "section") {
      throw new Error(`${filename}: slides must contain only top-level <section> elements`);
    }
    sections.push(node);
  }
  if (sections.length === 0) throw new Error(`${filename}: expected at least one <section>`);

  for (const section of sections) {
    const directSections = section.childNodes.filter(
      (child): child is Element => isElement(child) && child.tagName === "section",
    );
    const nestedSections = descendants(section).filter((child) => child.tagName === "section");
    if (nestedSections.length === 0) continue;
    if (directSections.length !== nestedSections.length) {
      throw new Error(`${filename}: nested slides must be direct children of a top-level <section>`);
    }
    for (const child of section.childNodes) {
      if (isWhitespace(child) || (!isElement(child) && !("value" in child))) continue;
      if (!isElement(child) || child.tagName !== "section") {
        throw new Error(`${filename}: a vertical slide stack cannot contain content beside nested <section> elements`);
      }
    }
  }
  return sections;
}

function nonEmptyString(value: unknown, field: string, filename: string): string {
  if (typeof value !== "string" || value.trim() === "") {
    throw new Error(`${filename}: ${field} must be a non-empty string`);
  }
  return value.trim();
}

function canonicalLanguage(value: unknown, field: string, filename: string): string {
  const tag = nonEmptyString(value, field, filename);
  try {
    return Intl.getCanonicalLocales(tag)[0]!;
  } catch {
    throw new Error(`${filename}: ${field} must be a valid language tag`);
  }
}

function parseBrand(value: unknown, filename: string): SlidesBrand | undefined {
  if (value === undefined) return undefined;
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new Error(`${filename}: brand must be an object`);
  }
  const brand = value as Record<string, unknown>;
  const label = brand.label === undefined ? undefined : nonEmptyString(brand.label, "brand.label", filename);
  const rawLogos = brand.logos ?? [];
  if (!Array.isArray(rawLogos)) throw new Error(`${filename}: brand.logos must be an array`);
  const logos = rawLogos.map((value, index) => {
    if (typeof value !== "object" || value === null || Array.isArray(value)) {
      throw new Error(`${filename}: brand.logos[${index}] must be an object`);
    }
    const logo = value as Record<string, unknown>;
    return {
      alt: nonEmptyString(logo.alt, `brand.logos[${index}].alt`, filename),
      src: nonEmptyString(logo.src, `brand.logos[${index}].src`, filename),
    };
  });
  if (!label && logos.length === 0) {
    throw new Error(`${filename}: brand requires label or logos`);
  }
  return { label, logos };
}

function parseLocales(value: unknown, lang: string, title: string, filename: string): SlidesLocale[] {
  if (value === undefined) {
    return [{ label: lang, lang, source: "slides.html", title }];
  }
  if (!Array.isArray(value) || value.length === 0) {
    throw new Error(`${filename}: locales must be a non-empty array`);
  }
  const locales = value.map((value, index): SlidesLocale => {
    if (typeof value !== "object" || value === null || Array.isArray(value)) {
      throw new Error(`${filename}: locales[${index}] must be an object`);
    }
    const locale = value as Record<string, unknown>;
    return {
      label: nonEmptyString(locale.label, `locales[${index}].label`, filename),
      lang: canonicalLanguage(locale.lang, `locales[${index}].lang`, filename),
      source: nonEmptyString(locale.source, `locales[${index}].source`, filename),
      title: locale.title === undefined ? title : nonEmptyString(locale.title, `locales[${index}].title`, filename),
    };
  });
  if (new Set(locales.map((locale) => locale.lang)).size !== locales.length) {
    throw new Error(`${filename}: locales must use unique language tags`);
  }
  if (!locales.some((locale) => locale.lang === lang)) {
    throw new Error(`${filename}: locales must include the default lang ${JSON.stringify(lang)}`);
  }
  return locales;
}

function parseConfig(raw: string, filename: string): SlidesConfig {
  const config = parseObject(raw, filename);
  const availableThemes = Object.keys(themes).join(", ");
  if (typeof config.theme !== "string" || config.theme.trim() === "") {
    throw new Error(`${filename}: theme must be a non-empty string; available themes: ${availableThemes}`);
  }
  const theme = config.theme;
  if (!Object.hasOwn(themes, theme)) {
    throw new Error(`${filename}: unknown theme ${JSON.stringify(theme)}; available themes: ${availableThemes}`);
  }
  const lang = Intl.getCanonicalLocales(language(config, filename))[0]!;
  const title = requiredString(config, "title", filename);
  return {
    brand: parseBrand(config.brand, filename),
    lang,
    locales: parseLocales(config.locales, lang, title, filename),
    theme: theme as SlidesTheme,
    title,
  };
}

function assertRevealUrl(value: string, attribute: string, filename: string): void {
  if (!URL.canParse(value, externalBase)) {
    throw new Error(`${filename}: unsafe URL in ${attribute}`);
  }
  const protocol = new URL(value, externalBase).protocol;
  const dataImage =
    attribute === "data-background-image" &&
    protocol === "data:" &&
    /^data:image\/(?:avif|gif|jpeg|png|svg\+xml|webp);base64,[a-z0-9+/]*={0,2}$/i.test(value.trim());
  if ((attribute === "data-background-image" || attribute === "data-background-video") && value.includes(",") && !dataImage) {
    throw new Error(`${filename}: ${attribute} must contain one URL`);
  }
  if (!["http:", "https:"].includes(protocol) && !dataImage) {
    throw new Error(`${filename}: unsafe URL in ${attribute}`);
  }
  if (attribute === "data-background-image" && !dataImage) {
    try { decodeURI(value); } catch { throw new Error(`${filename}: unsafe URL in ${attribute}`); }
  }
}

function imageAttribute(element: Element, name: string): boolean {
  return (
    name === "data-background-image" ||
    (name === "src" && element.tagName === "img") ||
    (name === "poster" && element.tagName === "video") ||
    (name === "href" && element.tagName === "image")
  );
}

async function compileSlidesFragment(
  content: string,
  sourceDirectory: string,
  filename: string,
): Promise<{ html: string; topology: number[] }> {
  validateFragment(content, filename);
  const fragment = parseFragment(content);
  const sections = validateSectionChildren(fragment.childNodes, filename);
  const sourceRoot = await realpath(sourceDirectory);
  const pending: Node[] = [...fragment.childNodes];
  const replacements: Promise<void>[] = [];

  for (const node of pending) {
    if (!isElement(node)) continue;
    pending.push(...node.childNodes);
    if ("content" in node) pending.push(...node.content.childNodes);
    for (const attribute of node.attrs) {
      if (unsupportedRevealAttributes.has(attribute.name)) throw new Error(`${filename}: ${attribute.name} is not supported`);
      if (attribute.name === "srcset") {
        throw new Error(`${filename}: srcset is not supported in portable slides`);
      }
      if (attribute.name === "style" || attribute.name === "data-background-gradient") {
        assertPortableCss(attribute.value, filename);
      }
      if (attribute.name === "data-background") {
        throw new Error(`${filename}: data-background is not supported; use an explicit background attribute`);
      }
      if (revealUrlAttributes.has(attribute.name)) assertRevealUrl(attribute.value, attribute.name, filename);
      if (!urlAttributes.includes(attribute.name) && !revealUrlAttributes.has(attribute.name)) continue;
      if (!localReference(attribute.value)) continue;
      if (!imageAttribute(node, attribute.name)) {
        throw new Error(`${filename}: local URL in ${attribute.name} is not portable`);
      }
      replacements.push(
        inlineImage(sourceRoot, attribute.value, filename).then((value) => {
          attribute.value = value;
        }),
      );
    }
  }

  await Promise.all(replacements);
  return { html: serialize(fragment), topology: sectionTopology(sections) };
}

function validatePortableOutput(root: Node, filename: string): void {
  const pending: Node[] = [root];
  for (const node of pending) {
    if (!isElement(node)) {
      if ("childNodes" in node) pending.push(...node.childNodes);
      continue;
    }
    pending.push(...node.childNodes);
    if ("content" in node) pending.push(...node.content.childNodes);
    if (node.tagName === "style") assertPortableCss(node.childNodes.map((child) => ("value" in child ? child.value : "")).join(""), filename);
    for (const attribute of node.attrs) {
      if (unsupportedRevealAttributes.has(attribute.name)) throw new Error(`${filename}: ${attribute.name} is not supported`);
      if (revealUrlAttributes.has(attribute.name)) assertRevealUrl(attribute.value, attribute.name, filename);
      if (attribute.name === "style" || attribute.name === "data-background-gradient") {
        assertPortableCss(attribute.value, filename);
      }
      if (attribute.name === "data-background") {
        throw new Error(`${filename}: data-background is not supported; use an explicit background attribute`);
      }
      if ((!urlAttributes.includes(attribute.name) && !revealUrlAttributes.has(attribute.name)) || !localReference(attribute.value)) {
        continue;
      }
      throw new Error(`${filename}: generated slides contain a local URL in ${attribute.name}`);
    }
  }
}

export function checkSlidesOutput(html: string, filename: string): void {
  const document = parse(html);
  const elements: Element[] = [];
  const pending: Node[] = [...document.childNodes];
  for (const node of pending) {
    if (!isElement(node)) continue;
    elements.push(node);
    pending.push(...node.childNodes);
    if ("content" in node) pending.push(...node.content.childNodes);
  }

  const root = elements.find((element) => element.tagName === "html");
  if (!root?.attrs.some((attribute) => attribute.name === "data-blueprint-preset" && attribute.value === "slides")) {
    throw new Error(`${filename}: missing data-blueprint-preset="slides"`);
  }
  if (!root.attrs.some((attribute) => attribute.name === "data-blueprint-theme" && Object.hasOwn(themes, attribute.value))) {
    throw new Error(`${filename}: missing a supported data-blueprint-theme`);
  }
  const reveal = elements.find((element) => hasClass(element, "reveal"));
  const slides = reveal?.childNodes.find((node): node is Element => isElement(node) && hasClass(node, "slides"));
  if (!slides) throw new Error(`${filename}: missing .reveal > .slides`);
  const primarySections = validateSectionChildren(slides.childNodes, filename);
  validatePresentationCapacity(leafSlides(primarySections), filename, slidesCapacityProfile);
  const topology = JSON.stringify(sectionTopology(primarySections));
  for (const template of elements.filter(
    (element) => element.tagName === "template" && element.attrs.some((attribute) => attribute.name === "data-slides-lang"),
  )) {
    const lang = template.attrs.find((attribute) => attribute.name === "data-slides-lang")?.value;
    const content = "content" in template ? template.content : undefined;
    if (
      !lang ||
      typeof content !== "object" ||
      content === null ||
      !("childNodes" in content) ||
      !Array.isArray(content.childNodes)
    ) {
      throw new Error(`${filename}: invalid locale template`);
    }
    const localeFilename = `${filename}: locale ${lang}`;
    const localeSections = validateSectionChildren(content.childNodes as Node[], localeFilename);
    validatePresentationCapacity(leafSlides(localeSections), localeFilename, slidesCapacityProfile);
    const localeTopology = JSON.stringify(sectionTopology(localeSections));
    if (localeTopology !== topology) {
      throw new Error(`${filename}: locale ${JSON.stringify(lang)} must match the default slide topology`);
    }
  }
  if (!/\bReveal\.initialize\s*\(/.test(html) || !/\bRevealNotes\b/.test(html)) {
    throw new Error(`${filename}: missing Reveal.js runtime`);
  }
  validatePortableOutput(document, filename);
}

function sectionTopology(sections: Element[]): number[] {
  return sections.map(
    (section) => section.childNodes.filter((node) => isElement(node) && node.tagName === "section").length,
  );
}

function leafSlides(sections: Element[]): Element[] {
  return sections.flatMap((section) => {
    const nested = section.childNodes.filter(
      (node): node is Element => isElement(node) && node.tagName === "section",
    );
    return nested.length > 0 ? nested : [section];
  });
}



async function resolveLocaleSource(
  sourceRoot: string,
  sourceDirectory: string,
  source: string,
  filename: string,
): Promise<string> {
  if (path.isAbsolute(source) || !localReference(source)) {
    throw new Error(`${filename}: locale source must be a relative HTML file inside src`);
  }
  const url = new URL(source, externalBase);
  if (url.search || url.hash || path.extname(url.pathname).toLowerCase() !== ".html") {
    throw new Error(`${filename}: locale source must be a relative HTML file inside src`);
  }
  let decoded: string;
  try {
    decoded = decodeURIComponent(url.pathname).replace(/^\/+/, "");
  } catch {
    throw new Error(`${filename}: locale source must be a relative HTML file inside src`);
  }
  const candidate = path.resolve(sourceRoot, decoded);
  if (!insideDirectory(sourceRoot, candidate)) {
    throw new Error(`${filename}: locale source must stay inside the project src directory`);
  }
  let sourceFile: string;
  try {
    sourceFile = await realpath(candidate);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") {
      throw new Error(`${filename}: missing slide source ${source} in ${sourceDirectory}`);
    }
    throw error;
  }
  if (!insideDirectory(sourceRoot, sourceFile)) {
    throw new Error(`${filename}: locale source must stay inside the project src directory`);
  }
  return sourceFile;
}

function assertMatchingTopologies(locales: Array<SlidesLocale & { topology: number[] }>, filename: string): void {
  const expected = JSON.stringify(locales[0]!.topology);
  for (const locale of locales.slice(1)) {
    if (JSON.stringify(locale.topology) !== expected) {
      throw new Error(`${filename}: locale ${JSON.stringify(locale.lang)} must match the default slide topology`);
    }
  }
}

async function inlineBrand(
  brand: SlidesBrand | undefined,
  sourceDirectory: string,
  filename: string,
): Promise<SlidesBrand | undefined> {
  if (!brand) return undefined;
  return {
    label: brand.label,
    logos: await Promise.all(
      brand.logos.map(async (logo) => {
        if (!localReference(logo.src)) {
          throw new Error(`${filename}: brand logo must be a local image inside src`);
        }
        return { alt: logo.alt, src: await inlineImage(sourceDirectory, logo.src, filename) };
      }),
    ),
  };
}

export async function createSlides(project: string, output?: string): Promise<string> {
  const projectDirectory = path.resolve(project);
  const sourceDirectory = path.join(projectDirectory, "src");
  const configFile = path.join(sourceDirectory, "slides.json");
  const customCssFile = path.join(sourceDirectory, "style.css");
  const [configRaw, customCss, resetCss, revealCss, revealRuntime, notesRuntime] = await Promise.all([
    readFile(configFile, "utf8"),
    optionalFile(customCssFile),
    readFile(nodeRequire.resolve("reveal.js/reset.css"), "utf8"),
    readFile(nodeRequire.resolve("reveal.js/reveal.css"), "utf8"),
    readFile(nodeRequire.resolve("reveal.js"), "utf8"),
    readFile(nodeRequire.resolve("reveal.js/plugin/notes"), "utf8"),
  ]);
  const config = parseConfig(configRaw, configFile);
  const sourceRoot = await realpath(sourceDirectory);
  const [locales, themeCss, brand] = await Promise.all([
    Promise.all(
      config.locales.map(async (locale) => {
        const sourceFile = await resolveLocaleSource(sourceRoot, sourceDirectory, locale.source, configFile);
        const source = await readFile(sourceFile, "utf8");
        return {
          ...locale,
          ...(await compileSlidesFragment(source, sourceDirectory, sourceFile)),
        };
      }),
    ),
    readFile(themes[config.theme], "utf8"),
    inlineBrand(config.brand, sourceRoot, configFile),
  ]);
  assertMatchingTopologies(locales, configFile);
  assertPortableCss(customCss, customCssFile);

  const sourceHash = await computePresetSourceHash("slides", projectDirectory);
  const outputFile = path.resolve(output ?? path.join(projectDirectory, "index.html"));
  const document = renderSlidesDocument({
    sourceHash: sourceHash!,
    brand,
    customCss,
    lang: config.lang,
    locales,
    notesRuntime,
    resetCss,
    revealCss,
    revealRuntime,
    theme: config.theme,
    themeCss,
  });

  checkSlidesOutput(document, outputFile);
  await mkdir(path.dirname(outputFile), { recursive: true });
  await writeFile(outputFile, document);
  return outputFile;
}
