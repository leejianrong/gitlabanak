import { expect, test } from "vitest";
import { blobLink, commitLink, commitsLink, match, treeLink } from "./routes";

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
