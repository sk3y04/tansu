import { type Page } from "@playwright/test";

// The token lives in tab memory only, so every test must unlock first. This
// helper pastes the e2e token and waits for the nav rail to appear.
export const TOKEN = "e2e-token";

export async function unlock(page: Page): Promise<void> {
  await page.goto("/");
  await page.locator("#pv-token").fill(TOKEN);
  await page.getByRole("button", { name: "Unlock" }).click();
  // The nav rail replaces the unlock card once the token is held.
  await page.getByRole("navigation", { name: "Views" }).waitFor();
}

export async function openView(page: Page, label: string): Promise<void> {
  await page.getByRole("navigation", { name: "Views" }).getByRole("button", { name: label, exact: true }).click();
}