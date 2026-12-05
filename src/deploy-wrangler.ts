import { execFile, spawn } from "node:child_process";
import { constants } from "node:fs";
import { access, readFile, realpath, stat } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { chooseOne } from "./interactive.ts";

const execFileAsync = promisify(execFile);
const authenticationGuidance = "Wrangler is not authenticated. Run wrangler login for browser login, or set CLOUDFLARE_API_TOKEN for CI and agent shells.";
const installGuidance = "Wrangler 4+ is required. Run npm install -g wrangler." +
  (process.platform === "darwin" ? " On macOS, you can also run brew install cloudflare-wrangler." : "");

export type DeployAccount = { id: string; name: string };
type WranglerCommand = { file: string; prefix: string[] };

async function isFile(filename: string): Promise<boolean> {
  try {
    return (await stat(filename)).isFile();
  } catch (error) {
    if (["ENOENT", "ENOTDIR"].includes((error as NodeJS.ErrnoException).code ?? "")) return false;
    throw error;
  }
}

async function shimNodeEntry(filename: string, seen = new Set<string>()): Promise<string | undefined> {
  const key = filename.toLowerCase();
  if (seen.has(key)) return;
  seen.add(key);
  const shim = await readFile(filename, "utf8");
  for (const match of shim.matchAll(/"%(?:~dp0|dp0%)[\\/]([^"\r\n]+\.(?:[cm]?js|cmd))"/gi)) {
    const target = path.resolve(path.dirname(filename), match[1]!.replaceAll("\\", path.sep));
    if (!(await isFile(target))) continue;
    if (!target.toLowerCase().endsWith(".cmd")) return target;
    const entry = await shimNodeEntry(target, seen);
    if (entry) return entry;
  }
}

async function commandFor(filename: string): Promise<WranglerCommand> {
  if (process.platform === "win32" && filename.toLowerCase().endsWith(".cmd")) {
    const entry = await shimNodeEntry(filename);
    if (entry) return { file: process.execPath, prefix: [entry] };
    throw new Error(`${filename}: cannot find the Wrangler Node entry. ${installGuidance}`);
  }
  return { file: filename, prefix: [] };
}

async function assertVersion(command: WranglerCommand): Promise<void> {
  const { stdout } = await execFileAsync(command.file, [...command.prefix, "--version"], { encoding: "utf8" });
  const major = Number(/\b(\d+)\.\d+\.\d+\b/.exec(stdout)?.[1]);
  if (!Number.isInteger(major) || major < 4) throw new Error(installGuidance);
}

async function noExtendedPosixAcl(targetPath?: string): Promise<boolean> {
  if (!targetPath) return false;
  const options = { encoding: "utf8" as const, env: { ...process.env, LC_ALL: "C" } };
  try {
    const { stdout } = await execFileAsync("getfacl", ["--skip-base", "--absolute-names", "--", targetPath], options);
    return stdout.trim() === "";
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT") return false;
  }
  try {
    const version = await execFileAsync("ls", ["--version"], options);
    if (!version.stdout.includes("GNU coreutils")) return false;
    const { stdout } = await execFileAsync("ls", ["-ld", "--", targetPath], options);
    const modeToken = stdout.trimStart().split(/\s+/)[0] ?? "";
    return /^[dlcbps-][rwxstST-]{9}\.?$/.test(modeToken);
  } catch {
    return false;
  }
}

