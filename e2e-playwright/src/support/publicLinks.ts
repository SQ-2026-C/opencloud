import { request, type APIRequestContext, type APIResponse, type Page } from '@playwright/test'
import { config } from '../config'
import type { WebDav } from './webdav'

/** OCS share permissions of a public link on a file. */
export const LinkRole = { canView: 1, canEdit: 15 } as const
export type LinkRoleName = keyof typeof LinkRole

export interface PublicLink {
  id: string
  token: string
  url: string
  /** As reported by the server ("YYYY-MM-DD HH:MM:SS", UTC) or null. */
  expiration: string | null
}

export interface CreateResult {
  status: number
  /** OCS meta.message: the reason given by the server. */
  message: string
  link?: PublicLink
}

const OCS_SHARES = '/ocs/v2.php/apps/files_sharing/api/v1/shares'

async function ocsBody(res: APIResponse) {
  try {
    const body = await res.json()
    return { message: String(body?.ocs?.meta?.message ?? ''), data: body?.ocs?.data }
  } catch {
    return { message: (await res.text()).slice(0, 200), data: undefined }
  }
}

const toLink = (d: any): PublicLink => ({ id: String(d.id), token: d.token, url: d.url, expiration: d.expiration || null })

/**
 * Owner side: public links through the OCS sharing API (another point of entry of the system).
 * Uses the bearer token of the logged-in owner (taken from the web app, like the WebDAV helper).
 * Used to create links for API-level cases, and to read back the URL of a link created in the UI
 * (headless browsers cannot read the clipboard).
 */
export class PublicLinksApi {
  constructor(
    private readonly page: Page,
    private readonly webdav: WebDav
  ) {}

  async create(path: string, opts: { password?: string; role?: LinkRoleName; expireDate?: string } = {}): Promise<CreateResult> {
    const form: Record<string, string> = {
      path: `/${path}`,
      shareType: '3',
      permissions: String(LinkRole[opts.role ?? 'canView'])
    }
    if (opts.password !== undefined) form.password = opts.password
    if (opts.expireDate !== undefined) form.expireDate = opts.expireDate
    const res = await this.page.request.post(`${config.baseURL}${OCS_SHARES}?format=json`, {
      headers: { ...(await this.webdav.headers()), 'OCS-APIRequest': 'true' },
      form
    })
    const { message, data } = await ocsBody(res)
    return { status: res.status(), message, link: res.ok() && data?.token ? toLink(data) : undefined }
  }

  /** The public links of a resource of the owner's Personal space. */
  async list(path: string): Promise<PublicLink[]> {
    const res = await this.page.request.get(`${config.baseURL}${OCS_SHARES}?format=json&path=${encodeURIComponent('/' + path)}`, {
      headers: { ...(await this.webdav.headers()), 'OCS-APIRequest': 'true' }
    })
    if (!res.ok()) return []
    const { data } = await ocsBody(res)
    return (Array.isArray(data) ? data : []).filter((s: any) => Number(s.share_type) === 3).map(toLink)
  }

  async remove(link: PublicLink) {
    const res = await this.page.request.delete(`${config.baseURL}${OCS_SHARES}/${link.id}?format=json`, {
      headers: { ...(await this.webdav.headers()), 'OCS-APIRequest': 'true' }
    })
    return res.status()
  }
}

/**
 * Visitor side: what someone WITHOUT an account can do with a link, through the public WebDAV
 * endpoint the web app itself uses (/dav/public-files/<token>, basic auth "public:<password>").
 * A fresh request context: no cookies, no token of the owner.
 */
export class Visitor {
  private constructor(private readonly ctx: APIRequestContext) {}

  static async create() {
    return new Visitor(await request.newContext({ baseURL: config.baseURL, ignoreHTTPSErrors: true }))
  }

  private auth(password?: string) {
    return password === undefined ? {} : { Authorization: `Basic ${Buffer.from(`public:${password}`).toString('base64')}` }
  }

  /** HTTP status of opening the link (207 = access). */
  async open(token: string, password?: string) {
    const res = await this.ctx.fetch(`/dav/public-files/${token}/`, { method: 'PROPFIND', headers: { Depth: '0', ...this.auth(password) } })
    return res.status()
  }

  async read(token: string, file: string, password?: string) {
    const res = await this.ctx.get(`/dav/public-files/${token}/${encodeURIComponent(file)}`, { headers: this.auth(password) })
    return { status: res.status(), body: await res.text() }
  }

  async write(token: string, file: string, content: string, password?: string) {
    const res = await this.ctx.put(`/dav/public-files/${token}/${encodeURIComponent(file)}`, { headers: this.auth(password), data: content })
    return res.status()
  }

  dispose() {
    return this.ctx.dispose()
  }
}
