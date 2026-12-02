import { createHash } from "node:crypto";
import { lstat, readFile, stat } from "node:fs/promises";
import path from "node:path";
import { credentialsPath, deleteDeploymentCredentials, readDeploymentCredentials, saveDeploymentCredentials } from "./credentials.ts";
import { assertSafeSiteDirectory, deployWorker, maxWorkerNameLength, type DeployAccount, type DeployPackageMode } from "./deploy.ts";
import { checkDocumentBasics, checkExternalHtml } from "./presets/check.ts";
import { findProjectOrNull, projectFilename, readProject, recordDeployment, recordProject, type ProjectManifest } from "./project.ts";
import { checkEntry } from "./preview.ts";
import { packageVersion } from "./create-project.ts";

export type DeployCommandOptions = {
  account?: string;
  allowRepo?: boolean;
  name?: string;
  noTrack?: boolean;
  protect?: boolean;
  public?: boolean;
  rotateCredentials?: boolean;
};

export async function deriveWorkerName(projectRoot: string, projectName: string, isDirectory: boolean): Promise<string> {
  const resolvedRoot = path.resolve(projectRoot);
  let directory = resolvedRoot;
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

  const rawName =
    repository && !(isDirectory && directory === resolvedRoot && repository === projectName)
      ? `${repository}-${projectName}`
      : projectName;
  const value = rawName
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

export type DeployPlan =
  | {
      assetsRoot?: string;
      entry: string;
      kind: "managed";
      mode: DeployPackageMode;
      name: string;
      project: { manifest: ProjectManifest; root: string };
      target: string;
    }
  | {
      entry: string;
      kind: "unmanaged-file";
      mode: "single-file";
      name: string;
      target: string;
    }
  | {
      assetsRoot: string;
      entry: string;
      kind: "unmanaged-directory";
      mode: "static-directory";
      name: string;
      target: string;
    };

export async function resolveDeployPlan(
  target: string,
  options: DeployCommandOptions,
): Promise<DeployPlan> {
  const resolvedTarget = path.resolve(target);
  const targetStat = await stat(resolvedTarget);

  if (targetStat.isDirectory()) {
    let directManifest: ProjectManifest | undefined;
    try {
      directManifest = await readProject(resolvedTarget);
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
    }

    if (directManifest) {
      if (directManifest.preset === "prototype-full" || directManifest.preset === "dossier") {
        throw new Error(`${directManifest.preset}: run pnpm build and deploy ${path.join(resolvedTarget, "dist")}`);
      }
      const entry = path.resolve(resolvedTarget, directManifest.entry);
      if (directManifest.preset === "html") {
        checkExternalHtml(entry, await readFile(entry, "utf8"), { allowLocalAssets: true });
      } else {
        await checkEntry(resolvedTarget);
      }
      const mode: DeployPackageMode =
        directManifest.preset === "html"
          ? "static-directory"
          : directManifest.preset === "archive"
            ? "archive"
            : "single-file";
      const name =
        options.name ??
        directManifest.deployment?.workerName ??
        (await deriveWorkerName(resolvedTarget, directManifest.name, true));
      return {
        assetsRoot: directManifest.preset === "html" ? resolvedTarget : undefined,
        entry,
        kind: "managed",
        mode,
        name,
        project: { manifest: directManifest, root: resolvedTarget },
        target: resolvedTarget,
      };
    }

    const parentProject = await findProjectOrNull(path.dirname(resolvedTarget));
    if (
      parentProject &&
      (parentProject.manifest.preset === "prototype-full" || parentProject.manifest.preset === "dossier") &&
      resolvedTarget === path.join(parentProject.root, "dist")
    ) {
      const entry = path.join(resolvedTarget, "index.html");
      checkDocumentBasics(entry, await readFile(entry, "utf8"));
      const name =
        options.name ??
        parentProject.manifest.deployment?.workerName ??
        (await deriveWorkerName(parentProject.root, parentProject.manifest.name, true));
      return {
        assetsRoot: resolvedTarget,
        entry,
        kind: "managed",
        mode: "static-directory",
        name,
        project: parentProject,
        target: resolvedTarget,
      };
    }

    await assertSafeSiteDirectory(resolvedTarget);
    const entry = path.join(resolvedTarget, "index.html");
    let hasIndexHtml = false;
    try {
      hasIndexHtml = (await stat(entry)).isFile();
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
    }
    if (!hasIndexHtml) {
      throw new Error(`${resolvedTarget}: directory does not contain ${projectFilename} or index.html`);
    }

    let hasGit = false;
    try {
      await lstat(path.join(resolvedTarget, ".git"));
      hasGit = true;
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
    }
    if (hasGit && !options.noTrack && !options.allowRepo) {
      throw new Error(
        `${resolvedTarget}: directory contains .git; pass --allow-repo to deploy and track this repository root, or --no-track to deploy without writing ${projectFilename}`,
      );
    }

    checkExternalHtml(entry, await readFile(entry, "utf8"), { allowLocalAssets: true });
    const name = options.name ?? (await deriveWorkerName(resolvedTarget, path.basename(resolvedTarget), true));
    return {
      assetsRoot: resolvedTarget,
      entry,
      kind: "unmanaged-directory",
      mode: "static-directory",
      name,
      target: resolvedTarget,
    };
  }

  const project = await findProjectOrNull(resolvedTarget);
  if (project && path.resolve(project.root, project.manifest.entry) === resolvedTarget) {
    if (project.manifest.preset === "prototype-full" || project.manifest.preset === "dossier") {
      throw new Error(`${project.manifest.preset}: run pnpm build and deploy ${path.join(project.root, "dist")}`);
    }
    if (project.manifest.preset === "html") {
      checkExternalHtml(resolvedTarget, await readFile(resolvedTarget, "utf8"), { allowLocalAssets: true });
    } else {
      await checkEntry(resolvedTarget);
    }
    const mode: DeployPackageMode =
      project.manifest.preset === "html"
        ? "static-directory"
        : project.manifest.preset === "archive"
          ? "archive"
          : "single-file";
    const name =
      options.name ??
      project.manifest.deployment?.workerName ??
      (await deriveWorkerName(project.root, project.manifest.name, true));
    return {
      assetsRoot: project.manifest.preset === "html" ? project.root : undefined,
      entry: resolvedTarget,
      kind: "managed",
      mode,
      name,
      project,
      target: resolvedTarget,
    };
  }

  if (project && project.root === path.dirname(resolvedTarget)) {
    throw new Error(
      `${resolvedTarget}: not the entry of the project at ${project.root}; deploy ${project.manifest.entry} or the project directory`,
    );
  }

  if (
    project &&
    (project.manifest.preset === "prototype-full" || project.manifest.preset === "dossier") &&
    path.dirname(resolvedTarget) === path.join(project.root, "dist")
  ) {
    throw new Error(`${project.manifest.preset}: run pnpm build and deploy ${path.join(project.root, "dist")}`);
  }

  checkExternalHtml(resolvedTarget, await readFile(resolvedTarget, "utf8"), { allowLocalAssets: false });
  const fileStem = path.basename(resolvedTarget, path.extname(resolvedTarget)) || path.basename(resolvedTarget);
  const name = options.name ?? (await deriveWorkerName(path.dirname(resolvedTarget), fileStem, false));
  return {
    entry: resolvedTarget,
    kind: "unmanaged-file",
    mode: "single-file",
    name,
    target: resolvedTarget,
  };
}

export async function runDeployCommand(target: string, args: DeployCommandOptions): Promise<number> {
  const plan = await resolveDeployPlan(target, {
    allowRepo: args.allowRepo,
    name: args.name,
    noTrack: args.noTrack,
    public: args.public,
  });

  const protect = Boolean(args.protect || args.rotateCredentials);
  const existingProject = plan.kind === "managed" ? plan.project : undefined;
  const existingDeployment = existingProject?.manifest.deployment ?? null;
  const result = await deployWorker(plan.target, plan.entry, {
    account: args.account ?? existingDeployment?.account,
    assetsRoot: plan.kind === "unmanaged-file" ? undefined : plan.assetsRoot,
    mode: plan.mode,
    name: plan.name,
    protect,
    prepareCredentials: async (account: DeployAccount) => {
      if (existingProject && existingDeployment?.credentials) {
        const legacyWorkerName = existingDeployment.workerName;
        if (!args.rotateCredentials || legacyWorkerName !== plan.name) {
          await saveDeploymentCredentials(account.id, legacyWorkerName, existingDeployment.credentials);
        }
        await recordDeployment(existingProject.root, {
          account: existingDeployment.account,
          ...(typeof existingDeployment.protected === "boolean"
            ? { protected: existingDeployment.protected }
            : {}),
          provider: existingDeployment.provider,
          url: existingDeployment.url,
          workerName: legacyWorkerName,
        });
        process.stderr.write(
          `Migrated basic auth credentials from .blueprint.json to ${credentialsPath()}. If .blueprint.json was committed to Git history, run blueprint deploy --protect --rotate-credentials to rotate the password.\n`,
        );
      }

      if (!protect) return undefined;
      if (args.rotateCredentials) return undefined;

      const stored = await readDeploymentCredentials(account.id, plan.name);
      if (stored) return stored;

      if (existingDeployment?.protected && existingDeployment.workerName === plan.name) {
        throw new Error(
          `${plan.name}: deployment is marked protected, but no local credentials were found for ${account.id}:${plan.name} in ${credentialsPath()}. Pass --protect --rotate-credentials to generate a new password.`,
        );
      }
      return undefined;
    },
  });

  if (result.credentials) {
    await saveDeploymentCredentials(result.accountId, plan.name, result.credentials);
  } else {
    await deleteDeploymentCredentials(result.accountId, plan.name);
  }

  if (plan.kind === "managed") {
    await recordDeployment(plan.project.root, {
      account: result.account,
      protected: protect,
      provider: "cloudflare-workers",
      url: result.url,
      workerName: plan.name,
    });
  } else if (plan.kind === "unmanaged-directory" && !args.noTrack) {
    await recordProject(plan.target, "html", plan.entry, await packageVersion());
    await recordDeployment(plan.target, {
      account: result.account,
      protected: protect,
      provider: "cloudflare-workers",
      url: result.url,
      workerName: plan.name,
    });
  }

  process.stdout.write(`Published ${result.url}\n`);
  if (result.credentials) {
    process.stdout.write(
      `Basic auth enabled; username: ${result.credentials.username}, password: ${result.credentials.password}\n`,
    );
  }
  return 0;
}
