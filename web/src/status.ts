/** A short mark for a pipeline or job status, so colour is never the only signal. */
export function statusMark(status: string): string {
  switch (status) {
    case "success":
      return "✔ passed";
    case "failed":
      return "✘ failed";
    case "running":
      return "▶ running";
    case "pending":
    case "created":
      return "… " + status;
    case "canceled":
      return "⊘ canceled";
    case "skipped":
      return "↷ skipped";
    default:
      return status;
  }
}

/** A running or waiting job still has output to come. */
export const isLive = (status: string): boolean => status === "running" || status === "pending" || status === "created";

/** Reporter is 20, developer 30: the level that may retry and cancel. */
export const canRun = (accessLevel: number | undefined): boolean => (accessLevel ?? 0) >= 30;

/** Jobs grouped by stage, stages in the order they first appear. */
export function byStage<T extends { stage: string }>(jobs: T[]): { stage: string; jobs: T[] }[] {
  const out: { stage: string; jobs: T[] }[] = [];
  for (const j of jobs) {
    const g = out.find((s) => s.stage === j.stage);
    if (g) g.jobs.push(j);
    else out.push({ stage: j.stage, jobs: [j] });
  }
  return out;
}

export const roles = [
  { level: 10, name: "Guest" },
  { level: 20, name: "Reporter" },
  { level: 30, name: "Developer" },
  { level: 40, name: "Maintainer" },
  { level: 50, name: "Owner" },
];

export const roleName = (level: number): string => roles.find((r) => r.level === level)?.name ?? String(level);

/** Who may push or merge on a protected branch: 0 is no one. */
export const branchLevels = [
  { level: 40, name: "Maintainers" },
  { level: 30, name: "Developers + Maintainers" },
  { level: 0, name: "No one" },
];
