import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  renameSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { gunzipSync } from "node:zlib";

const here = path.dirname(fileURLToPath(import.meta.url));

export function mapPlatform(platform = process.platform, arch = process.arch) {
  const osMap = { darwin: "darwin", linux: "linux", win32: "windows" };
  const archMap = { x64: "amd64", arm64: "arm64" };
  const mappedOS = osMap[platform];
  const mappedArch = archMap[arch];
  if (!mappedOS || !mappedArch) {
    return null;
  }
  return { os: mappedOS, arch: mappedArch };
}

export function archiveFilename(version, mapped) {
  const ext = mapped.os === "windows" ? "zip" : "tar.gz";
  return `blueprint-v${version}-${mapped.os}-${mapped.arch}.${ext}`;
}

export function parseChecksum(checksumsText, filename) {
  for (const line of checksumsText.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const match = /^([a-f0-9]{64})\s+\*?(.+)$/i.exec(trimmed);
    if (match && match[2].trim() === filename) {
      return match[1].toLowerCase();
    }
  }
  return null;
}

export function verifySha256(buffer, expectedHex) {
  const actual = createHash("sha256").update(buffer).digest("hex");
  if (actual !== expectedHex.toLowerCase()) {
    throw new Error(`checksum mismatch: expected ${expectedHex}, got ${actual}`);
  }
  return actual;
}

export function extractBinaryFromTarGz(tarGzBuffer, targetName) {
  const tar = gunzipSync(tarGzBuffer);
  let offset = 0;
  while (offset + 512 <= tar.length) {
    const header = tar.subarray(offset, offset + 512);
    if (header.every((byte) => byte === 0)) {
      break;
    }
    const rawName = header.subarray(0, 100).toString("utf8").replace(/\0.*$/, "");
    const rawPrefix = header.subarray(345, 500).toString("utf8").replace(/\0.*$/, "");
    const fullName = rawPrefix ? `${rawPrefix}/${rawName}` : rawName;
    const sizeOctal = header.subarray(124, 136).toString("utf8").replace(/\0.*$/, "").trim();
    const size = sizeOctal ? Number.parseInt(sizeOctal, 8) : 0;
    const typeFlag = String.fromCharCode(header[156]);
    const dataStart = offset + 512;
    const dataEnd = dataStart + size;
    if ((typeFlag === "0" || typeFlag === "\0") && path.posix.basename(fullName) === targetName) {
      return Buffer.from(tar.subarray(dataStart, dataEnd));
    }
    offset = dataStart + Math.ceil(size / 512) * 512;
  }
  throw new Error(`archive does not contain ${targetName}`);
}

function extractBinaryFromZip(zipBuffer, targetName) {
  const scratch = mkdtempSync(path.join(os.tmpdir(), "blueprint-zip-"));
  try {
    const zipPath = path.join(scratch, "release.zip");
    const outDir = path.join(scratch, "out");
    mkdirSync(outDir, { recursive: true });
    writeFileSync(zipPath, zipBuffer);
    let res = spawnSync("tar", ["-xf", zipPath, "-C", outDir, targetName], { stdio: "pipe" });
    if (res.status !== 0) {
      res = spawnSync(
        "powershell",
        ["-NoProfile", "-Command", `Expand-Archive -LiteralPath '${zipPath}' -DestinationPath '${outDir}' -Force`],
        { stdio: "pipe" },
      );
    }
    const binPath = path.join(outDir, targetName);
    if (!existsSync(binPath)) {
      throw new Error(`archive does not contain ${targetName}`);
    }
    return readFileSync(binPath);
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
}

export async function installBinary(options = {}) {
  const env = options.env ?? process.env;
  const platform = options.platform ?? process.platform;
  const arch = options.arch ?? process.arch;
  const baseDir = options.baseDir ?? here;
  const fetchImpl = options.fetch ?? globalThis.fetch;

  if (env.BLUEPRINT_SKIP_DOWNLOAD === "1" || env.BLUEPRINT_BINARY_PATH?.trim()) {
    return { status: "skipped", reason: "env" };
  }

  const ext = platform === "win32" ? ".exe" : "";
  const binDir = path.join(baseDir, "bin");
  const destPath = path.join(binDir, `blueprint-${platform}-${arch}${ext}`);
  if (existsSync(destPath)) {
    return { status: "skipped", reason: "exists", path: destPath };
  }

  const mapped = mapPlatform(platform, arch);
  if (!mapped) {
    process.stderr.write(`blueprint postinstall: unsupported platform ${platform}/${arch}; falling back to PATH\n`);
    return { status: "skipped", reason: "unsupported" };
  }

  const pkg = JSON.parse(readFileSync(path.join(baseDir, "package.json"), "utf8"));
  const archive = archiveFilename(pkg.version, mapped);
  const releaseBase = env.BLUEPRINT_RELEASE_BASE_URL?.trim() ||
    `https://github.com/samzong/blueprint/releases/download/v${pkg.version}`;

  let checksumsText;
  let archiveBuffer;
  try {
    const checksumResp = await fetchImpl(`${releaseBase}/checksums.txt`);
    if (!checksumResp.ok) {
      throw new Error(`HTTP ${checksumResp.status} fetching checksums.txt`);
    }
    checksumsText = await checksumResp.text();

    const archiveResp = await fetchImpl(`${releaseBase}/${archive}`);
    if (!archiveResp.ok) {
      throw new Error(`HTTP ${archiveResp.status} fetching ${archive}`);
    }
    archiveBuffer = Buffer.from(await archiveResp.arrayBuffer());
  } catch (err) {
    process.stderr.write(
      `blueprint postinstall: failed to download ${archive} (${err.message}); falling back to blueprint on PATH\n`,
    );
    return { status: "skipped", reason: "network" };
  }

  const expected = parseChecksum(checksumsText, archive);
  if (!expected) {
    throw new Error(`checksums.txt does not list ${archive}`);
  }
  verifySha256(archiveBuffer, expected);

  const innerName = `blueprint${ext}`;
  const binary = mapped.os === "windows"
    ? extractBinaryFromZip(archiveBuffer, innerName)
    : extractBinaryFromTarGz(archiveBuffer, innerName);

  mkdirSync(binDir, { recursive: true });
  const tmpPath = path.join(binDir, `.blueprint-${process.pid}.tmp`);
  try {
    writeFileSync(tmpPath, binary);
    if (platform !== "win32") {
      chmodSync(tmpPath, 0o755);
    }
    renameSync(tmpPath, destPath);
  } finally {
    if (existsSync(tmpPath)) {
      rmSync(tmpPath, { force: true });
    }
  }
  return { status: "installed", path: destPath };
}

const isMain = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  installBinary().catch((err) => {
    process.stderr.write(`blueprint postinstall failed: ${err.message}\n`);
    process.exit(1);
  });
}
