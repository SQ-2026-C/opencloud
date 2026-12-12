import { expect, type Locator, type Page } from '@playwright/test'

/**
 * Page Object: what a visitor WITHOUT an account sees when opening a public link (/s/<token>):
 * the password prompt, its error, the "resource could not be located" card, then the resource.
 * Must be used with a browser context that has no session.
 */
export class PublicLinkPage {
  readonly card: Locator
  readonly passwordInput: Locator
  readonly continueButton: Locator
  readonly errorCard: Locator

  constructor(readonly page: Page) {
    this.card = page.locator('.oc-link-resolve')
    this.passwordInput = this.card.locator('input[type="password"]')
    this.continueButton = this.card.locator('.oc-login-authorize-button')
    this.errorCard = this.card.getByTestId('error-message')
  }

  async open(url: string) {
    await this.page.goto(url)
    await expect(this.card).toBeVisible()
  }

  async expectPasswordPrompt() {
    await expect(this.card).toContainText('This link is password-protected')
    await expect(this.passwordInput).toBeVisible()
  }

  async submitPassword(password: string) {
    await this.passwordInput.fill(password)
    await this.continueButton.click()
  }

  async expectIncorrectPassword() {
    await expect(this.card.getByText('Incorrect password').first()).toBeVisible()
    await expect(this.passwordInput).toBeVisible()
  }

  async expectNotLocated() {
    await expect(this.errorCard).toHaveText(/could not be located/)
  }

  /** Access granted: the prompt is gone and the resource's content is shown. */
  async expectContent(text: string) {
    await expect(this.card).toHaveCount(0)
    await expect(this.page.getByText(text).first()).toBeVisible()
  }
}
