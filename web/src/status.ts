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
