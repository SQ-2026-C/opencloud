import { test, expect, GOOD_PASSWORD, utcDate } from '../src/fixtures-public-link'
import type { PolicyRuleName } from '../src/pages/CreateLinkModal'

/**
 * Functionality: Public link (Enlace público): role, password, expiration. OpenCloud Web + public access.
 * Requirements: src/requirements-public-link.ts (FR-LNK-01 … FR-LNK-10). Test design: README, "Public link".
 * Run only these:  npx playwright test public-link   |   one requirement:  npx playwright test --grep @FR-LNK-03
 *
 * Interfaces: the owner works in the UI (Page Objects) for the main course and a few exception courses;
 * the breadth of the password policy, the decision table and the link lifecycle go through the system's
 * HTTP boundary (OCS sharing API for the owner, public WebDAV for the visitor), as in Lab 3.
 */

const x = (n: number) => 'x'.repeat(n)

// Equivalence classes (P) and boundaries (L) of the link password (FR-LNK-03); rules the UI must show as not met.
const passwordClasses: { id: string; cls: string; pw: string; unmet: PolicyRuleName[]; api: RegExp | null }[] = [
  { id: 'a', cls: 'P1 typical valid', pw: GOOD_PASSWORD, unmet: [], api: null },
  { id: 'b', cls: 'P2 empty', pw: '', unmet: ['minLength', 'upper', 'lower', 'digit', 'special'], api: /password/i },
  { id: 'c', cls: 'P3 no uppercase', pw: 'abcdefg1!', unmet: ['upper'], api: /uppercase/i },
  { id: 'd', cls: 'P4 no lowercase', pw: 'ABCDEFG1!', unmet: ['lower'], api: /lowercase/i },
  { id: 'e', cls: 'P5 no digit', pw: 'Abcdefgh!', unmet: ['digit'], api: /number|digit/i },
  { id: 'f', cls: 'P6 no special character', pw: 'Abcdefgh1', unmet: ['special'], api: /special/i },
  { id: 'g', cls: 'L1 7 characters (min-1)', pw: 'Abcde1!', unmet: ['minLength'], api: /8 characters/i },
  { id: 'h', cls: 'L2 8 characters (min)', pw: 'Abcdef1!', unmet: [], api: null },
  { id: 'i', cls: 'L3 72 characters (max)', pw: 'Aa1!' + x(68), unmet: [], api: null },
  { id: 'j', cls: 'L4 73 characters (max+1)', pw: 'Aa1!' + x(69), unmet: ['maxLength'], api: /72|characters|long/i }
]

/** Independent oracle of the policy (FR-LNK-03), used to judge the password the system generates. */
const satisfiesPolicy = (pw: string) =>
  pw.length >= 8 && pw.length <= 72 && /[A-Z]/.test(pw) && /[a-z]/.test(pw) && /\d/.test(pw) && /[^A-Za-z0-9]/.test(pw)

const expectRejected = (r: { status: number; message: string; link?: unknown }, reason: RegExp) => {
  expect(r.link, 'no link must be created').toBeUndefined()
  expect(r.status, `client error (4xx) expected; server said: "${r.message}"`).toBeGreaterThanOrEqual(400)
  expect(r.status, `client error (4xx) expected; server said: "${r.message}"`).toBeLessThan(500)
  expect(r.message).toMatch(reason)
}

// ---------------------------------------------------------------- UI: owner

