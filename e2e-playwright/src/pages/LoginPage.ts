import { expect, type Locator, type Page } from '@playwright/test'

/** Page Object: OpenCloud sign-in page (/signin/v1/identifier). */
export class LoginPage {
  readonly username: Locator
  readonly password: Locator
  readonly submit: Locator

  constructor(readonly page: Page) {
    this.username = page.locator('#oc-login-username')
    this.password = page.locator('#oc-login-password')
    this.submit = page.locator('button[type="submit"]')
  }

  /** Opening any protected URL redirects to the sign-in page. */
  async open(protectedPath: string) {
    await this.page.goto(protectedPath)
    await expect(this.username).toBeVisible()
  }

  async login(user: string, password: string) {
    await this.username.fill(user)
    await this.password.fill(password)
    await this.submit.click()
    // Observable condition: we left the sign-in page and are back in the web app.
    await this.page.waitForURL((url) => !url.pathname.startsWith('/signin'))
  }
}
