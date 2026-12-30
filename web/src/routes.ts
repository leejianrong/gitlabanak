export type Route =
  | { name: "home" }
  | { name: "project"; id: number }
  | { name: "tree"; id: number; ref: string; path: string }
  | { name: "blob"; id: number; ref: string; path: string }
  | { name: "notfound" };

/** Maps a path and query to a screen. A ref or path rides in the query because refs contain slashes. */
export function match(path: string, search = ""): Route {
  const p = path.length > 1 ? path.replace(/\/+$/, "") : path;
  if (p === "/") return { name: "home" };
  const m = /^\/projects\/(\d+)(?:\/(tree|blob))?$/.exec(p);
  if (!m) return { name: "notfound" };
  const id = Number(m[1]);
  if (!m[2]) return { name: "project", id };
  const q = new URLSearchParams(search);
  return { name: m[2] as "tree" | "blob", id, ref: q.get("ref") ?? "", path: q.get("path") ?? "" };
}

export function treeLink(id: number, ref: string, path = ""): string {
  return `/projects/${id}/tree?${new URLSearchParams({ ref, ...(path && { path }) })}`;
}

export function blobLink(id: number, ref: string, path: string): string {
  return `/projects/${id}/blob?${new URLSearchParams({ ref, path })}`;
}
