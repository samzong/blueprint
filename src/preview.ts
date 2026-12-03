import { spawn } from "node:child_process";
import { rmSync } from "node:fs";
import { copyFile, mkdtemp, readdir, readFile, rm, stat } from "node:fs/promises";
import { connect, createServer } from "node:net";
import os from "node:os";
import path from "node:path";
import { assertSafeSiteDirectory } from "./deploy.ts";
import { serveStaticPreview } from "./preview-http.ts";
import { checkDocumentBasics, checkExternalHtml, checkPresetOutput } from "./presets/check.ts";
import { chooseOne, type Choice } from "./interactive.ts";
import { findProjectOrNull, listProjects, type ProjectPreset } from "./project.ts";
import { checkProjectThemeSnapshot, isUserThemedPreset } from "./themes.ts";

export async function resolveEntry(target: string): Promise<string> {
  const absoluteTarget = path.resolve(target);
  const targetStat = await stat(absoluteTarget);
  if (!targetStat.isDirectory()) return absoluteTarget;

  const project = await findProjectOrNull(absoluteTarget);
  return project?.root === absoluteTarget
    ? path.resolve(project.root, project.manifest.entry)
    : path.join(absoluteTarget, "index.html");
}

export async function checkEntry(target: string): Promise<string> {
  const targetProject = await findProjectOrNull(target);
  const entry = await resolveEntry(target);
  const html = await readFile(entry, "utf8");
  checkDocumentBasics(entry, html);

  const project = targetProject ?? (await findProjectOrNull(entry));
  if (project && path.resolve(project.root, project.manifest.entry) === entry) {
    await checkPresetOutput(project.manifest.preset, entry, html, project.root);
    if (isUserThemedPreset(project.manifest.preset)) {
      checkExternalHtml(entry, html, { allowLocalAssets: true });
      await checkProjectThemeSnapshot(project.root, project.manifest.theme ?? null);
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

function openBrowser(url: string): void {
  const command = process.platform === "darwin" ? "open" : process.platform === "win32" ? "cmd" : "xdg-open";
  const args = process.platform === "win32" ? ["/c", "start", "", url] : [url];
  const child = spawn(command, args, { stdio: "ignore" });
  const warn = () => process.stderr.write(`Could not open the browser. Open ${url} manually.\n`);
  child.once("error", warn);
  child.once("exit", (code, signal) => { if (code !== 0 || signal) warn(); });
  child.unref();
}

function announceWhenListening(port: number, ready: () => void): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let socket: ReturnType<typeof connect> | undefined;
  const probe = () => {
    if (stopped) return;
    socket = connect({ host: "127.0.0.1", port });
    socket.setTimeout(500, () => socket?.destroy());
    socket.once("connect", () => {
      stopped = true;
      socket?.destroy();
      ready();
    });
    socket.once("error", () => {});
    socket.once("close", () => { if (!stopped) timer = setTimeout(probe, 50); });
  };
  probe();
  return () => { stopped = true; clearTimeout(timer); socket?.destroy(); };
}

export async function preview(target: string, rootOption: string | undefined, port: number, options?: { open?: boolean }): Promise<number> {
  const resolvedTarget = path.resolve(target);
  const targetStat = await stat(resolvedTarget);
  const targetProject = await findProjectOrNull(resolvedTarget);
  const entry = await resolveEntry(resolvedTarget);
  const entryProject = targetStat.isDirectory() ? targetProject : (targetProject ?? (await findProjectOrNull(entry)));
  const isManagedEntry = Boolean(
    entryProject && path.resolve(entryProject.root, entryProject.manifest.entry) === entry,
  );
  const viteProject =
    isManagedEntry &&
    entryProject &&
    (entryProject.manifest.preset === "prototype-full" || entryProject.manifest.preset === "dossier")
      ? entryProject
      : null;
  if (viteProject && rootOption) throw new Error(`${viteProject.manifest.preset}: --root is not supported`);
  if (rootOption) await assertSafeSiteDirectory(path.resolve(rootOption));
  if (!viteProject && targetStat.isDirectory() && !isManagedEntry) {
    await assertSafeSiteDirectory(resolvedTarget);
  }

  let html: string;
  try {
    html = await readFile(entry, "utf8");
  } catch (error) {
    if (
      (error as NodeJS.ErrnoException).code === "ENOENT" &&
      targetStat.isDirectory() &&
      !isManagedEntry
    ) {
      const entries = await readdir(resolvedTarget, { withFileTypes: true });
      const htmlFiles = entries
        .filter((item) => item.isFile() && !item.name.startsWith(".") && /\.html?$/i.test(item.name))
        .map((item) => item.name)
        .sort();
      if (htmlFiles.length > 0) {
        const exampleFile = path.join(resolvedTarget, htmlFiles[0]);
        throw new Error(
          `${resolvedTarget}: directory preview requires index.html. Found HTML files: ${htmlFiles.join(", ")}. Run blueprint preview <file> --root ${JSON.stringify(resolvedTarget)} (for example, blueprint preview ${JSON.stringify(exampleFile)} --root ${JSON.stringify(resolvedTarget)}).`,
        );
      }
      throw new Error(`${resolvedTarget}: directory preview requires index.html.`);
    }
    throw error;
  }
  let localAssets: string[] = [];
  if (isManagedEntry && entryProject && entryProject.manifest.preset !== "html") {
    checkDocumentBasics(entry, html);
    await checkPresetOutput(entryProject.manifest.preset, entry, html, entryProject.root);
    if (isUserThemedPreset(entryProject.manifest.preset)) {
      localAssets = checkExternalHtml(entry, html, { allowLocalAssets: true });
    }
  } else {
    localAssets = checkExternalHtml(entry, html, { allowLocalAssets: true });
  }

  let isolatedRoot: string | undefined;
  let serveEntry = entry;
  let root: string;
  if (viteProject) {
    root = viteProject.root;
  } else if (rootOption) {
    root = path.resolve(rootOption);
    await assertSafeSiteDirectory(root);
  } else if (targetStat.isFile() && !isManagedEntry) {
    if (localAssets.length > 0) {
      let guidance: string;
      const entryName = path.basename(entry);
      try {
        await assertSafeSiteDirectory(path.dirname(entry));
        guidance =
          entryName === "index.html"
            ? `Preview the containing directory or pass --root ${JSON.stringify(path.dirname(entry))} to load local assets.`
            : `Pass --root ${JSON.stringify(path.dirname(entry))} to load local assets, or move the files into a dedicated folder and rename ${entryName} to index.html.`;
      } catch {
        guidance =
          entryName === "index.html"
            ? "Move index.html and its local assets into a dedicated folder, then preview that folder."
            : `Move ${entryName} and its local assets into a dedicated folder, rename it to index.html, and preview that folder.`;
      }
      process.stderr.write(
        `Single-file preview isolates ${entryName} in a temporary directory. Sibling local assets (${localAssets.join(", ")}) will not load. ${guidance}\n`,
      );
    }
    isolatedRoot = await mkdtemp(path.join(os.tmpdir(), "blueprint-preview-"));
    root = isolatedRoot;
  } else if (isManagedEntry && entryProject) {
    const relativeToProject = path.relative(entryProject.root, entry);
    const insideProject =
      relativeToProject !== ".." &&
      !relativeToProject.startsWith(`..${path.sep}`) &&
      !path.isAbsolute(relativeToProject);
    root = insideProject ? entryProject.root : path.dirname(entry);
  } else {
    root = path.dirname(entry);
    await assertSafeSiteDirectory(root);
  }

  const removeIsolatedSync = () => {
    if (isolatedRoot) rmSync(isolatedRoot, { force: true, recursive: true });
  };
  if (isolatedRoot) process.once("exit", removeIsolatedSync);

  try {
    if (isolatedRoot) {
      serveEntry = path.join(isolatedRoot, path.basename(entry));
      await copyFile(entry, serveEntry);
    }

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
    const url = viteProject ? `http://127.0.0.1:${port}/` : entryUrl(serveEntry, root, port);
    const onReady = () => { if (options?.open) openBrowser(url); };
    const child = viteProject
      ? spawn("pnpm", ["--reporter=silent", "--ignore-workspace", "dev", "--port", String(port), "--strictPort"], {
          cwd: root,
          stdio: "inherit",
        })
      : spawn("gofs", ["--host", "127.0.0.1", "--port", String(port), "-d", `/:${root}:ro:blueprint`], {
          stdio: "inherit",
        });

    return await new Promise<number>((resolve, reject) => {
      let cancelAnnouncement = () => {};
      let interrupted = false;
      const stop = (signal: NodeJS.Signals) => {
        interrupted = true;
        if (!child.killed) child.kill(signal);
      };
      const stopOnInterrupt = () => stop("SIGINT");
      const stopOnTerminate = () => stop("SIGTERM");
      const cleanup = () => {
        cancelAnnouncement();
        process.off("SIGINT", stopOnInterrupt);
        process.off("SIGTERM", stopOnTerminate);
      };

      process.once("SIGINT", stopOnInterrupt);
      process.once("SIGTERM", stopOnTerminate);
      child.once("spawn", () => {
        process.stdout.write(`Open ${url}\n`);
        if (options?.open) cancelAnnouncement = announceWhenListening(port, onReady);
      });
      child.once("error", (error) => {
        cleanup();
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") { reject(error); return; }
        if (viteProject) {
          reject(new Error(`pnpm is required for ${viteProject.manifest.preset} preview; run corepack enable or install pnpm`));
        } else if (interrupted) {
          resolve(0);
        } else {
          serveStaticPreview(root, port, url, onReady).then(resolve, reject);
        }
      });
      child.once("exit", (code, signal) => {
        cleanup();
        if (interrupted || signal === "SIGINT" || signal === "SIGTERM") return resolve(0);
        if (signal) return resolve(128);
        resolve(code ?? 1);
      });
    });
  } finally {
    if (isolatedRoot) {
      process.off("exit", removeIsolatedSync);
      await rm(isolatedRoot, { force: true, recursive: true });
    }
  }
}


type ManagedCommand = "check" | "credentials" | "deploy" | "export" | "preview";

async function targetForProject(root: string, preset: ProjectPreset, command: ManagedCommand): Promise<string> {
  if (command !== "deploy" || (preset !== "prototype-full" && preset !== "dossier")) return root;

  const target = path.join(root, "dist");
  try {
    if (!(await stat(path.join(target, "index.html"))).isFile()) throw new Error("not a file");
  } catch {
    throw new Error(`${preset}: build the Artifact first. Run pnpm --dir ${root} install && pnpm --dir ${root} build`);
  }
  return target;
}

export async function resolveArtifactTarget(
  command: ManagedCommand,
  target: string | undefined,
  preferredName: string | undefined,
  prompt: typeof chooseOne<string> = chooseOne,
): Promise<string> {
  if (!target || preferredName) return await selectManagedTarget(command, preferredName, prompt);

  try {
    await stat(target);
    return target;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT" || path.basename(target) !== target) throw error;
  }
  return await selectManagedTarget(command, target, prompt);
}

async function selectManagedTarget(
  command: ManagedCommand,
  preferredName?: string,
  prompt: typeof chooseOne<string> = chooseOne,
): Promise<string> {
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
  if (preferredName && candidates.length === 1 && unavailable.length === 1) {
    throw new Error(String(unavailable[0].choice.disabled));
  }
  if (available.length === 0) {
    throw new Error(
      `no usable Artifacts found under ${path.resolve(".")}: ${candidates
        .map((row) => `${row.choice.name}: ${row.choice.disabled}`)
        .join("; ")}`,
    );
  }
  const requiresExplicitSelection = command === "deploy" || command === "credentials";
  if (available.length === 1 && (preferredName || !requiresExplicitSelection)) {
    return available[0].target;
  }

  const nonInteractiveMessage =
    requiresExplicitSelection && available.length === 1
      ? "outside a project directory, pass a target path or --project <name>"
      : `multiple Artifacts available; pass an Artifact name, target path, or --project <name>: ${available
          .map((row) => `${row.choice.name} (${row.project.path})`)
          .join(", ")}`;

  return await prompt(
    `Select an Artifact to ${command}`,
    [...available, ...unavailable].map((row) => row.choice),
    nonInteractiveMessage,
  );
}
