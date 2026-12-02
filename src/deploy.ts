import { execFile, spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync } from "node:fs";
import { copyFile, lstat, mkdir, mkdtemp, readdir, readFile, realpath, rm, stat, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { promisify } from "node:util";

import type { DeployCredentials } from "./credentials.ts";
import { chooseOne } from "./interactive.ts";
import { findProjectOrNull, projectFilename, readProject } from "./project.ts";

export type { DeployCredentials };

const execFileAsync = promisify(execFile);
export const maxWorkerNameLength = 54;
export const maxStaticAssetBytes = 25 * 1024 * 1024;

export type DeployAccount = {
  id: string;
  name: string;
};

export type DeployPackageMode = "archive" | "single-file" | "static-directory";

function parseAccounts(output: string): DeployAccount[] {
  let value: unknown;
  try {
    value = JSON.parse(output);
  } catch {
    throw new Error("Wrangler returned invalid account data");
  }
  if (
    typeof value !== "object" ||
    value === null ||
    !("loggedIn" in value) ||
    value.loggedIn !== true ||
    !("accounts" in value) ||
    !Array.isArray(value.accounts)
  ) {
    throw new Error("Wrangler is not authenticated; run wrangler login");
  }

  const accounts = value.accounts.filter(
    (account): account is DeployAccount =>
      typeof account === "object" &&
      account !== null &&
      "id" in account &&
      typeof account.id === "string" &&
      "name" in account &&
      typeof account.name === "string",
  );
  if (accounts.length === 0) throw new Error("no Cloudflare accounts are available");
  return accounts;
}

async function selectAccount(accounts: DeployAccount[], requested: string | undefined): Promise<DeployAccount> {
  if (requested) {
    const matches = accounts.filter((account) => account.id === requested || account.name === requested);
    if (matches.length === 1) return matches[0];
    if (matches.length > 1) throw new Error(`Cloudflare account name is ambiguous: ${requested}`);
    throw new Error(`Cloudflare account not found: ${requested}`);
  }

  if (accounts.length === 1) return accounts[0];
  const names = accounts.map((account) => account.name).join(", ");
  return await chooseOne(
    "Select a Cloudflare account",
    accounts.map((account) => ({ description: account.id, name: account.name, value: account })),
    `multiple Cloudflare accounts available; pass --account <name-or-id>: ${names}`,
  );
}

async function canonicalDirectory(directory: string): Promise<string> {
  const resolved = path.resolve(directory);
  try {
    return await realpath(resolved);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") return resolved;
    throw error;
  }
}

export async function assertSafeSiteDirectory(directory: string): Promise<void> {
  const resolved = await canonicalDirectory(directory);
  const home = os.homedir();
  const blockedCandidates = [
    path.parse(resolved).root,
    home,
    os.tmpdir(),
    path.join(home, "Downloads"),
    path.join(home, "Desktop"),
    path.join(home, "Documents"),
  ];
  const blocked = new Set(await Promise.all(blockedCandidates.map(canonicalDirectory)));
  if (blocked.has(resolved)) {
    throw new Error(
      `${directory}: broad system or personal directories cannot serve as a site root; move files into a dedicated subdirectory`,
    );
  }
}

export async function resolveDeployAccount(requested?: string): Promise<DeployAccount> {
  let version: string;
  try {
    ({ stdout: version } = await execFileAsync("wrangler", ["--version"], { encoding: "utf8" }));
  } catch {
    throw new Error("wrangler 4+ is required; install with brew install cloudflare-wrangler");
  }
  const major = Number(/\b(\d+)\.\d+\.\d+\b/.exec(version)?.[1]);
  if (!Number.isInteger(major) || major < 4) {
    throw new Error("wrangler 4+ is required; install with brew install cloudflare-wrangler");
  }

  let whoami: string;
  try {
    ({ stdout: whoami } = await execFileAsync("wrangler", ["whoami", "--json"], { encoding: "utf8" }));
  } catch {
    throw new Error("Wrangler is not authenticated; run wrangler login");
  }
  return await selectAccount(parseAccounts(whoami), requested ?? process.env.CLOUDFLARE_ACCOUNT_ID);
}

const gateWorkerSource = `export default {
  async fetch(request, env) {
    if (!isAuthorized(request.headers.get("Authorization"), env.BASIC_AUTH_USER, env.BASIC_AUTH_PASS)) {
      return new Response("401 Unauthorized", {
        status: 401,
        headers: {
          "WWW-Authenticate": 'Basic realm="blueprint", charset="UTF-8"',
          "Cache-Control": "no-store",
        },
      });
    }
    return env.ASSETS.fetch(request);
  },
};

function isAuthorized(header, user, pass) {
  if (!header || !header.startsWith("Basic ") || !user || !pass) return false;
  let decoded;
  try {
    decoded = atob(header.slice(6));
  } catch {
    return false;
  }
  const expected = \`\${user}:\${pass}\`;
  if (decoded.length !== expected.length) return false;
  let diff = 0;
  for (let i = 0; i < decoded.length; i++) diff |= decoded.charCodeAt(i) ^ expected.charCodeAt(i);
  return diff === 0;
}
`;

async function assertPublishableFileSize(filename: string, size?: number): Promise<void> {
  const bytes = size ?? (await stat(filename)).size;
  if (bytes > maxStaticAssetBytes) {
    throw new Error(
      `${filename}: file exceeds Cloudflare Workers Static Assets 25 MiB limit (${bytes} bytes)`,
    );
  }
}

async function stageStaticDirectory(sourceRoot: string, destinationRoot: string): Promise<void> {
  await mkdir(destinationRoot, { recursive: true });
  const stack: Array<{ dest: string; source: string }> = [{ dest: destinationRoot, source: sourceRoot }];
  while (stack.length > 0) {
    const current = stack.pop()!;
    const entries = await readdir(current.source, { withFileTypes: true });
    for (const entry of entries) {
      if (entry.name.startsWith(".") || entry.name === "node_modules") continue;
      const sourcePath = path.join(current.source, entry.name);
      const destPath = path.join(current.dest, entry.name);
      const entryStat = await lstat(sourcePath);
      if (entryStat.isSymbolicLink()) {
        throw new Error(`${sourcePath}: symbolic links are not publishable site assets`);
      }
      if (entryStat.isDirectory()) {
        await mkdir(destPath, { recursive: true });
        stack.push({ dest: destPath, source: sourcePath });
      } else if (entryStat.isFile()) {
        await assertPublishableFileSize(sourcePath, entryStat.size);
        await copyFile(sourcePath, destPath);
      } else {
        throw new Error(`${sourcePath}: unsupported file type in site assets`);
      }
    }
  }
}

async function runWrangler(args: string[], env: NodeJS.ProcessEnv, cwd: string, input?: string): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    const child = spawn("wrangler", args, {
      cwd,
      env,
      stdio: input === undefined ? "inherit" : ["pipe", "inherit", "inherit"],
    });
    child.once("error", reject);
    child.once("exit", (code, signal) => {
      if (code === 0) resolve();
      else reject(new Error(`wrangler exited with ${signal ?? code ?? "an unknown status"}`));
    });
    if (input !== undefined) child.stdin?.end(input);
  });
}

