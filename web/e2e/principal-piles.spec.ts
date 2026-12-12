import { test, expect } from '@playwright/test';
import { pileOf, principalPiles } from '../src/lib/principalPiles';
import type { PatternAccess, Right } from '../src/lib/api';

// v34 O1.29: the piles of a principal, outside the browser (pure function).
const right = (operation: string, effect: Right['effect'], hosts?: Right['hosts']): Right => ({ operation, effect, hosts, acls: [] });
const pattern = (resource_type: PatternAccess['resource_type'], name: string, rights: Right[], more: Partial<PatternAccess> = {}): PatternAccess => ({ resource_type, pattern: 'literal', name, rights, ...more });

test.describe('the piles of a principal', () => {
  test('allowed and denied operations apart; a host that differs counts', () => {
    const p = pileOf(pattern('topic', 'orders', [right('Read', 'allow'), right('Write', 'none', [{ host: '10.0.0.1', effect: 'allow' }]), right('Delete', 'deny'), right('Alter', 'allow', [{ host: '10.0.0.2', effect: 'deny' }])]));
    expect(p.allowed).toEqual(['Read', 'Write', 'Alter']);
    expect(p.denied).toEqual(['Delete', 'Alter']);
    expect(p.wide).toBe(false);
    expect(p.id).toBe('topic:literal:orders');
  });

  test('what a pattern covers, the wide ones, a denial that comes from another pattern', () => {
    const p = pileOf(pattern('topic', 'orders-', [right('Read', 'allow')], { pattern: 'prefixed', covers: { count: 12, sample: [] }, denied_by: [], denied_total: 3 }));
    expect(p.wide).toBe(true);
    expect(p.covers).toBe(12);
    expect(p.deniedElsewhere).toBe(3);
    expect(pileOf(pattern('group', '*', [right('Read', 'allow')])).wide).toBe(true);
    expect(pileOf(pattern('topic', 'a', [right('Read', 'allow')])).covers).toBeNull();
  });

  test('the most refused pile first, the split by type of resource; no pattern, no pile', () => {
    const r = principalPiles([
      pattern('group', 'g1', [right('Read', 'allow')]),
      pattern('topic', 't1', [right('Read', 'allow'), right('Write', 'allow')]),
      pattern('topic', 't2', [right('Read', 'deny')]),
      pattern('cluster', 'kafka-cluster', [right('Describe', 'allow')]),
    ]);
    expect(r.piles.map((p) => p.name)).toEqual(['t2', 't1', 'g1', 'kafka-cluster']);
    expect(r.byType.map((s) => [s.type, s.piles, s.share, s.denied])).toEqual([
      ['topic', 2, 50, 1],
      ['group', 1, 25, 0],
      ['cluster', 1, 25, 0],
    ]);
    expect(principalPiles([])).toEqual({ piles: [], byType: [] });
  });
});