test.describe('Public link: create in the UI (owner)', () => {
  let file: { name: string; content: string }

  test.beforeEach(async ({ seedFile, filesPage, sharing }) => {
    file = await seedFile('link')
    await filesPage.open()
    await sharing.openFor(filesPage, file.name)
    await sharing.openCreateLinkDialog()
  })

  test('TC-LNK-01 Create a link with the proposed settings (main course)', { tag: ['@FR-LNK-01', '@FR-LNK-02'] }, async ({ sharing }) => {
    await expect(sharing.modal.selectedRoleText()).toHaveText('Can view')
    await expect(sharing.modal.proposedPassword()).toHaveText(/^Password:\s*\S{8,}$/)

    await sharing.modal.confirm()

    const item = sharing.linkItem(0)
    await expect(item.role).toHaveText(/Can view/)
    await expect(item.hasPassword).toBeVisible()
  })

  test('TC-LNK-02 Roles offered for a file link: Can view, Can edit (EP)', { tag: ['@FR-LNK-01'] }, async ({ sharing }) => {
    await sharing.modal.switchToAdvanced()
    await sharing.modal.openRoleDropdown()
    await expect(sharing.modal.roleOptions).toHaveCount(2)
    await expect(sharing.modal.roleOptions.nth(0)).toContainText('Can view')
    await expect(sharing.modal.roleOptions.nth(1)).toContainText('Can edit')
  })

  for (const c of passwordClasses) {
    test(`TC-LNK-03${c.id} Password policy shown in the UI: ${c.cls} (EP/BVA)`, { tag: ['@FR-LNK-03'] }, async ({ sharing }) => {
      await sharing.modal.switchToAdvanced()
      await sharing.modal.setPassword(c.pw)

      await sharing.modal.expectUnmetRules(c.unmet)
      if (c.unmet.length) await expect(sharing.modal.confirmButton).toBeDisabled()
      else await expect(sharing.modal.confirmButton).toBeEnabled()
    })
  }

  test('TC-LNK-04 The proposed password satisfies the policy (EP)', { tag: ['@FR-LNK-02', '@FR-LNK-03'] }, async ({ sharing }) => {
    await sharing.modal.switchToAdvanced()
    const generated = await sharing.modal.passwordInput.inputValue()

    expect(satisfiesPolicy(generated), `generated password "${generated}"`).toBe(true)
    await sharing.modal.expectUnmetRules([])
  })
})

test('TC-LNK-06 A banned password is rejected in the UI after confirming (EP, exception course)', { tag: ['@FR-LNK-04'] }, async ({ seedFile, filesPage, sharing, links }) => {
  const file = await seedFile('banned-ui')
  await filesPage.open()
  await sharing.openFor(filesPage, file.name)
  await sharing.openCreateLinkDialog()
  await sharing.modal.switchToAdvanced()
  await sharing.modal.setPassword('OpenCloud-1')

  // The UI does not know the banned list: every rule is shown as met and "Copy link" is enabled (H-5).
  await sharing.modal.expectUnmetRules([])
  await sharing.modal.confirmButton.click()

  // The server rejects it: the dialog stays open with the reason, and no link exists.
  await expect(sharing.modal.root.getByText(/commonly used/)).toBeVisible()
  await expect(sharing.modal.root).toBeVisible()
  expect(await links.list(file.name)).toHaveLength(0)
})

// ---------------------------------------------------------------- UI: visitor

test('TC-LNK-05 Visitor without / with a wrong password gets no access (exception course)', { tag: ['@FR-LNK-05'] }, async ({ seedFile, links, visitorPage }) => {
  const file = await seedFile('visitor')
  const { link } = await links.create(file.name, { password: GOOD_PASSWORD })
  expect(link, 'precondition: link created').toBeDefined()

  await visitorPage.open(link!.url)
  await visitorPage.expectPasswordPrompt()
  await expect(visitorPage.continueButton).toBeDisabled() // R3: no password → cannot continue

  await visitorPage.submitPassword('Incorrecta-2026') // R4: wrong password
  await visitorPage.expectIncorrectPassword()
  await expect(visitorPage.page.getByText(file.content.trim())).toHaveCount(0)
})

// ---------------------------------------------------------------- API: password (decision table R1, R2; EP/BVA)

test.describe('Public link: password rules at the API', () => {
  test('TC-LNK-10 A link without password is rejected (decision table R1)', { tag: ['@FR-LNK-02', '@FR-LNK-10'] }, async ({ seedFile, links }) => {
    const file = await seedFile('nopw')
    expectRejected(await links.create(file.name), /missing required password/i)
    expect(await links.list(file.name)).toHaveLength(0)
  })

  for (const c of passwordClasses.filter((c) => c.id !== 'b')) {
    const tags = c.api ? ['@FR-LNK-03', '@FR-LNK-10'] : ['@FR-LNK-03']
    test(`TC-LNK-11${c.id} API password policy: ${c.cls} (EP/BVA, decision table R2)`, { tag: tags }, async ({ seedFile, links }) => {
      const file = await seedFile(`pw-${c.id}`)
      const r = await links.create(file.name, { password: c.pw })
      if (c.api) expectRejected(r, c.api)
      else expect(r.link, `accepted; server said ${r.status} "${r.message}"`).toBeDefined()
    })
  }

  test('TC-LNK-12 A banned password is rejected even if it satisfies the rules (EP)', { tag: ['@FR-LNK-04', '@FR-LNK-10'] }, async ({ seedFile, links }) => {
    const file = await seedFile('banned')
    expect(satisfiesPolicy('OpenCloud-1'), 'the value satisfies the rules').toBe(true)
    expectRejected(await links.create(file.name, { password: 'OpenCloud-1' }), /commonly used/i)
  })
})

