import { createHash } from "node:crypto";
import { readdir, readFile, realpath, stat } from "node:fs/promises";
import path from "node:path";

import { parseFragment } from "parse5";

import type { ProjectPreset } from "../project.ts";
import { insideDirectory, isElement, localReference, type HtmlNode } from "./shared.ts";

const compiledPresets = new Set(["pitch", "briefing", "slides", "archive", "progress"]);
const portableBase = "https://blueprint.invalid/";

type SourceFile = { filename: string; content: Buffer };

export async function archiveMarkdownFiles(directory: string, projectDirectory: string): Promise<string[]> {
  const projectRoot = await realpath(projectDirectory);
  const visited = new Set<string>();
  const files: string[] = [];
  const validateTarget = (filename: string, target: string): void => {
    if (!insideDirectory(projectRoot, target)) {
      throw new Error(`${filename}: symbolic link points outside the project directory`);
    }
    if (path.relative(projectRoot, target).split(path.sep).some(part => part.startsWith(".") || part === "node_modules")) {
      throw new Error(`${filename}: symbolic link points to a hidden or excluded path`);
    }
  };
  const walk = async (current: string, prefix: string): Promise<void> => {
    const canonical = await realpath(current);
    validateTarget(current, canonical);
    if (visited.has(canonical)) return;
    visited.add(canonical);
    const entries = (await readdir(current, { withFileTypes: true })).sort((a, b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0);
    for (const entry of entries) {
      if (entry.name.startsWith(".") || entry.name === "node_modules") continue;
      const relativePath = prefix ? `${prefix}/${entry.name}` : entry.name;
      const absolutePath = path.join(current, entry.name);
      let entryStat: Pick<typeof entry, "isDirectory" | "isFile"> = entry;
      if (entry.isSymbolicLink()) {
        const target = await realpath(absolutePath);
        validateTarget(absolutePath, target);
        entryStat = await stat(target);
      }
      if (entryStat.isDirectory()) await walk(absolutePath, relativePath);
      else if (entryStat.isFile() && entry.name.endsWith(".md")) files.push(relativePath);
    }
  };
  await walk(directory, "");
  return files.sort();
}

async function presetSourceFiles(preset: ProjectPreset, projectRoot: string): Promise<SourceFile[] | undefined> {
  if (!compiledPresets.has(preset)) return undefined;
  try {
    await stat(path.resolve(projectRoot, "src", `${preset}.json`));
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") return undefined;
    throw error;
  }
  const root = await realpath(projectRoot);
  const sourceDirectory = path.join(root, "src");
  const configFile = path.join(sourceDirectory, `${preset}.json`);
  const sourceRoot = await realpath(sourceDirectory);
  const files = new Map<string, Buffer>();
  const add = async (filename: string, boundary = sourceRoot): Promise<void> => {
    const canonical = await realpath(filename);
    if (!insideDirectory(boundary, canonical)) throw new Error(`${filename}: source must stay inside the project directory`);
    files.set(path.resolve(filename), await readFile(canonical));
  };
  await add(configFile);
  const config = JSON.parse(files.get(configFile)!.toString("utf8"));
  try {
    await add(path.join(sourceDirectory, "style.css"));
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
  }
  const addImage = async (value: string): Promise<void> => {
    if (!localReference(value)) return;
    const decoded = preset === "pitch"
      ? decodeURIComponent(value.trim().split(/[?#]/, 1)[0] ?? "")
      : decodeURIComponent(new URL(value, portableBase).pathname).replace(/^\/+/, "");
    const boundaries = preset === "pitch" ? [sourceRoot, root] : [sourceRoot];
    for (const boundary of boundaries) {
      const candidate = path.resolve(boundary, decoded);
      if (!insideDirectory(boundary, candidate)) throw new Error(`${value}: source must stay inside the project directory`);
      try {
        await add(candidate, boundary);
        return;
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      }
    }
    throw new Error(`${value}: missing local image in ${projectRoot}`);
  };
  const htmlSources: string[] = [];
  if (preset === "pitch") {
    htmlSources.push("sections.html");
    if (config.brandLogo) await add(path.resolve(sourceRoot, config.brandLogo));
  } else if (preset === "briefing") htmlSources.push("slides.html");
  else if (preset === "slides") {
    htmlSources.push(...(config.locales ?? [{ source: "slides.html" }]).map((locale: { source: string }) => locale.source));
    for (const logo of config.brand?.logos ?? []) await addImage(logo.src);
  } else if (preset === "archive") {
    const docs = path.join(sourceDirectory, "docs");
    for (const filename of await archiveMarkdownFiles(docs, root)) await add(path.join(docs, filename), root);
  }
  for (const source of htmlSources) {
    const filename = path.resolve(sourceRoot, decodeURIComponent(new URL(source, portableBase).pathname).replace(/^\/+/, ""));
    await add(filename);
    const pending: HtmlNode[] = [...parseFragment(files.get(filename)!.toString("utf8")).childNodes];
    for (const node of pending) {
      if (!isElement(node)) continue;
      pending.push(...node.childNodes);
      if ("content" in node) pending.push(...node.content.childNodes);
      for (const attribute of node.attrs) {
        if ((attribute.name === "src" && node.tagName === "img") ||
            (attribute.name === "poster" && node.tagName === "video") ||
            (["href", "xlink:href"].includes(attribute.name) && node.tagName === "image") ||
            (preset === "slides" && attribute.name === "data-background-image")) {
          await addImage(attribute.value);
        }
      }
    }
  }
  return [...files].sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0).map(([filename, content]) => ({ filename, content }));
}

export async function computePresetSourceHash(preset: ProjectPreset, projectRoot: string): Promise<string | undefined> {
  const files = await presetSourceFiles(preset, projectRoot);
  if (!files) return undefined;
  const root = await realpath(projectRoot);
  const hash = createHash("sha256");
  for (const { filename, content } of files) {
    hash.update(path.relative(root, filename).split(path.sep).join("/"));
    hash.update(`\0${content.byteLength}\0`);
    hash.update(content);
    hash.update("\0");
  }
  return hash.digest("hex");
}

export async function sourceNewerThanEntry(preset: ProjectPreset, projectRoot: string, entry: string): Promise<boolean> {
  const files = await presetSourceFiles(preset, projectRoot);
  if (!files) return false;
  const entryTime = (await stat(entry)).mtimeMs;
  return (await Promise.all(files.map(async ({ filename }) => (await stat(filename)).mtimeMs))).some(time => time > entryTime);
}