function deploymentUrl(output: string): string {
  for (const line of output.trim().split(/\r?\n/).reverse()) {
    try {
      const event: unknown = JSON.parse(line);
      if (
        typeof event === "object" &&
        event !== null &&
        "type" in event &&
        event.type === "deploy" &&
        "targets" in event &&
        Array.isArray(event.targets)
      ) {
        const target = event.targets.find(
          (candidate): candidate is string =>
            typeof candidate === "string" && URL.canParse(candidate) && new URL(candidate).protocol === "https:",
        );
        if (target) return target;
      }
    } catch {
      continue;
    }
  }
  throw new Error("Wrangler did not report a deployment URL");
}

async function verifyDeployment(url: string, credentials?: DeployCredentials): Promise<void> {
  let status: number | undefined;
  for (let attempt = 0; attempt < 5; attempt += 1) {
    try {
      const response = await fetch(url, {
        redirect: "follow",
        signal: AbortSignal.timeout(10_000),
      });
      status = response.status;
      await response.body?.cancel();
      if (!credentials && response.ok) return;
      if (credentials && response.status === 401) {
        const authorized = await fetch(url, {
          headers: {
            Authorization: `Basic ${Buffer.from(`${credentials.username}:${credentials.password}`).toString("base64")}`,
          },
          redirect: "follow",
          signal: AbortSignal.timeout(10_000),
        });
        status = authorized.status;
        await authorized.body?.cancel();
        if (authorized.ok) return;
      }
    } catch {
      status = undefined;
    }
    if (attempt < 4) await delay(1_000);
  }
  throw new Error(
    `published ${url}, but it did not return the expected response${status ? ` (last status: ${status})` : ""}`,
  );
}

