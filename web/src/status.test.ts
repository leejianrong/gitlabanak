import { expect, test } from "vitest";
import { byStage, canRun, isLive, statusMark } from "./status";

test("status marks say more than colour", () => {
  expect(statusMark("success")).toBe("✔ passed");
  expect(statusMark("failed")).toBe("✘ failed");
  expect(statusMark("weird")).toBe("weird");
});

test("only running and waiting jobs are live", () => {
  expect(["running", "pending", "created"].every(isLive)).toBe(true);
  expect(["success", "failed", "canceled", "skipped", "manual"].some(isLive)).toBe(false);
});

test("a developer, not a reporter, may retry and cancel", () => {
  expect(canRun(30)).toBe(true);
  expect(canRun(50)).toBe(true);
  expect(canRun(20)).toBe(false);
  expect(canRun(undefined)).toBe(false);
});

test("byStage keeps the order stages first appear in", () => {
  const g = byStage([
    { stage: "build", n: 1 },
    { stage: "test", n: 2 },
    { stage: "build", n: 3 },
  ]);
  expect(g.map((s) => [s.stage, s.jobs.map((j) => j.n)])).toEqual([
    ["build", [1, 3]],
    ["test", [2]],
  ]);
});
