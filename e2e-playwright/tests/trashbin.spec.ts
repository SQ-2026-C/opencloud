import fs from 'node:fs/promises'
import { test, expect } from '../src/fixtures'
import { config } from '../src/config'
import { TrashbinPage } from '../src/pages/TrashbinPage'

/**
 * F5 — Trash bin: delete, restore, delete permanently.
 *
 * State model of a resource:
 *   Active --delete--> InTrash --restore--> Active
 *   InTrash --delete permanently--> Purged (final)
 *
 * Preconditions (the resources to delete) are seeded through WebDAV; every step of the
 * functionality under test (delete, restore, delete permanently) and every verdict go through the UI.
 */
test.describe('F5 Trash bin', () => {
  let trash: TrashbinPage

  test.beforeEach(async ({ page }) => {
    trash = new TrashbinPage(page, config.user)
  })

  test('TR-01 Deleted file leaves its folder and appears in the trash bin', { tag: ['@FR-19'] }, async ({ filesPage, testData, webdav }) => {
    const file = testData.track(testData.name('tr01.txt'))
    await webdav.createFile(file, 'TR-01 content')

    await filesPage.open()
    await filesPage.deleteResource(file)

    await expect(filesPage.notification.filter({ hasText: `"${file}" was moved to trash bin` })).toBeVisible()
    await filesPage.expectResourceAbsent(file)
    await filesPage.reload()
    await filesPage.expectResourceAbsent(file)

    await trash.open()
    await trash.expectResourceVisible(file)
  })

  test('TR-02 Restored file returns to its original folder with the same content', { tag: ['@FR-20'] }, async ({ filesPage, testData, webdav }) => {
    const folder = await testData.seedFolder(testData.name('tr02-origin'))
    const fileName = testData.name('tr02.txt')
    const content = `TR-02 content ${Date.now()} ñandú`
    await webdav.createFile(testData.track(`${folder}/${fileName}`), content)

    await filesPage.open()
    await filesPage.openResource(folder)
    await filesPage.expectResourceVisible(fileName)
    await filesPage.deleteResource(fileName)
    await filesPage.expectResourceAbsent(fileName)

    const trashedPath = `${folder}/${fileName}`
    await trash.open()
    await trash.expectResourceVisible(trashedPath)
    await trash.restore(trashedPath)
    await expect(trash.notification.filter({ hasText: `${fileName} was restored successfully` })).toBeVisible()
    await trash.expectResourceAbsent(trashedPath)
    await trash.reload()
    await trash.expectResourceAbsent(trashedPath)

    // Original location, same content (downloaded through the UI).
    await filesPage.open()
    await filesPage.openResource(folder)
    await filesPage.expectResourceVisible(fileName)
    const download = await filesPage.downloadResource(fileName)
    expect(await fs.readFile(await download.path(), 'utf8')).toBe(content)
  })

  test('TR-03 Deleted folder is one trash entry and is restored with all its content', { tag: ['@FR-19', '@FR-20'] }, async ({ filesPage, testData, webdav }) => {
    const folder = await testData.seedFolder(testData.name('tr03-folder'))
    const subfolder = testData.name('tr03-sub')
    const file = testData.name('tr03.txt')
    await webdav.createFolder(testData.track(`${folder}/${subfolder}`))
    await webdav.createFile(testData.track(`${folder}/${file}`), 'TR-03 content')

    await filesPage.open()
    await filesPage.deleteResource(folder)
    await filesPage.expectResourceAbsent(folder)

    // A single entry: the folder, not its children.
    await trash.open()
    await trash.expectResourceVisible(folder)
    await trash.expectResourceAbsent(`${folder}/${subfolder}`)
    await trash.expectResourceAbsent(`${folder}/${file}`)

    await trash.restore(folder)
    await expect(trash.notification.filter({ hasText: `${folder} was restored successfully` })).toBeVisible()
    await trash.expectResourceAbsent(folder)

    await filesPage.open()
    await filesPage.openResource(folder)
    await filesPage.expectResourceVisible(subfolder)
    await filesPage.expectResourceVisible(file)
  })

  test('TR-04 Permanently deleted file leaves the trash bin and is not in Files', { tag: ['@FR-21'] }, async ({ filesPage, testData, webdav }) => {
    const file = testData.track(testData.name('tr04.txt'))
    await webdav.createFile(file, 'TR-04 content')

    await filesPage.open()
    await filesPage.deleteResource(file)
    await filesPage.expectResourceAbsent(file)

    await trash.open()
    await trash.openPermanentDeleteDialog(file)
    await expect(trash.dialogTitle).toHaveText(`Permanently delete file »${file}«`)
    await trash.confirmDialog()

    await trash.expectResourceAbsent(file)
    await trash.reload()
    await trash.expectResourceAbsent(file)

    await filesPage.open()
    await filesPage.expectResourceAbsent(file)
  })

  test('TR-05 A permanently deleted file cannot be restored (invalid transition Purged → restore)', { tag: ['@FR-21'] }, async ({ filesPage, testData, webdav }) => {
    const file = testData.track(testData.name('tr05.txt'))
    await webdav.createFile(file, 'TR-05 content')

    // Precondition: reach the state Purged through the UI.
    await filesPage.open()
    await filesPage.deleteResource(file)
    await filesPage.expectResourceAbsent(file)
    await trash.open()
    await trash.openPermanentDeleteDialog(file)
    await trash.confirmDialog()
    await trash.expectResourceAbsent(file)

    // On a fresh load of the trash bin the item is not offered: there is nothing to restore.
    await trash.open()
    await trash.expectResourceAbsent(file)
    await expect(trash.contextMenuTrigger(file)).toHaveCount(0)

    // And it did not come back to its original location.
    await filesPage.open()
    await filesPage.expectResourceAbsent(file)
  })
})
