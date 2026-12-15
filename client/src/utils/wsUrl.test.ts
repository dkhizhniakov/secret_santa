import { describe, it, expect } from "vitest";
import { buildWsUrl } from "./wsUrl";

const https = { protocol: "https:", host: "santa.dkweb.net" };
const http = { protocol: "http:", host: "localhost:3000" };

describe("buildWsUrl", () => {
  it("uses wss for relative /api on https", () => {
    expect(buildWsUrl("/api", https, "r1", "tok")).toBe(
      "wss://santa.dkweb.net/api/raffles/r1/chat/ws?token=tok"
    );
  });
  it("uses ws for relative /api on http", () => {
    expect(buildWsUrl("/api", http, "r1", "tok")).toBe(
      "ws://localhost:3000/api/raffles/r1/chat/ws?token=tok"
    );
  });
  it("defaults to /api when apiUrl is empty/undefined", () => {
    expect(buildWsUrl(undefined, https, "r1", "t")).toBe(
      "wss://santa.dkweb.net/api/raffles/r1/chat/ws?token=t"
    );
    expect(buildWsUrl("", http, "r1", "t")).toContain("ws://localhost:3000/api/");
  });
  it("follows scheme of absolute API URL regardless of page protocol", () => {
    expect(buildWsUrl("http://localhost:8080/api", https, "r1", "t")).toBe(
      "ws://localhost:8080/api/raffles/r1/chat/ws?token=t"
    );
    expect(buildWsUrl("https://api.example.com/api", http, "r1", "t")).toBe(
      "wss://api.example.com/api/raffles/r1/chat/ws?token=t"
    );
  });
  it("strips trailing slashes", () => {
    expect(buildWsUrl("/api///", https, "r1", "t")).toBe(
      "wss://santa.dkweb.net/api/raffles/r1/chat/ws?token=t"
    );
  });
  it("encodes the token and raffle id", () => {
    const url = buildWsUrl("/api", https, "a/b", "a b&c=d+e");
    expect(url).toContain("/raffles/a%2Fb/");
    expect(url).toContain("token=a%20b%26c%3Dd%2Be");
  });
  it("supports a custom path", () => {
    expect(buildWsUrl("/api", https, "r1", "t", "/other/ws")).toBe(
      "wss://santa.dkweb.net/api/raffles/r1/other/ws?token=t"
    );
  });
});
