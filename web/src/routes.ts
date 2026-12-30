export type Route =
  | { name: "home" }
  | { name: "project"; id: number }
  | { name: "tree"; id: number; ref: string; path: string }
  | { name: "blob"; id: number; ref: string; path: string }
  | { name: "commits"; id: number; ref: string; page: number }
  | { name: "commit"; id: number; sha: string }
  | { name: "notfound" };

/** Maps a path and query to a screen. A ref or path rides in the query because refs contain slashes. */
export function match(path: string, search = ""): Route {
  const p = path.length > 1 ? path.replace(/\/+$/, "") : path;
  if (p === "/") return { name: "home" };
  const m = /^\/projects\/(\d+)(?:\/(tree|blob|commits|commit))?$/.exec(p);
  if (!m) return { name: "notfound" };
  const id = Number(m[1]);
  if (!m[2]) return { name: "project", id };
  const q = new URLSearchParams(search);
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
