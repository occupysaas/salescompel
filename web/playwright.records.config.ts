import { defineConfig } from '@playwright/test';
export default defineConfig({
  testDir: './test', testMatch: 'record-page.spec.ts', workers: 1, retries: 0,
  use: { baseURL: 'http://127.0.0.1:4179', headless: true, launchOptions: process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {} },
  webServer: { command: 'npm exec -- vite --host 127.0.0.1 --port 4179 --strictPort', url: 'http://127.0.0.1:4179', reuseExistingServer: false },
});
