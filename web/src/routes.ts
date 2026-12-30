export type Route = { name: "home" } | { name: "project"; id: number } | { name: "notfound" };

/** Maps a path to a screen. Paths with a trailing slash mean the same as without. */
export function match(path: string): Route {
  const p = path.length > 1 ? path.replace(/\/+$/, "") : path;
  if (p === "/") return { name: "home" };
  const m = /^\/projects\/(\d+)$/.exec(p);
  if (m) return { name: "project", id: Number(m[1]) };
  return { name: "notfound" };
}
