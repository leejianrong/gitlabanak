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
      const url = new URL(a.href, location.href);
      if (url.origin !== location.origin) return;
      e.preventDefault();
      this.go(url.pathname + url.search);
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
