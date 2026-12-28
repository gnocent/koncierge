// The families of topics in pure functions: those with a topic apart, the others by what can be said of them, their room.
import type { CheckFinding, ChecksFull, PopulationFamily } from '../../lib/api/checks.ts';
import { said, type Context } from './shape.ts';

const WEIGHT = { severe: 2, warn: 1, info: 0 } as const;

export interface Apart {
  f: CheckFinding;
  /** Bytes of the odd topics; absent when one of them was not read. */
  bytes?: number;
}

/** One finding a family and a setting: the server gives one a value found. */
export function merged(list: CheckFinding[]): CheckFinding[] {
  const out = new Map<string, CheckFinding>();
  for (const f of list) {
    const id = `${f.family}|${f.key}`;
    const m = out.get(id);
    out.set(id, m ? { ...m, objects: [...m.objects, ...f.objects].sort(), total: m.total + f.total, values: [...(m.values ?? []), ...(f.values ?? [])], object_bytes: { ...m.object_bytes, ...f.object_bytes } } : f);
  }
  return [...out.values()];
}

/** One box (a family and a setting), the heaviest first. */
export function apart(r: ChecksFull): Apart[] {
  return merged(r.findings.filter((f) => f.check === 'family_outlier'))
    .map((f) => {
      const sizes = f.objects.map((n) => f.object_bytes?.[n]);
      const known = f.objects.length === f.total && sizes.every((v) => v !== undefined);
      return { f, bytes: known ? sizes.reduce((a: number, v) => a + v!, 0) : undefined };
    })
    .sort((a, b) => WEIGHT[b.f.severity] - WEIGHT[a.f.severity] || (b.bytes ?? -1) - (a.bytes ?? -1) || b.f.total - a.f.total);
}

/** The names without that of their family; a first segment shared with the first name is said once. */
function short(names: string[], family: string): string {
  const cut = names.map((n) => (n.startsWith(`${family}.`) || n.startsWith(`${family}-`) ? n.slice(family.length + 1) : n));
  const head = cut[0]?.split('.')[0];
  return cut.map((n, i) => (i && n.includes('.') && n.split('.')[0] === head ? n.slice(head.length + 1) : n)).join(', ');
}

/** The odd topics of a box and what they hold: several values are each said with their names. */
export function oddSaid(f: CheckFinding, x: Context): { names: string; value: string; all: string } {
  const family = f.family ?? '';
  const values = (f.values ?? []).map((v) => ({ names: short(v.objects, family), value: v.absent ? x.words.t('cb.unset') : said(f.key ?? '', v.value, x) }));
  const one = values.length === 1;
  const names = one ? values[0].names : short(f.objects, family);
  const value = one ? values[0].value : '';
  const listed = f.values?.reduce((a, v) => a + v.objects.length, 0) ?? f.objects.length;
  const rest = f.total > listed ? ` +${f.total - listed}` : '';
  return { names: names + rest, value, all: values.map((v) => `${v.names} ${v.value}`).join(' ; ') + rest };
}

/** The families without a topic apart, the biggest first. */
export function groups(r: ChecksFull): Record<'same' | 'torn' | 'partial' | 'small', PopulationFamily[]> {
  const of = (state: PopulationFamily['state']) => r.population.families.filter((f) => f.state === state).sort((a, b) => b.topics - a.topics || a.name.localeCompare(b.name));
  return { same: of('same'), torn: of('no_majority'), partial: of('partial'), small: of('small') };
}

/** The step of `n` squares filling a room, 10 at most; null when they would be too small to see. */
export function squareStep(n: number, w: number, h: number): number | null {
  for (let st = 10; st >= 2.6; st -= 0.1) {
    const per = Math.floor(w / st);
    if (per > 0 && Math.ceil(n / per) * st <= h) return Math.round(st * 10) / 10;
  }
  return null;
}

/** Cells of `cells` columns, `step` wide each and 5 apart, on one line: what fits, and how many do not. */
export function strip(cells: number[], step: number, room: number): { shown: { i: number; x: number; w: number }[]; more: number } {
  const shown: { i: number; x: number; w: number }[] = [];
  let x = 0;
  for (let i = 0; i < cells.length; i++) {
    const w = Math.min(cells[i] * step, room);
    if (x + w > room) break;
    shown.push({ i, x, w });
    x += w + 5;
  }
  return { shown, more: cells.length - shown.length };
}

/** A line of families: every one of them, or a single band when they do not all fit. */
export function line(cells: number[], step: number, room: number): { shown: ReturnType<typeof strip>['shown']; whole: boolean } {
  const { shown, more } = strip(cells, step, room);
  return more ? { shown: [], whole: true } : { shown, whole: false };
}
