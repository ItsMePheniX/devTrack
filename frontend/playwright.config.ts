import { defineConfig, devices } from '@playwright/test'

// E2E_BASE_URL points the tests at an app that is already running, such as
// the built frontend in the throwaway pod from scripts/e2e.sh (make e2e).
// Without it they start the Vite dev server, which proxies /api to the pod
// from "make up".
const target = process.env.E2E_BASE_URL

export default defineConfig({
  testDir: 'e2e',
  timeout: 60_000,
  forbidOnly: !!process.env.CI, // a stray test.only must not pass CI by skipping the rest
  use: { baseURL: target ?? 'http://localhost:5173', trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: target
    ? undefined
    : {
        command: 'npm run dev',
        url: 'http://localhost:5173',
        reuseExistingServer: true,
        // Same-origin requests through Vite's /api proxy; an API URL from .env would be cross-origin.
        env: { VITE_API_URL: '' },
      },
})
