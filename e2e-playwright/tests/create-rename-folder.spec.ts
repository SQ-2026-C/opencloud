import { test, expect } from '../src/fixtures'

/**
 * Functionality: Create folder and rename (Crear carpeta y renombrar) — OpenCloud Web, Personal space.
 * Each test is tagged with the requirements it verifies (see src/requirements.ts).
 * Run one requirement:  npx playwright test --grep @FR-02
 */

// Byte-length boundaries (FR-02: max 255 bytes, UTF-8)
const MAX_BYTES = 255
const pad = (prefix: string, bytes: number, ch = 'x') => prefix + ch.repeat(bytes - Buffer.byteLength(prefix))

// Invalid-name equivalence classes (FR-02); expected messages as shown by the UI.
const invalidNames = [
  { id: 'a', cls: 'empty', name: '', message: 'The name cannot be empty' },
  { id: 'b', cls: 'contains "/"', name: 'e2e-a/b', message: 'The name cannot contain "/"' },
  { id: 'c', cls: 'contains "\\"', name: 'e2e-a\\b', message: 'The name cannot contain "\\"' },
  { id: 'd', cls: 'equals "."', name: '.', message: 'The name cannot be equal to "."' },
  { id: 'e', cls: 'equals ".."', name: '..', message: 'The name cannot be equal to ".."' },
  { id: 'f', cls: 'leading whitespace', name: ' e2e-x', message: 'The name cannot start or end with whitespace' },
  { id: 'g', cls: 'trailing whitespace', name: 'e2e-x ', message: 'The name cannot start or end with whitespace' }
]

test.describe('Create folder', () => {
  test.beforeEach(async ({ filesPage }) => {
    await filesPage.open()
  })

  test('TC-01 Create a folder with a valid name (main course)', { tag: ['@FR-01', '@FR-06'] }, async ({ filesPage, testData }) => {
    const name = testData.track(testData.name('Informe final 2026'))

    await filesPage.createFolder(name)
    await expect(filesPage.modal.root).toHaveCount(0)
    await filesPage.reload()
    await filesPage.expectResourceVisible(name)
  })

  for (const c of invalidNames) {
    test(`TC-02${c.id} Reject invalid name: ${c.cls} (EP)`, { tag: ['@FR-02'] }, async ({ filesPage }) => {
      await filesPage.openCreateFolderDialog()
      await filesPage.modal.fillName(c.name)
      await filesPage.modal.expectRejected(c.message)
    })
  }

  test('TC-03a Name of exactly 255 bytes is accepted (BVA: max)', { tag: ['@FR-01', '@FR-02'] }, async ({ filesPage, testData }) => {
    const name = testData.track(pad(testData.name('max-'), MAX_BYTES))
    expect(Buffer.byteLength(name)).toBe(255)

    await filesPage.createFolder(name)
  })

  test('TC-03b Name of 256 bytes is rejected (BVA: max+1)', { tag: ['@FR-02'] }, async ({ filesPage, testData }) => {
    const name = pad(testData.name('max-'), MAX_BYTES + 1)

    await filesPage.openCreateFolderDialog()
    await filesPage.modal.fillName(name)
    await filesPage.modal.expectRejected('The name is too long')
  })

  test('TC-03c 128 two-byte characters (256 bytes, 128 chars) are rejected (BVA: bytes, not chars)', { tag: ['@FR-02'] }, async ({ filesPage }) => {
    const name = 'ñ'.repeat(128)
    expect(Buffer.byteLength(name)).toBe(256)

    await filesPage.openCreateFolderDialog()
    await filesPage.modal.fillName(name)
    await filesPage.modal.expectRejected('The name is too long')
  })

  test('TC-03d Name of 1 character is accepted (BVA: min)', { tag: ['@FR-01', '@FR-02'] }, async ({ filesPage, testData, webdav }) => {
    // Pick a 1-character name that is not in use, so the test does not depend on existing data.
    const existing = await webdav.list()
    const name = testData.track([...'QZXJKWVY'].find((c) => !existing.includes(c))!)

    await filesPage.reload()
    await filesPage.createFolder(name)
  })

  test('TC-04 Reject a name already used in the same folder', { tag: ['@FR-03'] }, async ({ filesPage, testData }) => {
    const name = await testData.seedFolder(testData.name('dup'))
    await filesPage.reload()

    await filesPage.openCreateFolderDialog()
    await filesPage.modal.fillName(name)
    await filesPage.modal.expectRejected(`The name »${name}« is already taken`)
  })

  test('TC-05 Fixing an invalid name re-enables Create (state transition invalid → valid)', { tag: ['@FR-02', '@FR-01'] }, async ({ filesPage, testData }) => {
    const name = testData.track(testData.name('fixed'))

    await filesPage.openCreateFolderDialog()
    await filesPage.modal.fillName(`${name} `)
    await filesPage.modal.expectRejected('The name cannot start or end with whitespace')
    await filesPage.modal.fillName(name)
    await filesPage.modal.expectAccepted()
    await filesPage.modal.confirm()
    await filesPage.expectResourceVisible(name)
  })

  test('TC-06 Cancelling the create dialog creates nothing (state transition open → closed)', { tag: ['@FR-07'] }, async ({ filesPage, testData }) => {
    const name = testData.track(testData.name('cancelled'))

    await filesPage.openCreateFolderDialog()
    await filesPage.modal.fillName(name)
    await filesPage.modal.cancel()
    await filesPage.expectResourceAbsent(name)
    await filesPage.reload()
    await filesPage.expectResourceAbsent(name)
  })
})

