import { defineConfig } from '@playwright/test'
import { config } from './src/config'

export default defineConfig({
  testDir: './tests',
  outputDir: 'results/artifacts',
  timeout: 60_000,
  expect: { timeout: 10_000 },
  // One shared user account / Personal space: run serially so the system state is deterministic.
  workers: 1,
  fullyParallel: false,
  retries: 0,
  reporter: [
    ['list'],
    ['html', { outputFolder: 'results/html', open: 'never' }],
    ['junit', { outputFile: 'results/junit.xml' }],
    ['./reporters/traceability-reporter.ts', { outputDir: 'results' }]
  ],
  use: {
    baseURL: config.baseURL,
    // The locally installed Google Chrome; OC_BROWSER=chromium uses Playwright's bundled Chromium instead.
    channel: process.env.OC_BROWSER === 'chromium' ? undefined : 'chrome',
    headless: true,
    ignoreHTTPSErrors: true, // local deployment uses a self-signed certificate
    locale: 'en-US', // expected messages are the English ones
    viewport: { width: 1600, height: 1000 },
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure'
  },
  projects: [
    { name: 'setup', testMatch: /auth\.setup\.ts/ },
    {
      name: 'e2e',
      testMatch: /.*\.spec\.ts/,
      dependencies: ['setup'],
      use: { storageState: config.authFile }
    }
  ]
})
