import { expect, type Locator, type Page } from '@playwright/test'

type ShareRole = 'view' | 'edit'

/** Page Object (component): the sidebar panel used to share a resource with people. */
export class ShareDialog {
  readonly root: Locator
  readonly inviteForm: Locator
  readonly inviteInput: Locator
  readonly inviteButton: Locator
  readonly roleButton: Locator

  constructor(readonly page: Page) {
    this.root = page.locator('#oc-files-sharing-sidebar')
    this.inviteForm = this.root.getByTestId('new-collaborators-form')
    this.inviteInput = this.inviteForm.locator('#files-share-invite-input')
    this.inviteButton = this.inviteForm.getByTestId('new-collaborators-form-create-button')
    this.roleButton = this.inviteForm.locator('#files-collaborators-role-button-new')
  }

  recipientOption(displayName: string): Locator {
    return this.inviteForm.getByTestId(`recipient-autocomplete-item-${displayName}`)
  }

  recipient(displayName: string): Locator {
    return this.root.getByTestId(`collaborator-user-item-${displayName}`)
  }

  async waitOpen() {
    await expect(this.root).toBeVisible()
    await expect(this.inviteInput).toBeVisible()
  }

  async selectRecipient(identifier: string, displayName: string) {
    await this.inviteInput.fill(identifier)
    const option = this.recipientOption(displayName)
    await expect(option).toBeVisible()
    await option.click()
  }

  async submitInvitation() {
    await expect(this.inviteButton).toBeEnabled()
    await this.inviteButton.click()
  }

  async selectRole(role: ShareRole) {
    await expect(this.roleButton).toBeVisible()
    await this.roleButton.click()

    const roleLabel = role === 'view' ? 'Can view' : 'Can edit'
    const option = this.page.getByRole('menuitem', { name: new RegExp(`^${roleLabel}\\b`) })
    await expect(option).toBeVisible()
    await option.click()
    await expect(this.roleButton).toContainText(roleLabel)
  }

  async removeRecipient(displayName: string) {
    const recipient = this.recipient(displayName)
    await recipient.locator('.collaborator-edit-dropdown-options-btn').click()
    await recipient.locator('.remove-share').click()

    const confirmButton = this.page.locator('.oc-modal-body-actions-confirm')
    await expect(confirmButton).toBeVisible()
    await Promise.all([
      this.page.waitForResponse(
        (response) =>
          response.url().includes('permissions') &&
          response.status() === 204 &&
          response.request().method() === 'DELETE'
      ),
      confirmButton.click()
    ])
    await expect(recipient).toHaveCount(0)
  }

  async expectRecipientVisible(displayName: string) {
    await expect(this.recipient(displayName)).toBeVisible()
  }
}
