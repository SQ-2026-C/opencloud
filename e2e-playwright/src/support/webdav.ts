import { expect, type Page } from '@playwright/test'
import { config } from '../config'

/**
 * Test-data helper. Seeds and removes folders through OpenCloud's WebDAV API
 * (another point of entry of the system), so that:
 *  - rename tests start from a known folder without depending on the "create" UI,
 *  - every resource the suite creates is deleted afterwards.
 * It is NOT used to decide verdicts: results are observed in the UI.
 *
 * Auth: the bearer token the web app keeps in localStorage (it refreshes it itself),
 * so the page must be on the OpenCloud origin.
 */
export class WebDav {
  constructor(private readonly page: Page) {}

  private url(name = '') {
    return `${config.baseURL}/remote.php/dav/files/${encodeURIComponent(config.user)}/${encodeURIComponent(name)}`
  }

  /** Bearer authorization of the logged-in user (also used by the OCS sharing helper). */
  async headers() {
    if (!this.page.url().startsWith(config.baseURL)) {
      await this.page.goto('/')
    }
    const read = () =>
      this.page.evaluate(() => {
        const key = Object.keys(localStorage).find((k) => k.startsWith('oc_oAuth.user:'))
        return key ? (JSON.parse(localStorage.getItem(key)!).access_token as string) : null
      })
    await expect.poll(read, { message: 'access token in localStorage' }).not.toBeNull()
    return { Authorization: `Bearer ${await read()}` }
  }

  /** Names of the entries in the root of the user's Personal space. */
  async list(): Promise<string[]> {
    const res = await this.page.request.fetch(this.url(), {
      method: 'PROPFIND',
      headers: { ...(await this.headers()), Depth: '1' }
    })
    expect(res.status(), 'PROPFIND status').toBe(207)
    const root = new URL(this.url()).pathname
    return [...(await res.text()).matchAll(/<d:href>([^<]*)<\/d:href>/g)]
      .map((m) => decodeURIComponent(m[1]))
      .filter((href) => href !== root)
      .map((href) => href.slice(root.length).replace(/\/$/, ''))
  }

  async exists(name: string) {
    return (await this.list()).includes(name)
  }

  async createFolder(name: string) {
    const res = await this.page.request.fetch(this.url(name), { method: 'MKCOL', headers: await this.headers() })
    expect(res.status(), `MKCOL ${name}`).toBe(201)
  }

  async uploadFile(name: string, content: string) {
    const res = await this.page.request.fetch(this.url(name), { method: 'PUT', headers: await this.headers(), data: content })
    expect([201, 204], `PUT ${name}`).toContain(res.status())
  }

  async readFile(name: string): Promise<string> {
    const res = await this.page.request.fetch(this.url(name), { method: 'GET', headers: await this.headers() })
    expect(res.status(), `GET ${name}`).toBe(200)
    return res.text()
  }

  /** Best effort: a resource that does not exist (404) is fine. */
  async remove(name: string) {
    const res = await this.page.request.fetch(this.url(name), { method: 'DELETE', headers: await this.headers() })
    expect([204, 404], `DELETE ${name}`).toContain(res.status())
  }

  /**
   * Permanently delete, from the trash bin of the Personal space, the entries whose original name
   * starts with `prefix` (DELETE above only moves resources to the trash bin, which keeps growing).
   */
  async purgeTrash(prefix = config.dataPrefix) {
    const headers = await this.headers()
    const drive = await this.page.request.get(`${config.baseURL}/graph/v1.0/me/drive`, { headers })
    expect(drive.status(), 'GET /me/drive').toBe(200)
    const trash = `${config.baseURL}/remote.php/dav/spaces/trash-bin/${(await drive.json()).id}/`
    const res = await this.page.request.fetch(trash, {
      method: 'PROPFIND',
      headers: { ...headers, Depth: '1' },
      data: '<?xml version="1.0"?><d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns"><d:prop><oc:trashbin-original-filename/></d:prop></d:propfind>'
    })
    expect(res.status(), 'PROPFIND trash-bin').toBe(207)
    for (const [, entry] of (await res.text()).matchAll(/<d:response>(.*?)<\/d:response>/gs)) {
      const href = entry.match(/<d:href>([^<]*)<\/d:href>/)?.[1]
      const original = entry.match(/<oc:trashbin-original-filename>([^<]+)<\/oc:trashbin-original-filename>/)?.[1]
      if (href && original?.startsWith(prefix)) {
        await this.page.request.fetch(`${config.baseURL}${href}`, { method: 'DELETE', headers })
      }
    }
  }

  /** Delete leftovers of earlier runs (everything whose name starts with the data prefix). */
  async purge(prefix = config.dataPrefix) {
    for (const name of await this.list()) {
      if (name.startsWith(prefix)) await this.remove(name)
    }
  }
}
