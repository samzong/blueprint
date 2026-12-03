import { randomUUID } from "node:crypto";
import { readdir, readFile, rename, rm, stat, writeFile } from "node:fs/promises";
import path from "node:path";

import { isUserThemedPreset, isValidThemeId } from "./themes.ts";

export const projectFilename = ".blueprint.json";

export type ProjectPreset =
  | "architecture"
  | "archive"
  | "briefing"
  | "dossier"
  | "html"
  | "pitch"
  | "progress"
  | "prototype-full"
  | "prototype-lite"
  | "slides";

export type ProjectDeployment = {
  account: string;
  credentials?: { username: string; password: string };
  protected?: boolean;
  provider: "cloudflare-workers";
  url: string;
  workerName: string;
};

export type ProjectTheme = {
  id: string;
  sha256: string;
};

export type ProjectManifest = {
  createdWith: string;
  deployment: ProjectDeployment | null;
  entry: string;
  name: string;
  preset: ProjectPreset;
  projectId: string;
  schemaVersion: 1;
  theme?: ProjectTheme | null;
};

export type ProjectSummary = {
  createdWith?: string;
  deployed: boolean;
  entry?: string;
  error?: string;
  name?: string;
  path: string;
  preset?: ProjectPreset;
  projectId?: string;
  protected?: boolean;
  theme?: string | null;
  updatedAt?: string | null;
  url: string | null;
};

const presets = new Set<ProjectPreset>([
  "architecture",
  "archive",
  "briefing",
  "dossier",
  "html",
  "pitch",
  "progress",
  "prototype-full",
  "prototype-lite",
  "slides",
]);
const ignoredDirectories = new Set([".git", ".cache", ".Trash", "Library", "node_modules"]);

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function nonEmpty(value: unknown): value is string {
  return typeof value === "string" && value.length > 0;
}

function parseDeployment(value: unknown, filename: string): ProjectDeployment | null {
  if (value === null) return null;
  if (
    !object(value) ||
    value.provider !== "cloudflare-workers" ||
    !nonEmpty(value.account) ||
    !nonEmpty(value.workerName) ||
    !nonEmpty(value.url)
  ) {
    throw new Error(`${filename}: invalid deployment`);
  }

  let url: URL;
  try {
    url = new URL(value.url);
  } catch {
    throw new Error(`${filename}: deployment URL must be HTTPS`);
  }
  if (url.protocol !== "https:") throw new Error(`${filename}: deployment URL must be HTTPS`);

  if ("protected" in value && typeof value.protected !== "boolean") {
    throw new Error(`${filename}: invalid deployment`);
  }
  const rawCredentials = "credentials" in value ? value.credentials : undefined;
  const credentials =
    object(rawCredentials) && nonEmpty(rawCredentials.username) && nonEmpty(rawCredentials.password)
      ? { username: rawCredentials.username, password: rawCredentials.password }
      : undefined;
  if (rawCredentials !== undefined && credentials === undefined) {
    throw new Error(`${filename}: invalid deployment`);
  }

  return {
    account: value.account,
    ...(credentials ? { credentials } : {}),
    ...(typeof value.protected === "boolean" ? { protected: value.protected } : {}),
    provider: value.provider,
    url: value.url,
    workerName: value.workerName,
  };
}

function parseTheme(
  value: unknown,
  preset: ProjectPreset,
  filename: string,
): ProjectTheme | null | undefined {
  if (value === undefined) return undefined;
  if (value === null) return null;
  if (!isUserThemedPreset(preset)) {
    throw new Error(
      `${filename}: theme metadata is only supported for html, prototype-lite, and prototype-full projects`,
    );
  }
  if (
    !object(value) ||
    !nonEmpty(value.id) ||
    !isValidThemeId(value.id) ||
    typeof value.sha256 !== "string" ||
    !/^[a-f0-9]{64}$/.test(value.sha256)
  ) {
    throw new Error(`${filename}: invalid theme metadata`);
  }
  return {
    id: value.id,
    sha256: value.sha256,
  };
}

