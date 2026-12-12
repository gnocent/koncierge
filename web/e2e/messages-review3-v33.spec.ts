import { test, expect } from '@playwright/test';
import { middle, pathText } from '../src/lib/messages/label';
import { pair, split } from '../src/lib/messages/compare';
import type { Message, ShapeGenre, Structure, TableCell } from '../src/lib/api/messages';

// v33, lot C4a, relecture de l'écran, troisième partie: the pure parts (long labels, names that vary, the fields not compared).
const sv = { text: '', format: 'text' as const, size: 0 };
const msg = (offset: number, cells: Record<string, TableCell>): Message => ({ partition: 0, offset, timestamp: 0, key: sv, value: sv, shape: 0, cells }) as Message;

test('relecture 9: two values that start alike stay apart once cut in the middle, and the cut keeps both ends', () => {
  const a = '2026-11-30T10:15:00.000+01:00-aaaaaaaa-0001';
  const b = '2026-11-30T10:15:00.000+01:00-aaaaaaaa-0002';
  expect(middle(a, 20)).not.toBe(middle(b, 20));
  expect(middle(a, 20)).toHaveLength(20);
  expect(middle(a, 20).startsWith('2026-11-30')).toBe(true);
  expect(middle(a, 20).endsWith('0001')).toBe(true);
  expect(middle('short', 20)).toBe('short');
  expect(middle('x'.repeat(256), 24)).toHaveLength(24);
});

test('relecture 20 (serveur): the names that vary are told in words, the other names are untouched', () => {
  expect(pathText(['items', '{*}', 'price'], 'noms variables')).toBe('items.noms variables.price');
  expect(pathText(['a', 'b'], 'noms variables')).toBe('a.b');
});

test('relecture 10: 200 fields that could not be compared are one count, not 200 rows, and the real differences stay', () => {
  const fields: Structure['fields'] = [];
  const cells: Record<string, TableCell> = {};
  for (let i = 0; i < 200; i++) {
    fields.push({ path: [`f${i}`], genre: 'text' as ShapeGenre });
    cells[`f${i}`] = { kind: 'string', text: 'x', truncated: true };
  }
  fields.push({ path: ['real'], genre: 'text' as ShapeGenre });
  const st: Structure = { fields, shapes: [fields.map((_, i) => i)], cut_shapes: [], changes: [], odd: { messages: 2, median: 1 } };
  const a = msg(1, { ...cells, real: { kind: 'string', text: 'a' } });
  const b = msg(2, { ...cells, real: { kind: 'string', text: 'b' } });
  const p = pair(st, a, b);
  expect(p.why).toBe('ok');
  const s = split(p);
  expect(s.uncompared).toBe(200);
  expect(s.rows.map((r) => r.path.join('.'))).toEqual(['real']);
});
