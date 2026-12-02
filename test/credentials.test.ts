import assert from "node:assert/strict";
import { cp, mkdir, mkdtemp, readFile, rm, stat, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import { main } from "../src/cli.ts";
import { recordProject } from "../src/project.ts";

test("migrates legacy credentials, prevents lockout when missing, and rotates with --rotate-credentials", async () => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-creds-test-"));
  const bin = path.join(directory, "bin");
  const log = path.join(directory, "args.json");
  const secretsFile = path.join(directory, "secrets.log");
  const stateDir = path.join(directory, "state");
  await mkdir(bin);
  await writeFile(
    path.join(bin, "wrangler"),
    `#!/usr/bin/env node
import { appendFileSync, existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
const args = process.argv.slice(2);
appendFileSync(process.env.BLUEPRINT_TEST_LOG + ".calls", JSON.stringify(args) + "\\n");
if (args[0] === "--version") {
  console.log("wrangler 4.105.0");
} else if (args[0] === "whoami") {
  console.log(JSON.stringify({
    loggedIn: true,
    accounts: JSON.parse(process.env.BLUEPRINT_TEST_ACCOUNTS),
  }));
} else if (args[0] === "secret") {
  let input = "";
  process.stdin.on("data", (chunk) => (input += chunk));
  process.stdin.on("end", () => {
    appendFileSync(
      process.env.BLUEPRINT_TEST_SECRETS,
      JSON.stringify({ name: args[2], worker: args[args.indexOf("--name") + 1], value: input }) + "\\n",
    );
  });
} else {
  writeFileSync(process.env.BLUEPRINT_TEST_LOG, JSON.stringify({ args }));
  writeFileSync(
    process.env.WRANGLER_OUTPUT_FILE_PATH,
    JSON.stringify({ type: "deploy", targets: ["https://blueprint-demo.example"] }) + "\\n",
  );
}
`,
    { mode: 0o755 },
  );

  const originalPath = process.env.PATH;
  const originalAccounts = process.env.BLUEPRINT_TEST_ACCOUNTS;
  const originalCloudflareAccountId = process.env.CLOUDFLARE_ACCOUNT_ID;
  const originalStateDir = process.env.BLUEPRINT_STATE_DIR;
  const originalLog = process.env.BLUEPRINT_TEST_LOG;
  const originalSecrets = process.env.BLUEPRINT_TEST_SECRETS;
  const originalFetch = globalThis.fetch;

  process.env.PATH = `${bin}${path.delimiter}${originalPath ?? ""}`;
  process.env.BLUEPRINT_TEST_ACCOUNTS = JSON.stringify([{ id: "account-1", name: "personal" }]);
  process.env.BLUEPRINT_STATE_DIR = stateDir;
  process.env.BLUEPRINT_TEST_LOG = log;
  process.env.BLUEPRINT_TEST_SECRETS = secretsFile;
  delete process.env.CLOUDFLARE_ACCOUNT_ID;
  globalThis.fetch = async (_input: unknown, init?: RequestInit) => {
    const authorization = new Headers(init?.headers).get("Authorization");
    return new Response(authorization?.startsWith("Basic ") ? "ok" : "denied", {
      status: authorization?.startsWith("Basic ") ? 200 : 401,
    });
  };

  try {
    const legacySite = path.join(directory, "legacy-site");
    await mkdir(legacySite);
    const legacyEntry = path.join(legacySite, "index.html");
    await writeFile(legacyEntry, "<html><head></head><body>legacy</body></html>");
    await recordProject(legacySite, "html", legacyEntry, "0.2.0");
    await writeFile(
      path.join(legacySite, ".blueprint.json"),
      JSON.stringify(
        {
          createdWith: "0.2.0",
          deployment: {
            account: "personal",
            credentials: { password: "legacy-password-123", username: "viewer" },
            protected: true,
            provider: "cloudflare-workers",
            url: "https://legacy.example",
            workerName: "legacy-worker",
          },
          entry: "index.html",
          name: "legacy-site",
          preset: "html",
          projectId: "same-project-id",
          schemaVersion: 1,
        },
        null,
        2,
      ),
    );

    const originalStderrWrite = process.stderr.write;
    let stderr = "";
    process.stderr.write = ((chunk: string | Uint8Array) => {
      stderr += chunk.toString();
      return true;
    }) as typeof process.stderr.write;

    try {
      assert.equal(await main(["deploy", legacySite, "--protect"]), 0);
    } finally {
      process.stderr.write = originalStderrWrite;
    }

    assert.match(stderr, /Migrated basic auth credentials/);
    assert.match(stderr, /--rotate-credentials/);
    const migratedManifest = JSON.parse(await readFile(path.join(legacySite, ".blueprint.json"), "utf8")) as {
      deployment: { credentials?: unknown; protected: boolean };
    };
    assert.equal(migratedManifest.deployment.protected, true);
    assert.equal("credentials" in migratedManifest.deployment, false);

    const credFile = path.join(stateDir, "credentials.json");
    assert.equal((await stat(stateDir)).mode & 0o777, 0o700);
    assert.equal((await stat(credFile)).mode & 0o777, 0o600);
    const store = JSON.parse(await readFile(credFile, "utf8")) as Record<
      string,
      { password: string; username: string }
    >;
    assert.equal(store["account-1:legacy-worker"].password, "legacy-password-123");

    const clonedSite = path.join(directory, "cloned-site");
    await cp(legacySite, clonedSite, { recursive: true });
    assert.equal(await main(["deploy", clonedSite, "--name", "cloned-worker", "--protect"]), 0);
    const clonedStore = JSON.parse(await readFile(credFile, "utf8")) as Record<
      string,
      { password: string; username: string }
    >;
    assert.equal(clonedStore["account-1:legacy-worker"].password, "legacy-password-123");
    assert.notEqual(clonedStore["account-1:cloned-worker"].password, "legacy-password-123");

    await rm(credFile);
    const callsBeforeLockout = await readFile(`${log}.calls`, "utf8");
    await assert.rejects(main(["deploy", legacySite, "--protect"]), /--rotate-credentials/);
    const addedCalls = (await readFile(`${log}.calls`, "utf8"))
      .slice(callsBeforeLockout.length)
      .trim()
      .split("\n")
      .filter(Boolean)
      .map((line) => (JSON.parse(line) as string[])[0]);
    assert.deepEqual(addedCalls, ["--version", "whoami"]);

    assert.equal(await main(["deploy", legacySite, "--protect", "--rotate-credentials"]), 0);
    const rotatedStore = JSON.parse(await readFile(credFile, "utf8")) as Record<
      string,
      { password: string; username: string }
    >;
    assert.notEqual(rotatedStore["account-1:legacy-worker"].password, "legacy-password-123");
    const secretLines = (await readFile(secretsFile, "utf8")).trim().split("\n");
    const lastSecret = JSON.parse(secretLines[secretLines.length - 1]) as { name: string; value: string };
    assert.equal(lastSecret.name, "BASIC_AUTH_PASS");
    assert.equal(lastSecret.value, rotatedStore["account-1:legacy-worker"].password);

    const targetLink = path.join(directory, "outside-creds.json");
    await writeFile(targetLink, "{}");
    await rm(credFile);
    await symlink(targetLink, credFile);
    await assert.rejects(
      main(["deploy", legacySite, "--protect", "--rotate-credentials"]),
      /must not be a symbolic link/,
    );
  } finally {
    if (originalPath === undefined) delete process.env.PATH;
    else process.env.PATH = originalPath;
    if (originalAccounts === undefined) delete process.env.BLUEPRINT_TEST_ACCOUNTS;
    else process.env.BLUEPRINT_TEST_ACCOUNTS = originalAccounts;
    if (originalCloudflareAccountId === undefined) delete process.env.CLOUDFLARE_ACCOUNT_ID;
    else process.env.CLOUDFLARE_ACCOUNT_ID = originalCloudflareAccountId;
    if (originalStateDir === undefined) delete process.env.BLUEPRINT_STATE_DIR;
    else process.env.BLUEPRINT_STATE_DIR = originalStateDir;
    if (originalLog === undefined) delete process.env.BLUEPRINT_TEST_LOG;
    else process.env.BLUEPRINT_TEST_LOG = originalLog;
    if (originalSecrets === undefined) delete process.env.BLUEPRINT_TEST_SECRETS;
    else process.env.BLUEPRINT_TEST_SECRETS = originalSecrets;
    globalThis.fetch = originalFetch;
    await rm(directory, { force: true, recursive: true });
  }
});