// ---------------------------------------------------------------- API: access (decision table R3–R7)

test.describe('Public link: what the visitor can do', () => {
  test('TC-LNK-13 Access only with the correct password (decision table R3, R4, R5)', { tag: ['@FR-LNK-05'] }, async ({ seedFile, links, visitor }) => {
    const file = await seedFile('access')
    const { link } = await links.create(file.name, { password: GOOD_PASSWORD })

    expect(await visitor.open(link!.token), 'R3 no password').toBe(401)
    expect(await visitor.open(link!.token, 'Incorrecta-2026'), 'R4 wrong password').toBe(401)
    expect(await visitor.open(link!.token, GOOD_PASSWORD), 'R5 correct password').toBe(207)
    expect(await visitor.read(link!.token, file.name, GOOD_PASSWORD)).toEqual({ status: 200, body: file.content })
  })

  test('TC-LNK-14 "Can view": the visitor cannot modify the file (decision table R6)', { tag: ['@FR-LNK-06'] }, async ({ seedFile, links, visitor, webdav }) => {
    const file = await seedFile('view')
    const { link } = await links.create(file.name, { password: GOOD_PASSWORD, role: 'canView' })

    expect(await visitor.write(link!.token, file.name, 'changed by visitor', GOOD_PASSWORD)).toBe(403)
    expect(await webdav.readFile(file.name)).toBe(file.content)
  })

  test('TC-LNK-15 "Can edit": the visitor can modify the file (decision table R7)', { tag: ['@FR-LNK-06'] }, async ({ seedFile, links, visitor, webdav }) => {
    const file = await seedFile('edit')
    const { link } = await links.create(file.name, { password: GOOD_PASSWORD, role: 'canEdit' })

    const status = await visitor.write(link!.token, file.name, 'changed by visitor\n', GOOD_PASSWORD)
    expect([200, 201, 204]).toContain(status)
    expect(await webdav.readFile(file.name)).toBe('changed by visitor\n')
  })
})

// ---------------------------------------------------------------- API: lifecycle (state transitions)

test.describe('Public link: lifecycle', () => {
  test('TC-LNK-16 Expiration yesterday is rejected (BVA: date, past)', { tag: ['@FR-LNK-07', '@FR-LNK-10'] }, async ({ seedFile, links }) => {
    const file = await seedFile('exp-past')
    expectRejected(await links.create(file.name, { password: GOOD_PASSWORD, expireDate: utcDate(-1) }), /expir|date|past/i)
  })

  test('TC-LNK-17 Expiration today is accepted and lasts until the end of the day (BVA: date, today)', { tag: ['@FR-LNK-07'] }, async ({ seedFile, links, visitor }) => {
    const file = await seedFile('exp-today')
    const today = utcDate(0)
    const r = await links.create(file.name, { password: GOOD_PASSWORD, expireDate: today })

    expect(r.link, `server said ${r.status} "${r.message}"`).toBeDefined()
    expect(r.link!.expiration).toBe(`${today} 23:59:59`)
    expect(await visitor.open(r.link!.token, GOOD_PASSWORD)).toBe(207)
  })

  test('TC-LNK-18 Active → Expired: access stops when the link expires (state transition)', { tag: ['@FR-LNK-07'] }, async ({ seedFile, links, visitor }) => {
    test.setTimeout(120_000)
    const file = await seedFile('exp-soon')
    const expiresAt = new Date(Date.now() + 20_000)
    const r = await links.create(file.name, { password: GOOD_PASSWORD, expireDate: expiresAt.toISOString().replace(/\.\d+Z$/, 'Z') })
    expect(r.link, `server said ${r.status} "${r.message}"`).toBeDefined()

    expect(await visitor.open(r.link!.token, GOOD_PASSWORD), 'before expiration').toBe(207)
    await expect
      .poll(() => visitor.open(r.link!.token, GOOD_PASSWORD), { message: 'after expiration', timeout: 90_000, intervals: [3_000] })
      .not.toBe(207)
    expect(Date.now(), 'access must not stop before the expiration').toBeGreaterThanOrEqual(expiresAt.getTime() - 1_000)
  })

  test('TC-LNK-20 The reported expiration equals the one that was set', { tag: ['@FR-LNK-07'] }, async ({ seedFile, links }) => {
    const file = await seedFile('exp-report')
    // Minutes ≠ seconds on purpose (10:20:30): with 23:59:59 a mix-up of the two fields is invisible.
    const set = `${utcDate(1)}T10:20:30Z`
    const r = await links.create(file.name, { password: GOOD_PASSWORD, expireDate: set })

    expect(r.link, `server said ${r.status} "${r.message}"`).toBeDefined()
    expect(r.link!.expiration).toBe(`${utcDate(1)} 10:20:30`)
  })

  test('TC-LNK-19 Active → Deleted: a deleted link gives no access (state transition)', { tag: ['@FR-LNK-08'] }, async ({ seedFile, links, visitor }) => {
    const file = await seedFile('del-link')
    const { link } = await links.create(file.name, { password: GOOD_PASSWORD })
    expect(await visitor.open(link!.token, GOOD_PASSWORD), 'precondition: link works').toBe(207)

    expect(await links.remove(link!)).toBe(200)
    expect(await visitor.open(link!.token, GOOD_PASSWORD)).not.toBe(207)
  })
})