async function resolvePackagePlan(
  targetPath: string,
  entryPath: string,
  mode?: DeployPackageMode,
  assetsRoot?: string,
): Promise<{ mode: DeployPackageMode; sourceRoot?: string }> {
  const targetStat = await stat(targetPath);
  if (mode) {
    if (mode === "static-directory") {
      return {
        mode,
        sourceRoot: assetsRoot ?? (targetStat.isDirectory() ? targetPath : path.dirname(entryPath)),
      };
    }
    return { mode };
  }

  if (targetStat.isDirectory()) {
    try {
      const project = await readProject(targetPath);
      if (project.preset === "prototype-full" || project.preset === "dossier") {
        throw new Error(`${projectFilename}: run pnpm build and deploy the dist directory`);
      }
      if (project.preset === "html") return { mode: "static-directory", sourceRoot: targetPath };
      if (project.preset === "archive") return { mode: "archive" };
      return { mode: "single-file" };
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      return { mode: "static-directory", sourceRoot: targetPath };
    }
  }

  const project = await findProjectOrNull(entryPath);
  if (project && path.resolve(project.root, project.manifest.entry) === entryPath) {
    if (project.manifest.preset === "html") return { mode: "static-directory", sourceRoot: project.root };
    if (project.manifest.preset === "archive") return { mode: "archive" };
  }
  return { mode: "single-file" };
}

export async function deployWorker(
  target: string,
  entry: string,
  options: {
    account?: string | DeployAccount;
    assetsRoot?: string;
    credentials?: DeployCredentials;
    mode?: DeployPackageMode;
    name: string;
    prepareCredentials?: (account: DeployAccount) => Promise<DeployCredentials | undefined>;
    protect?: boolean;
  },
): Promise<{ account: string; accountId: string; url: string; credentials?: DeployCredentials }> {
  if (options.name.length > maxWorkerNameLength) {
    throw new Error(
      `Worker names must be at most ${maxWorkerNameLength} characters for preview URLs; pass --name <shorter-name>`,
    );
  }

  const targetPath = path.resolve(target);
  const entryPath = path.resolve(entry);
  const plan = await resolvePackagePlan(targetPath, entryPath, options.mode, options.assetsRoot);
  const temporary = await mkdtemp(path.join(os.tmpdir(), "blueprint-deploy-"));

  try {
    const cache = path.join(temporary, "cache");
    const output = path.join(temporary, "wrangler.ndjson");
    const assets = path.join(temporary, "site");
    await mkdir(cache);

    if (plan.mode === "static-directory") {
      await stageStaticDirectory(plan.sourceRoot!, assets);
    } else {
      await assertPublishableFileSize(entryPath);
      await mkdir(assets);
      await copyFile(entryPath, path.join(assets, "index.html"));
      if (plan.mode === "archive") {
        for (const textFile of ["llms.txt", "llms-full.txt"]) {
          const source = path.join(path.dirname(entryPath), textFile);
          if (existsSync(source)) {
            const sourceStat = await lstat(source);
            if (sourceStat.isSymbolicLink()) {
              throw new Error(`${source}: symbolic links are not publishable site assets`);
            }
            await assertPublishableFileSize(source, sourceStat.size);
            await copyFile(source, path.join(assets, textFile));
          }
        }
      }
    }

    const account =
      typeof options.account === "object" && options.account !== null
        ? options.account
        : await resolveDeployAccount(options.account);

    const preparedCredentials = options.prepareCredentials
      ? await options.prepareCredentials(account)
      : options.credentials;

    const wranglerEnv = {
      ...process.env,
      CLOUDFLARE_ACCOUNT_ID: account.id,
      WRANGLER_CACHE_DIR: cache,
      WRANGLER_OUTPUT_FILE_PATH: output,
    };

    let credentials: DeployCredentials | undefined;
    if (options.protect) {
      credentials = preparedCredentials ?? { username: "viewer", password: randomBytes(16).toString("hex") };
      await writeFile(path.join(temporary, "worker.js"), gateWorkerSource);
      await writeFile(
        path.join(temporary, "wrangler.jsonc"),
        `${JSON.stringify(
          {
            name: options.name,
            main: "worker.js",
            compatibility_date: new Date().toISOString().slice(0, 10),
            workers_dev: true,
            assets: {
              directory: path.relative(temporary, assets),
              binding: "ASSETS",
              run_worker_first: true,
            },
          },
          null,
          2,
        )}\n`,
      );
      await runWrangler(["deploy", "--strict"], wranglerEnv, temporary);
      await runWrangler(
        ["secret", "put", "BASIC_AUTH_USER", "--name", options.name],
        wranglerEnv,
        temporary,
        credentials.username,
      );
      await runWrangler(
        ["secret", "put", "BASIC_AUTH_PASS", "--name", options.name],
        wranglerEnv,
        temporary,
        credentials.password,
      );
    } else {
      await runWrangler(
        [
          "deploy",
          "--assets",
          assets,
          "--name",
          options.name,
          "--compatibility-date",
          new Date().toISOString().slice(0, 10),
          "--no-autoconfig",
          "--strict",
        ],
        wranglerEnv,
        temporary,
      );
    }

    const url = deploymentUrl(await readFile(output, "utf8"));
    await verifyDeployment(url, credentials);
    return { account: account.name, accountId: account.id, url, credentials };
  } finally {
    await rm(temporary, { force: true, recursive: true });
  }
}
