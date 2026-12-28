// Where each object stands on the drawing of the notes: three rows (how much it counts) by three columns (what is written of it). Up to
// 200 objects are labels; beyond, a few lines of them and the calm rest as squares. What does not fit is counted. Pure: no DOM.
import type { NoteLevel, NoteObject, NoteTold, NotesBoard } from '../../lib/api/flow';
import { fr as causes } from '../../lib/i18n/alerts.ts';
import { date, span } from '../../lib/groupSay.ts';
import type { Words } from './top.ts';

export const LEVELS: NoteLevel[] = ['alert', 'critical', 'calm'];
export const TOLDS: NoteTold[] = ['none', 'stale', 'ok'];
export const CROWD = 200;

export interface GridObject extends Omit<NoteObject, 'kind' | 'level' | 'told'> {
  kind: 'topic' | 'group' | 'gone';
  /** `unread`: the levels of the cluster are not read, which is not calm. */
  level: NoteLevel | 'unread';
  told: NoteTold;
}

/** The deleted objects, one a name: a topic and a consumer group of one name share their label and their address. */
export function goneByName(gone: NonNullable<NotesBoard['gone']>): NonNullable<NotesBoard['gone']> {
  const out = new Map<string, (typeof gone)[number]>();
  for (const g of gone) {
    const seen = out.get(g.name);
    // The kind and the date are those of the latest deletion.
    out.set(g.name, seen ? { ...(g.at > seen.at ? g : seen), notes: [...new Set([...(seen.notes ?? []), ...(g.notes ?? [])])] } : g);
  }
  return [...out.values()];
}

/** The objects of the board with their defaults, the deleted ones a note names first: calm, to be read again. */
export function gridObjects(board: Pick<NotesBoard, 'objects' | 'gone' | 'levels_known'>): GridObject[] {
  const rest = board.levels_known ? 'calm' : 'unread';
  return [
    ...goneByName(board.gone ?? []).map((g): GridObject => ({ kind: 'gone', name: g.name, level: rest, told: 'stale', notes: g.notes })),
    ...board.objects.map((o): GridObject => ({ ...o, level: o.level ?? rest, told: o.told ?? 'none' })),
  ];
}

const known = (key: string) => key in causes;

/** The second line of the label of an object in alert. */
export function second(o: GridObject, t: Words['t']): string {
  if (o.kind === 'group' && o.stopped) return o.since === undefined ? t('fi.cell.stopped') : t('fi.cell.stoppedSince', { date: date(o.since / 1000) });
  if (o.kind === 'group' && o.age_s !== undefined) return t('fi.cell.late', { age: span(o.age_s) });
  if (o.cause === 'flow') return t('fi.cell.behind');
  return o.cause && known(`alerts.kind.${o.cause}`) ? t(`alerts.kind.${o.cause}`) : t('fi.cell.alert');
}

/** What a label of one line adds, for an alert with nothing written: how long it has lasted; empty when not known. */
export function tag(o: GridObject, now: number, t: Words['t']): string {
  if (o.level !== 'alert' || o.told !== 'none') return '';
  if (o.stopped) return t('fi.cell.stopped');
  if (o.age_s !== undefined) return span(o.age_s);
  return o.since === undefined ? '' : span((now - o.since) / 1000);
}

export interface Chip {
  o: GridObject;
  x: number;
  cy: number;
  w: number;
  h: number;
  /** Two lines: an alert with room for them. */
  two: boolean;
  chosen: boolean;
}

export interface Layout {
  crowd: boolean;
  columns: { told: NoteTold; x: number; n: number }[];
  bands: { level: GridObject['level']; y: number; h: number; n: number }[];
  chips: Chip[];
  squares: { o: GridObject; x: number; y: number; side: number; chosen: boolean }[];
  /** « and N others »: the cell it opens in the table. */
  more: { level: GridObject['level']; told: NoteTold; n: number; x: number; y: number }[];
  /** Where the ribbon to the open note starts. */
  at: [number, number] | null;
}

const TOP = 38;
const X0 = 14;
const HEAD = 29;
const FOOT = 7;
const GAP = 10;
/** The least height of a line of labels. */
const LINE = 24;

