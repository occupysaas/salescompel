import { defineConfig } from '@playwright/test';
export default defineConfig({
  testDir: './test', testMatch: 'form.spec.ts', workers: 1, retries: 0,
  use: { baseURL: 'http://127.0.0.1:4183', headless: true, launchOptions: process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {} },
  webServer: { command: 'npm exec -- vite --host 127.0.0.1 --port 4183 --strictPort', url: 'http://127.0.0.1:4183', reuseExistingServer: false },
});
