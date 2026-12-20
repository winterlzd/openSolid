import { describe, expect, test } from "bun:test";
import { parseWindowsPlatformVersion } from "../src/windows_ui";

describe("parseWindowsPlatformVersion", () => {
  test("detects Windows 10 without system backdrop", () => {
    expect(parseWindowsPlatformVersion("10.0.0")).toEqual({
      generation: "10",
      supportsBackdrop: false,
    });
    expect(parseWindowsPlatformVersion("8.0.0")).toEqual({
      generation: "10",
      supportsBackdrop: false,
    });
    expect(parseWindowsPlatformVersion("1.0.0")).toEqual({
      generation: "10",
      supportsBackdrop: false,
    });
  });

  test("detects Windows 11 21H2 (major 13) without DWMWA_SYSTEMBACKDROP_TYPE", () => {
    expect(parseWindowsPlatformVersion("13.0.0")).toEqual({
      generation: "11",
      supportsBackdrop: false,
    });
    expect(parseWindowsPlatformVersion("14.0.0")).toEqual({
      generation: "11",
      supportsBackdrop: false,
    });
  });

  test("detects Windows 11 22H2+ (major >= 15) with Acrylic backdrop", () => {
    expect(parseWindowsPlatformVersion("15.0.0")).toEqual({
      generation: "11",
      supportsBackdrop: true,
    });
    expect(parseWindowsPlatformVersion("19.0.0")).toEqual({
      generation: "11",
      supportsBackdrop: true,
    });
  });

  test("falls back gracefully on empty or malformed versions", () => {
    expect(parseWindowsPlatformVersion("")).toEqual({
      generation: "11",
      supportsBackdrop: true,
    });
    expect(parseWindowsPlatformVersion(undefined)).toEqual({
      generation: "11",
      supportsBackdrop: true,
    });
  });
});
