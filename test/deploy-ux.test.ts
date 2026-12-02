import assert from "node:assert/strict";
import { chmod, mkdir, mkdtemp, readFile, realpath, rm, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { main } from "../src/cli.ts";
import { credentialsPath, readDeploymentCredentials } from "../src/credentials.ts";
import { resolveDeployPlan, runDeployCommand } from "../src/deploy-plan.ts";
import { type Choice } from "../src/interactive.ts";
import { resolveArtifactTarget } from "../src/preview.ts";
import { recordProject } from "../src/project.ts";

const html = "<!doctype html><html><head><title>Site</title></head><body>Ready</body></html>";
const fakeWrangler = `#!${process.execPath}
import { appendFileSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
const args = process.argv.slice(2);
const fault = process.env.BLUEPRINT_TEST_FAULT;
appendFileSync(process.env.BLUEPRINT_TEST_CALLS, JSON.stringify(args) + "\\n");
if (args[0] === "--version") {
  console.log(fault === "outdated" ? "3.99.0" : "4.105.0");
} else if (args[0] === "whoami") {
  if (fault === "whoami-exit") process.exit(1);
  console.log(JSON.stringify({ loggedIn: fault !== "logged-out", accounts: [{ id: "test-account", name: "test" }] }));
} else if (args[0] === "secret") {
  process.stdin.resume();
} else {
  if (fault === "subdomain" || fault === "10063" || fault === "deploy-auth" || fault === "deploy-other") {
    console.error(fault === "subdomain" ? "Register a workers.dev subdomain" : fault === "10063" ? "API error [code: 10063]" : fault === "deploy-auth" ? "Authentication error [code: 10000]" : "Upload rejected");
    process.exit(1);
  }
  const config = args.includes("--assets") ? null : JSON.parse(readFileSync(join(process.cwd(), "wrangler.jsonc"), "utf8"));
  writeFileSync(process.env.BLUEPRINT_TEST_PACKAGE, JSON.stringify({ config, args }));
  writeFileSync(process.env.WRANGLER_OUTPUT_FILE_PATH, JSON.stringify({ type: "deploy", targets: ["https://ux-test.example"] }) + "\\n");
}
`;

async function capture(action: () => Promise<unknown>, stream: NodeJS.WriteStream = process.stdout): Promise<string> {
  const write = stream.write;
  let output = "";
  stream.write = ((chunk: string | Uint8Array) => {
    output += chunk.toString();
    return true;
  }) as typeof write;
  try {
    await action();
    return output;
  } finally {
    stream.write = write;
  }
}

test("deployment UX at the CLI and Wrangler boundaries", async (t) => {
  const directory = await mkdtemp(path.join(os.tmpdir(), "blueprint-deploy-ux-"));
  const bin = path.join(directory, "bin");
  await mkdir(bin);
  const originalEnv = { ...process.env };
  const originalCwd = process.cwd();
  const originalFetch = globalThis.fetch;
  process.env.PATH = bin;
  process.env.BLUEPRINT_STATE_DIR = path.join(directory, "state");
  process.env.BLUEPRINT_TEST_CALLS = path.join(directory, "calls.ndjson");
  process.env.BLUEPRINT_TEST_PACKAGE = path.join(directory, "package.json");
  delete process.env.CLOUDFLARE_ACCOUNT_ID;
  delete process.env.CLOUDFLARE_API_TOKEN;
  delete process.env.BLUEPRINT_TEST_FAULT;
  globalThis.fetch = async (_url, init) => {
    const deployment = JSON.parse(await readFile(process.env.BLUEPRINT_TEST_PACKAGE!, "utf8"));
    const authorized = new Headers(init?.headers).has("Authorization");
    return new Response("test", { status: deployment.config && !authorized ? 401 : 200 });
  };
  t.after(async () => {
    process.chdir(originalCwd);
    globalThis.fetch = originalFetch;
    for (const key of Object.keys(process.env)) if (!(key in originalEnv)) delete process.env[key];
    Object.assign(process.env, originalEnv);
    await rm(directory, { force: true, recursive: true });
  });
  const executable = path.join(bin, "wrangler");
  const installWrangler = async (filename = executable) => {
    await mkdir(path.dirname(filename), { recursive: true });
    await writeFile(filename, fakeWrangler);
    await chmod(filename, 0o755);
  };
  t.beforeEach(async () => {
    await installWrangler();
    delete process.env.BLUEPRINT_TEST_FAULT;
  });
  const site = path.join(directory, "site");
  await mkdir(site);
  await writeFile(path.join(site, "index.html"), html);
  await recordProject(site, "html", path.join(site, "index.html"), "0.2.0");

  await t.test("inherits protection, does not echo reused passwords, and requires --public to remove credentials", async () => {
    await installWrangler();
    const first = await capture(() => main(["deploy", site, "--protect"]));
    const credentials = await readDeploymentCredentials("test-account", "site");
    assert.ok(credentials);
    assert.ok(first.includes(`password: ${credentials.password}`));
    process.chdir(site);
    try {
      const repeated = await capture(() => main(["deploy"]));
      const manifest = JSON.parse(await readFile(path.join(site, ".blueprint.json"), "utf8"));
      assert.equal(manifest.deployment.protected, true);
      assert.deepEqual(await readDeploymentCredentials("test-account", "site"), credentials);
      assert.ok(repeated.includes(`Basic auth enabled (reusing stored credentials in ${credentialsPath()})`));
      assert.equal(repeated.includes(credentials.password), false);
      const rotatedOutput = await capture(() => main(["deploy", "--rotate-credentials"]));
      const rotated = await readDeploymentCredentials("test-account", "site");
      assert.ok(rotated);
      assert.notEqual(rotated.password, credentials.password);
      assert.ok(rotatedOutput.includes(`password: ${rotated.password}`));
      process.env.BLUEPRINT_TEST_FAULT = "deploy-other";
      await assert.rejects(main(["deploy", "--public"]), /wrangler exited with 1/);
      assert.equal(JSON.parse(await readFile(path.join(site, ".blueprint.json"), "utf8")).deployment.protected, true);
      assert.deepEqual(await readDeploymentCredentials("test-account", "site"), rotated);
      delete process.env.BLUEPRINT_TEST_FAULT;
      await capture(() => main(["deploy", "--public"]));
      assert.equal(JSON.parse(await readFile(path.join(site, ".blueprint.json"), "utf8")).deployment.protected, false);
      assert.equal(await readDeploymentCredentials("test-account", "site"), undefined);
    } finally {
      process.chdir(originalCwd);
    }
  });

  await t.test("retains protection for untracked files and directories until explicit --public", async () => {
    const entry = path.join(directory, "private.html");
    const folder = path.join(directory, "private-folder");
    await writeFile(entry, html);
    await mkdir(folder);
    await writeFile(path.join(folder, "index.html"), html);
    for (const [target, name, flags] of [[entry, "private", []], [folder, "private-folder", ["--no-track"]]] as const) {
      await capture(() => main(["deploy", target, ...flags, "--protect"]));
      const stored = await readDeploymentCredentials("test-account", name);
      assert.ok(stored);
      const repeated = await capture(() => main(["deploy", target, ...flags]));
      assert.ok(JSON.parse(await readFile(process.env.BLUEPRINT_TEST_PACKAGE!, "utf8")).config);
      assert.deepEqual(await readDeploymentCredentials("test-account", name), stored);
      assert.equal(repeated.includes(stored.password), false);
      await capture(() => main(["deploy", target, ...flags, "--public"]));
      assert.equal(JSON.parse(await readFile(process.env.BLUEPRINT_TEST_PACKAGE!, "utf8")).config, null);
      assert.equal(await readDeploymentCredentials("test-account", name), undefined);
    }
  });

  await t.test("refuses an implicit single discovered Artifact outside a project in a non-TTY", async () => {
    const workspace = path.join(directory, "workspace");
    const artifact = path.join(workspace, ".local", "demo");
    await mkdir(artifact, { recursive: true });
    await writeFile(path.join(artifact, "index.html"), html);
    await recordProject(artifact, "html", path.join(artifact, "index.html"), "0.2.0");
    const unbuiltDossier = path.join(workspace, ".local", "research");
    await mkdir(unbuiltDossier, { recursive: true });
    await writeFile(path.join(unbuiltDossier, "index.html"), html);
    await recordProject(unbuiltDossier, "dossier", path.join(unbuiltDossier, "index.html"), "0.2.0");
    process.chdir(workspace);
    try {
      const before = await readFile(process.env.BLUEPRINT_TEST_CALLS!, "utf8");
      await assert.rejects(main(["deploy"]), /outside a project directory, pass a target path or --project <name>/);
      assert.equal(await readFile(process.env.BLUEPRINT_TEST_CALLS!, "utf8"), before);
      let prompted: Choice<string>[] | undefined;
      const selected = await resolveArtifactTarget("deploy", undefined, undefined, async (_message, choices) => {
        prompted = choices;
        return choices[0].value;
      });
      assert.equal(selected, await realpath(artifact));
      assert.equal(prompted?.length, 2);
      assert.equal(prompted?.find((choice) => choice.name === "demo")?.disabled, undefined);
      assert.match(
        String(prompted?.find((choice) => choice.name === "research")?.disabled),
        /dossier: build the Artifact first\. Run pnpm --dir .* install && pnpm --dir .* build/,
      );
      await capture(() => main(["deploy", "--project", "demo"]));
      await capture(() => main(["deploy", artifact]));
      await capture(() => runDeployCommand(artifact, {}));
    } finally {
      process.chdir(originalCwd);
    }
  });

  for (const preset of ["dossier", "prototype-full"] as const) {
    await t.test(`deploys the built ${preset} from its root and source entry`, async () => {
      const project = path.join(directory, preset);
      const entry = path.join(project, "index.html");
      await mkdir(project);
      await writeFile(entry, html);
      await recordProject(project, preset, entry, "0.2.0");
      const build = `pnpm --dir ${project} install && pnpm --dir ${project} build`;
      for (const target of [project, entry]) {
        await assert.rejects(resolveDeployPlan(target, {}), (error: Error) => error.message.includes(build));
      }
      const dist = path.join(project, "dist");
      const outside = path.join(directory, `${preset}-outside`);
      await mkdir(outside);
      await writeFile(path.join(outside, "index.html"), html);
      await symlink(outside, dist, "dir");
      for (const target of [project, entry, dist]) {
        await assert.rejects(resolveDeployPlan(target, {}), /symbolic links/);
      }
      await rm(dist);
      await mkdir(dist);
      const distEntry = path.join(dist, "index.html");
      await writeFile(distEntry, html);
      for (const target of [project, entry, dist, distEntry]) {
        const plan = await resolveDeployPlan(target, {});
        assert.equal(plan.kind, "managed");
        assert.equal(plan.mode, "static-directory");
        assert.equal(plan.target, dist);
        assert.equal(plan.entry, distEntry);
        assert.equal(plan.kind === "managed" && plan.project.root, project);
        await capture(() => main(["deploy", target]));
        assert.equal(JSON.parse(await readFile(path.join(project, ".blueprint.json"), "utf8")).deployment.workerName, preset);
      }
      await writeFile(path.join(dist, "other.html"), html);
      await assert.rejects(resolveDeployPlan(path.join(dist, "other.html"), {}), /not the built entry of the project/);
      const isolatedDossier = path.join(directory, `${preset}-only`);
      await mkdir(isolatedDossier);
      await writeFile(path.join(isolatedDossier, "index.html"), html);
      await recordProject(isolatedDossier, preset, path.join(isolatedDossier, "index.html"), "0.2.0");
      const isolatedRoot = await realpath(isolatedDossier);
      process.chdir(isolatedDossier);
      try {
        await assert.rejects(resolveArtifactTarget("deploy", undefined, undefined), (error: Error) =>
          error.message.includes(`pnpm --dir ${isolatedRoot} install && pnpm --dir ${isolatedRoot} build`));
      } finally {
        process.chdir(originalCwd);
      }
      await writeFile(distEntry, html.replace("Ready", '<img src="file:///private/photo.png">'));
      await assert.rejects(resolveDeployPlan(project, {}), /file:\/\//);
    });
  }

  await t.test("gives one-step folder guidance only for local assets in an unmanaged HTML file", async () => {
    const entry = path.join(directory, "standalone.html");
    await writeFile(entry, html.replace("Ready", '<img src="images/photo.png">'));
    await assert.rejects(resolveDeployPlan(entry, {}), (error: Error) =>
      error.message.includes("dedicated folder") && error.message.includes("index.html") && error.message.includes("blueprint deploy <folder>"));
    await writeFile(entry, html.replace("Ready", '<img src="file:///private/photo.png">'));
    await assert.rejects(resolveDeployPlan(entry, {}), /contains file:\/\/ URLs/);
  });

  await t.test("reports missing and outdated Wrangler with portable install guidance", async () => {
    await rm(executable);
    await assert.rejects(main(["deploy", site]), /npm install -g wrangler/);
    await installWrangler();
    process.env.BLUEPRINT_TEST_FAULT = "outdated";
    await assert.rejects(main(["deploy", site]), /npm install -g wrangler/);
    delete process.env.BLUEPRINT_TEST_FAULT;
  });

  await t.test("reports browser and headless authentication paths for whoami and deploy failures", async () => {
    for (const fault of ["whoami-exit", "logged-out", "deploy-auth"]) {
      process.env.BLUEPRINT_TEST_FAULT = fault;
      await assert.rejects(main(["deploy", site]), (error: Error) =>
        error.message.includes("wrangler login") && error.message.includes("CLOUDFLARE_API_TOKEN"));
    }
    delete process.env.BLUEPRINT_TEST_FAULT;
  });

  await t.test("preserves deploy diagnostics and points missing subdomains to Workers onboarding", async () => {
    for (const fault of ["subdomain", "10063"]) {
      process.env.BLUEPRINT_TEST_FAULT = fault;
      const diagnostics = await capture(async () => {
        await assert.rejects(main(["deploy", site]), (error: Error) =>
          error.message.includes("https://dash.cloudflare.com/?to=/:account/workers-and-pages") && error.message.includes("workers.dev subdomain"));
      }, process.stderr);
      assert.ok(diagnostics.includes(fault === "subdomain" ? "Register a workers.dev subdomain" : "API error [code: 10063]"));
    }
    process.env.BLUEPRINT_TEST_FAULT = "deploy-other";
    await assert.rejects(main(["deploy", site]), /wrangler exited with 1/);
    delete process.env.BLUEPRINT_TEST_FAULT;
  });

  await t.test("uses PATH before an ancestor node_modules/.bin fallback, including staged deployment subprocesses", async () => {
    const workspace = path.join(directory, "local-wrangler");
    const nested = path.join(workspace, "nested");
    await mkdir(nested, { recursive: true });
    await writeFile(path.join(workspace, "package.json"), "{}");
    const local = path.join(workspace, "node_modules", ".bin", "wrangler");
    await installWrangler(local);
    await writeFile(local, fakeWrangler.replace('"4.105.0"', '"3.99.0"'));
    process.chdir(nested);
    try {
      process.env.PATH = path.relative(nested, bin);
      await capture(() => main(["deploy", site]));
      process.env.PATH = bin;
      await rm(executable);
      await assert.rejects(main(["deploy", site]), /Wrangler 4\+/i);
      await installWrangler(local);
      await capture(() => main(["deploy", site]));
      await installWrangler();
    } finally {
      process.chdir(originalCwd);
    }
  });

  await t.test("does not execute an ancestor fallback outside the project or with unsafe write permissions", async () => {
    const shared = path.join(directory, "shared");
    const project = path.join(shared, "victim");
    const nested = path.join(project, "nested");
    await mkdir(nested, { recursive: true });
    await writeFile(path.join(project, "package.json"), "{}");
    const planted = path.join(shared, "node_modules", ".bin", "wrangler");
    await installWrangler(planted);
    await chmod(shared, 0o777);
    await rm(executable);
    const before = await readFile(process.env.BLUEPRINT_TEST_CALLS!, "utf8");
    process.chdir(nested);
    try {
      await assert.rejects(main(["deploy", site]), /Wrangler 4\+/);
      assert.equal(await readFile(process.env.BLUEPRINT_TEST_CALLS!, "utf8"), before);
      const local = path.join(project, "node_modules", ".bin", "wrangler");
      await installWrangler(local);
      await chmod(path.dirname(local), 0o777);
      await assert.rejects(main(["deploy", site]), /Wrangler 4\+/);
      assert.equal(await readFile(process.env.BLUEPRINT_TEST_CALLS!, "utf8"), before);
      await chmod(path.dirname(local), 0o755);
      await chmod(local, 0o777);
      await assert.rejects(main(["deploy", site]), /Wrangler 4\+/);
      assert.equal(await readFile(process.env.BLUEPRINT_TEST_CALLS!, "utf8"), before);
      await chmod(local, 0o755);
      await capture(() => main(["deploy", site]));
    } finally {
      process.chdir(originalCwd);
      await chmod(shared, 0o755);
    }
  });
});
