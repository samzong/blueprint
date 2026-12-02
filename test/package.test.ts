import assert from "node:assert/strict";
import { execFile, spawnSync } from "node:child_process";
import { cp, mkdir, mkdtemp, readFile, readdir, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

const exec = promisify(execFile);
const repository = fileURLToPath(new URL("..", import.meta.url));

test("installs a runnable package with every preset and the bundled skill", { timeout: 30_000 }, async () => {
  const scratch = await mkdtemp(path.join(os.tmpdir(), "blueprint-package-"));
  await exec("npm", ["pack", "--pack-destination", scratch], { cwd: repository });
  const tarball = (await readdir(scratch)).find((entry) => entry.endsWith(".tgz"));
  assert.ok(tarball);

  const prefix = path.join(scratch, "install");
  await exec(
    "npm",
    ["install", "--ignore-scripts", "--no-audit", "--no-fund", "--prefix", prefix, path.join(scratch, tarball)],
    { cwd: repository },
  );

  const executable = path.join(prefix, "node_modules", ".bin", "blueprint");
  const { stdout: version } = await exec(executable, ["--version"], { cwd: scratch });
  const metadata: { version: string } = JSON.parse(await readFile(path.join(repository, "package.json"), "utf8"));
  assert.equal(version.trim(), `blueprint ${metadata.version}`);
  const alias = path.join(prefix, "node_modules", ".bin", "bp");
  const { stdout: aliasVersion } = await exec(alias, ["--version"], { cwd: scratch });
  assert.equal(aliasVersion.trim(), `blueprint ${metadata.version}`);

  const palettePass = spawnSync(executable, ["palette", "check", "#255387,#bf8832,#248164,#9572b1,#682122", "--mode", "light", "--json"], { cwd: scratch, encoding: "utf8" });
  assert.equal(palettePass.status, 0, palettePass.stderr);
  assert.equal(JSON.parse(palettePass.stdout).pass, true);
  const paletteFail = spawnSync(executable, ["palette", "check", "#243078,#c07818,#243079", "--mode", "light", "--json"], { cwd: scratch, encoding: "utf8" });
  assert.equal(paletteFail.status, 1, paletteFail.stderr);
  assert.equal(JSON.parse(paletteFail.stdout).pass, false);

  const { stdout: help, stderr: helpError } = await exec(executable, [], { cwd: scratch });
  assert.equal(helpError, "");
  assert.match(help, /^blueprint — agent-native web scaffolding\n\nUsage:\n  blueprint <command>/);
  assert.match(help, /\nPresets:\n  architecture, pitch, briefing, archive, slides/);
  assert.doesNotMatch(help, /\nOptions:/);

  const { stdout: createHelp, stderr: createHelpError } = await exec(executable, ["create", "--help"], {
    cwd: scratch,
  });
  assert.equal(createHelpError, "");
  assert.match(createHelp, /^Usage:\n  blueprint create <preset>/);
  assert.match(createHelp, /--output <file>/);

  for (const preset of ["architecture", "pitch", "briefing", "archive", "slides"]) {
    const project = path.join(scratch, preset);
    await cp(path.join(repository, "test", "fixtures", preset), project, { recursive: true });
    await exec(executable, ["create", preset, project], { cwd: scratch });
    await exec(executable, ["check", project], { cwd: scratch });
  }

  const progressProject = path.join(scratch, "progress");
  await exec(executable, ["create", "progress", progressProject], { cwd: scratch });
  const progressSource = path.join(progressProject, "src", "progress.json");
  const progressConfig = JSON.parse(await readFile(progressSource, "utf8"));
  progressConfig.goal = "Verify the installed package compiles changed JSON.";
  await writeFile(progressSource, JSON.stringify(progressConfig));
  await exec(executable, ["create", "progress", progressProject], { cwd: scratch });
  await exec(executable, ["check", progressProject], { cwd: scratch });
  assert.match(await readFile(path.join(progressProject, "index.html"), "utf8"), /Verify the installed package compiles changed JSON\./);

  const architectureProject = path.join(scratch, "architecture");
  await exec(executable, ["export", architectureProject, "--format", "svg"], { cwd: scratch });
  await exec(executable, ["export", architectureProject, "--format", "png"], { cwd: scratch });
  assert.match(await readFile(path.join(architectureProject, "architecture.svg"), "utf8"), /data-blueprint-diagram/);
  assert.deepEqual(
    [...(await readFile(path.join(architectureProject, "architecture.png"))).subarray(0, 8)],
    [137, 80, 78, 71, 13, 10, 26, 10],
  );

  for (const preset of ["html", "prototype-lite", "prototype-full", "dossier"]) {
    const project = path.join(scratch, preset);
    await exec(executable, ["create", preset, project], { cwd: scratch });
    assert.match(await readFile(path.join(project, "index.html"), "utf8"), /<html/);
  }

  assert.match(await readFile(path.join(scratch, "prototype-lite", "index.html"), "utf8"), /ReactDOM\.createRoot/);

  const { stdout: listOutput } = await exec(executable, ["list", "--root", scratch, "--json"], { cwd: scratch });
  const projects: Array<{ name: string; preset: string }> = JSON.parse(listOutput);
  assert.equal(projects.length, 10);
  assert.deepEqual(
    projects.map((project) => project.preset).sort(),
    ["architecture", "archive", "briefing", "dossier", "html", "pitch", "progress", "prototype-full", "prototype-lite", "slides"],
  );

  const paperMintProject = path.join(scratch, "slides-paper-mint");
  await cp(path.join(repository, "test", "fixtures", "slides"), paperMintProject, { recursive: true });
  const paperMintConfigPath = path.join(paperMintProject, "src", "slides.json");
  const paperMintConfig = JSON.parse(await readFile(paperMintConfigPath, "utf8"));
  paperMintConfig.theme = "paper-mint";
  await writeFile(paperMintConfigPath, JSON.stringify(paperMintConfig));
  await exec(executable, ["create", "slides", paperMintProject], { cwd: scratch });
  await exec(executable, ["check", paperMintProject], { cwd: scratch });
  assert.match(await readFile(path.join(paperMintProject, "index.html"), "utf8"), /data-blueprint-theme="paper-mint"/);

  const installHome = path.join(scratch, "home");
  const installEnv = { ...process.env, HOME: installHome };
  await exec(
    executable,
    ["skill", "install", "--scope", "user", "--agent", "codex", "--yes"],
    { cwd: scratch, env: installEnv },
  );
  const installedSkill = path.join(installHome, ".agents", "skills", "blueprint");
  const installedSkillText = await readFile(path.join(installedSkill, "SKILL.md"), "utf8");
  assert.match(installedSkillText, /^# blueprint$/m);
  assert.doesNotMatch(installedSkillText, /use Chinese with the user/i);
  assert.doesNotMatch(installedSkillText, /\/Volumes\/git\/scratch/);
  assert.match(installedSkillText, /\bbp\b/);
  assert.match(installedSkillText, /--public\b/);
  assert.match(installedSkillText, /--open\b/);
  const installedDifyTheme = await readFile(path.join(installedSkill, "references", "theme-dify-x.md"), "utf8");
  assert.doesNotMatch(installedDifyTheme, /Trust Center/);
  const installedUserThemes = await readFile(path.join(installedSkill, "references", "user-themes.md"), "utf8");
  for (const token of ["palettes", "surfaces", "text", "marks"]) {
    assert.match(installedUserThemes, new RegExp(`\\b${token}\\b`));
  }
  for (const filename of ["README.md", "README.zh-CN.md"]) {
    const readme = await readFile(path.join(repository, filename), "utf8");
    assert.match(readme, /@samzong\/blueprint/);
    assert.match(readme, /blueprint skill install --yes/);
    if (filename === "README.md") assert.doesNotMatch(readme, /\p{Script=Han}/u);
  }
  assert.match(await readFile(path.join(installedSkill, "references", "theme-paper-mint.md"), "utf8"), /^# Theme: paper-mint$/m);
  assert.match(await readFile(path.join(installedSkill, ".kitup.json"), "utf8"), /"appId": "blueprint"/);
  await exec(
    executable,
    ["skill", "install", "--scope", "user", "--agent", "codex", "--yes"],
    { cwd: scratch, env: installEnv },
  );

  const conflictHome = path.join(scratch, "conflict-home");
  const conflictSkill = path.join(conflictHome, ".agents", "skills", "blueprint");
  await mkdir(conflictSkill, { recursive: true });
  await writeFile(path.join(conflictSkill, "sentinel.txt"), "keep\n");
  await assert.rejects(
    exec(
      executable,
      ["skill", "install", "--scope", "user", "--agent", "codex", "--yes"],
      { cwd: scratch, env: { ...process.env, HOME: conflictHome } },
    ),
    /Installation has conflicts/,
  );
  assert.equal(await readFile(path.join(conflictSkill, "sentinel.txt"), "utf8"), "keep\n");

  assert.match(
    await readFile(
      path.join(prefix, "node_modules", "@samzong", "blueprint", "skill", "blueprint", "SKILL.md"),
      "utf8",
    ),
    /^# blueprint$/m,
  );
});
