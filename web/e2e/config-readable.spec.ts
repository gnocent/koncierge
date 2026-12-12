import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { test, expect } from '@playwright/test';
import { rawReadable } from '../src/lib/configRaw';

// The readable form of a value of configuration is computed twice: by the server for every value Kafka has or a preview carries
// (internal/clusters/configvalue.go), and by the editor for what is typed and not sent yet (src/lib/configRaw.ts). One file of cases
// is played by both (go test: TestConfigReadable), so that they say the same of a value: Long.MAX_VALUE, never_forced, derived,
// zero, a fraction where a whole number is expected. The cases marked `web: false` are read by the server alone.

interface Case {
  name?: string;
  key: string;
  type: string;
  raw: string;
  web?: boolean;
  sensitive?: boolean;
  readable: Record<string, unknown> | null;
}

const file = resolve(dirname(fileURLToPath(import.meta.url)), '../../internal/clusters/testdata/readable_cases.json');
const cases: Case[] = JSON.parse(readFileSync(file, 'utf8'));

test.describe('the readable form of a value typed', () => {
  test('the file has the cases', () => {
    expect(cases.length).toBeGreaterThan(40);
    expect(cases.filter((c) => c.web !== false).length).toBeGreaterThan(30);
  });

  for (const c of cases.filter((c) => c.web !== false)) {
    test(`${c.key} = ${JSON.stringify(c.raw)} ${c.name ?? ''}`.trim(), () => {
      // undefined and null say the same: nothing to add to the raw text.
      expect(JSON.parse(JSON.stringify(rawReadable(c.key, c.raw, c.type) ?? null))).toEqual(c.readable);
    });
  }

  test('the server alone reads the others (a list, a bool, a text): the editor adds nothing to them', () => {
    for (const c of cases.filter((c) => c.web === false && !c.sensitive)) expect(rawReadable(c.key, c.raw, c.type), `${c.key}=${c.raw}`).toBeUndefined();
  });
});
