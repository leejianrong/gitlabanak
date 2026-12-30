import { ownDestination } from "./routes";

/** A path-based router with no library: the current path and query, and navigation that keeps history. */
class Router {
  path = $state(location.pathname);
  search = $state(location.search);

  constructor() {
    addEventListener("popstate", () => this.sync());
    // links to our own pages change the page without a reload
    addEventListener("click", (e) => {
      const a = (e.target as Element | null)?.closest("a");
      if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || a.target) return;
      const to = ownDestination(a.href, location.href);
      if (to === null) return;
      e.preventDefault();
      this.go(to);
    });
  }

  private sync() {
    this.path = location.pathname;
    this.search = location.search;
  }

  go(to: string) {
    if (to !== location.pathname + location.search) history.pushState(null, "", to);
    this.sync();
  }
}

export const router = new Router();
