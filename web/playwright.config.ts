import { defineConfig, devices } from "@playwright/test";

// Playwright drives the built SPA against a real `tansu serve`. The web
// server is started from the repo-root binary so the embedded dist (built by
// `make web-build` / `npm run build`) is what the browser loads — matching how
// the Docker image and release artifacts ship it.
const PORT = Number(process.env.E2E_PORT) || 8791;
const BASE = `http://127.0.0.1:${PORT}`;

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  retries: process.env.CI ? 1 : 0,
  reporter: [["list"]],
  use: {
    baseURL: BASE,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  projects: [
    {
      name: "chromium",
      use: { ...devices["Desktop Chrome"] },
    },
  ],
  webServer: {
    command: `../tansu serve --web-listen 127.0.0.1:${PORT} --web-token e2e-token --output ./e2e-downloads --vault ./e2e-vault`,
    url: `${BASE}/api/v1/health`,
    reuseExistingServer: !process.env.CI,
    timeout: 30_000,
    stdout: "ignore",
    stderr: "pipe",
  },
});