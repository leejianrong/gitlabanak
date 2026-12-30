/** A path-based router with no library: the current path, and navigation that keeps history. */
class Router {
  path = $state(location.pathname);

  constructor() {
    addEventListener("popstate", () => (this.path = location.pathname));
    // links to our own pages change the path without a reload
    addEventListener("click", (e) => {
      const a = (e.target as Element | null)?.closest("a");
      if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || a.target) return;
      const url = new URL(a.href, location.href);
      if (url.origin !== location.origin) return;
      e.preventDefault();
      this.go(url.pathname);
    });
  }

  go(path: string) {
    if (path !== this.path) history.pushState(null, "", path);
    this.path = path;
  }
}

export const router = new Router();
