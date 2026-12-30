// The only place the UI talks to the server. It speaks the GitLab v4 API with the session cookie.

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

/** GitLab errors come as {message: "text"}, {message: {field: ["text"]}} or {error: "text"}. */
export function errorMessage(body: unknown, status: number): string {
  const b = body as { message?: unknown; error?: unknown } | null;
  const m = b?.message ?? b?.error;
  if (typeof m === "string") return m;
  if (m && typeof m === "object") {
    return Object.entries(m)
      .map(([field, text]) => `${field} ${Array.isArray(text) ? text.join(", ") : String(text)}`)
      .join("; ");
  }
  return `Request failed (${status})`;
}

export interface Page<T> {
  items: T[];
  /** the next page number from X-Next-Page, or null on the last page */
  next: number | null;
}

export interface Client {
  get<T>(path: string): Promise<T>;
  /** a plain-text body, such as a job trace */
  text(path: string): Promise<string>;
  page<T>(path: string): Promise<Page<T>>;
  send<T>(method: "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown): Promise<T>;
}

export interface Options {
  fetch?: typeof fetch;
  /** the CSRF token of the current session, sent on every write */
  csrf: () => string;
  /** called on a 401 from anything but the sign-in call itself */
  onUnauthorized: () => void;
}

export function createClient(opts: Options): Client {
  const doFetch = opts.fetch ?? fetch;
  async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
    return (await call<T>(method, path, body)).json;
  }
  async function call<T>(method: string, path: string, body?: unknown): Promise<{ json: T; resp: Response }> {
    const headers: Record<string, string> = {};
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (method !== "GET") headers["X-CSRF-Token"] = opts.csrf();
    const resp = await doFetch("/api/v4" + path, {
      method,
      headers,
      credentials: "same-origin",
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await resp.text();
    const json: unknown = text ? JSON.parse(text) : null;
    if (!resp.ok) {
      if (resp.status === 401 && path !== "/session") opts.onUnauthorized();
      throw new ApiError(resp.status, errorMessage(json, resp.status));
    }
    return { json: json as T, resp };
  }
  return {
    get: (path) => request("GET", path),
    text: async (path) => {
      const resp = await doFetch("/api/v4" + path, { credentials: "same-origin" });
      if (resp.status === 401) opts.onUnauthorized();
      if (!resp.ok) throw new ApiError(resp.status, errorMessage(await resp.json().catch(() => null), resp.status));
      return resp.text();
    },
    page: async <T>(path: string) => {
      const { json, resp } = await call<T[]>("GET", path);
      const next = Number(resp.headers.get("X-Next-Page"));
      return { items: json, next: next > 0 ? next : null };
    }, send: (method, path, body) => request(method, path, body),
  };
}
