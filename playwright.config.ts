import { defineConfig } from "@playwright/test";
const baseURL = "http://127.0.0.1:18744";
const binary =
  process.platform === "win32" ? "work\\cloudguard.exe" : "./work/cloudguard";
export default defineConfig({
  testDir: "web/tests",
  workers: 1,
  timeout: 45000,
  expect: { timeout: 10000 },
  use: {
    baseURL,
    channel: process.platform === "win32" ? "chrome" : undefined,
    viewport: { width: 1420, height: 930 },
  },
  webServer: {
    command:
      binary +
      " -port 18744 -prefix CloudGuardE2E" +
      Date.now() +
      " -ddb " +
      (process.env.CG_DDB_PORT || 18743),
    url: baseURL + "/health",
    reuseExistingServer: false,
    timeout: 30000,
  },
});
