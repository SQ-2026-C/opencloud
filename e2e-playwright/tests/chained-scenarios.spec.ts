import fs from 'node:fs/promises'
import type { Browser } from '@playwright/test'
import { test, expect } from '../src/fixtures'
import { config } from '../src/config'
import { FilesPage } from '../src/pages/FilesPage'
import { LoginPage } from '../src/pages/LoginPage'
import { TrashbinPage } from '../src/pages/TrashbinPage'

/**
 * Scenarios that chain several functionalities (Project Delivery 3, section 3.2):
 *  - SC-03  F2 → F5: create and rename a folder with content, delete it, restore it.
 *  - SC-04  F3 → F5: a recipient with edit role deletes a file inside a shared folder; the owner restores it.
 *
 * Preconditions (files inside folders, the shared folder of SC-04) are seeded through WebDAV;
 * every step of the functionalities and every verdict go through the UI.
 */

// Demo user of the deployment (DEMO_USERS=true in opencloud-compose/.env), as in user-share-tests.spec.ts.
const recipient = {
  email: 'alan@example.org',
  displayName: 'Alan Turing',
  username: 'alan',
  password: 'demo'
}

/** A second, independent browser session logged in as the recipient. */
async function recipientSession(browser: Browser) {
  const context = await browser.newContext({
    baseURL: config.baseURL,
    ignoreHTTPSErrors: true,
    locale: 'en-US',
    storageState: { cookies: [], origins: [] }
  })
  const page = await context.newPage()
  const login = new LoginPage(page)
  await login.open(`/files/spaces/personal/${encodeURIComponent(recipient.username)}`)
  await login.login(recipient.username, recipient.password)
  const files = new FilesPage(page, recipient.username)
  await files.waitLoaded()
  return { context, page, files, trash: new TrashbinPage(page, recipient.username) }
}

test.describe('Chained scenarios', () => {
  test('SC-03 Create folder → add content → rename → delete → restore: the renamed folder comes back with its content', { tag: ['@FR-04', '@FR-19', '@FR-20'] }, async ({ page, filesPage, testData, webdav }) => {
    const trash = new TrashbinPage(page, config.user)
    const original = testData.track(testData.name('sc03 informe'))
    const renamed = testData.track(testData.name('sc03 informe final'))
    const file = testData.name('sc03-datos.txt')
    const content = `SC-03 content ${Date.now()} ñandú`

    // F2: create the folder through the UI; precondition: a file inside it.
    await filesPage.open()
    await filesPage.createFolder(original)
    await webdav.createFile(testData.track(`${original}/${file}`), content)
    testData.track(`${renamed}/${file}`)

    // F2: rename it; it keeps its content (FR-04).
    await filesPage.reload()
    await filesPage.renameResource(original, renamed)
    await filesPage.openResource(renamed)
    await filesPage.expectResourceVisible(file)

    // F5: delete it; it is in the trash bin as one entry (FR-19).
    await filesPage.open()
    await filesPage.deleteResource(renamed)
    await expect(filesPage.notification.filter({ hasText: `"${renamed}" was moved to trash bin` })).toBeVisible()
    await filesPage.expectResourceAbsent(renamed)
    await trash.open()
    await trash.expectResourceVisible(renamed)
    await trash.expectResourceAbsent(`${renamed}/${file}`)

    // F5: restore it (FR-20).
    await trash.restore(renamed)
    await expect(trash.notification.filter({ hasText: `${renamed} was restored successfully` })).toBeVisible()
    await trash.expectResourceAbsent(renamed)

    // Back with its last name and its content, also after reloading.
    await filesPage.open()
    await filesPage.expectResourceVisible(renamed)
    await filesPage.expectResourceAbsent(original)
    await filesPage.openResource(renamed)
    await filesPage.expectResourceVisible(file)
    const download = await filesPage.downloadResource(file)
    expect(await fs.readFile(await download.path(), 'utf8')).toBe(content)
  })

  test('SC-04 Share with edit role → recipient deletes a file → it is in the owner\'s trash bin → owner restores it → recipient sees it again', { tag: ['@FR-06', '@FR-07', '@FR-19', '@FR-20'] }, async ({ browser, page, filesPage, testData, webdav }) => {
    const ownerTrash = new TrashbinPage(page, config.user)
    const folder = await testData.seedFolder(testData.name('sc04-shared'))
    const file = testData.name('sc04.txt')
    await webdav.createFile(testData.track(`${folder}/${file}`), 'SC-04 content')

    // F3: the owner shares the folder with edit role (FR-06).
    await filesPage.open()
    await filesPage.openShareDialog(folder)
    await filesPage.shareDialog.selectRecipient(recipient.email, recipient.displayName)
    await filesPage.shareDialog.selectRole('edit')
    await filesPage.shareDialog.submitInvitation()
    await filesPage.shareDialog.expectRecipientVisible(recipient.displayName)

    const r = await recipientSession(browser)
    try {
      // F3: the recipient sees it in Shared with me and, with edit role, can delete inside it (FR-06, FR-07).
      await r.page.goto('/files/shares/with-me')
      await r.files.expectResourceVisible(folder)
      await r.files.openResource(folder)
      await r.files.expectResourceVisible(file)
      await r.files.deleteResource(file)
      await r.files.expectResourceAbsent(file)

      // F5: the deleted file is not in the recipient's trash bin, but in the owner's (FR-19;
      // oracle: [E2E] smoke/trashbinDelete.feature, "delete and restore a file inside a received shared folder").
      await r.trash.open()
      await r.trash.expectResourceAbsent(`${folder}/${file}`)
      await r.trash.expectResourceAbsent(file)

      await ownerTrash.open()
      await ownerTrash.expectResourceVisible(`${folder}/${file}`)

      // F5: the owner restores it (FR-20) and the recipient sees it again in the shared folder.
      await ownerTrash.restore(`${folder}/${file}`)
      await expect(ownerTrash.notification.filter({ hasText: `${file} was restored successfully` })).toBeVisible()
      await ownerTrash.expectResourceAbsent(`${folder}/${file}`)

      await r.page.goto('/files/shares/with-me')
      await r.files.openResource(folder)
      await r.files.expectResourceVisible(file)
    } finally {
      await r.context.close()
    }
  })
})
