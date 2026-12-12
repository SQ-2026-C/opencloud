import fs from 'node:fs/promises'
import { expect, type Download, type Locator, type Page } from '@playwright/test'
import { FilesPage } from './FilesPage'

export interface LocalFile {
  name: string
  mimeType: string
  buffer: Buffer
}

/** Page Object: upload (menu, progress panel, conflict dialog) and download actions. */
export class TransferPanel {
  readonly uploadFilesButton: Locator
  readonly uploadInfo: Locator
  readonly uploadSucceeded: Locator
  readonly uploadFailed: Locator
  readonly closeUploadInfo: Locator
  readonly conflictDialog: Locator

  constructor(
    readonly page: Page,
    private readonly files: FilesPage
  ) {
    this.uploadFilesButton = page.getByRole('menuitem', { name: 'Files Upload' })
    this.uploadInfo = page.locator('#upload-info')
    this.uploadSucceeded = this.uploadInfo.locator('.upload-info-success')
    this.uploadFailed = this.uploadInfo.locator('.upload-info-danger')
    this.closeUploadInfo = page.locator('#close-upload-info-btn')
    this.conflictDialog = page.locator('.oc-modal[role="dialog"]')
  }

  /** Choose files in the native file picker, as a user does. Does not wait for the result. */
  async chooseFiles(...selected: LocalFile[]) {
    await this.pick(selected)
  }

  private async pick(files: LocalFile[]) {
    // a panel left over from an earlier upload would satisfy the next assertion too early
    if (await this.closeUploadInfo.isVisible()) {
      await this.closeUploadInfo.click()
      await expect(this.uploadInfo).toHaveCount(0)
    }
    await this.files.newButton.click()
    const chooser = this.page.waitForEvent('filechooser')
    await this.uploadFilesButton.click()
    await (await chooser).setFiles(files)
  }

  async upload(...selected: LocalFile[]) {
    await this.chooseFiles(...selected)
    await this.expectCompleted()
    for (const file of selected) await this.files.expectResourceVisible(file.name)
  }

  async expectCompleted() {
    await expect(this.uploadSucceeded).toBeVisible({ timeout: 30_000 })
  }

  async expectConflict(name: string) {
    await expect(this.conflictDialog).toContainText(`File with name »${name}« already exists.`)
  }

  /** `applyToAll` ticks "Apply to all N files" first (offered when several names clash). */
  async resolveConflict(choice: 'Replace' | 'Keep both' | 'Skip' | 'Close', { applyToAll = false } = {}) {
    if (applyToAll) await this.conflictDialog.getByText(/Apply to all \d+ files/).click()
    const button =
      choice === 'Close'
        ? this.conflictDialog.locator('.oc-modal-title-actions-cancel')
        : this.conflictDialog.getByRole('button', { name: choice, exact: true })
    await button.click()
    await expect(this.conflictDialog).toHaveCount(0)
  }

  /** Context menu > Download. Returns the suggested file name and the received bytes. */
  async download(name: string) {
    await this.files.contextMenuTrigger(name).click()
    const item = this.page.locator(
      '[id^="oc-files-context-actions"] :is(.oc-files-actions-download-file-trigger, .oc-files-actions-download-archive-trigger)'
    )
    const event = this.page.waitForEvent('download')
    await item.click()
    return this.read(await event)
  }

  private async read(download: Download) {
    expect(await download.failure(), 'download failure').toBeNull()
    return { fileName: download.suggestedFilename(), content: await fs.readFile(await download.path()) }
  }
}
