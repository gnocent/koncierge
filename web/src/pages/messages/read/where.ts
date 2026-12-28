// The panel of « under which condition »: what the last reading knows of the messages, the line being written, and what the address
// takes of the blocks. Pure: no Svelte, no DOM. Rules and bounds are those of `lib/messages/where.ts`.
import type { MessagePage } from '../../../lib/api/messages';
import { t, type Key } from '../../../lib/i18n';
import { isNamed, newBlock, readable, retarget, sameParams, takesValue, toParams, type Block, type Blocks, type On, type Params } from '../../../lib/messages/where.ts';
import { blindOf, cellOf } from './rows.ts';

/** Past this many fields, they are chosen by their prefix first. */
export const GROUPED = 40;

export interface Chip {
  name: string;
  masked: boolean;
  /** The most frequent value, when the field takes few of them; never of a masked field. */
  top?: string;
  /** The messages that have it, out of those whose fields are read; absent when all do. */
  partial?: { n: number; of: number };
}

export function chipsOf(page: MessagePage | null): Chip[] {
  if (!page) return [];
  const items = (page.items ?? []).filter((m) => !blindOf(m) && !m.value_null);
  const names = page.columns?.map((c) => c.path) ?? [...new Set(items.flatMap((m) => Object.keys(m.cells ?? {})))];
  return names.map((name) => {
    const counts = new Map<string, number>();
    let n = 0;
    let masked = false;
    for (const m of items) {
      const c = cellOf(m, name);
      if (c.kind === 'absent' || c.kind === 'tombstone') continue;
      n++;
      if (c.kind === 'masked') masked = true;
      else counts.set(c.text, (counts.get(c.text) ?? 0) + 1);
    }
    const best = [...counts].sort((a, b) => b[1] - a[1])[0];
    return {
      name,
      masked,
      ...(!masked && best && counts.size < 9 ? { top: best[0] } : {}),
      ...(n && n < items.length ? { partial: { n, of: items.length } } : {}),
    };
  });
}

/** The chips by the first part of their path. */
export function groupsOf(chips: Chip[]): [string, Chip[]][] {
  const out = new Map<string, Chip[]>();
  for (const c of chips) {
    const g = c.name.split('.')[0];
    out.set(g, [...(out.get(g) ?? []), c]);
  }
  return [...out];
}

export type Group = 'and' | 'or';
export interface Sel {
  group: Group;
  i: number;
}

/** The line being written takes this target; with no line yet, it is the first one of « et ». */
export function aim(bl: Blocks, sel: Sel, on: On, name = ''): { blocks: Blocks; sel: Sel } {
  const list = bl[sel.group];
  if (!list[sel.i]) return { blocks: { ...bl, and: [...bl.and, { ...newBlock(on), name }] }, sel: { group: 'and', i: bl.and.length } };
  const next = { ...retarget(list[sel.i], on), name };
  return { blocks: put(bl, sel, next), sel };
}

export const put = (bl: Blocks, sel: Sel, b: Block): Blocks => ({ ...bl, [sel.group]: bl[sel.group].map((o, i) => (i === sel.i ? b : o)) });

export function add(bl: Blocks, group: Group): { blocks: Blocks; sel: Sel } {
  return { blocks: { ...bl, [group]: [...bl[group], newBlock('key')] }, sel: { group, i: bl[group].length } };
}

export const drop = (bl: Blocks, sel: Sel): Blocks => ({ ...bl, [sel.group]: bl[sel.group].filter((_, i) => i !== sel.i) });

/** What the address takes: the blocks that can be read now; the reading waits for « Lire ». */
export function patchOf(bl: Blocks): Record<string, string | number | null> {
  const p = toParams(readable(bl));
  return { ...Object.fromEntries(Object.entries(p).map(([k, v]) => [k, v || null])), cursor: null, wait: 1 };
}

/** Whether the address still says these blocks: otherwise the form takes what the address says. */
export const saysSame = (bl: Blocks, p: Params) => sameParams(toParams(readable(bl)), { key: p.key, value: p.value, header: p.header, field: p.field, decoded: p.decoded, where: p.where });

export const opWord = (op: Block['op']) => t(`mread.where.op.${op}` as Key);
export const targetWord = (b: Pick<Block, 'on' | 'name'>) => (isNamed(b.on) && b.name ? b.name : t(`mread.where.on.${b.on}` as Key));

/** A condition as the sentence writes it: « clé est k-266 ». */
export const short = (b: Block) => [b.on === 'message' ? '' : targetWord(b), opWord(b.op), takesValue(b.op) ? `${b.value.trim()}${b.op === 'size_ge' ? ` ${t(`messages.fb.unit.${b.unit}` as Key)}` : ''}` : ''].filter(Boolean).join(' ');
