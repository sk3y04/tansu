import { test, expect } from "@playwright/test";
import { unlock, openView } from "./helpers";

const SHOT_VIEWS = ["Capture", "Activity", "Subscriptions", "Library", "Torrent", "Soulseek", "Encode", "Settings"];

const VIEWPORTS = [
  { name: "mobile", width: 390, height: 844 },
  { name: "desktop", width: 1440, height: 1000 },
];

for (const vp of VIEWPORTS) {
  test.describe(`${vp.name} ${vp.width}x${vp.height}`, () => {
    test.use({ viewport: { width: vp.width, height: vp.height } });
    for (const label of SHOT_VIEWS) {
      test(`screenshot: ${label}`, async ({ page }) => {
        await unlock(page);
        await openView(page, label);
        await expect(page.locator("header h1")).toHaveText(label);
        await page.waitForTimeout(300);
        await page.screenshot({
          path: `e2e-screenshots/${vp.name}-${label.toLowerCase()}.png`,
          fullPage: false,
        });
      });
    }
  });
}

test("no horizontal overflow at tested widths", async ({ page }) => {
  for (const vp of VIEWPORTS) {
    await page.setViewportSize({ width: vp.width, height: vp.height });
    await unlock(page);
    for (const label of SHOT_VIEWS) {
      await openView(page, label);
      await page.waitForTimeout(200);
      const overflow = await page.evaluate(() => {
        const el = document.documentElement;
        return el.scrollWidth - el.clientWidth;
      });
      expect(overflow, `${label} overflows horizontally at ${vp.width}px`).toBeLessThanOrEqual(1);
    }
  }
});
