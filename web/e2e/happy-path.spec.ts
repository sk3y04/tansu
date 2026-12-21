import { test, expect } from "@playwright/test";
import * as http from "node:http";
import { unlock, openView } from "./helpers";

let server: http.Server;
let clipUrl: string;

test.beforeAll(async () => {
  server = http.createServer((_req, res) => {
    res.setHeader("Content-Type", "video/mp4");
    res.setHeader("Content-Length", "2048");
    res.end(Buffer.alloc(2048, 7));
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  const port = typeof addr === "object" && addr ? addr.port : 0;
  clipUrl = `http://127.0.0.1:${port}/clip.mp4`;
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => server?.close(() => resolve()));
});

test("capture -> jobs -> library workstation flow", async ({ page }) => {
  await unlock(page);

  await openView(page, "Capture");
  await page.getByLabel("URL to capture").fill(clipUrl);
  await page.getByRole("button", { name: "Download" }).click();
  await expect(page.getByTestId("capture-submitted")).toContainText("Started job");

  await page.getByRole("button", { name: "Open Jobs" }).click();
  await expect(page.locator("header h1")).toHaveText("Jobs");
  const row = page.getByTestId("job-row").filter({ hasText: "clip.mp4" }).first();
  await expect(row).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId("job-dock")).toBeVisible();

  await openView(page, "Library");
  await expect(page.locator("header h1")).toHaveText("Library");
});
