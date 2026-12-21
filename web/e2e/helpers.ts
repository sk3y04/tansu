import { type Page } from "@playwright/test";

// The token lives in tab memory only, so every test must unlock first. This
// helper pastes the e2e token and waits for the desktop navigation sidebar.
export const TOKEN = "e2e-token";

export async function unlock(page: Page): Promise<void> {
  await page.goto("/");
  await page.locator("#pv-token").fill(TOKEN);
  await page.getByRole("button", { name: "Unlock" }).click();
  await page.getByRole("navigation", { name: "Views" }).waitFor();
}

export async function openView(page: Page, label: string): Promise<void> {
  // On narrow viewports (<960px), open the off-canvas navigation drawer first.
  const menuBtn = page.getByRole("button", { name: "Toggle navigation" });
  if (await menuBtn.isVisible()) {
    const expanded = await menuBtn.getAttribute("aria-expanded");
    if (expanded !== "true") {
      await menuBtn.click();
    }
  }
  await page
    .getByRole("navigation", { name: "Views" })
    .getByRole("button", { name: label, exact: true })
    .click();
}
