import fs from 'node:fs'
import path from 'node:path'
import type { FullResult, Reporter, Suite, TestCase } from '@playwright/test/reporter'
import { requirements } from '../src/requirements'

type Verdict = 'PASS' | 'FAIL' | 'INCONCLUSIVE' | 'SKIPPED' | 'NOT RUN'

interface Row {
  id: string
  title: string
  tags: string[]
  verdict: Verdict
  detail: string
}

/**
 * Builds the traceability matrix (requirement → test cases → verdicts) from the test tags,
 * and lists the requirements that remain unverified. Writes results/traceability.{md,json}.
 */
export default class TraceabilityReporter implements Reporter {
  private root!: Suite
  constructor(private readonly options: { outputDir?: string } = {}) {}

  onBegin(_config: unknown, suite: Suite) {
    this.root = suite
  }

  private verdict(test: TestCase): { verdict: Verdict; detail: string } {
    const result = test.results.at(-1)
    if (!result) return { verdict: 'NOT RUN', detail: 'a precondition (setup project) failed' }
    const annotations = [...test.annotations, ...(result?.annotations ?? [])]
    const skipReason = annotations.find((a) => a.type === 'skip')?.description ?? ''
    if (annotations.some((a) => a.type === 'verdict' && a.description === 'INCONCLUSIVE')) {
      return { verdict: 'INCONCLUSIVE', detail: skipReason || annotations.find((a) => a.type === 'reason')?.description || '' }
    }
    switch (test.outcome()) {
      case 'expected':
      case 'flaky':
        return { verdict: 'PASS', detail: test.outcome() === 'flaky' ? 'passed on retry' : '' }
      case 'skipped':
        return { verdict: 'SKIPPED', detail: skipReason }
      default: {
        const msg = (result?.error?.message ?? '').replace(/\u001b\[[0-9;]*m/g, '').split('\n').find((l) => l.trim()) ?? ''
        return { verdict: 'FAIL', detail: msg.trim().slice(0, 200) }
      }
    }
  }

  onEnd(_result: FullResult) {
    const rows: Row[] = this.root
      .allTests()
      .filter((t) => t.tags.some((tag) => tag.startsWith('@FR-')))
      .map((t) => ({
        id: t.title.match(/^((?:CR|TC|SC|SF|SD|TR)-(?:[A-Z]+-)?\d+[a-z]?)/)?.[1] ?? t.title,
        title: t.title,
        tags: t.tags.filter((tag) => tag.startsWith('@FR-')).map((tag) => tag.slice(1)),
        ...this.verdict(t)
      }))

    const matrix = requirements.map((r) => {
      const tests = rows.filter((row) => row.tags.includes(r.id))
      const v = tests.map((t) => t.verdict)
      const status = !tests.length
        ? 'UNVERIFIED (no test)'
        : v.includes('FAIL')
          ? 'FAIL'
          : v.every((x) => x === 'PASS')
            ? 'PASS'
            : v.includes('PASS')
              ? 'PARTIAL (some tests did not run)'
              : 'UNVERIFIED (inconclusive)'
      return { ...r, status, tests: tests.map((t) => `${t.id}:${t.verdict}`) }
    })

    const count = (v: Verdict) => rows.filter((r) => r.verdict === v).length
    const md = [
      `# Traceability matrix — OpenCloud functional system tests (E2E)`,
      ``,
      `Run: ${new Date().toISOString()}  `,
      `Tests: ${rows.length} — PASS ${count('PASS')}, FAIL ${count('FAIL')}, INCONCLUSIVE ${count('INCONCLUSIVE')}, SKIPPED ${count('SKIPPED')}, NOT RUN ${count('NOT RUN')}`,
      ``,
      `## Requirement → test cases → verdicts`,
      ``,
      `| Requirement | Assumption | Test cases (verdict) | Status |`,
      `|---|---|---|---|`,
      ...matrix.map((m) => `| ${m.id} | ${m.assumption ? 'yes' : 'no'} | ${m.tests.join(', ') || '—'} | ${m.status} |`),
      ``,
      `## Unverified requirements`,
      ``,
      ...(matrix.filter((m) => m.status.startsWith('UNVERIFIED')).map((m) => `- **${m.id}** — ${m.text} _(${m.status})_`) || []),
      ...(matrix.some((m) => m.status.startsWith('UNVERIFIED')) ? [] : ['- none']),
      ``,
      `## Test cases`,
      ``,
      `| ID | Test | Requirements | Verdict | Detail |`,
      `|---|---|---|---|---|`,
      ...rows.map((r) => `| ${r.id} | ${r.title.replace(/^\S+\s/, '').replace(/\|/g, '\\|')} | ${r.tags.join(', ')} | ${r.verdict} | ${r.detail.replace(/\|/g, '\\|')} |`),
      ``
    ].join('\n')

    const dir = this.options.outputDir ?? 'results'
    fs.mkdirSync(dir, { recursive: true })
    fs.writeFileSync(path.join(dir, 'traceability.md'), md)
    fs.writeFileSync(path.join(dir, 'traceability.json'), JSON.stringify({ tests: rows, requirements: matrix }, null, 2))

    console.log(`\nTraceability (${path.join(dir, 'traceability.md')}):`)
    for (const m of matrix) console.log(`  ${m.id.padEnd(10)} ${m.status.padEnd(34)} ${m.tests.join(' ')}`)
  }

  printsToStdio() {
    return false
  }
}
