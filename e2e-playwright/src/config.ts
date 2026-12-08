/**
 * Test environment configuration. Override any value with an environment variable,
 * e.g.  OC_BASE_URL=https://host:9200 OC_USER=alice OC_PASSWORD=secret npm test
 */
export const config = {
  baseURL: process.env.OC_BASE_URL ?? 'https://cloud.opencloud.localtest.me:4443',
  user: process.env.OC_USER ?? 'admin',
  // Default matches INITIAL_ADMIN_PASSWORD in opencloud-compose/.env
  password: process.env.OC_PASSWORD ?? 'admin',
  /** Every resource created by the suite starts with this prefix, so leftovers can be purged. */
  dataPrefix: 'e2e-',
  authFile: 'results/.auth/user.json'
}

/** Unique per run: keeps names of different runs from colliding. */
export const runId = Date.now().toString(36)
