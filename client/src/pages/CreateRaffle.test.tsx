import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}));
vi.mock("../components/ParticipantProfileDialog", () => ({
  ParticipantProfileDialog: (p: { hideContactDetails?: boolean }) => (
    <div data-testid="dialog" data-hide={String(!!p.hideContactDetails)} />
  ),
}));

const createRaffle = vi.fn();
vi.mock("../services/api", () => ({
  createRaffle: (...a: unknown[]) => createRaffle(...a),
  uploadAvatar: vi.fn(),
  getProfile: vi.fn().mockRejectedValue(new Error("none")),
}));

import CreateRaffle from "./CreateRaffle";

function renderPage() {
  createRaffle.mockImplementation(async (d: { isLocal?: boolean }) => ({ id: "r1", isLocal: !!d.isLocal }));
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <CreateRaffle />
      </MemoryRouter>
    </QueryClientProvider>
  );
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

async function submitWithName() {
  fireEvent.change(screen.getByLabelText(/createRaffle\.nameLabel/), { target: { value: "Party" } });
  fireEvent.click(screen.getByRole("button", { name: "createRaffle.create" }));
}

describe("CreateRaffle isLocal", () => {
  it("sends isLocal=false by default", async () => {
    renderPage();
    await submitWithName();
    await waitFor(() => expect(createRaffle).toHaveBeenCalledTimes(1));
    expect(createRaffle.mock.calls[0][0]).toMatchObject({ name: "Party", isLocal: false });
  });

  it("sends isLocal=true when the switch is on and passes it to the profile dialog", async () => {
    renderPage();
    fireEvent.click(screen.getByLabelText(/createRaffle\.localLabel/));
    await submitWithName();
    await waitFor(() => expect(createRaffle).toHaveBeenCalledTimes(1));
    expect(createRaffle.mock.calls[0][0]).toMatchObject({ name: "Party", isLocal: true });
    expect((await screen.findByTestId("dialog")).getAttribute("data-hide")).toBe("true");
  });
});
