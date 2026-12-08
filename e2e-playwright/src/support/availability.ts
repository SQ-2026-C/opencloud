import { request } from '@playwright/test'
import { config } from '../config'

export const INCONCLUSIVE = 'INCONCLUSIVE'

/**
 * Is the system under test reachable? A test that cannot run because the system is not
 * available gets the verdict INCONCLUSIVE (not FAIL): its result says nothing about the requirement.
 */
export async function checkAvailability(): Promise<{ available: boolean; reason: string }> {
  const ctx = await request.newContext({ ignoreHTTPSErrors: true })
  try {
    const res = await ctx.get(`${config.baseURL}/config.json`, { timeout: 10_000 })
    return res.ok()
      ? { available: true, reason: '' }
      : { available: false, reason: `${config.baseURL}/config.json answered HTTP ${res.status()}` }
  } catch (e) {
    return { available: false, reason: `${config.baseURL} not reachable: ${(e as Error).message.split('\n')[0]}` }
  } finally {
    await ctx.dispose()
  }
}
