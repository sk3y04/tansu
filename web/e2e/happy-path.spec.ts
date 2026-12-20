import { test, expect } from "@playwright/test";
import * as http from "node:http";
import { unlock, openView } from "./helpers";

// The happy path grabs a real file — but a local one, so the download is
// fast, deterministic and network-free. A tiny static server serves a couple
// of KiB of bytes; the engine's generic extractor pulls it straight in, the
// job runs to completion, and the vault view is the landing point.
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

test("capture → jobs → vault happy path", async ({ page }) => {
  page.on("pageerror", (e) => console.log("PAGEERROR:", e.message));
  await unlock(page);

  await openView(page, "Capture");
  await page.getByLabel("URL to capture").fill(clipUrl);
  await page.getByRole("button", { name: "Download" }).click();
  await page.waitForTimeout(800);
  console.log("CAPTURE_TEXT>>>", await page.locator(".capture").innerText(), "<<<END");
  await expect(page.locator(".capture__submitted")).toContainText("started");

  await openView(page, "Jobs");
  const item = page.locator(".jobs__item").filter({ hasText: "clip.mp4" }).first();
  await expect(item).toBeVisible({ timeout: 15_000 });
  // The local grab is small and fast; wait for the job to finish.
  await expect(item).toContainText("completed", { timeout: 30_000 });

  await openView(page, "Library");
  await expect(page.locator("main h2").first()).toBeVisible();
});