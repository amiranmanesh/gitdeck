import { defineConfig, devices } from "@playwright/test";

const PORT = Number(process.env.GITDECK_E2E_PORT ?? 47901);

// The six viewports every screen must pass (phones are touch devices).
const sizes = [
  { name: "phone-360", w: 360, h: 780, touch: true },
  { name: "phone-390", w: 390, h: 844, touch: true },
  { name: "tablet-768", w: 768, h: 1024, touch: true },
  { name: "laptop-1024", w: 1024, h: 768, touch: false },
  { name: "desktop-1280", w: 1280, h: 800, touch: false },
  { name: "desktop-1440", w: 1440, h: 900, touch: false },
];

export default defineConfig({
  testDir: "./e2e",
  outputDir: "./test-results",
  timeout: 45_000,
  expect: { timeout: 8_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["list"], ["html", { open: "never", outputFolder: "playwright-report" }]],
  globalSetup: "./e2e/global-setup.ts",
  webServer: {
    command: "bash run-daemon.sh",
    url: `http://127.0.0.1:${PORT}/api/health`,
    reuseExistingServer: !!process.env.E2E_REUSE, // E2E_REUSE=1 keeps a hand-started daemon for debugging
    timeout: 120_000,
    stdout: "pipe",
  },
  use: {
    baseURL: `http://127.0.0.1:${PORT}`,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    colorScheme: "dark",
  },
  projects: [
    ...sizes.map((s) => ({
      name: s.name,
      testIgnore: /perf\.spec\.ts/,
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: s.w, height: s.h },
        isMobile: false,
        hasTouch: s.touch,
        // coarse pointer for touch sizes so the 36px rows / 40px taps kick in
        launchOptions: s.touch ? { args: ["--blink-settings=primaryPointerType=4,availablePointerTypes=4,primaryHoverType=1,availableHoverTypes=1"] } : {},
      },
    })),
    { name: "perf", testMatch: /perf\.spec\.ts/, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } },
  ],
});
