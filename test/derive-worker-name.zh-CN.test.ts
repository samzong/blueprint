import assert from "node:assert/strict";
import { mkdir, mkdtemp, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import { deriveWorkerName } from "../src/deploy-plan.ts";

test("derives deterministic non-colliding Worker names for Chinese directories", async (t) => {
  const workspace = await mkdtemp(path.join(os.tmpdir(), "blueprint-cjk-worker-"));
  t.after(() => rm(workspace, { force: true, recursive: true }));

  const standalone = path.join(workspace, "融资计划书");
  await mkdir(standalone, { recursive: true });
  const standaloneName = await deriveWorkerName(standalone, "融资计划书", true);
  assert.match(standaloneName, /^artifact-[a-f0-9]{8}$/);
  assert.equal(await deriveWorkerName(standalone, "融资计划书", true), standaloneName);

  const repo = path.join(workspace, "blueprint");
  await mkdir(path.join(repo, ".git"), { recursive: true });
  const pitchDir = path.join(repo, ".local", "融资计划书");
  const reviewDir = path.join(repo, ".local", "竞品分析");
  await mkdir(pitchDir, { recursive: true });
  await mkdir(reviewDir, { recursive: true });

  const pitchName = await deriveWorkerName(pitchDir, "融资计划书", true);
  const reviewName = await deriveWorkerName(reviewDir, "竞品分析", true);
  assert.match(pitchName, /^blueprint-artifact-[a-f0-9]{8}$/);
  assert.match(reviewName, /^blueprint-artifact-[a-f0-9]{8}$/);
  assert.notEqual(pitchName, reviewName);

  const mixedA = await deriveWorkerName(standalone, "2026-融资", true);
  const mixedB = await deriveWorkerName(standalone, "2026-汇报", true);
  assert.match(mixedA, /^2026-[a-f0-9]{8}$/);
  assert.match(mixedB, /^2026-[a-f0-9]{8}$/);
  assert.notEqual(mixedA, mixedB);

  await assert.rejects(deriveWorkerName(standalone, "---", true), /cannot derive a Worker name/);
});
