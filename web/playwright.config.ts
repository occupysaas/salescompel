import { defineConfig } from "@playwright/test";
const acceptance = process.env.CANDIDATE_ACCEPTANCE === "1";
export default defineConfig({
  ...(acceptance
    ? {
        outputDir: process.env.CANDIDATE_BROWSER_OUTPUT,
        reporter: [
          ["json", { outputFile: process.env.CANDIDATE_BROWSER_REPORT }],
        ] as unknown as [string, Record<string, unknown>][],
      }
    : {}),
  testDir: "./test",
  testMatch: process.env.CANDIDATE_OAUTH_AUTHORIZE_URL
    ? "oauth-login.spec.ts"
    : ["app.spec.ts", "app-security.spec.ts", "records.spec.ts", "opportunities.spec.ts", "products.spec.ts", "campaigns.spec.ts", "quotes.spec.ts", "activities.spec.ts", "email.spec.ts", "email-template.spec.ts", "email-deliverability.spec.ts", "named-credentials.spec.ts", "external-services.spec.ts", "record-types.spec.ts", "list-views.spec.ts", "search.spec.ts", "reports.spec.ts", "leads.spec.ts", "dynamic-schema.spec.ts", "field-types.spec.ts", "record-page.spec.ts", "form.spec.ts", "recycle-bin.spec.ts", "flows.spec.ts", "assignment-rules.spec.ts", "workflow-rules.spec.ts", "outbound-messages.spec.ts", "screen-flows.spec.ts", "processes.spec.ts", "a11y.spec.ts", "homes.spec.ts", "person-accounts.spec.ts", "sign-in-provider.spec.ts"],
  workers: 1,
  retries: 0,
  use: {
    baseURL: process.env.CANDIDATE_URL,
    ignoreHTTPSErrors: true,
    headless: true,
    launchOptions: process.env.CHROMIUM_PATH
      ? { executablePath: process.env.CHROMIUM_PATH }
      : {},
  },
});
