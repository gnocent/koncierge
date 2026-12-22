// The measures of the catalogue (internal/dashboard/testdata/measures.json, written by the server) each have their words
// in both languages and a unit the page knows. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { chartUnit, VALUE_UNITS } from '../src/lib/dashboardChart.ts';
import { en, fr } from '../src/lib/i18n/dashboard.ts';

type Row = { name: string; object: string; unit: string; series: boolean; family: string; agent: string };

const path = fileURLToPath(new URL('../../internal/dashboard/testdata/measures.json', import.meta.url));
const rows: Row[] = JSON.parse(readFileSync(path, 'utf8'));
const dicts: Record<string, Record<string, string>> = { fr, en };

// A count has no format of its own: the unit comes back as the server wrote it (a plural noun, no "per", no number unit).
const isCount = (unit: string) => /^[A-Za-z ]+$/.test(unit) && !/ per |^bytes|^percent|^milliseconds/.test(unit);

test('the catalogue has its 54 measures', () => {
  assert.equal(rows.length, 54);
});

// The 19 measures of before the 0.56 are worded by their label when they have no "by" (dashboardDescribe.ts).
const OLD = new Set(
  `group_lag group_delay group_read topic_size topic_rate topic_bytes_in topic_growth broker_disk broker_leaders broker_out_of_isr
  broker_in broker_out broker_replicated rack_disk rack_in rack_out cluster_issues cluster_partitions cluster_alerts`.split(/\s+/),
);

test('each measure has a label in French and English, and the new ones a "by"', () => {
  const missing: string[] = [];
  rows.forEach((r) => {
    for (const [lang, d] of Object.entries(dicts)) {
      for (const key of OLD.has(r.name) ? [`dashboard.measure.${r.name}`] : [`dashboard.measure.${r.name}`, `dashboard.by.${r.name}`]) {
        if (!(typeof d[key] === 'string' && d[key].trim() !== '')) missing.push(`${lang}: ${key}`);
      }
    }
  });
  assert.deepEqual(missing, []);
});

test('each measure has a unit the page formats', () => {
  for (const r of rows) {
    const u = chartUnit(r.unit);
    assert.ok(VALUE_UNITS.includes(u) || isCount(u), `${r.name}: the unit "${r.unit}" gives "${u}"`);
  }
});
