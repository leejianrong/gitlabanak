import { expect, test } from "vitest";
import { decodeText, formatSize } from "./text";

const b64 = (bytes: number[]) => btoa(String.fromCharCode(...bytes));

test("decodeText reads UTF-8 and refuses binary", () => {
  expect(decodeText(b64([...new TextEncoder().encode("héllo ✓")]))).toBe("héllo ✓");
  expect(decodeText(b64([0x50, 0x4b, 0x00, 0x03]))).toBeNull(); // a NUL byte
  expect(decodeText(b64([0xff, 0xfe, 0x41]))).toBeNull(); // not UTF-8
});

test("formatSize", () => {
  expect(formatSize(12)).toBe("12 B");
  expect(formatSize(2048)).toBe("2.0 KiB");
  expect(formatSize(3 * 1024 * 1024)).toBe("3.0 MiB");
});
