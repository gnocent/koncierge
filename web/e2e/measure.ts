import { appendFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { test } from '@playwright/test';

// A time is a measure, not a check (T0b): `measure` shows it (annotation, console line), writes it to the file named by
// KONCIERGE_MEASURES when KONCIERGE_MEASURE is set (one line: date, commit, name, value, limit, reference; the file
// scripts/measures.mjs reads), and is never red. The result checks of the spec stay blocking expects.
// A test that measures carries `@measure` in its title: KONCIERGE_E2E_MEASURE=only plays those alone (playwright.config.ts).

let commit: string | undefined;
function head(): string {
  if (commit === undefined) {
    try {
      commit = execFileSync('git', ['rev-parse', '--short', 'HEAD'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
    } catch {
      commit = 'unknown';
    }
  }
  return commit;
}

/** `ms` against `limit` (a reference, for instance an older version's time, is written beside it). Over the limit says so, nothing more. */
export function measure(name: string, ms: number, limit: number, reference?: number): void {
  const over = ms > limit;
  const ref = reference === undefined ? '' : ` (reference ${reference} ms, ${ms - reference >= 0 ? '+' : ''}${ms - reference} ms)`;
  const text = `${name}: ${ms} ms, limit ${limit} ms${ref}${over ? ' OVER' : ''}`;
  console.log(`measure ${text}`);
  test.info().annotations.push({ type: 'measure', description: text });
  const file = process.env.KONCIERGE_MEASURES;
  if (process.env.KONCIERGE_MEASURE && file) {
    appendFileSync(file, [new Date().toISOString(), head(), name, ms, limit, reference ?? ''].join('\t') + '\n');
  }
}
