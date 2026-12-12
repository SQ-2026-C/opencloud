import { randomBytes } from 'node:crypto'
import { test, expect } from '../src/fixtures'
import { TransferPanel, type LocalFile } from '../src/pages/TransferPanel'

const text = (name: string, body: string): LocalFile => ({ name, mimeType: 'text/plain', buffer: Buffer.from(body) })
const binary = (name: string, buffer: Buffer): LocalFile => ({ name, mimeType: 'application/octet-stream', buffer })

test.describe('Upload and download files (F1)', () => {
  let transfer: TransferPanel

  test.beforeEach(async ({ page, filesPage }) => {
    transfer = new TransferPanel(page, filesPage)
    await filesPage.open()
  })

  async function expectContent(name: string, expected: Buffer) {
    const { fileName, content } = await transfer.download(name)
    expect(fileName).toBe(name)
    expect(content.equals(expected), `content of ${name} (${content.length} vs ${expected.length} bytes)`).toBe(true)
  }

  test('SD-01 upload a text file and download it unchanged', { tag: ['@FR-01', '@FR-02'] }, async ({ filesPage, testData }) => {
    const file = text(testData.track(testData.name('informe ñandú.txt')), 'línea 1\nlínea 2\n')
    await transfer.upload(file)
    await filesPage.reload()
    await expectContent(file.name, file.buffer)
  })

  // BVA on size (0, 1 byte) and EP on content type (binary, large)
  for (const [id, label, size] of [
    ['SD-02a', 'empty file (0 bytes)', 0],
    ['SD-02b', '1 byte', 1],
    ['SD-02c', 'binary of 12 MiB', 12 * 1024 * 1024]
  ] as const) {
    test(`${id} round trip: ${label}`, { tag: ['@FR-01', '@FR-02'] }, async ({ testData }) => {
      const file = binary(testData.track(testData.name(`${id}.bin`)), randomBytes(size))
      await transfer.upload(file)
      await expectContent(file.name, file.buffer)
    })
  }

  test('SD-03 upload several files at once', { tag: ['@FR-01'] }, async ({ filesPage, testData }) => {
    const selected = ['a', 'b', 'c'].map((n) => text(testData.track(testData.name(`${n}.txt`)), n))
    await transfer.upload(...selected)
    await filesPage.reload()
    for (const file of selected) await filesPage.expectResourceVisible(file.name)
  })

  // Decision table: the name exists x the user's choice
  for (const [id, choice, originalKept, copyCreated] of [
    ['SD-04a', 'Replace', false, false],
    ['SD-04b', 'Keep both', true, true],
    ['SD-04c', 'Skip', true, false],
    ['SD-04d', 'Close', true, false]
  ] as const) {
    test(`${id} upload an existing name and choose ${choice} (decision table)`, { tag: ['@FR-03'] }, async ({ filesPage, testData }) => {
      const base = testData.name(id)
      const name = await testData.seedFile(`${base}.txt`, 'original')
      const copy = testData.track(`${base} (1).txt`)
      await filesPage.reload()

      await transfer.chooseFiles(text(name, 'new content'))
      await transfer.expectConflict(name)
      await transfer.resolveConflict(choice)
      if (choice === 'Replace' || choice === 'Keep both') await transfer.expectCompleted()

      await filesPage.reload()
      await expectContent(name, Buffer.from(originalKept ? 'original' : 'new content'))
      if (copyCreated) await expectContent(copy, Buffer.from('new content'))
      else await filesPage.expectResourceAbsent(copy)
    })
  }

  // Decision table, several conflicts: "Apply to all" answers every conflict with the same choice
  test('SD-05 upload two existing names and choose Replace for all (Apply to all)', { tag: ['@FR-03'] }, async ({ filesPage, testData }) => {
    const base = testData.name('SD-05')
    const names = [`${base}-a.txt`, `${base}-b.txt`]
    for (const name of names) await testData.seedFile(name, 'original')
    await filesPage.reload()

    await transfer.chooseFiles(...names.map((name) => text(name, 'new content')))
    await transfer.expectConflict(names[0])
    await transfer.resolveConflict('Replace', { applyToAll: true })
    // no second dialog: the upload goes on and finishes
    await transfer.expectCompleted()

    await filesPage.reload()
    for (const name of names) await expectContent(name, Buffer.from('new content'))
  })
})
