import { execFile, spawn } from "node:child_process";
import { constants } from "node:fs";
import { access, stat } from "node:fs/promises";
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

async function commandFor(filename: string): Promise<WranglerCommand> {
  if (process.platform === "win32" && filename.endsWith(".cmd")) {
    for (const relative of ["../wrangler/bin/wrangler.js", "node_modules/wrangler/bin/wrangler.js"]) {
      const entry = path.resolve(path.dirname(filename), relative);
      if (await isFile(entry)) return { file: process.execPath, prefix: [entry] };
    }
    throw new Error(`${filename}: cannot find the Wrangler Node entry. ${installGuidance}`);
  }
  return { file: filename, prefix: [] };
}

async function assertVersion(command: WranglerCommand): Promise<void> {
  const { stdout } = await execFileAsync(command.file, [...command.prefix, "--version"], { encoding: "utf8" });
  const major = Number(/\b(\d+)\.\d+\.\d+\b/.exec(stdout)?.[1]);
  if (!Number.isInteger(major) || major < 4) throw new Error(installGuidance);
}

export async function resolveWrangler(): Promise<WranglerCommand> {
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
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      }
    }
  }

  const seen = new Set<string>();
  for (const start of [process.cwd(), import.meta.dirname]) {
    let directory = start;
    for (;;) {
      const filename = path.join(directory, "node_modules", ".bin", process.platform === "win32" ? "wrangler.cmd" : "wrangler");
      if (!seen.has(filename)) {
        seen.add(filename);
        if (await isFile(filename)) {
          const command = await commandFor(filename);
          await assertVersion(command);
          return command;
        }
      }
      const parent = path.dirname(directory);
      if (parent === directory) break;
      directory = parent;
    }
  }
  throw new Error(installGuidance);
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
  } catch {
    throw new Error(authenticationGuidance);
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