function parseManifest(value: unknown, filename: string): ProjectManifest {
  if (
    !object(value) ||
    value.schemaVersion !== 1 ||
    !nonEmpty(value.projectId) ||
    !nonEmpty(value.name) ||
    !nonEmpty(value.entry) ||
    !nonEmpty(value.createdWith) ||
    typeof value.preset !== "string" ||
    !presets.has(value.preset as ProjectPreset) ||
    !("deployment" in value)
  ) {
    throw new Error(`${filename}: invalid blueprint project metadata`);
  }

  const preset = value.preset as ProjectPreset;
  const theme = "theme" in value ? parseTheme(value.theme, preset, filename) : undefined;

  return {
    createdWith: value.createdWith,
    deployment: parseDeployment(value.deployment, filename),
    entry: value.entry,
    name: value.name,
    preset,
    projectId: value.projectId,
    schemaVersion: 1,
    ...(theme !== undefined ? { theme } : {}),
  };
}

function errorCode(error: unknown): string | undefined {
  return object(error) && typeof error.code === "string" ? error.code : undefined;
}

async function writeManifest(projectRoot: string, manifest: ProjectManifest): Promise<void> {
  const filename = path.join(projectRoot, projectFilename);
  const content = `${JSON.stringify(manifest, null, 2)}\n`;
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

export async function readProject(projectRoot: string): Promise<ProjectManifest> {
  const filename = path.join(path.resolve(projectRoot), projectFilename);
  let value: unknown;
  try {
    value = JSON.parse(await readFile(filename, "utf8"));
  } catch (error) {
    if (error instanceof SyntaxError) throw new Error(`${filename}: invalid JSON`);
    throw error;
  }
  return parseManifest(value, filename);
}

export async function readCompatibleProject(
  projectRoot: string,
  preset: ProjectPreset,
): Promise<ProjectManifest | undefined> {
  const root = path.resolve(projectRoot);
  let existing: ProjectManifest;
  try {
    existing = await readProject(root);
  } catch (error) {
    if (errorCode(error) === "ENOENT") return undefined;
    throw error;
  }
  if (existing.preset !== preset) {
    throw new Error(`${path.join(root, projectFilename)}: preset is ${existing.preset}, not ${preset}`);
  }
  return existing;
}

export async function recordProject(
  projectRoot: string,
  preset: ProjectPreset,
  entry: string,
  createdWith: string,
  options: { theme?: ProjectTheme | null } = {},
): Promise<ProjectManifest> {
  const root = path.resolve(projectRoot);
  const relativeEntry = path.relative(root, path.resolve(entry)).split(path.sep).join("/") || ".";
  const existing = await readCompatibleProject(root, preset);
  const nextTheme = options.theme === undefined ? existing?.theme : options.theme === null ? undefined : options.theme;

  let manifest: ProjectManifest;
  if (existing) {
    const rest = { ...existing };
    delete rest.theme;
    manifest = {
      ...rest,
      entry: relativeEntry,
      ...(nextTheme !== undefined ? { theme: nextTheme } : {}),
    };
  } else {
    manifest = {
      createdWith,
      deployment: null,
      entry: relativeEntry,
      name: path.basename(root),
      preset,
      projectId: randomUUID(),
      schemaVersion: 1,
      ...(nextTheme !== undefined ? { theme: nextTheme } : {}),
    };
  }
  await writeManifest(root, manifest);
  return manifest;
}

export async function findProjectOrNull(
  target: string,
): Promise<{ manifest: ProjectManifest; root: string } | null> {
  const resolved = path.resolve(target);
  let directory = (await stat(resolved)).isDirectory() ? resolved : path.dirname(resolved);

  for (;;) {
    try {
      return { manifest: await readProject(directory), root: directory };
    } catch (error) {
      if (errorCode(error) !== "ENOENT") throw error;
    }
    const parent = path.dirname(directory);
    if (parent === directory) break;
    directory = parent;
  }

  return null;
}

export async function findProject(target: string): Promise<{ manifest: ProjectManifest; root: string }> {
  const project = await findProjectOrNull(target);
  if (!project) throw new Error(`${projectFilename} not found for ${path.resolve(target)}`);
  return project;
}

export async function recordDeployment(projectRoot: string, deployment: ProjectDeployment): Promise<void> {
  const manifest = await readProject(projectRoot);
  const persisted: ProjectDeployment = {
    account: deployment.account,
    ...(typeof deployment.protected === "boolean" ? { protected: deployment.protected } : {}),
    provider: deployment.provider,
    url: deployment.url,
    workerName: deployment.workerName,
  };
  await writeManifest(projectRoot, { ...manifest, deployment: persisted });
}

async function directoryEntries(directory: string) {
  try {
    return await readdir(directory, { withFileTypes: true });
  } catch (error) {
    if (["EACCES", "ENOENT", "EPERM"].includes(errorCode(error) ?? "")) return [];
    throw error;
  }
}

async function projectUpdatedAt(directory: string, entry: string): Promise<string | null> {
  for (const candidate of [path.resolve(directory, entry), path.join(directory, projectFilename)]) {
    try {
      const info = await stat(candidate);
      return info.mtime.toISOString();
    } catch (error) {
      if (["EACCES", "ENOENT", "EPERM"].includes(errorCode(error) ?? "")) continue;
      throw error;
    }
  }
  return null;
}

export async function listProjects(
  root: string,
  options: { deployed?: boolean } = {},
): Promise<ProjectSummary[]> {
  const resolvedRoot = path.resolve(root);
  if (!(await stat(resolvedRoot)).isDirectory()) throw new Error(`list root must be a directory: ${resolvedRoot}`);

  const directories = [resolvedRoot];
  const projects: ProjectSummary[] = [];

  while (directories.length > 0) {
    const batch = directories.splice(0, 32);
    const listings = await Promise.all(batch.map(async (directory) => [directory, await directoryEntries(directory)] as const));

    for (const [directory, entries] of listings) {
      for (const entry of entries) {
        if (entry.isFile() && entry.name === projectFilename) {
          try {
            const manifest = await readProject(directory);
            const updatedAt = await projectUpdatedAt(directory, manifest.entry);
            projects.push({
              createdWith: manifest.createdWith,
              deployed: manifest.deployment !== null,
              entry: manifest.entry,
              name: manifest.name,
              path: directory,
              preset: manifest.preset,
              projectId: manifest.projectId,
              protected: Boolean(manifest.deployment?.protected),
              theme: manifest.theme?.id ?? null,
              updatedAt,
              url: manifest.deployment?.url ?? null,
            });
          } catch (error) {
            projects.push({
              deployed: false,
              error: error instanceof Error ? error.message : String(error),
              path: directory,
              url: null,
            });
          }
        }

        if (!entry.isDirectory() || ignoredDirectories.has(entry.name)) continue;
        directories.push(path.join(directory, entry.name));
      }
    }
  }

  const filtered = options.deployed ? projects.filter((project) => project.deployed) : projects;
  return filtered.sort((left, right) => left.path.localeCompare(right.path));
}

function formatUpdatedAt(iso: string): string {
  return `${iso.slice(0, 16).replace("T", " ")}Z`;
}

export function formatProjectList(
  projects: ProjectSummary[],
  color = false,
  options: { deployed?: boolean } = {},
): string {
  const paint = (code: number, value: string) => (color ? `\u001b[${code}m${value}\u001b[0m` : value);
  const label = (value: string) => paint(2, value.padEnd(8));
  if (projects.length === 0) {
    const empty = options.deployed ? "No deployed blueprint projects found" : "No blueprint projects found";
    return `${paint(2, empty)}\n`;
  }

  return `${projects
    .map((project) => {
      if (project.error) {
        return `${paint(31, "×")} ${paint(1, "invalid")}  ${paint(31, "invalid")}\n  ├─ ${label("local")} ${project.path}\n  └─ ${label("error")} ${project.error}`;
      }
      const status = project.deployed ? (project.protected ? "deployed (protected)" : "deployed") : "local";
      const statusColor = project.deployed ? 32 : 33;
      const lines = [
        `${paint(statusColor, project.deployed ? "●" : "○")} ${paint(1, project.name ?? "unnamed")}  ${paint(statusColor, status)}`,
        `  ├─ ${label("preset")} ${project.preset}`,
      ];
      if (project.theme) {
        lines.push(`  ├─ ${label("theme")} ${project.theme}`);
      }
      lines.push(`  ├─ ${label("version")} ${project.createdWith}`);
      if (project.updatedAt) {
        lines.push(`  ├─ ${label("updated")} ${formatUpdatedAt(project.updatedAt)}`);
      }
      lines.push(`  ├─ ${label("local")} ${project.path}`);
      lines.push(`  └─ ${label("remote")} ${project.url ?? "-"}`);
      return lines.join("\n");
    })
    .join("\n\n")}\n`;
}
