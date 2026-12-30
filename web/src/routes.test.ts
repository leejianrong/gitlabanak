import { expect, test } from "vitest";
import { ownDestination, pageTitle, blobLink, commitLink, commitsLink, jobLink, match, mrLink, mrsLink, newMrLink, pipelineLink, pipelinesLink, treeLink } from "./routes";

test("match maps paths to screens", () => {
  expect(match("/")).toEqual({ name: "home" });
  expect(match("/projects/7")).toEqual({ name: "project", id: 7 });
  expect(match("/projects/7/")).toEqual({ name: "project", id: 7 });
  expect(match("/projects/seven")).toEqual({ name: "notfound" });
  expect(match("/elsewhere")).toEqual({ name: "notfound" });
});

test("refs with slashes and paths survive a round trip through a link", () => {
  const link = blobLink(7, "feature/x y", "src/a b.go");
  const [path, search] = link.split("?");
  expect(match(path, "?" + search)).toEqual({ name: "blob", id: 7, ref: "feature/x y", path: "src/a b.go" });
  const dir = treeLink(7, "main").split("?");
  expect(match(dir[0], "?" + dir[1])).toEqual({ name: "tree", id: 7, ref: "main", path: "" });
});

test("commit routes round-trip", () => {
  const list = commitsLink(7, "feature/x", 3).split("?");
  expect(match(list[0], "?" + list[1])).toEqual({ name: "commits", id: 7, ref: "feature/x", page: 3 });
  expect(match("/projects/7/commits", "?ref=main&page=0")).toEqual({ name: "commits", id: 7, ref: "main", page: 1 });
  const one = commitLink(7, "abc123").split("?");
  expect(match(one[0], "?" + one[1])).toEqual({ name: "commit", id: 7, sha: "abc123" });
});

test("pipeline and job routes round-trip", () => {
  expect(match(pipelinesLink(7, 2).split("?")[0], "?page=2")).toEqual({ name: "pipelines", id: 7, page: 2 });
  expect(match(pipelinesLink(7))).toEqual({ name: "pipelines", id: 7, page: 1 });
  expect(match(pipelineLink(7, 12))).toEqual({ name: "pipeline", id: 7, pid: 12 });
  expect(match(jobLink(7, 30))).toEqual({ name: "job", id: 7, jid: 30 });
  expect(match("/projects/7/jobs/x")).toEqual({ name: "notfound" });
});

test("merge request routes", () => {
  expect(match(mrsLink(7))).toEqual({ name: "mrs", id: 7, state: "opened" });
  expect(match("/projects/7/merge_requests", "?state=merged")).toEqual({ name: "mrs", id: 7, state: "merged" });
  expect(match("/projects/7/merge_requests", "?state=bogus")).toEqual({ name: "mrs", id: 7, state: "opened" });
  expect(match(mrLink(7, 3))).toEqual({ name: "mr", id: 7, iid: 3 });
  expect(match(newMrLink(7))).toEqual({ name: "newmr", id: 7 });
});

test("token and admin routes", () => {
  expect(match("/tokens")).toEqual({ name: "tokens" });
  expect(match("/admin/audit", "?page=3")).toEqual({ name: "admin", page: "audit", n: 3 });
  expect(match("/admin/users")).toEqual({ name: "admin", page: "users", n: 1 });
  expect(match("/admin/other")).toEqual({ name: "notfound" });
});

test("every screen has a title", () => {
  expect(pageTitle(match("/"))).toBe("Projects · GitLabAnak");
  expect(pageTitle(match("/nowhere"))).toBe("Not found · GitLabAnak");
});

test("ownDestination leaves fragments, files and other sites to the browser", () => {
  const here = "https://git.example.com/projects/7?x=1";
  expect(ownDestination("/projects/8?ref=main", here)).toBe("/projects/8?ref=main");
  expect(ownDestination("#main", here)).toBeNull();
  expect(ownDestination("https://elsewhere.example/", here)).toBeNull();
  expect(ownDestination("/api/v4/projects/7/repository/files/a/raw?ref=main", here)).toBeNull();
});

test("project creation, group and member routes", () => {
  expect(match("/projects/new")).toEqual({ name: "newproject", namespace: 0 });
  expect(match("/projects/new", "?namespace=4")).toEqual({ name: "newproject", namespace: 4 });
  expect(match("/groups")).toEqual({ name: "groups" });
  expect(match("/groups/4")).toEqual({ name: "group", id: 4 });
  expect(match("/projects/7/members")).toEqual({ name: "members", id: 7 });
  expect(match("/projects/7/protected_branches")).toEqual({ name: "protected", id: 7 });
});
