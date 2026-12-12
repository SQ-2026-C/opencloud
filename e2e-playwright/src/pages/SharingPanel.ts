import { expect, type Locator, type Page } from '@playwright/test'
import { CreateLinkModal } from './CreateLinkModal'
import type { FilesPage } from './FilesPage'

/** Page Object: the "Shares" panel of the right sidebar (people + public links of one resource). */
export class SharingPanel {
  readonly root: Locator
  readonly addLinkButton: Locator
  readonly links: Locator
  readonly modal: CreateLinkModal

  constructor(readonly page: Page) {
    this.root = page.locator('#oc-files-sharing-sidebar')
    this.addLinkButton = page.locator('#files-file-link-add')
    this.links = page.locator('#oc-files-file-link').locator('.files-links-name')
    this.modal = new CreateLinkModal(page)
  }

  /** Opens the panel for a resource through its context menu ("⋮" › Share). */
  async openFor(files: FilesPage, name: string) {
    await files.contextMenuTrigger(name).click()
    await this.page.locator('.oc-files-actions-show-shares-trigger:visible').first().click()
    await expect(this.addLinkButton).toBeVisible()
  }

  async openCreateLinkDialog() {
    await this.addLinkButton.click()
    await this.modal.waitOpen()
  }

  /** One entry of "Public links": its role label and the "has password" indicator. */
  linkItem(index = 0) {
    const item = this.page.locator('#oc-files-file-link li').nth(index)
    return {
      root: item,
      role: item.locator('.link-current-role').first(),
      hasPassword: item.locator('.oc-files-file-link-has-password')
    }
  }
}