export async function trustedLocalPermissions(
  info: { uid: number; gid: number; mode: number },
  platform = process.platform,
  uid = process.getuid?.(),
  readGroups: () => Promise<string> = () => readFile("/etc/group", "utf8"),
  readUsers: () => Promise<string> = () => readFile("/etc/passwd", "utf8"),
  targetPath?: string,
  checkAcl: (targetPath?: string) => Promise<boolean> = noExtendedPosixAcl,
): Promise<boolean> {
  if (info.uid !== uid || (info.mode & 0o002) !== 0) return false;
  if ((info.mode & 0o020) === 0) return true;
  if (platform !== "linux" || info.gid !== uid) return false;
  try {
    const groups = (await readGroups()).split(/\r?\n/).map((line) => line.split(":"));
    const matches = groups.filter((fields) => fields.length === 4 && fields[2] === String(info.gid));
    if (matches.length !== 1 || matches[0][0] === "" || matches[0][3] !== "") return false;
    const users = (await readUsers()).split(/\r?\n/).filter(Boolean).map((line) => line.split(":"));
    if (users.some((fields) => fields.length !== 7 || !/^\d+$/.test(fields[2]) || !/^\d+$/.test(fields[3]))) return false;
    const members = users.filter((fields) => Number(fields[3]) === info.gid);
    if (members.length !== 1 || Number(members[0][2]) !== uid) return false;
    return await checkAcl(targetPath);
  } catch {
    return false;
  }
}

async function inspectLocalTrust(
  filename: string,
  boundary: string,
): Promise<{ trusted: true } | { trusted: false; reason?: string }> {
  if (!(await isFile(filename))) return { trusted: false };
  const root = await realpath(boundary);
  const resolved = await realpath(filename);
  const relative = path.relative(root, resolved);
  if (relative === ".." || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative)) {
    return {
      trusted: false,
      reason: `Wrangler 4+ is required. Skipped untrusted local Wrangler at ${filename} (resolves outside ${root}). Install globally with: npm install -g wrangler`,
    };
  }
  if (process.platform === "win32") return { trusted: true };
  const uid = process.getuid?.();
  for (const start of [filename, resolved]) {
    let current = start;
    for (;;) {
      const info = await stat(current);
      if (!(await trustedLocalPermissions(info, process.platform, uid, undefined, undefined, current))) {
        const detail =
          info.uid !== uid
            ? `not owned by current user: ${current}`
            : `writable by group or others: ${current}`;
        return {
          trusted: false,
          reason: `Wrangler 4+ is required. Skipped untrusted local Wrangler at ${filename} (${detail}). Fix permissions or install globally with: npm install -g wrangler`,
        };
      }
      if (current === boundary || current === root) break;
      current = path.dirname(current);
    }
  }
  return { trusted: true };
}

export async function resolveWrangler(): Promise<WranglerCommand> {
  let versionError: unknown;
  let untrustedReason: string | undefined;
  const names = process.platform === "win32" ? ["wrangler.exe", "wrangler.cmd"] : ["wrangler"];
  for (const directory of (process.env.PATH ?? (process.platform === "win32" ? "" : "/usr/bin:/bin")).split(path.delimiter)) {
    for (const name of names) {
      const filename = path.resolve(directory, name);
      if (!(await isFile(filename))) continue;
      try {
        await access(filename, constants.X_OK);
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code === "EACCES") continue;
        throw error;
      }
      const command = await commandFor(filename);
      try {
        await assertVersion(command);
        return command;
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") versionError = error;
      }
    }
  }

  const seen = new Set<string>();
  const temporary = await realpath(os.tmpdir());
  for (const start of [process.cwd(), import.meta.dirname]) {
    let boundary = await realpath(start);
    for (;;) {
      const parent = path.dirname(boundary);
      if (parent === boundary || temporary === boundary || temporary.startsWith(`${boundary}${path.sep}`)) break;
      if (await isFile(path.join(boundary, "package.json")) || await isFile(path.join(boundary, ".git")) ||
        await isFile(path.join(boundary, ".git", "HEAD"))) break;
      boundary = parent;
    }
    if (path.dirname(boundary) === boundary || temporary === boundary || temporary.startsWith(`${boundary}${path.sep}`)) continue;
    let directory = await realpath(start);
    for (;;) {
      const filename = path.join(directory, "node_modules", ".bin", process.platform === "win32" ? "wrangler.cmd" : "wrangler");
      if (!seen.has(filename)) {
        seen.add(filename);
        const trust = await inspectLocalTrust(filename, boundary);
        if (!trust.trusted) {
          if (trust.reason && !untrustedReason) untrustedReason = trust.reason;
        } else {
          const command = await commandFor(filename);
          const targetTrust = await inspectLocalTrust(command.prefix[0] ?? command.file, boundary);
          if (!targetTrust.trusted) {
            if (targetTrust.reason && !untrustedReason) untrustedReason = targetTrust.reason;
            if (directory === boundary) break;
            directory = path.dirname(directory);
            continue;
          }
          try {
            await assertVersion(command);
            return command;
          } catch (error) {
            if ((error as NodeJS.ErrnoException).code !== "ENOENT") versionError = error;
          }
        }
      }
      if (directory === boundary) break;
      directory = path.dirname(directory);
    }
  }
  throw versionError ?? (untrustedReason ? new Error(untrustedReason) : new Error(installGuidance));
}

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
    throw new Error(authenticationGuidance);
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

