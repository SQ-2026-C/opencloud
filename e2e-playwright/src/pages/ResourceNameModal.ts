import { expect, type Locator, type Page } from '@playwright/test'

/**
 * Page Object (component): the dialog used both for "Create a new folder" and "Rename folder".
 *
 * The recorded XPaths (//*[@id="oc-modal-actions-<uuid>"]/button, //*[@id="oc-textinput-12"])
 * contain ids that are generated on every page load, so they are replaced by stable locators:
 * the modal's role and the CSS classes the component always renders.
 */
export class ResourceNameModal {
  readonly root: Locator
  readonly title: Locator
  readonly input: Locator
  readonly message: Locator
  readonly confirmButton: Locator
  readonly cancelButton: Locator

  constructor(readonly page: Page) {
    this.root = page.locator('.oc-modal[role="dialog"]')
    this.title = this.root.locator('.oc-modal-title h2')
    this.input = this.root.locator('input[type="text"]').first()
    this.message = this.root.locator('.oc-text-input-message')
    this.confirmButton = this.root.locator('.oc-modal-body-actions-confirm')
    this.cancelButton = this.root.locator('.oc-modal-title-actions-cancel')
  }

  async waitOpen() {
    await expect(this.root).toBeVisible()
    await expect(this.input).toBeEditable()
  }

  async fillName(name: string) {
    await this.input.fill(name)
  }

  async confirm() {
    await expect(this.confirmButton).toBeEnabled()
    await this.confirmButton.click()
    await this.waitClosed()
  }

  async cancel() {
    await this.cancelButton.click()
    await this.waitClosed()
  }

  async waitClosed() {
    await expect(this.root).toHaveCount(0)
  }

  /** The dialog shows `message` and does not allow confirming. */
  async expectRejected(message: string | RegExp) {
    await expect(this.message).toHaveText(message)
    await expect(this.confirmButton).toBeDisabled()
    await expect(this.input).toHaveAttribute('aria-invalid', 'true')
  }

  /** No validation message and the confirm button is enabled. */
  async expectAccepted() {
    await expect(this.message).toHaveText('')
    await expect(this.confirmButton).toBeEnabled()
  }
}
