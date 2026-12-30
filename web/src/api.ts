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

export interface Client {
  get<T>(path: string): Promise<T>;
  send<T>(method: "POST" | "PUT" | "DELETE", path: string, body?: unknown): Promise<T>;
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
    return json as T;
  }
  return { get: (path) => request("GET", path), send: (method, path, body) => request(method, path, body) };
}