export async function resolveDeployAccount(requested?: string, command?: WranglerCommand): Promise<DeployAccount> {
  const wrangler = command ?? await resolveWrangler();
  let whoami: string;
  try {
    ({ stdout: whoami } = await execFileAsync(wrangler.file, [...wrangler.prefix, "whoami", "--json"], { encoding: "utf8" }));
  } catch (error) {
    const failure = error as { stdout?: string; stderr?: string };
    let loggedOut = false;
    try {
      loggedOut = JSON.parse(failure.stdout ?? "null")?.loggedIn === false;
    } catch {
      loggedOut = false;
    }
    let detail = loggedOut ? "" : (failure.stderr ?? "").split(/\r?\n/).find((line) => line.trim())?.trim() ?? "";
    for (const [key, value] of Object.entries(process.env)) {
      if (value && /token|secret|password/i.test(key)) detail = detail.split(value).join("[redacted]");
    }
    detail = detail
      .replace(/\bbearer\s+(?:"[^"]*"|'[^']*'|[^\s,;"']+)/gi, "Bearer [redacted]")
      .replace(/\b([\w-]*token[\w-]*["']?\s*(?:[:=]\s*|\s+))(?:"[^"]*"|'[^']*'|[^\s,;]+)/gi, "$1[redacted]");
    throw new Error(`${authenticationGuidance}${detail ? ` (${detail})` : ""}`);
  }
  return await selectAccount(parseAccounts(whoami), requested ?? process.env.CLOUDFLARE_ACCOUNT_ID);
}

export async function runWrangler(
  command: WranglerCommand,
  args: string[],
  env: NodeJS.ProcessEnv,
  cwd: string,
  input?: string,
): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    const child = spawn(command.file, [...command.prefix, ...args], {
      cwd,
      env,
      stdio: [input === undefined ? "inherit" : "pipe", "inherit", "pipe"],
    });
    let diagnostics = "";
    child.stderr?.on("data", (chunk: Buffer) => {
      process.stderr.write(chunk);
      diagnostics = (diagnostics + chunk.toString()).slice(-65_536);
    });
    child.once("error", reject);
    child.once("close", (code, signal) => {
      if (code === 0) return resolve();
      if (args[0] === "deploy" && /workers\.dev subdomain|register a workers\.dev|\b10063\b/i.test(diagnostics)) {
        return reject(new Error("Register a workers.dev subdomain once at https://dash.cloudflare.com/?to=/:account/workers-and-pages. Then run blueprint deploy again."));
      }
      if (/authentication|not authenticated|not logged in|code:\s*(10000|9109)\b/i.test(diagnostics)) {
        return reject(new Error(authenticationGuidance));
      }
      reject(new Error(`wrangler exited with ${signal ?? code ?? "an unknown status"}`));
    });
    if (input !== undefined) {
      child.stdin?.on("error", (error: NodeJS.ErrnoException) => {
        if (error.code !== "EPIPE") reject(error);
      });
      child.stdin?.end(input);
    }
  });
}
