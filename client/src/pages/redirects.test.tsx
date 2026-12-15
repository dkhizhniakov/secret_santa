import React from "react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, waitFor, cleanup, fireEvent, act } from "@testing-library/react";
import { MemoryRouter, Routes, Route, useLocation } from "react-router-dom";

const setToken = vi.fn(async (token: string) => {
  void token;
});
let authState = { isAuthenticated: false, loading: false };

vi.mock("../context/AuthContext", () => ({
  useAuth: () => ({ ...authState, setToken }),
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}));
const telegramLogin = vi.fn();
const vkLogin = vi.fn();
vi.mock("../services/api", () => ({
  telegramLogin: (...a: unknown[]) => telegramLogin(...a),
  vkLogin: (...a: unknown[]) => vkLogin(...a),
}));

import AuthCallback from "./AuthCallback";
import Login from "./Login";

const Probe = () => {
  const l = useLocation();
  return <div data-testid="loc">{l.pathname + l.search}</div>;
};

function renderAt(entry: string, element: React.ReactElement, path: string) {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <Routes>
        <Route path={path} element={element} />
        <Route path="*" element={<Probe />} />
      </Routes>
    </MemoryRouter>
  );
}

type TgUser = { id: number; first_name: string; auth_date: number; hash: string };
const tgCallback = () => (window as unknown as { onTelegramAuth?: (u: TgUser) => Promise<void> }).onTelegramAuth as (u: TgUser) => Promise<void>;

const landed = async () => (await screen.findByTestId("loc")).textContent;

beforeEach(() => {
  sessionStorage.clear();
  authState = { isAuthenticated: false, loading: false };
  setToken.mockClear();
  telegramLogin.mockReset();
  vkLogin.mockReset();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("AuthCallback redirect handling", () => {
  it.each([
    ["//evil.com", "/"],
    ["https://evil.com", "/"],
    ["/\\evil.com", "/"],
    ["javascript:alert(1)", "/"],
    ["/%2f%2fevil.com", "/"],
    ["/%5cevil.com", "/"],
  ])("ignores malicious ?redirect=%s", async (bad, expected) => {
    renderAt(`/auth/callback?token=t1&redirect=${encodeURIComponent(bad)}`, <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe(expected);
    expect(setToken).toHaveBeenCalledWith("t1");
  });

  it("follows a safe ?redirect", async () => {
    renderAt(`/auth/callback?token=t1&redirect=${encodeURIComponent("/raffles/42?tab=chat")}`, <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe("/raffles/42?tab=chat");
  });

  it("uses sessionStorage fallback through safeRedirect and clears it", async () => {
    sessionStorage.setItem("redirectAfterLogin", "https://evil.com/phish");
    renderAt("/auth/callback?token=t1", <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe("/");
    expect(sessionStorage.getItem("redirectAfterLogin")).toBeNull();
  });

  it("safe sessionStorage fallback is honoured", async () => {
    sessionStorage.setItem("redirectAfterLogin", "/join/abc");
    renderAt("/auth/callback?token=t1", <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe("/join/abc");
  });

  it("URL redirect param wins over sessionStorage", async () => {
    sessionStorage.setItem("redirectAfterLogin", "/from-storage");
    renderAt(`/auth/callback?token=t1&redirect=${encodeURIComponent("/from-url")}`, <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe("/from-url");
  });

  it("goes to /login?error=no_token without a token (and never calls setToken)", async () => {
    renderAt("/auth/callback", <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe("/login?error=no_token");
    expect(setToken).not.toHaveBeenCalled();
  });

  it("forwards provider error to /login", async () => {
    renderAt("/auth/callback?error=exchange_failed&token=ignored", <AuthCallback />, "/auth/callback");
    expect(await landed()).toBe("/login?error=exchange_failed");
    expect(setToken).not.toHaveBeenCalled();
  });
});

describe("Login redirect handling", () => {
  it("authenticated user with malicious stored redirect lands on /", async () => {
    authState = { isAuthenticated: true, loading: false };
    sessionStorage.setItem("redirectAfterLogin", "//evil.com");
    renderAt("/login", <Login />, "/login");
    expect(await landed()).toBe("/");
    expect(sessionStorage.getItem("redirectAfterLogin")).toBeNull();
  });

  it("authenticated user with safe stored redirect is sent there", async () => {
    authState = { isAuthenticated: true, loading: false };
    sessionStorage.setItem("redirectAfterLogin", "/raffles/7");
    renderAt("/login", <Login />, "/login");
    expect(await landed()).toBe("/raffles/7");
  });

  it("authenticated user without stored redirect lands on /", async () => {
    authState = { isAuthenticated: true, loading: false };
    renderAt("/login", <Login />, "/login");
    expect(await landed()).toBe("/");
  });

  it("Telegram callback sanitises the stored redirect", async () => {
    sessionStorage.setItem("redirectAfterLogin", "https://evil.com");
    telegramLogin.mockResolvedValue({ token: "tok" });
    renderAt("/login", <Login />, "/login");
    await waitFor(() => expect(typeof tgCallback()).toBe("function"));
    await act(async () => {
      await tgCallback()({ id: 1, first_name: "a", auth_date: 1, hash: "h" });
    });
    expect(setToken).toHaveBeenCalledWith("tok");
    expect(await landed()).toBe("/");
  });

  it("Telegram callback honours a safe stored redirect", async () => {
    sessionStorage.setItem("redirectAfterLogin", "/raffles/9");
    telegramLogin.mockResolvedValue({ token: "tok" });
    renderAt("/login", <Login />, "/login");
    await waitFor(() => expect(typeof tgCallback()).toBe("function"));
    await act(async () => {
      await tgCallback()({ id: 1, first_name: "a", auth_date: 1, hash: "h" });
    });
    expect(await landed()).toBe("/raffles/9");
  });

  it("Telegram failure goes to /login?error=telegram_failed", async () => {
    telegramLogin.mockRejectedValue(new Error("boom"));
    vi.spyOn(console, "error").mockImplementation(() => {});
    render(
      <MemoryRouter initialEntries={["/login"]}>
        <Probe />
        <Routes>
          <Route path="/login" element={<Login />} />
        </Routes>
      </MemoryRouter>
    );
    await waitFor(() => expect(typeof tgCallback()).toBe("function"));
    await act(async () => {
      await tgCallback()({ id: 1, first_name: "a", auth_date: 1, hash: "h" });
    });
    await waitFor(() => expect(screen.getByTestId("loc").textContent).toBe("/login?error=telegram_failed"));
  });

  it("Google login button forwards only safe redirects to the API", async () => {
    const fake = { href: "" } as unknown as Location;
    vi.stubGlobal("location", fake);

    sessionStorage.setItem("redirectAfterLogin", "//evil.com");
    const { unmount } = renderAt("/login", <Login />, "/login");
    fireEvent.click(await screen.findByText("login.googleButton"));
    expect(fake.href).toMatch(/\/auth\/google$/);
    unmount();

    sessionStorage.setItem("redirectAfterLogin", "/raffles/5?x=1");
    renderAt("/login", <Login />, "/login");
    fireEvent.click(await screen.findByText("login.googleButton"));
    expect(fake.href).toMatch(/\/auth\/google\?redirect=%2Fraffles%2F5%3Fx%3D1$/);
  });
});
