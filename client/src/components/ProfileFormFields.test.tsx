import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import { useForm } from "react-hook-form";

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (k: string) => k, i18n: { language: "en" } }),
}));

import { ProfileFormFields, ProfileFormData } from "./ProfileFormFields";

const Harness = ({ hide, notice = true }: { hide?: boolean; notice?: boolean }) => {
  const { control, register, setValue, watch, formState } = useForm<ProfileFormData>();
  return (
    <ProfileFormFields
      control={control}
      errors={formState.errors}
      register={register}
      setValue={setValue}
      watch={watch}
      hideContactDetails={hide}
      showPrivacyNotice={notice}
    />
  );
};

afterEach(cleanup);

describe("ProfileFormFields hideContactDetails", () => {
  it("shows phone and address fields by default", () => {
    render(<Harness />);
    expect(screen.getByLabelText("profile.phone")).toBeTruthy();
    expect(screen.getByText(/profile\.addressSection/)).toBeTruthy();
    expect(screen.getByLabelText("profile.country")).toBeTruthy();
    expect(screen.getByLabelText("profile.addressLine1")).toBeTruthy();
    expect(screen.getByLabelText("profile.city")).toBeTruthy();
    expect(screen.getByLabelText("profile.postalCode")).toBeTruthy();
    expect(screen.getByText("profile.privacyNotice")).toBeTruthy();
    expect(screen.queryByText("profile.privacyNoticeLocal")).toBeNull();
  });

  it("hides phone and address block when hideContactDetails, keeps other fields", () => {
    render(<Harness hide />);
    expect(screen.queryByLabelText("profile.phone")).toBeNull();
    expect(screen.queryByText(/profile\.addressSection/)).toBeNull();
    expect(screen.queryByLabelText("profile.country")).toBeNull();
    expect(screen.queryByLabelText("profile.addressLine1")).toBeNull();
    expect(screen.queryByLabelText("profile.addressLine2")).toBeNull();
    expect(screen.queryByLabelText("profile.city")).toBeNull();
    expect(screen.queryByLabelText("profile.region")).toBeNull();
    expect(screen.queryByLabelText("profile.postalCode")).toBeNull();
    expect(screen.getByLabelText("profile.name")).toBeTruthy();
    expect(screen.getByLabelText("profile.about")).toBeTruthy();
    expect(screen.getByLabelText("profile.wishlist")).toBeTruthy();
    expect(screen.getByLabelText("profile.antiWishlist")).toBeTruthy();
  });

  it("swaps the privacy notice for the local variant", () => {
    render(<Harness hide />);
    expect(screen.getByText("profile.privacyNoticeLocal")).toBeTruthy();
    expect(screen.queryByText("profile.privacyNotice")).toBeNull();
  });

  it("renders no notice when showPrivacyNotice is false", () => {
    render(<Harness hide notice={false} />);
    expect(screen.queryByText("profile.privacyNoticeLocal")).toBeNull();
    expect(screen.queryByText("profile.privacyNotice")).toBeNull();
  });
});
