import { test, expect } from "@playwright/test";
import { unlock, openView } from "./helpers";

const ALL_VIEWS = [
  "Capture",
  "Jobs",
  "Watches",
  "Library",
  "Collections",
  "History",
  "Sessions",
  "Torrent",
  "Soulseek",
  "Encode",
  "Cookies",
  "Settings",
  "System",
];

test("every view renders its toolbar heading with zero console errors", async ({ page }) => {
  const errors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(err.message));

  await unlock(page);
  for (const label of ALL_VIEWS) {
    await openView(page, label);
    await expect(page.locator("header h1")).toHaveText(label);
    await expect(
      page.getByRole("navigation", { name: "Views" }).getByRole("button", { name: label, exact: true }),
    ).toHaveAttribute("aria-current", "page");
  }
  expect(errors).toEqual([]);
});

test("the unlock screen gates the shell and rejects an invalid token cleanly", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByTestId("unlock-panel")).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Views" })).toHaveCount(0);

  await page.locator("#pv-token").fill("wrong-token");
  await page.getByRole("button", { name: "Unlock" }).click();
  await expect(page.getByRole("alert")).toContainText("Invalid bearer token");
  await expect(page.getByRole("navigation", { name: "Views" })).toHaveCount(0);
});
