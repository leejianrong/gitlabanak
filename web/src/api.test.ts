import { expect, test, vi } from "vitest";
import { ApiError, createClient, errorMessage } from "./api";

function reply(status: number, body: unknown): typeof fetch {
  return vi.fn(async () => new Response(body === null ? "" : JSON.stringify(body), { status })) as unknown as typeof fetch;
}

test("errorMessage reads GitLab's three error shapes", () => {
  expect(errorMessage({ message: "401 Unauthorized" }, 401)).toBe("401 Unauthorized");
  expect(errorMessage({ message: { username: ["has already been taken"] } }, 409)).toBe("username has already been taken");
  expect(errorMessage({ error: "insufficient_scope" }, 403)).toBe("insufficient_scope");
  expect(errorMessage(null, 502)).toBe("Request failed (502)");
});

test("a write carries the CSRF token and a read does not", async () => {
  const f = reply(200, {});
  const c = createClient({ fetch: f, csrf: () => "tok", onUnauthorized: () => {} });
  await c.get("/user");
  await c.send("POST", "/groups", { path: "acme" });
  const calls = (f as unknown as ReturnType<typeof vi.fn>).mock.calls;
  expect(calls[0][1].headers["X-CSRF-Token"]).toBeUndefined();
  expect(calls[1][1].headers["X-CSRF-Token"]).toBe("tok");
  expect(calls[1][1].body).toBe('{"path":"acme"}');
});

test("page reads X-Next-Page, and is null on the last page", async () => {
  const f = (next: string) =>
    vi.fn(async () => new Response("[1,2]", { status: 200, headers: { "X-Next-Page": next } })) as unknown as typeof fetch;
  const mk = (fn: typeof fetch) => createClient({ fetch: fn, csrf: () => "", onUnauthorized: () => {} });
  expect(await mk(f("3")).page("/x")).toEqual({ items: [1, 2], next: 3 });
  expect(await mk(f("")).page("/x")).toEqual({ items: [1, 2], next: null });
});

test("a 401 signs the page out, except from the sign-in call", async () => {
  const out = vi.fn();
  const c = createClient({ fetch: reply(401, { message: "401 Unauthorized" }), csrf: () => "", onUnauthorized: out });
  await expect(c.get("/user")).rejects.toBeInstanceOf(ApiError);
  expect(out).toHaveBeenCalledTimes(1);
  await expect(c.send("POST", "/session", {})).rejects.toThrow("401 Unauthorized");
  expect(out).toHaveBeenCalledTimes(1);
});
