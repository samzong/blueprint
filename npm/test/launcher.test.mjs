import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import {
  archiveFilename,
  extractBinaryFromTarGz,
  installBinary,
  mapPlatform,
  parseChecksum,
  verifySha256,
} from "../install.js";

const testDir = path.dirname(fileURLToPath(import.meta.url));
const npmDir = path.resolve(testDir, "..");
const launcherPath = path.join(npmDir, "bin", "blueprint.js");

function makeUstarTarGz(filename, content) {
  const payload = Buffer.from(content);
  const header = Buffer.alloc(512, 0);
  Buffer.from(filename).copy(header, 0);
  Buffer.from("0000755\0").copy(header, 100);
  Buffer.from("0000000\0").copy(header, 108);
  Buffer.from("0000000\0").copy(header, 116);
  Buffer.from(`${payload.length.toString(8).padStart(11, "0")}\0`).copy(header, 124);
  Buffer.from("00000000000\0").copy(header, 136);
  Buffer.from("        ").copy(header, 148);
  header[156] = "0".charCodeAt(0);
  Buffer.from("ustar\0").copy(header, 257);
  Buffer.from("00").copy(header, 263);
  let sum = 0;
  for (let i = 0; i < 512; i++) sum += header[i];
  Buffer.from(`${sum.toString(8).padStart(6, "0")}\0 `).copy(header, 148);

  const paddedLen = Math.ceil(payload.length / 512) * 512;
  const body = Buffer.alloc(paddedLen, 0);
  payload.copy(body, 0);
  const trailer = Buffer.alloc(1024, 0);
  return gzipSync(Buffer.concat([header, body, trailer]));
}

function writeMockBinary(targetPath, kind) {
  if (process.platform === "win32") {
    const srcDir = mkdtempSync(path.join(os.tmpdir(), "bp-mock-go-"));
    try {
      const code =
        kind === "colocated"
          ? `package main\nimport "fmt"\nfunc main() { fmt.Println("COLOCATED_OK") }\n`
          : `package main\nimport (\n\t"encoding/json"\n\t"fmt"\n\t"os"\n)\nfunc main() {\n\targs := os.Args[1:]\n\tif args == nil {\n\t\targs = []string{}\n\t}\n\tb, _ := json.Marshal(args)\n\tfmt.Printf("ARGS:%s\\n", b)\n\tfor _, a := range args {\n\t\tif a == "--fail" {\n\t\t\tos.Exit(42)\n\t\t}\n\t}\n}\n`;
      const srcFile = path.join(srcDir, "main.go");
      writeFileSync(srcFile, code);
      const res = spawnSync("go", ["build", "-o", targetPath, srcFile], { encoding: "utf8" });
      assert.equal(res.status, 0, `go build mock binary failed: ${res.stderr}`);
      return;
    } finally {
      rmSync(srcDir, { recursive: true, force: true });
    }
  }
  const script =
    kind === "colocated"
      ? `#!/usr/bin/env node\nconsole.log("COLOCATED_OK");\n`
      : `#!/usr/bin/env node\nconsole.log("ARGS:" + JSON.stringify(process.argv.slice(2)));\nprocess.exit(process.argv.includes("--fail") ? 42 : 0);\n`;
  writeFileSync(targetPath, script);
  chmodSync(targetPath, 0o755);
}

test("blueprint.js forwards args and exit code via BLUEPRINT_BINARY_PATH", () => {
  const scratch = mkdtempSync(path.join(os.tmpdir(), "bp-launcher-"));
  try {
    const ext = process.platform === "win32" ? ".exe" : "";
    const mockBin = path.join(scratch, `mock-bp${ext}`);
    writeMockBinary(mockBin, "forward");

    const ok = spawnSync(process.execPath, [launcherPath, "--version", "extra"], {
      env: { ...process.env, BLUEPRINT_BINARY_PATH: mockBin },
      encoding: "utf8",
    });
    assert.equal(ok.status, 0);
    assert.match(ok.stdout, /ARGS:\["--version","extra"\]/);

    const fail = spawnSync(process.execPath, [launcherPath, "--fail"], {
      env: { ...process.env, BLUEPRINT_BINARY_PATH: mockBin },
      encoding: "utf8",
    });
    assert.equal(fail.status, 42);
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
});

test("blueprint.js resolves co-located platform binary when BLUEPRINT_BINARY_PATH is unset", () => {
  const scratch = mkdtempSync(path.join(os.tmpdir(), "bp-colocated-"));
  try {
    const binDir = path.join(scratch, "bin");
    mkdirSync(binDir, { recursive: true });
    copyFileSync(launcherPath, path.join(binDir, "blueprint.js"));

    const ext = process.platform === "win32" ? ".exe" : "";
    const colocated = path.join(binDir, `blueprint-${process.platform}-${process.arch}${ext}`);
    writeMockBinary(colocated, "colocated");

    const env =
      process.platform === "win32"
        ? { SystemRoot: process.env.SystemRoot, PATH: path.dirname(process.execPath) }
        : { PATH: path.dirname(process.execPath) };
    const res = spawnSync(process.execPath, [path.join(binDir, "blueprint.js")], {
      env,
      encoding: "utf8",
    });
    assert.equal(res.status, 0);
    assert.match(res.stdout, /COLOCATED_OK/);
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
});

test("blueprint.js exits 1 when binary is missing", () => {
  const res = spawnSync(process.execPath, [launcherPath, "--version"], {
    env: { ...process.env, BLUEPRINT_BINARY_PATH: "/nonexistent/blueprint-missing-bin" },
    encoding: "utf8",
  });
  assert.equal(res.status, 1);
  assert.match(res.stderr, /blueprint binary not found/);
});

test("install.js helpers validate archive name, checksum, tar extraction, and skip env", async () => {
  const mapped = mapPlatform("darwin", "arm64");
  assert.deepEqual(mapped, { os: "darwin", arch: "arm64" });
  const archive = archiveFilename("2.0.0-alpha.1", mapped);
  assert.equal(archive, "blueprint-v2.0.0-alpha.1-darwin-arm64.tar.gz");

  const tgz = makeUstarTarGz("blueprint", "binary-payload");
  const extracted = extractBinaryFromTarGz(tgz, "blueprint");
  assert.equal(extracted.toString("utf8"), "binary-payload");

  const digest = createHash("sha256").update(tgz).digest("hex");
  const parsed = parseChecksum(`${digest}  ${archive}\n`, archive);
  assert.equal(parsed, digest);
  assert.equal(verifySha256(tgz, parsed), digest);
  assert.throws(() => verifySha256(tgz, "0".repeat(64)), /checksum mismatch/);

  const skipped = await installBinary({ env: { BLUEPRINT_SKIP_DOWNLOAD: "1" } });
  assert.equal(skipped.status, "skipped");

  const scratch = mkdtempSync(path.join(os.tmpdir(), "bp-install-"));
  try {
    writeFileSync(path.join(scratch, "package.json"), JSON.stringify({ version: "2.0.0-alpha.1" }));
    const result = await installBinary({
      env: {},
      platform: "darwin",
      arch: "arm64",
      baseDir: scratch,
      fetch: async (url) => {
        if (url.endsWith("/checksums.txt")) {
          return new Response(`${digest}  ${archive}\n`, { status: 200 });
        }
        return new Response(tgz, { status: 200 });
      },
    });
    assert.equal(result.status, "installed");
    assert.equal(readFileSync(result.path, "utf8"), "binary-payload");
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
});
