import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (k: string) => k, i18n: { language: "en" } }),
}));

const updateProfile = vi.fn();
const updateMyRaffleProfile = vi.fn();
vi.mock("../services/api", () => ({
  updateProfile: (...a: unknown[]) => updateProfile(...a),
  updateMyRaffleProfile: (...a: unknown[]) => updateMyRaffleProfile(...a),
}));

import { ParticipantProfileDialog } from "./ParticipantProfileDialog";

const CONTACT = [
  "phone",
  "address_line1",
  "address_line2",
  "city",
  "region",
  "postal_code",
  "country",
  "address_line1_en",
  "address_line2_en",
  "city_en",
  "region_en",
];

const initialData = {
  name: "Anna",
  phone: "+34600111222",
  address_line1: "Main st 1",
  city: "Madrid",
  country: "ES",
  address_line1_en: "Main st 1",
  city_en: "Madrid",
  wishlist: "a book",
};

async function save(hide: boolean) {
  updateProfile.mockResolvedValue({});
  updateMyRaffleProfile.mockResolvedValue({});
  render(
    <ParticipantProfileDialog
      open
      onClose={() => {}}
      raffleId="r1"
      initialData={initialData}
      hideContactDetails={hide}
    />
  );
  fireEvent.click(screen.getByText("common.save"));
  await waitFor(() => expect(updateMyRaffleProfile).toHaveBeenCalled());
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("ParticipantProfileDialog hideContactDetails payload", () => {
  it("omits phone and address keys from both API calls in local mode", async () => {
    await save(true);
    for (const call of [updateProfile.mock.calls[0][0], updateMyRaffleProfile.mock.calls[0][1]]) {
      for (const k of CONTACT) expect(k in call, k).toBe(false);
      expect(call.wishlist).toBe("a book");
    }
  });

  it("still sends contact fields in normal mode", async () => {
    await save(false);
    const payload = updateProfile.mock.calls[0][0];
    expect(payload.phone).toBe("+34600111222");
    expect(payload.city).toBe("Madrid");
  });
});