/** `width` of the drawing of the grid, `height` of the card; `chosen` is `kind:name` of the object opened. */
export function layout(objects: GridObject[], { width, height, chosen }: { width: number; height: number; chosen: string | null }): Layout {
  const end = height - 46;
  const crowd = objects.filter((o) => o.kind !== 'gone').length > CROWD;
  const is = (o: GridObject) => `${o.kind}:${o.name}` === chosen;
  // The third row is the rest: calm, or not read when the levels are not.
  const levels: GridObject['level'][] = objects.some((o) => o.level === 'unread') ? ['alert', 'critical', 'unread'] : LEVELS;
  const cells = levels.map((l) => TOLDS.map((t) => objects.filter((o) => o.level === l && o.told === t)));
  const sizes = cells.map((r) => r.reduce((a, c) => a + c.length, 0));
  const share = crowd ? [0.57, 0.19, 0.24] : [1 / 3, 1 / 3, 1 / 3];
  const ws = share.map((s) => (width - 24 - 2 * GAP) * s);
  const xs = [X0 + 14, X0 + 14 + ws[0] + GAP, X0 + 14 + ws[0] + ws[1] + 2 * GAP];
  const across = crowd ? [2, 1, 1] : [1, 1, 1];
  const room = end - TOP - 8 * (sizes.filter(Boolean).length - 1);

  const most = (r: GridObject[][]) => Math.max(1, ...r.map((c) => c.length));
  const rows = crowd ? [6, 3, 0] : cells.map(most);
  const pitch = crowd ? [26, 26, 0] : [42, 30, 26];
  const tallOf = (i: number) => (sizes[i] ? HEAD + FOOT + rows[i] * pitch[i] : 0);
  const least = () => (sizes[2] ? HEAD + FOOT + Math.min(rows[2], crowd ? 3 : 2) * LINE : 0);
  // The alerts and the critical objects come first, but never push the calm ones out: their pitch shrinks, then their lines.
  if (tallOf(0) + tallOf(1) + least() > room) pitch[0] = 28;
  while (tallOf(0) + tallOf(1) + least() > room) {
    const i = tallOf(0) >= tallOf(1) ? 0 : 1;
    if (rows[i] <= 1) break;
    rows[i]--;
  }
  const hs = [tallOf(0), tallOf(1), 0];
  const left = room - hs[0] - hs[1];
  if (!crowd) {
    while (rows[2] > 2 && HEAD + FOOT + rows[2] * LINE > left) rows[2]--;
    pitch[2] = Math.min(34, (left - HEAD - FOOT) / rows[2]);
    const extra = left - HEAD - FOOT - rows[2] * pitch[2];
    if (extra > 0) {
      pitch[0] = Math.min(52, pitch[0] + extra / 2 / Math.max(1, rows[0]));
      pitch[1] = Math.min(42, pitch[1] + extra / 2 / Math.max(1, rows[1]));
      hs[0] = tallOf(0);
      hs[1] = tallOf(1);
    }
  }
  hs[2] = room - hs[0] - hs[1];

  const out: Layout = { crowd, columns: TOLDS.map((told, i) => ({ told, x: xs[i], n: cells.reduce((a, r) => a + r[i].length, 0) })), bands: [], chips: [], squares: [], more: [], at: null };
  let y = TOP;
  levels.forEach((level, i) => {
    if (!sizes[i]) return;
    const h = hs[i];
    out.bands.push({ level, y, h, n: sizes[i] });
    cells[i].forEach((c, j) => {
      if (!c.length) return;
      const told = TOLDS[j];
      const x = xs[j];
      const w = ws[j];
      const y0 = y + HEAD;
      if (crowd && i === 2) {
        const area = h - HEAD - FOOT;
        const fits = (z: number) => Math.floor((w + 1) / z) * Math.floor((area + 1) / z);
        let z = 14;
        while (fits(z) < c.length && z > 3) z -= 0.1;
        const k = Math.floor((w + 1) / z);
        const side = z - Math.max(1, Math.min(2.5, z * 0.22));
        const shown = c.length > fits(z) ? [...c.filter(is), ...c.filter((o) => !is(o))].slice(0, fits(z)) : c;
        shown.forEach((o, q) => {
          const sx = x + (q % k) * z;
          const sy = y0 + Math.floor(q / k) * z;
          out.squares.push({ o, x: sx, y: sy, side, chosen: is(o) });
          if (is(o)) out.at = [sx + z, sy + z / 2];
        });
        if (shown.length < c.length) out.more.push({ level, told, n: c.length - shown.length, x, y: y + h - 2 });
        return;
      }
      const p = pitch[i];
      const ch = crowd ? 21 : Math.min(p - 5, i ? 30 : 42);
      const n = across[j];
      const cw = (w - 6 * (n - 1)) / n;
      const fit = rows[i] * n;
      const sorted = [...c.filter(is), ...c.filter((o) => !is(o))];
      const shown = sorted.length > fit ? sorted.slice(0, fit - 1) : sorted;
      const place = (q: number) => ({ x: x + (q % n) * (cw + 6), cy: y0 + (Math.floor(q / n) + 0.5) * p });
      shown.forEach((o, q) => {
        const at = place(q);
        out.chips.push({ o, ...at, w: cw, h: ch, two: ch >= 34 && o.level === 'alert', chosen: is(o) });
        if (is(o)) out.at = [at.x + cw, at.cy];
      });
      if (sorted.length > fit) out.more.push({ level, told, n: sorted.length - shown.length, x: place(fit - 1).x + 6, y: place(fit - 1).cy + 4.5 });
    });
    y += h + 8;
  });
  return out;
}
