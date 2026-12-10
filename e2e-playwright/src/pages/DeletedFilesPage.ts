import { expect, type Locator, type Page } from '@playwright/test'

const attr = (value: string) => value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')

/** Page Object: "Deleted files" (trash bin) of the Personal space. Only what the link scenario needs. */
export class DeletedFilesPage {
  readonly navLink: Locator

  constructor(readonly page: Page) {
    this.navLink = page.locator('a[href^="/files/trash/"]').first()
  }

  resource(name: string): Locator {
    return this.page.locator(`.oc-resource-name[data-test-resource-name="${attr(name)}"]`)
  }

  async open() {
    await this.navLink.click()
    await this.page.waitForURL(/\/files\/trash\//)
  }

  async restore(name: string) {
    await expect(this.resource(name)).toBeVisible()
    await this.page.locator(`[data-test-context-menu-resource-name="${attr(name)}"]`).click()
    await this.page.locator('.oc-files-actions-restore-trigger:visible').first().click()
    await expect(this.resource(name)).toHaveCount(0)
  }
}
