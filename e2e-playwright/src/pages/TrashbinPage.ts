import { expect, type Locator, type Page } from '@playwright/test'

/** Escape a value for use inside a CSS attribute selector in double quotes. */
const attr = (value: string) => value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')

/**
 * Page Object: the trash bin ("Deleted files") of the Personal space of the logged-in user.
 *
 * Locators come from the components of OpenCloud Web (GenericTrash.vue, useFileActionsRestore.ts,
 * useFileActionsDelete.ts, useFileActionsDeleteResources.ts): CSS classes of the actions and
 * data-test attributes, never positions or generated ids.
 */
export class TrashbinPage {
  readonly emptyTrashBinButton: Locator
  readonly emptyMessage: Locator
  readonly listFooter: Locator
  readonly contextMenu: Locator
  readonly notification: Locator
  readonly dialog: Locator
  readonly dialogTitle: Locator
  readonly dialogConfirm: Locator

  constructor(
    readonly page: Page,
    private readonly user: string
  ) {
    this.emptyTrashBinButton = page.locator('.oc-files-actions-empty-trash-bin-trigger')
    this.emptyMessage = page.locator('#files-trashbin-empty')
    this.listFooter = page.getByTestId('files-list-footer-info')
    this.contextMenu = page.locator('div[id^="context-menu-drop"]')
    this.notification = page.locator('.oc-notification-message-title')
    this.dialog = page.locator('.oc-modal[role="dialog"]')
    this.dialogTitle = this.dialog.locator('.oc-modal-title h2')
    this.dialogConfirm = this.dialog.locator('.oc-modal-body-actions-confirm')
  }

  /**
   * A deleted resource in the trash bin list, by its original path relative to the space root
   * (e.g. "file.txt" or "folder/file.txt"). The trash bin shows the path next to the name, so the
   * resource-name attribute is "folder/file.txt" for a nested item; the path attribute is matched instead.
   */
  resource(path: string): Locator {
    const p = attr(path.replace(/^\/+/, ''))
    return this.page.locator(
      `.oc-resource-name[data-test-resource-path="/${p}"], .oc-resource-name[data-test-resource-path="${p}"]`
    )
  }

  /** The "⋮" button of a deleted resource (the attribute holds the name, not the path). */
  contextMenuTrigger(path: string): Locator {
    const name = path.split('/').filter(Boolean).at(-1) ?? path
    return this.page.locator(`[data-test-context-menu-resource-name="${attr(name)}"]`)
  }

  async open() {
    await this.page.goto(`/files/trash/personal/${encodeURIComponent(this.user)}`)
    await this.waitLoaded()
  }

  async reload() {
    await this.page.reload()
    await this.waitLoaded()
  }

  /** Observable condition: the "Empty trash bin" button and either the list footer or the empty-state message. */
  async waitLoaded() {
    await expect(this.emptyTrashBinButton).toBeVisible()
    await expect(this.listFooter.or(this.emptyMessage)).toBeVisible()
  }

  async openContextMenu(path: string) {
    await this.contextMenuTrigger(path).click()
    await expect(this.contextMenu).toBeVisible()
  }

  /** Context menu › Restore. No dialog when there is no name conflict at the original location. */
  async restore(path: string) {
    await this.openContextMenu(path)
    await this.contextMenu.locator('button.oc-files-actions-restore-trigger').click()
  }

  /** Context menu › Delete (permanent): opens the confirmation dialog. */
  async openPermanentDeleteDialog(path: string) {
    await this.openContextMenu(path)
    await this.contextMenu.locator('button.oc-files-actions-delete-permanent-trigger').click()
    await expect(this.dialog).toBeVisible()
  }

  async confirmDialog() {
    await this.dialogConfirm.click()
    await expect(this.dialog).toHaveCount(0)
  }

  // ---------- Assertions ----------

  async expectResourceVisible(path: string) {
    await expect(this.resource(path)).toBeVisible()
  }

  async expectResourceAbsent(path: string) {
    await expect(this.resource(path)).toHaveCount(0)
  }
}
