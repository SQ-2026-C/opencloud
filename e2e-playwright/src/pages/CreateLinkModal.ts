import { expect, type Locator, type Page } from '@playwright/test'

/** Text of each password-policy rule, as the UI shows it (FR-LNK-03). */
export const PolicyRule = {
  minLength: '8+ letters',
  maxLength: 'At most 72 characters',
  upper: '1+ uppercase letters',
  lower: '1+ lowercase letters',
  digit: '1+ numbers',
  special: '1+ special characters'
} as const
export type PolicyRuleName = keyof typeof PolicyRule

/**
 * Page Object (component): the "Copy link for »name«" dialog opened by Share › Add link.
 * Simple mode shows the role and the proposed password; "Options" switches to advanced mode
 * (role dropdown, password input with the policy rules, expiration date).
 */
export class CreateLinkModal {
  readonly root: Locator
  readonly optionsButton: Locator
  readonly passwordInput: Locator
  readonly rules: Locator
  readonly roleToggle: Locator
  readonly roleOptions: Locator
  readonly confirmButton: Locator

  constructor(readonly page: Page) {
    this.root = page.locator('.oc-modal')
    this.optionsButton = this.root.locator('.link-modal-advanced-mode-button')
    this.passwordInput = this.root.locator('.link-modal-password-input input[type="password"], .link-modal-password-input input[type="text"]').first()
    this.rules = this.root.locator('.oc-text-input-password-policy-rule')
    this.roleToggle = this.root.locator('.link-role-dropdown-toggle')
    this.roleOptions = page.locator('.link-role-dropdown .role-dropdown-list [id^="files-role-"]')
    // The confirm button is teleported into the modal's action bar.
    this.confirmButton = this.root.locator('.link-modal-confirm.oc-modal-body-actions-confirm')
  }

  async waitOpen() {
    await expect(this.root).toBeVisible()
    await expect(this.confirmButton).toBeVisible()
  }

  /** Simple mode: role shown as text, e.g. "Can view". */
  selectedRoleText() {
    return this.root.locator('.font-semibold').first()
  }

  /** Simple mode: the line with the proposed password ("Password: <value>"). */
  proposedPassword() {
    return this.root.getByText('Password:', { exact: true }).locator('..')
  }

  async switchToAdvanced() {
    await this.optionsButton.click()
    await expect(this.passwordInput).toBeVisible()
  }

  async setPassword(password: string) {
    await this.passwordInput.fill(password)
    await expect(this.passwordInput).toHaveValue(password)
  }

  /** Error message under the password input (e.g. a rejection by the server). */
  passwordError() {
    return this.root.locator('.link-modal-password-input [id$="-message"]')
  }

  /** Labels of the rules shown as not met (the label carries the error class). */
  unmetRules() {
    return this.rules.locator('.oc-text-input-danger')
  }

  async expectUnmetRules(expected: PolicyRuleName[]) {
    await expect(this.rules).toHaveCount(Object.keys(PolicyRule).length)
    await expect(this.unmetRules()).toHaveText(expected.map((r) => PolicyRule[r]))
  }

  async openRoleDropdown() {
    await this.roleToggle.click()
    await expect(this.roleOptions.first()).toBeVisible()
  }

  async selectRole(label: string) {
    await this.openRoleDropdown()
    await this.roleOptions.filter({ hasText: label }).first().click()
    await expect(this.roleToggle).toContainText(label)
  }

  async confirm() {
    await expect(this.confirmButton).toBeEnabled()
    await this.confirmButton.click()
    await expect(this.root).toHaveCount(0)
  }
}
