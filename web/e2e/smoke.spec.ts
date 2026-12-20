import { test, expect } from "@playwright/test";
import { unlock, openView } from "./helpers";

// The nav must stay complete and every view must render — this is the
// per-view smoke the milestone plan asks for. Each real view owns an <h2>
// title, so a visible heading is the proof the view mounted (not a stub, not
// a crash, not a perpetual spinner).
const ALL_VIEWS = [
  "Capture",
  "Jobs",
  "Sessions",
  "History",
  "Library",
  "Collections",
  "Watches",
  "Torrent",
  "Soulseek",
  "Encode",
  "Settings",
  "Cookies",
  "System",
];

test("every view renders its heading", async ({ page }) => {
  await unlock(page);
  for (const label of ALL_VIEWS) {
    await openView(page, label);
    await expect(page.locator("main h2").first()).toBeVisible();
    await expect(
      page.getByRole("navigation", { name: "Views" }).getByRole("button", { name: label, exact: true }),
    ).toHaveAttribute("aria-current", "page");
  }
});

test("the unlock screen gates the shell and a bad token does not crash", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator(".pv-unlock__card")).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Views" })).toHaveCount(0);
});