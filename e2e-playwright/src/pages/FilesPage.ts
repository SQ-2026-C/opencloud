import { expect, type Download, type Locator, type Page } from '@playwright/test'
import { ResourceNameModal } from './ResourceNameModal'
import { ShareDialog } from './ShareDialog'

type FileContextAction = 'download-file' | 'rename' | 'delete'

/** Escape a value for use inside a CSS attribute selector in double quotes. */
const attr = (value: string) => value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')

/** Page Object: the Files app, Personal space of the logged-in user. */
export class FilesPage {
  readonly newButton: Locator
  readonly newFolderButton: Locator
  readonly createFolderInput: Locator
  readonly listFooter: Locator
  readonly contextMenu: Locator
  readonly notification: Locator
  readonly modal: ResourceNameModal
  readonly shareDialog: ShareDialog

  constructor(
    readonly page: Page,
    private readonly user: string
  ) {
    // "+ New" floating action button and its "Folder" entry (ids from the recorded flow; stable)
    this.newButton = page.locator(
      '#app-floating-action-button-com-github-opencloud-eu-web-files-floating-action-button'
    )
    this.newFolderButton = page.locator('#new-folder-btn')
    this.createFolderInput = page.locator('#create-folder-input')
    this.listFooter = page.getByTestId('files-list-footer-info')
    this.contextMenu = page.locator('div[id^="context-menu-drop"]')
    this.notification = page.locator('.oc-notification-message-title')
    this.modal = new ResourceNameModal(page)
    this.shareDialog = new ShareDialog(page)
  }

  /** A resource (tile or row) in the file list, by its exact name. */
  resource(name: string): Locator {
    return this.page.locator(`.oc-resource-name[data-test-resource-name="${attr(name)}"]`)
  }

  /** The "⋮" context menu button of a resource (replaces the id built from the resource's UUID). */
  contextMenuTrigger(name: string): Locator {
    return this.page.locator(`[data-test-context-menu-resource-name="${attr(name)}"]`)
  }

  contextMenuAction(action: FileContextAction): Locator {
    return this.contextMenu.locator(`button.oc-files-actions-${action}-trigger`)
  }

  async open() {
    await this.page.goto(`/files/spaces/personal/${encodeURIComponent(this.user)}`)
    await this.waitLoaded()
  }

  async reload() {
    await this.page.reload()
    await this.waitLoaded()
  }

  /** Observable condition: the "New" button and the list footer ("N items in total") are shown. */
  async waitLoaded() {
    await expect(this.newButton).toBeEnabled()
    await expect(this.listFooter.or(this.page.locator('#files-space-empty'))).toBeVisible()
  }

  // ---------- Create folder ----------

  async openCreateFolderDialog() {
    await this.newButton.click()
    await this.newFolderButton.click()
    await this.modal.waitOpen()
    await expect(this.createFolderInput).toBeVisible()
  }

  async createFolder(name: string) {
    await this.openCreateFolderDialog()
    await this.modal.fillName(name)
    await this.modal.confirm()
    await this.expectResourceVisible(name)
  }

  // ---------- Rename ----------

  async openRenameDialog(name: string) {
    await this.contextMenuTrigger(name).click()
    const renameItem = this.page.locator('#oc-files-context-actions-tertiary .oc-files-actions-rename-trigger')
    await renameItem.click()
    await this.modal.waitOpen()
    await expect(this.modal.input).toHaveValue(name)
  }

  async renameResource(oldName: string, newName: string) {
    await this.openRenameDialog(oldName)
    await this.modal.fillName(newName)
    await this.modal.confirm()
    await this.expectResourceVisible(newName)
    await this.expectResourceAbsent(oldName)
  }

  // ---------- Resource actions ----------

  async openResource(name: string) {
    await this.resource(name).click()
  }

  async openContextMenu(name: string) {
    await this.contextMenuTrigger(name).click()
    await expect(this.contextMenu).toBeVisible()
  }

  async downloadResource(name: string): Promise<Download> {
    await this.openContextMenu(name)
    const [download] = await Promise.all([
      this.page.waitForEvent('download'),
      this.contextMenuAction('download-file').click()
    ])
    return download
  }

  /** Context menu › Delete: moves the resource to the trash bin (no confirmation dialog). */
  async deleteResource(name: string) {
    await this.openContextMenu(name)
    await this.contextMenuAction('delete').click()
  }

  // ---------- Share ----------

  async openShareDialog(name: string) {
    await this.openContextMenu(name)
    const shareItem = this.contextMenu.locator('button.oc-files-actions-show-shares-trigger')
    await expect(shareItem).toBeVisible()
    await shareItem.click()
    await this.shareDialog.waitOpen()
  }

  // ---------- Assertions ----------

  async expectResourceVisible(name: string) {
    await expect(this.resource(name)).toBeVisible()
  }

  async expectResourceAbsent(name: string) {
    await expect(this.resource(name)).toHaveCount(0)
  }
}
