import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import { MemoryRouter, Routes, Route } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (k: string) => k }),
}));
vi.mock("../components/AnonymousChat", () => ({ AnonymousChat: () => null }));

const getMyGiftee = vi.fn();
const getRaffle = vi.fn();
const getMe = vi.fn();
vi.mock("../services/api", () => ({
  getMyGiftee: (...a: unknown[]) => getMyGiftee(...a),
  getRaffle: (...a: unknown[]) => getRaffle(...a),
  getMe: (...a: unknown[]) => getMe(...a),
}));

import GifteePage from "./GifteePage";

const giftee = {
  name: "Anna",
  wishlist: "a book",
  phone: "+34600111222",
  address_line1: "Main st 1",
  city: "Madrid",
  country: "ES",
};

function renderPage(isLocal: boolean, raffleFails = false) {
  getMyGiftee.mockResolvedValue({ ...giftee, isLocal });
  getMe.mockResolvedValue({ id: "u1" });
  if (raffleFails) {
    getRaffle.mockRejectedValue(new Error("boom"));
  } else {
    // raffle.isLocal deliberately disagrees with giftee.isLocal: gating must follow giftee
    getRaffle.mockResolvedValue({ id: "r1", isLocal: false, members: [{ id: "m1", userId: "u1" }] });
  }
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={["/raffle/r1/giftee"]}>
        <Routes>
          <Route path="/raffle/:id/giftee" element={<GifteePage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>
  );
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("GifteePage contact card", () => {
  it("shows contact info for a normal raffle", async () => {
    renderPage(false);
    expect(await screen.findByText("giftee.contactInfo")).toBeTruthy();
    expect(screen.getByText("+34600111222")).toBeTruthy();
    expect(screen.getByText("Main st 1")).toBeTruthy();
  });

  it("hides contact info for a local raffle but still shows wishlist", async () => {
    renderPage(true);
    expect(await screen.findByText("a book")).toBeTruthy();
    expect(screen.queryByText("giftee.contactInfo")).toBeNull();
    expect(screen.queryByText("+34600111222")).toBeNull();
    expect(screen.queryByText("Main st 1")).toBeNull();
  });

  it("shows the non-local contact card even when the raffle query fails", async () => {
    renderPage(false, true);
    expect(await screen.findByText("giftee.contactInfo")).toBeTruthy();
    expect(screen.getByText("+34600111222")).toBeTruthy();
    await vi.waitFor(() => expect(getRaffle).toHaveBeenCalled());
  });

  it("hides the local contact card (and noContactInfo warning) even when the raffle query fails", async () => {
    getMyGiftee.mockResolvedValue({ name: "Anna", wishlist: "a book", isLocal: true });
    getMe.mockResolvedValue({ id: "u1" });
    getRaffle.mockRejectedValue(new Error("boom"));
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/raffle/r1/giftee"]}>
          <Routes>
            <Route path="/raffle/:id/giftee" element={<GifteePage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    );
    expect(await screen.findByText("a book")).toBeTruthy();
    expect(screen.queryByText("giftee.contactInfo")).toBeNull();
    expect(screen.queryByText("giftee.noContactInfo")).toBeNull();
  });
});
