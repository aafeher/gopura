import { defineConfig } from "@playwright/test";

import { signedIn } from "./e2e/people";

const port = process.env["E2E_PORT"] ?? "38481";

export default defineConfig({
  testDir: "e2e",
  globalSetup: "./e2e/prepare.ts",
  forbidOnly: true,
  fullyParallel: true,
  reporter: "list",
  // Passkeys need a name, not a number.
  // Everybody is signed in as the person of prepare.ts. Who signs out needs a person of their own.
  use: { baseURL: `http://localhost:${port}`, storageState: signedIn },
  webServer: {
    command: `../scripts/serve-for-e2e.sh ${port}`,
    url: `http://localhost:${port}/realms/gopura/.well-known/openid-configuration`,
    timeout: 180_000,
    // Never test a program that something else has started.
    reuseExistingServer: false,
    // The script removes its containers.
    gracefulShutdown: { signal: "SIGTERM", timeout: 15_000 },
    stderr: "pipe",
  },
});
