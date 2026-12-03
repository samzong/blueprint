import { randomUUID } from "node:crypto";
import { constants as fsConstants } from "node:fs";
import { chmod, lstat, mkdir, open, rename, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

export type DeployCredentials = {
  username: string;
  password: string;
};

export type StoredCredentialRecord = DeployCredentials & {
  updatedAt: string;
};

export type StoredCredentialEntry = StoredCredentialRecord & {
  accountId: string;
  workerName: string;
};

type CredentialStore = Record<string, StoredCredentialRecord>;

export function credentialsPath(): string {
  const explicitDir = process.env.BLUEPRINT_STATE_DIR?.trim();
  if (explicitDir) return path.join(path.resolve(explicitDir), "credentials.json");
  const xdgStateHome = process.env.XDG_STATE_HOME?.trim();
  const base = xdgStateHome ? path.resolve(xdgStateHome) : path.join(os.homedir(), ".local", "state");
  return path.join(base, "blueprint", "credentials.json");
}

export function credentialKey(accountId: string, workerName: string): string {
  if (typeof accountId !== "string" || !accountId || accountId.trim() !== accountId || /[\0\r\n:]/.test(accountId)) {
    throw new Error(`invalid Cloudflare account id for credential store: ${accountId}`);
  }
  if (typeof workerName !== "string" || !workerName || workerName.trim() !== workerName || /[\0\r\n:]/.test(workerName)) {
    throw new Error(`invalid Worker name for credential store: ${workerName}`);
  }
  return `${accountId}:${workerName}`;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function errorCode(error: unknown): string | undefined {
  return isObject(error) && typeof error.code === "string" ? error.code : undefined;
}

async function assertNotSymlinkDirectory(directory: string): Promise<"exists" | "missing"> {
  try {
    const info = await lstat(directory);
    if (info.isSymbolicLink() || !info.isDirectory()) {
      throw new Error(`${directory}: credential state directory must be a real directory, not a symbolic link`);
    }
    return "exists";
  } catch (error) {
    if (errorCode(error) === "ENOENT") return "missing";
    throw error;
  }
}

async function assertNotSymlinkFile(filename: string): Promise<"exists" | "missing"> {
  try {
    const info = await lstat(filename);
    if (info.isSymbolicLink() || !info.isFile()) {
      throw new Error(`${filename}: credentials file must not be a symbolic link`);
    }
    return "exists";
  } catch (error) {
    if (errorCode(error) === "ENOENT") return "missing";
    throw error;
  }
}

function parseCredentialStore(raw: string, filename: string): CredentialStore {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new Error(`${filename}: invalid credentials JSON`);
  }
  if (!isObject(parsed)) {
    throw new Error(`${filename}: invalid credentials store`);
  }

  const store: CredentialStore = {};
  for (const [key, value] of Object.entries(parsed)) {
    if (
      !isObject(value) ||
      typeof value.username !== "string" ||
      value.username.length === 0 ||
      typeof value.password !== "string" ||
      value.password.length === 0 ||
      typeof value.updatedAt !== "string" ||
      value.updatedAt.length === 0
    ) {
      throw new Error(`${filename}: invalid credential record for ${key}`);
    }
    store[key] = {
      password: value.password,
      updatedAt: value.updatedAt,
      username: value.username,
    };
  }
  return store;
}

async function readCredentialsStore(filename: string): Promise<CredentialStore> {
  const dirState = await assertNotSymlinkDirectory(path.dirname(filename));
  if (dirState === "missing") return {};
  const fileState = await assertNotSymlinkFile(filename);
  if (fileState === "missing") return {};

  const noFollow = fsConstants.O_NOFOLLOW ?? 0;
  let handle;
  try {
    handle = await open(filename, fsConstants.O_RDONLY | noFollow);
  } catch (error) {
    if (errorCode(error) === "ENOENT") return {};
    if (errorCode(error) === "ELOOP") {
      throw new Error(`${filename}: credentials file must not be a symbolic link`);
    }
    throw error;
  }

  try {
    const info = await handle.stat();
    if (!info.isFile()) {
      throw new Error(`${filename}: credentials path must be a regular file`);
    }
    const raw = await handle.readFile("utf8");
    return parseCredentialStore(raw, filename);
  } finally {
    await handle.close();
  }
}

async function writeCredentialsStore(filename: string, store: CredentialStore): Promise<void> {
  const stateDir = path.dirname(filename);
  const dirState = await assertNotSymlinkDirectory(stateDir);
  if (dirState === "missing") {
    await mkdir(stateDir, { mode: 0o700, recursive: true });
    await assertNotSymlinkDirectory(stateDir);
  }
  await chmod(stateDir, 0o700);
  await assertNotSymlinkFile(filename);

  const temporary = `${filename}.${process.pid}.${randomUUID()}.tmp`;
  const content = `${JSON.stringify(store, null, 2)}\n`;
  try {
    await writeFile(temporary, content, { flag: "wx", mode: 0o600 });
    await chmod(temporary, 0o600);
    await assertNotSymlinkFile(filename);
    await rename(temporary, filename);
  } finally {
    await rm(temporary, { force: true });
  }
}

export async function listDeploymentCredentials(
  filter: { accountId?: string; workerName?: string } = {},
): Promise<StoredCredentialEntry[]> {
  const store = await readCredentialsStore(credentialsPath());
  const entries: StoredCredentialEntry[] = [];
  for (const [key, value] of Object.entries(store)) {
    const separator = key.indexOf(":");
    if (separator <= 0 || separator === key.length - 1) continue;
    const accountId = key.slice(0, separator);
    const workerName = key.slice(separator + 1);
    if (filter.accountId !== undefined && accountId !== filter.accountId) continue;
    if (filter.workerName !== undefined && workerName !== filter.workerName) continue;
    entries.push({
      accountId,
      password: value.password,
      updatedAt: value.updatedAt,
      username: value.username,
      workerName,
    });
  }
  return entries.sort(
    (left, right) => left.workerName.localeCompare(right.workerName) || left.accountId.localeCompare(right.accountId),
  );
}

export async function readDeploymentCredentials(
  accountId: string,
  workerName: string,
): Promise<DeployCredentials | undefined> {
  const key = credentialKey(accountId, workerName);
  const store = await readCredentialsStore(credentialsPath());
  const entry = store[key];
  if (!entry) return undefined;
  return { password: entry.password, username: entry.username };
}

export async function saveDeploymentCredentials(
  accountId: string,
  workerName: string,
  credentials: DeployCredentials,
): Promise<string> {
  const key = credentialKey(accountId, workerName);
  const filename = credentialsPath();
  const store = await readCredentialsStore(filename);
  store[key] = {
    password: credentials.password,
    updatedAt: new Date().toISOString(),
    username: credentials.username,
  };
  await writeCredentialsStore(filename, store);
  return filename;
}

export async function deleteDeploymentCredentials(accountId: string, workerName: string): Promise<void> {
  const key = credentialKey(accountId, workerName);
  const filename = credentialsPath();
  const store = await readCredentialsStore(filename);
  if (!(key in store)) return;
  delete store[key];
  await writeCredentialsStore(filename, store);
}
