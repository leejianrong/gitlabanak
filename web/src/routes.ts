export type Route =
  | { name: "home" }
  | { name: "project"; id: number }
  | { name: "tree"; id: number; ref: string; path: string }
  | { name: "blob"; id: number; ref: string; path: string }
  | { name: "commits"; id: number; ref: string; page: number }
  | { name: "commit"; id: number; sha: string }
  | { name: "pipelines"; id: number; page: number }
  | { name: "pipeline"; id: number; pid: number }
  | { name: "job"; id: number; jid: number }
  | { name: "mrs"; id: number; state: string }
  | { name: "mr"; id: number; iid: number }
  | { name: "newmr"; id: number }
  | { name: "tokens" }
  | { name: "admin"; page: "users" | "runners" | "audit"; n: number }
  | { name: "newproject"; namespace: number }
  | { name: "groups" }
  | { name: "group"; id: number }
  | { name: "members"; id: number }
  | { name: "protected"; id: number }
  | { name: "notfound" };

/** Maps a path and query to a screen. A ref or path rides in the query because refs contain slashes. */
export function match(path: string, search = ""): Route {
  const p = path.length > 1 ? path.replace(/\/+$/, "") : path;
  if (p === "/") return { name: "home" };
  if (p === "/tokens") return { name: "tokens" };
  if (p === "/projects/new") return { name: "newproject", namespace: Number(new URLSearchParams(search).get("namespace")) || 0 };
  if (p === "/groups") return { name: "groups" };
  const gr = /^\/groups\/(\d+)$/.exec(p);
  if (gr) return { name: "group", id: Number(gr[1]) };
  const pb = /^\/projects\/(\d+)\/protected_branches$/.exec(p);
  if (pb) return { name: "protected", id: Number(pb[1]) };
  const pm = /^\/projects\/(\d+)\/members$/.exec(p);
  if (pm) return { name: "members", id: Number(pm[1]) };
  const a = /^\/admin\/(users|runners|audit)$/.exec(p);
  if (a) return { name: "admin", page: a[1] as "users" | "runners" | "audit", n: Math.max(1, Number(new URLSearchParams(search).get("page")) || 1) };
  const r = /^\/projects\/(\d+)\/merge_requests(?:\/(new|\d+))?$/.exec(p);
  if (r) {
    const id = Number(r[1]);
    if (!r[2]) return { name: "mrs", id, state: new URLSearchParams(search).get("state") === "merged" ? "merged" : new URLSearchParams(search).get("state") === "closed" ? "closed" : "opened" };
    return r[2] === "new" ? { name: "newmr", id } : { name: "mr", id, iid: Number(r[2]) };
  }
  const n = /^\/projects\/(\d+)\/(pipelines|jobs)\/(\d+)$/.exec(p);
  if (n) return n[2] === "jobs" ? { name: "job", id: Number(n[1]), jid: Number(n[3]) } : { name: "pipeline", id: Number(n[1]), pid: Number(n[3]) };
  const m = /^\/projects\/(\d+)(?:\/(tree|blob|commits|commit|pipelines))?$/.exec(p);
  if (!m) return { name: "notfound" };
  const id = Number(m[1]);
  if (!m[2]) return { name: "project", id };
  const q = new URLSearchParams(search);
  if (m[2] === "pipelines") return { name: "pipelines", id, page: Math.max(1, Number(q.get("page")) || 1) };
  if (m[2] === "commits") return { name: "commits", id, ref: q.get("ref") ?? "", page: Math.max(1, Number(q.get("page")) || 1) };
  if (m[2] === "commit") return { name: "commit", id, sha: q.get("sha") ?? "" };
  return { name: m[2] as "tree" | "blob", id, ref: q.get("ref") ?? "", path: q.get("path") ?? "" };
}

export function treeLink(id: number, ref: string, path = ""): string {
  return `/projects/${id}/tree?${new URLSearchParams({ ref, ...(path && { path }) })}`;
}

export function blobLink(id: number, ref: string, path: string): string {
  return `/projects/${id}/blob?${new URLSearchParams({ ref, path })}`;
}

export function commitsLink(id: number, ref: string, page = 1): string {
  return `/projects/${id}/commits?${new URLSearchParams({ ref, ...(page > 1 && { page: String(page) }) })}`;
}

export function commitLink(id: number, sha: string): string {
  return `/projects/${id}/commit?${new URLSearchParams({ sha })}`;
}

export const pipelinesLink = (id: number, page = 1) => `/projects/${id}/pipelines${page > 1 ? `?page=${page}` : ""}`;
export const pipelineLink = (id: number, pid: number) => `/projects/${id}/pipelines/${pid}`;
export const jobLink = (id: number, jid: number) => `/projects/${id}/jobs/${jid}`;

export const mrsLink = (id: number, state = "opened") => `/projects/${id}/merge_requests${state === "opened" ? "" : `?state=${state}`}`;
export const mrLink = (id: number, iid: number) => `/projects/${id}/merge_requests/${iid}`;
export const newMrLink = (id: number) => `/projects/${id}/merge_requests/new`;

const titles: Record<Route["name"], string> = {
  home: "Projects",
  project: "Project",
  tree: "Files",
  blob: "File",
  commits: "Commits",
  commit: "Commit",
  pipelines: "Pipelines",
  pipeline: "Pipeline",
  job: "Job",
  mrs: "Merge requests",
  mr: "Merge request",
  newmr: "New merge request",
  tokens: "Tokens and keys",
  newproject: "New project",
  groups: "Groups",
  group: "Group",
  members: "Project members",
  protected: "Protected branches",
  admin: "Administration",
  notfound: "Not found",
};

/** The browser tab and screen-reader title for a screen. */
export const pageTitle = (r: Route): string => `${titles[r.name]} · GitLabAnak`;

/**
 * The in-app destination for a clicked link, or null when the browser should handle it:
 * another origin, a download or raw file under /api, or a #fragment on the current page (the skip link).
 */
export function ownDestination(href: string, current: string): string | null {
  const to = new URL(href, current);
  const here = new URL(current);
  if (to.origin !== here.origin || to.pathname.startsWith("/api/")) return null;
  if (to.hash && to.pathname === here.pathname && to.search === here.search) return null;
  return to.pathname + to.search;
}
