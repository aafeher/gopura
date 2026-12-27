import { defineConfig } from "@playwright/test";

const port = process.env["E2E_PORT"] ?? "38481";

export default defineConfig({
  testDir: "e2e",
  forbidOnly: true,
  fullyParallel: true,
  reporter: "list",
  use: { baseURL: `http://127.0.0.1:${port}` },
  webServer: {
    command: `../scripts/serve-for-e2e.sh ${port}`,
    url: `http://127.0.0.1:${port}/`,
    // Never test a program that something else has started.
    reuseExistingServer: false,
    // The script removes its database container.
    gracefulShutdown: { signal: "SIGTERM", timeout: 15_000 },
    stderr: "pipe",
  },
});
