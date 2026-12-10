import type { Page } from '@playwright/test'
import { test as base, expect } from './fixtures'
import { config } from './config'
import { PublicLinksApi, Visitor } from './support/publicLinks'
import { SharingPanel } from './pages/SharingPanel'
import { PublicLinkPage } from './pages/PublicLinkPage'
import { DeletedFilesPage } from './pages/DeletedFilesPage'

/**
 * Fixtures of the "Public link" tests, on top of the common ones (availability → INCONCLUSIVE,
 * test data, WebDAV). Two actors: the owner (the logged-in session of the suite) and a visitor
 * WITHOUT an account (a new browser context / request context with no session).
 */
type LinkFixtures = {
  /** Precondition: a file of the owner, created through WebDAV, deleted after the test. */
  seedFile: (label: string, content?: string) => Promise<{ name: string; content: string }>
  links: PublicLinksApi
  sharing: SharingPanel
  deletedFiles: DeletedFilesPage
  /** Visitor through HTTP (public WebDAV endpoint). */
  visitor: Visitor
  /** Visitor through the browser: fresh context, no cookies, no storage. */
  visitorPage: PublicLinkPage
}

export const test = base.extend<LinkFixtures>({
  seedFile: async ({ webdav, testData }, use) => {
    const seeded: string[] = []
    await use(async (label, content) => {
      const name = testData.track(testData.name(`${label}.txt`))
      const body = content ?? `contenido de ${name}\n`
      await webdav.uploadFile(name, body)
      seeded.push(name)
      return { name, content: body }
    })
    // Delete the file and also purge it from the trash bin, so the trash bin stays small
    // (the scenario SC-LNK-02 has to find its file there).
    for (const name of seeded) {
      await webdav.remove(name).catch(() => {})
      await webdav.purgeTrash(name).catch(() => {})
    }
  },

  links: async ({ page, webdav }, use) => use(new PublicLinksApi(page, webdav)),

  sharing: async ({ page }, use) => use(new SharingPanel(page)),

  deletedFiles: async ({ page }, use) => use(new DeletedFilesPage(page)),

  visitor: async ({}, use) => {
    const v = await Visitor.create()
    await use(v)
    await v.dispose()
  },

  visitorPage: async ({ browser }, use) => {
    const ctx = await browser.newContext({
      baseURL: config.baseURL,
      ignoreHTTPSErrors: true,
      locale: 'en-US',
      viewport: { width: 1600, height: 1000 },
      storageState: { cookies: [], origins: [] }
    })
    const page: Page = await ctx.newPage()
    await use(new PublicLinkPage(page))
    await ctx.close()
  }
})

export { expect }

/** Strong password used where the password itself is not under test. */
export const GOOD_PASSWORD = 'Sq-Test2026!'

/** Date in UTC, the time zone in which the server stores and reports expirations ("YYYY-MM-DD"). */
export const utcDate = (offsetDays = 0) => new Date(Date.now() + offsetDays * 86_400_000).toISOString().slice(0, 10)