// ---------------------------------------------------------------- Scenarios

test.describe('Scenarios (two actors, chained functionalities)', () => {
  test('SC-LNK-01 Owner creates a link with own password in the UI → visitor: wrong, then correct password → sees the file', { tag: ['@FR-LNK-01', '@FR-LNK-03', '@FR-LNK-05'] }, async ({ seedFile, filesPage, sharing, links, visitorPage }) => {
    const file = await seedFile('sc1', 'informe trimestral: ventas 2026\n')
    const password = 'Informe-2026!'

    await filesPage.open()
    await sharing.openFor(filesPage, file.name)
    await sharing.openCreateLinkDialog()
    await sharing.modal.switchToAdvanced()
    await sharing.modal.setPassword(password)
    await sharing.modal.expectUnmetRules([])
    await sharing.modal.confirm()
    await expect(sharing.linkItem(0).hasPassword).toBeVisible()

    // The URL cannot be read from the clipboard in a headless browser: read it back from the system.
    const created = await links.list(file.name)
    expect(created).toHaveLength(1)

    await visitorPage.open(created[0].url)
    await visitorPage.expectPasswordPrompt()
    await visitorPage.submitPassword('Informe-2025!')
    await visitorPage.expectIncorrectPassword()
    await visitorPage.submitPassword(password)
    await visitorPage.expectContent('informe trimestral: ventas 2026')
  })

  test('SC-LNK-02 Link → owner deletes the file → visitor → owner restores it → visitor (F1 → F3 → F4)', { tag: ['@FR-LNK-05', '@FR-LNK-09'] }, async ({ seedFile, filesPage, deletedFiles, links, visitor, visitorPage, page }) => {
    const file = await seedFile('sc2')
    const { link } = await links.create(file.name, { password: GOOD_PASSWORD })
    expect(await visitor.open(link!.token, GOOD_PASSWORD), 'Active: link works').toBe(207)

    // Owner deletes the file in the UI (it goes to the trash bin; no confirmation is asked).
    await filesPage.open()
    await filesPage.contextMenuTrigger(file.name).click()
    await page.locator('.oc-files-actions-delete-trigger:visible').first().click()
    await filesPage.expectResourceAbsent(file.name)

    // FR-LNK-09: while the file is in the trash bin the link gives no access.
    await visitorPage.open(link!.url)
    await visitorPage.submitPassword(GOOD_PASSWORD)
    await visitorPage.expectNotLocated()

    // Owner restores the file.
    await deletedFiles.open()
    await deletedFiles.restore(file.name)

    // No requirement says whether deleting a file must revoke its links (gap H-1): record what happens.
    const after = await visitor.open(link!.token, GOOD_PASSWORD)
    test.info().annotations.push({
      type: 'finding',
      description: `H-1 requirements gap: after restoring the file the old link ${after === 207 ? 'WORKS AGAIN with the same password' : `gives HTTP ${after}`}`
    })
  })
})
