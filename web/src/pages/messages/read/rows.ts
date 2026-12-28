// What the lines of the reader say: the columns, the cell of a message in one of them, the order of the messages and the one chosen.
// Pure: no Svelte, no DOM. Only what the server gave as readable for this person is ever taken: a value hidden whole gives no text.
import type { Message, MessagePage } from '../../../lib/api/messages';
import { isUnreadable, type Facts } from './facts.ts';

/** The column of the values that have no fields. */
/** A long key keeps its two ends on a line, and says its length. */
export function cutKey(text: string): { head: string; tail: string; chars: number } | null {
  const all = [...text];
  return all.length > 40 ? { head: all.slice(0, -8).join(''), tail: all.slice(-8).join(''), chars: all.length } : null;
}

export const VALUE = '';

export interface Column {
  /** The dotted path of the field; `VALUE` for the value as a whole. */
  name: string;
  head: string;
  number: boolean;
  masked: boolean;
}

export type Cell =
  | { kind: 'text' | 'number'; text: string }
  | { kind: 'masked'; text: string; rule: string; category: string }
  | { kind: 'absent' }
  | { kind: 'tombstone' };

export type Blind = { hidden: true } | { hidden: false; unreadable: true };

export const idOf = (m: { partition: number; offset: number }) => `${m.partition}-${m.offset}`;

/** The newest first, as the lines and the rail say them. */
export const newestFirst = (items: Message[]): Message[] => [...items].sort((a, b) => b.timestamp - a.timestamp || b.offset - a.offset || a.partition - b.partition);

/** A message whose line says no field: hidden whole, or unreadable. */
export function blindOf(m: Message): Blind | null {
  if (m.value.reason === 'undecodable' || m.masked?.some((f) => f.path === 'value') || m.shape_masked?.includes('value')) return { hidden: true };
  return isUnreadable(m) ? { hidden: false, unreadable: true } : null;
}

/** A readable value that is not JSON: among fields its line writes its text, not « absent » in each column. */
export const plainText = (m: Message): boolean => !m.value_null && !m.cells && m.value.format !== 'json' && !blindOf(m);

/** A value written as JSON, broken ones included: what the list in JSON colours and unfolds. */
export const isJson = (m: Message): boolean => !m.value_null && !blindOf(m) && (m.value.format === 'json' || !!m.value.unindented || !!m.invalid_json);

/** `bad`: unreadable; `warn`: a broken JSON, or a minority form that lacks a field. */
export function formOf(m: Message, facts: Facts): 'bad' | 'warn' | null {
  if (isUnreadable(m)) return 'bad';
  if (m.invalid_json) return 'warn';
  return m.shape !== undefined && facts.lacks.some((l) => l.shape === m.shape) ? 'warn' : null;
}

/** The rule that hid a field, or the object that holds it. */
const ruleOf = (m: Message, name: string) => m.masked?.find((f) => f.path === (name ? `value.${name}` : 'value') || (!!name && `value.${name}`.startsWith(`${f.path}.`)));

export function cellOf(m: Message, name: string): Cell {
  if (m.value_null) return { kind: 'tombstone' };
  const c = name === VALUE ? { kind: 'string' as const, text: m.value.text, count: 0 } : m.cells?.[name];
  if (!c) return { kind: 'absent' };
  const text = c.text ?? (c.kind === 'null' ? 'null' : c.kind === 'array' ? `[${c.count ?? 0}]` : '{}');
  const rule = ruleOf(m, name);
  if (rule) return { kind: 'masked', text, rule: rule.rule, category: rule.category };
  return { kind: c.kind === 'number' ? 'number' : 'text', text };
}

/** The fields that vary, the one that some messages lack second; what every message says the same is told once, elsewhere. */
export function columnsOf(page: MessagePage, facts: Facts): Column[] {
  const items = page.items ?? [];
  const same = new Set(facts.same.map((s) => s.name));
  const names = (page.columns?.map((c) => c.path) ?? [...new Set(items.flatMap((m) => Object.keys(m.cells ?? {})))]).filter((n) => !same.has(n));
  const lack = facts.lacks.flatMap((l) => l.fields).find((f) => names.includes(f));
  if (lack) {
    names.splice(names.indexOf(lack), 1);
    names.splice(1, 0, lack);
  }
  if (!names.length) return [{ name: VALUE, head: VALUE, number: false, masked: items.some((m) => !!ruleOf(m, VALUE)) }];
  const last = (n: string) => n.slice(n.lastIndexOf('.') + 1);
  return names.map((name) => {
    const short = name !== lack && last(name) !== 'name' && names.filter((o) => last(o) === last(name)).length === 1;
    const cells = items.filter((m) => !blindOf(m)).map((m) => cellOf(m, name)).filter((c) => c.kind !== 'absent' && c.kind !== 'tombstone');
    return { name, head: short ? last(name) : name, number: cells.length > 0 && cells.every((c) => c.kind === 'number'), masked: items.some((m) => !!ruleOf(m, name)) };
  });
}

/** The message that is chosen: the one the address names, else the pivot of « around », else the first to look at, else the newest. */
export function chosenOf(items: Message[], facts: Facts, said: string | null, around?: number): number {
  const at = (found: (m: Message) => boolean) => items.findIndex(found);
  for (const found of [(m: Message) => idOf(m) === said, (m: Message) => m.offset === around, (m: Message) => formOf(m, facts) !== null]) {
    const i = at(found);
    if (i >= 0) return i;
  }
  return 0;
}
