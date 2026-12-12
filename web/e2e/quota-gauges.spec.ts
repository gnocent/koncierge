import { test, expect } from '@playwright/test';
import { quotaGauges, quotaId } from '../src/lib/quotaGauges';
import type { Quota } from '../src/lib/api';

// v34 O1.24: the gauges of the quotas, outside the browser (pure function).
const q = (entity: [Quota['entity'][number]['type'], string][], values: Record<string, number>): Quota => ({ entity: entity.map(([type, name]) => ({ type, name })), values });
const P = 'producer_byte_rate';
const C = 'consumer_byte_rate';

test.describe('the gauges of the quotas', () => {
  test('one column per limit told, in the order of Kafka, the highest of the column is the full bar', () => {
    const g = quotaGauges([q([['user', 'a']], { [C]: 50, [P]: 100, zz_other: 1 }), q([['user', 'b']], { [P]: 25 }), q([['ip', '10.0.0.1']], { connection_creation_rate: 5 })]);
    expect(g.keys).toEqual([P, C, 'connection_creation_rate', 'zz_other']);
    expect(g.max).toEqual({ [P]: 100, [C]: 50, connection_creation_rate: 5, zz_other: 1 });
    expect(g.rows[0].cells.map((c) => c.share)).toEqual([100, 100, 0, 100]);
    expect(g.rows[1].cells[0]).toMatchObject({ value: 25, share: 25, inherited: false });
    expect(g.rows[1].cells[1]).toMatchObject({ value: null, share: 0, inherited: false });
  });

  test('the default of the type of entity: a mark on a limit of its own, the hatched bar when there is none', () => {
    const g = quotaGauges([q([['user', '']], { [P]: 20, [C]: 40 }), q([['user', 'a']], { [P]: 5 }), q([['user', 'b']], { [P]: 80 }), q([['client-id', 'x']], { [P]: 10 })]);
    const [def, a, b, x] = g.rows;
    expect(def.isDefault).toBe(true);
    expect(def.cells[0]).toMatchObject({ value: 20, fallback: null, fallbackShare: null, inherited: false });
    expect(a.cells[0]).toMatchObject({ value: 5, fallback: 20, share: 6.25, fallbackShare: 25, inherited: false });
    expect(a.cells[1]).toMatchObject({ value: null, fallback: 40, share: 100, fallbackShare: null, inherited: true });
    expect(b.cells[0].share).toBe(100);
    // another type of entity has not this default; an entity of two parts has none
    expect(x.cells[0]).toMatchObject({ fallback: null, fallbackShare: null, inherited: false });
    expect(quotaGauges([q([['user', '']], { [P]: 20 }), q([['user', 'u'], ['client-id', 'c']], { [C]: 3 })]).rows[1].cells[1]).toMatchObject({ fallback: null, inherited: false });
  });

  test('the same name in two types of entity stays two entities; the identifier tells every part', () => {
    const g = quotaGauges([q([['user', 'bob']], { [P]: 1 }), q([['client-id', 'bob']], { [P]: 2 }), q([['user', 'bob'], ['client-id', 'bob']], { [P]: 3 })]);
    expect(g.rows.map((r) => r.id)).toEqual(['user=bob', 'client-id=bob', 'user=bob+client-id=bob']);
    expect(quotaId(q([['user', '']], {}))).toBe('user=');
  });

  test('no quota, no limit told: nothing to draw, never a division by zero', () => {
    expect(quotaGauges([])).toEqual({ keys: [], max: {}, rows: [] });
    const g = quotaGauges([q([['user', 'a']], { [P]: 0 })]);
    expect(g.rows[0].cells[0]).toMatchObject({ value: 0, share: 0 });
  });
});
