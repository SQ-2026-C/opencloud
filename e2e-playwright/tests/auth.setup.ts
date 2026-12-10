import fs from 'node:fs'
import path from 'node:path'
import { test as setup } from '@playwright/test'
import { config } from '../src/config'
import { LoginPage } from '../src/pages/LoginPage'
import { FilesPage } from '../src/pages/FilesPage'
import { WebDav } from '../src/support/webdav'
import { checkAvailability, INCONCLUSIVE } from '../src/support/availability'

/**
 * Precondition shared by all tests: an authenticated session of the test user.
 * Logs in once through the UI and stores the session (cookies + localStorage) for the other tests.
 * Also controls the test data: removes leftovers (e2e-*) of earlier runs.
 */
setup('authenticate and clean test data', async ({ page }) => {
  fs.mkdirSync(path.dirname(config.authFile), { recursive: true })
  const check = await checkAvailability()
  if (!check.available) {
    // Empty session so dependent tests can start and be reported as INCONCLUSIVE.
    fs.writeFileSync(config.authFile, JSON.stringify({ cookies: [], origins: [] }))
    setup.skip(true, `${INCONCLUSIVE}: system not available (${check.reason})`)
  }

  const login = new LoginPage(page)
  await login.open(`/files/spaces/personal/${encodeURIComponent(config.user)}`)
  await login.login(config.user, config.password)
  await new FilesPage(page, config.user).waitLoaded()

  const webdav = new WebDav(page)
  await webdav.purge()
  await webdav.purgeTrash() // DELETE moves to the trash bin: purge e2e-* leftovers there too
  await page.context().storageState({ path: config.authFile })
})
