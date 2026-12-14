import { describe, it, expect } from "vitest";
import { safeRedirect } from "./safeRedirect";

describe("safeRedirect", () => {
  it.each([
    "/",
    "/raffles/123",
    "/raffles/123?tab=chat#top",
    "/login?redirect=%2Fraffles",
  ])("allows %s", (v) => expect(safeRedirect(v)).toBe(v));

  it.each([
    null,
    undefined,
    "",
    "raffles/1",
    "//evil.com",
    "///evil.com",
    "/\\evil.com",
    "\\\\evil.com",
    "/foo\\bar",
    "https://evil.com",
    "http://evil.com/x",
    "javascript:alert(1)",
    "data:text/html,x",
    "/javascript:alert(1)",
    "/\tevil.com",
    "/\nfoo",
    "/%5cevil.com",
    "/%2Fevil.com",
    " /foo",
  ])("rejects %j", (v) => expect(safeRedirect(v as string)).toBe("/"));

  it("uses custom fallback", () => {
    expect(safeRedirect("//x", "/home")).toBe("/home");
  });
});

describe("safeRedirect: additional bypass attempts", () => {
  it.each([
    "/%5Cevil.com", // upper-case encoded backslash
    "/%5cevil.com",
    "/%2F/evil.com",
    "/%2f%2fevil.com",
    "/%2F%2Fevil.com",
    "/\t/evil.com", // browsers strip tabs/newlines inside URLs -> "//evil.com"
    "/\n/evil.com",
    "/\r/evil.com",
    "/\r\n/evil.com",
    "/\u0000/evil.com",
    "/\u001f/evil.com",
    "/\u007f/evil.com",
    "\t//evil.com",
    "\n//evil.com",
    " //evil.com",
    " /foo", // NBSP prefix
    " /foo",
    "﻿/foo", // BOM
    "／／evil.com", // full-width solidus
    "／evil.com",
    "∕∕evil.com", // division slash
    "/\\/evil.com",
    "\\/evil.com",
    "/\\\\evil.com",
    "HTTPS://evil.com",
    "  https://evil.com",
    "JaVaScRiPt:alert(1)",
    "vbscript:msgbox(1)",
    "data:text/html;base64,PHNjcmlwdD4=",
    "file:///etc/passwd",
    "//\\evil.com",
    "///\\evil.com",
    "/javascript:alert(1)",
    "//javascript:alert(1)",
    "/JAVASCRIPT:alert(1)",
    "/ftp://evil.com",
    "/https://evil.com", // scheme-looking token directly after the slash
    "evil.com",
    "?next=/foo",
    "#/foo",
    ".",
    "..",
    "./foo",
  ])("rejects %j", (v) => expect(safeRedirect(v)).toBe("/"));

  it.each([
    "/a/b/c",
    "/a?redirect=https://evil.com", // scheme only inside the query
    "/a#https://evil.com",
    "/a/https://not-a-scheme-at-start",
    "/search?q=%2F%2Fevil.com",
    "/%D1%80%D0%B0%D1%84%D0%BB/1", // percent-encoded unicode path
    "/раффл/1",
    "/?x=1",
    "/#frag",
    "/a%20b",
  ])("allows %j", (v) => expect(safeRedirect(v)).toBe(v));

  it("falls back for non-string input types", () => {
    for (const v of [0, 1, {}, [], true, NaN, () => "/"] as unknown[]) {
      expect(safeRedirect(v as string)).toBe("/");
    }
  });

  it("honors custom fallback for every rejection path", () => {
    for (const v of [null, "", "//x", "/\\x", "https://x", "/\t/x", "/%2fx"]) {
      expect(safeRedirect(v as string, "/home")).toBe("/home");
    }
  });

  it("is idempotent for safe results", () => {
    for (const v of ["/a", "/a?b=1#c", "//x", "https://x"]) {
      const once = safeRedirect(v);
      expect(safeRedirect(once)).toBe(once);
    }
  });

  it("never returns a value that parses as cross-origin against a base", () => {
    const base = "https://app.example";
    const attempts = [
      "//evil.com", "/\\evil.com", "/\t/evil.com", "/%2f%2fevil.com", "https://evil.com",
      "javascript:alert(1)", "\\\\evil.com", "/\n/evil.com", "////evil.com", "/@evil.com", "/.evil.com",
    ];
    for (const a of attempts) {
      const out = safeRedirect(a);
      expect(new URL(out, base).origin).toBe(base);
    }
  });
});
