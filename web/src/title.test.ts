import { expect, test } from "vitest";
import { title } from "./title";

test("title names the product and version", () => {
  expect(title("0.6.0")).toBe("GitLabAnak 0.6.0");
});
