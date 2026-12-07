#!/usr/bin/env node
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const ext = process.platform === "win32" ? ".exe" : "";
const binaryName = `blueprint-${process.platform}-${process.arch}${ext}`;
const bundled = path.join(here, binaryName);
const override = process.env.BLUEPRINT_BINARY_PATH?.trim();
const executable = override || (existsSync(bundled) ? bundled : `blueprint${ext}`);

const result = spawnSync(executable, process.argv.slice(2), { stdio: "inherit" });
if (result.error) {
  process.stderr.write(
    `blueprint binary not found (${result.error.message}). Install with: brew tap samzong/tap && brew install blueprint, or download from https://github.com/samzong/blueprint/releases\n`,
  );
  process.exit(1);
}
if (result.signal) {
  try {
    process.kill(process.pid, result.signal);
  } catch {
    process.exit(1);
  }
}
process.exit(result.status ?? 1);
