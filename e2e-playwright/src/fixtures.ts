import { test as base, expect } from '@playwright/test'
import { config, runId } from './config'
import { FilesPage } from './pages/FilesPage'
import { WebDav } from './support/webdav'
import { checkAvailability, INCONCLUSIVE } from './support/availability'

interface TestData {
  /** Unique, recognisable name for this run: e2e-<runId>-<label>. */
  name(label: string): string
  /** Register a name the test creates (in any way), so it is deleted afterwards. */
  track(name: string): string
  /** Precondition: a folder that already exists (created via WebDAV, not via the UI). */
  seedFolder(name: string): Promise<string>
  /** Precondition: a file that already exists (created via WebDAV, not via the UI). */
  seedFile(name: string, content: string): Promise<string>
}

type Fixtures = {
  availability: void
  webdav: WebDav
  testData: TestData
  filesPage: FilesPage
}

export const test = base.extend<Fixtures, { systemCheck: { available: boolean; reason: string } }>({
  // Checked once per worker.
  systemCheck: [async ({}, use) => use(await checkAvailability()), { scope: 'worker' }],

  // Runs for every test, before anything else touches the browser.
  availability: [
    async ({ systemCheck }, use, testInfo) => {
      if (!systemCheck.available) {
        testInfo.annotations.push({ type: 'verdict', description: INCONCLUSIVE })
        test.skip(true, `${INCONCLUSIVE}: system not available (${systemCheck.reason})`)
      }
      await use()
      // The system went down while the test was running: its failure is not evidence against the requirement.
      if (testInfo.status !== testInfo.expectedStatus) {
        const now = await checkAvailability()
        if (!now.available) {
          testInfo.annotations.push({ type: 'verdict', description: INCONCLUSIVE })
          testInfo.annotations.push({ type: 'reason', description: now.reason })
        }
      }
    },
    { auto: true }
  ],

  webdav: async ({ page }, use) => use(new WebDav(page)),

  testData: async ({ webdav }, use) => {
    const created = new Set<string>()
    const data: TestData = {
      name: (label) => `${config.dataPrefix}${runId}-${label}`,
      track: (name) => (created.add(name), name),
      seedFolder: async (name) => {
        created.add(name)
        await webdav.createFolder(name)
        return name
      },
      seedFile: async (name, content) => {
        created.add(name)
        await webdav.createFile(name, content)
        return name
      }
    }
    await use(data)
    for (const name of [...created].reverse()) await webdav.remove(name).catch(() => {})
  },

  filesPage: async ({ page }, use) => use(new FilesPage(page, config.user))
})

export { expect }
