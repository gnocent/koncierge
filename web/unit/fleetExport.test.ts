// The rows of the export of the fleet: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FleetItem } from '../src/lib/api/home';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { exportRows } = await import('../src/pages/fleet/export.ts');

test('a cluster never reached, or in its first reading, is exported with no figure, never a zero', () => {
  const never = { id: 'a', name: 'A', environment: '', state: 'never', counts: { severe: 0, warn: 1, info: 0, upcoming: 0 }, totals: { brokers: 0, topics: 0, partitions: 0, groups: 0 }, summary: {} } as unknown as FleetItem;
  const [row, first] = exportRows([never, { ...never, id: 'b', state: 'reading' }], {});
  assert.equal(row.warn, 1);
  for (const k of ['brokers', 'topics', 'partitions', 'groups'] as const) assert.equal(first[k], null, k);
  for (const k of ['environment', 'brokers', 'topics', 'partitions', 'groups', 'produced_per_s', 'disk_total_bytes', 'read_at'] as const) assert.equal(row[k], null, k);
});
