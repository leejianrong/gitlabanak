import { expect, test } from "vitest";
import { match } from "./routes";

test("match maps paths to screens", () => {
  expect(match("/")).toEqual({ name: "home" });
  expect(match("/projects/7")).toEqual({ name: "project", id: 7 });
  expect(match("/projects/7/")).toEqual({ name: "project", id: 7 });
  expect(match("/projects/seven")).toEqual({ name: "notfound" });
  expect(match("/elsewhere")).toEqual({ name: "notfound" });
});