test.describe('Rename folder', () => {
  let original: string

  test.beforeEach(async ({ filesPage, testData }) => {
    original = await testData.seedFolder(testData.name('to-rename'))
    await filesPage.open()
    await filesPage.expectResourceVisible(original)
  })

  test('TC-07 Rename a folder with a valid name (main course)', { tag: ['@FR-04', '@FR-06'] }, async ({ filesPage, testData }) => {
    const renamed = testData.track(testData.name('renamed ñandú'))

    await filesPage.renameResource(original, renamed)
    await filesPage.reload()
    await filesPage.expectResourceVisible(renamed)
    await filesPage.expectResourceAbsent(original)
  })

  for (const c of [invalidNames[0], invalidNames[1], invalidNames[4], invalidNames[6]]) {
    test(`TC-08${c.id} Rename rejects invalid name: ${c.cls} (EP)`, { tag: ['@FR-05', '@FR-02'] }, async ({ filesPage }) => {
      await filesPage.openRenameDialog(original)
      await filesPage.modal.fillName(c.name)
      await filesPage.modal.expectRejected(c.message)
    })
  }

  test('TC-08h Rename rejects a name of 256 bytes (BVA: max+1)', { tag: ['@FR-05', '@FR-02'] }, async ({ filesPage, testData }) => {
    await filesPage.openRenameDialog(original)
    await filesPage.modal.fillName(pad(testData.name('max-'), MAX_BYTES + 1))
    await filesPage.modal.expectRejected('The name is too long')
  })

  test('TC-09 Rename rejects the name of a sibling folder', { tag: ['@FR-05', '@FR-03'] }, async ({ filesPage, testData }) => {
    const sibling = await testData.seedFolder(testData.name('sibling'))
    await filesPage.reload()

    await filesPage.openRenameDialog(original)
    await filesPage.modal.fillName(sibling)
    await filesPage.modal.expectRejected(`The name »${sibling}« is already taken`)
  })

  test('TC-10 Re-entering the current name is not reported as "already taken"', { tag: ['@FR-05', '@FR-03'] }, async ({ filesPage }) => {
    // FR-03 speaks of *another* resource: the folder itself must not count as a conflict.
    await filesPage.openRenameDialog(original)
    await filesPage.modal.fillName(`${original}x`)
    await filesPage.modal.fillName(original)
    await expect(filesPage.modal.message).not.toHaveText(/already taken/)
  })

  test('TC-11 Cancelling the rename dialog keeps the original name', { tag: ['@FR-07'] }, async ({ filesPage, testData }) => {
    const renamed = testData.track(testData.name('not-applied'))

    await filesPage.openRenameDialog(original)
    await filesPage.modal.fillName(renamed)
    await filesPage.modal.cancel()
    await filesPage.expectResourceVisible(original)
    await filesPage.expectResourceAbsent(renamed)
  })
})

test.describe('Scenarios (chained functionalities)', () => {
  test('SC-01 Log in → create folder → rename it → reload: the folder persists with its new name', { tag: ['@FR-01', '@FR-04', '@FR-06'] }, async ({ filesPage, testData }) => {
    const created = testData.track(testData.name('sc1 created'))
    const renamed = testData.track(testData.name('sc1 renamed'))

    await filesPage.open()
    await filesPage.createFolder(created)
    await filesPage.renameResource(created, renamed)
    await filesPage.reload()
    await filesPage.expectResourceVisible(renamed)
    await filesPage.expectResourceAbsent(created)
  })

  test('SC-02 Create A and B → renaming B to A is rejected → rename B to C → reload: A and C exist', { tag: ['@FR-01', '@FR-03', '@FR-04', '@FR-05', '@FR-06'] }, async ({ filesPage, testData }) => {
    const a = testData.track(testData.name('sc2 A'))
    const b = testData.track(testData.name('sc2 B'))
    const c = testData.track(testData.name('sc2 C'))

    await filesPage.open()
    await filesPage.createFolder(a)
    await filesPage.createFolder(b)

    await filesPage.openRenameDialog(b)
    await filesPage.modal.fillName(a)
    await filesPage.modal.expectRejected(`The name »${a}« is already taken`)
    await filesPage.modal.fillName(c)
    await filesPage.modal.confirm()

    await filesPage.reload()
    await filesPage.expectResourceVisible(a)
    await filesPage.expectResourceVisible(c)
    await filesPage.expectResourceAbsent(b)
  })
})
