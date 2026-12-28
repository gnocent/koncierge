// The filters of a reading as blocks: « sur quoi » (key, value, field of the JSON, header, message), an operator that depends on it,
// and a value. The blocks are the form's; the address and the server take them as the five older parameters when a block
// comes down to one of them (« contient »), and as `where` for the rest. Nothing here is a language: a block is checked, not read.
import type { Where, WhereBlock } from '../api';
import { t, type Key } from '../i18n';

export type On = WhereBlock['on'];
export type Op = WhereBlock['op'];
export type Unit = 'B' | 'KiB' | 'MiB';

/** What a block looks at, in the order the form shows them. */
export const ONS: On[] = ['key', 'value', 'field', 'header', 'message'];

/** The operators of each « sur quoi »; the first is the one a new block takes unless it has « contient ». */
export const OPS: Record<On, Op[]> = {
  key: ['eq', 'ne', 'contains', 'null'],
  value: ['contains', 'fields_contain'],
  field: ['eq', 'ne', 'gt', 'contains', 'absent', 'present'],
  header: ['eq', 'ne', 'contains', 'absent', 'present'],
  message: ['size_ge', 'schema_id', 'undecodable', 'tombstone'],
};

/** The bounds of the server (see messages_where.go): the form refuses beyond them, the server does too. */
export const LIMITS = { and: 8, or: 4, value: 256, path: 128, bytes: 4096 } as const;

export const UNITS: Record<Unit, number> = { B: 1, KiB: 1024, MiB: 1024 * 1024 };

/** One block as the form holds it: texts, as typed. */
export interface Block {
  on: On;
  op: Op;
  /** The path of a field, or the name of a header. */
  name: string;
  value: string;
  /** The unit of « taille ≥ »: the value is typed in it. */
  unit: Unit;
}

/** The blocks of a reading: all of `and` hold, and one of `or` when there are some. */
export interface Blocks {
  and: Block[];
  or: Block[];
}

/** The filters as the address and the requests carry them. */
export interface Params {
  key: string;
  value: string;
  header: string;
  field: string;
  decoded: string;
  where: string;
}

export const NO_PARAMS: Params = { key: '', value: '', header: '', field: '', decoded: '', where: '' };

export const takesValue = (op: Op) => !['null', 'absent', 'present', 'undecodable', 'tombstone'].includes(op);
export const isNamed = (on: On) => on === 'field' || on === 'header';

export function newBlock(on: On = 'key'): Block {
  const ops = OPS[on];
  return { on, op: ops.includes('contains') ? 'contains' : ops[0], name: '', value: '', unit: 'KiB' };
}

/** A block that changes what it looks at keeps what can stay (its operator when the new one has it, its value). */
export function retarget(b: Block, on: On): Block {
  const fresh = newBlock(on);
  const op = OPS[on].includes(b.op) ? b.op : fresh.op;
  return { ...fresh, op, name: isNamed(on) ? b.name : '', value: takesValue(op) ? b.value : '' };
}

/** A block that changes its operator drops the value it no longer takes. */
export function reop(b: Block, op: Op): Block {
  return { ...b, op, value: takesValue(op) ? b.value : '' };
}

const NUMBER = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;
const NONE = /^(aucun|none)$/i;

/** What is wrong with a block, as a code the form turns into a sentence; nothing when it can be read. */
export type Fault = 'name' | 'path' | 'value' | 'long' | 'number' | 'size' | 'schema';

export function fault(b: Block): Fault | undefined {
  const [name, value] = [b.name.trim(), b.value.trim()];
  if (isNamed(b.on)) {
    if (!name) return 'name';
    if (name.length > LIMITS.path || (b.on === 'field' && name.split('.').some((p) => !p.trim()))) return 'path';
  }
  if (!takesValue(b.op)) return undefined;
  if (!value) return 'value';
  if (value.length > LIMITS.value) return 'long';
  if (b.op === 'gt' && !NUMBER.test(value)) return 'number';
  if (b.op === 'size_ge' && !/^\d+$/.test(value)) return 'size';
  if (b.op === 'schema_id' && !NONE.test(value) && !/^\d+$/.test(value)) return 'schema';
  return undefined;
}

/** The block as `where` carries it. */
export function toWire(b: Block): WhereBlock {
  const out: WhereBlock = { on: b.on, op: b.op };
  if (isNamed(b.on)) out.name = b.name.trim();
  if (takesValue(b.op)) {
    const v = b.value.trim();
    out.value = b.op === 'size_ge' ? String(Number(v) * UNITS[b.unit]) : b.op === 'schema_id' && NONE.test(v) ? 'none' : v;
  }
  return out;
}

/** The blocks that can be read now: a block being typed is left out until it can. */
export const readable = (bl: Blocks): Blocks => ({ and: bl.and.filter((b) => !fault(b)), or: bl.or.filter((b) => !fault(b)) });

/**
 * What the address and the requests carry for these blocks: the first block of each older kind comes down to its
 * parameter (`key`, `value`, `header=name=text`, `field=path=text`, `decoded`), the others go to `where`.
 */
export function toParams(bl: Blocks): Params {
  const p = { ...NO_PARAMS };
  const rest: Block[] = [];
  for (const b of bl.and) {
    const v = b.value.trim();
    const n = b.name.trim();
    if (b.on === 'key' && b.op === 'contains' && !p.key) p.key = v;
    else if (b.on === 'value' && b.op === 'contains' && !p.value) p.value = v;
    else if (b.on === 'value' && b.op === 'fields_contain' && !p.decoded) p.decoded = v;
    else if (b.on === 'header' && (b.op === 'contains' || b.op === 'present') && !p.header && !n.includes('=')) p.header = b.op === 'present' ? n : `${n}=${v}`;
    else if (b.on === 'field' && (b.op === 'contains' || b.op === 'present') && !p.field && !n.includes('=')) p.field = b.op === 'present' ? n : `${n}=${v}`;
    else rest.push(b);
  }
  const where: Where = {};
  if (rest.length) where.and = rest.map(toWire);
  if (bl.or.length) where.or = bl.or.map(toWire);
  p.where = rest.length || bl.or.length ? JSON.stringify(where) : '';
  return p;
}

export const sameParams = (a: Params, b: Params) => a.key === b.key && a.value === b.value && a.header === b.header && a.field === b.field && a.decoded === b.decoded && a.where === b.where;

/** A block that `where` carries, as the form holds it; nothing when it is not one a form could have written. */
function fromWire(w: WhereBlock): Block | undefined {
  if (!(w && ONS.includes(w.on) && OPS[w.on].includes(w.op))) return undefined;
  const b = newBlock(w.on);
  b.op = w.op;
  b.name = w.name ?? '';
  const v = w.value ?? '';
  if (w.op === 'size_ge' && /^\d+$/.test(v)) {
    const n = Number(v);
    const unit: Unit = n > 0 && n % UNITS.MiB === 0 ? 'MiB' : n > 0 && n % UNITS.KiB === 0 ? 'KiB' : 'B';
    return { ...b, unit, value: String(n / UNITS[unit]) };
  }
  return { ...b, value: w.op === 'schema_id' && v === 'none' ? t('messages.fb.noneWord') : v };
}

/** The blocks that an address says: its older parameters first, then `where`. */
export function fromParams(p: Params): Blocks {
  const out: Blocks = { and: [], or: [] };
  const add = (on: On, op: Op, name: string, value: string) => out.and.push({ ...newBlock(on), op, name, value });
  if (p.key) add('key', 'contains', '', p.key);
  if (p.value) add('value', 'contains', '', p.value);
  if (p.header) {
    const i = p.header.indexOf('=');
    if (i < 0) add('header', 'present', p.header, '');
    else add('header', 'contains', p.header.slice(0, i), p.header.slice(i + 1));
  }
  if (p.field) {
    const i = p.field.indexOf('=');
    if (i < 0) add('field', 'present', p.field, '');
    else add('field', 'contains', p.field.slice(0, i), p.field.slice(i + 1));
  }
  if (p.decoded) add('value', 'fields_contain', '', p.decoded);
  if (p.where) {
    try {
      const w = JSON.parse(p.where) as Where;
      for (const [group, into] of [[w.and, out.and], [w.or, out.or]] as const) for (const b of group ?? []) {
        const block = fromWire(b);
        if (block) into.push(block);
      }
    } catch {
      /* an address that is not a `where`: the server says it when it is read */
    }
  }
  return out;
}

/** What is wrong with a block, as a sentence; empty when it can be read. */
export function faultSaid(b: Block): string {
  const f = fault(b);
  return f ? t(f === 'name' ? (b.on === 'field' ? 'messages.fb.fault.field' : 'messages.fb.fault.header') : (`messages.fb.fault.${f}` as Key), { value: b.value.trim() }) : '';
}

/** One block said in words, as a part of a sentence (« dont la clé contient « x » »). */
export function phrase(b: Block): string {
  const [v, n] = [b.value.trim(), b.name.trim()];
  if (b.on === 'message' && b.op === 'size_ge') return t('messages.fb.plain.message.size_ge', { v: `${v} ${t(`messages.fb.unit.${b.unit}` as Key)}` });
  if (b.on === 'message' && b.op === 'schema_id') return NONE.test(v) ? t('messages.fb.plain.message.schema_none') : t('messages.fb.plain.message.schema_id', { v });
  return t(`messages.fb.plain.${b.on}.${b.op}` as Key, { n, v });
}

/** The blocks said in words, to check what they ask before reading; nothing while there are none that can be read. */
export function plain(bl: Blocks): string {
  const ok = readable(bl);
  const [and, or] = [ok.and.map(phrase), ok.or.map(phrase)];
  if (!and.length && !or.length) return '';
  return t('messages.fb.plain', { what: [and.join(', '), or.join(t('messages.fb.plain.or'))].filter(Boolean).join(t('messages.fb.plain.then')) });
}

/** Whether the blocks hold at least one filter. */
export const any = (bl: Blocks) => bl.and.length + bl.or.length > 0;
