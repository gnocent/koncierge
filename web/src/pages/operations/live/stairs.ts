// The stairs of In progress: one clock, one line per unit (stopped, catching up, checked, what is forecast), the lines of a crowd
// gathered by machine or rack, and where each sentence is written. Pure: the words and the measure of a text are given, times in ms.
import type { OperationsLive, OperationUnit, UnitDef, UnitForecast } from '../../../lib/api/operations';
import { count, hour, span } from '../../../lib/groupSay.ts';
import { awaySeen, judging, unitName, type Words } from './top.ts';

export type SegKind = 'down' | 'catching' | 'checked' | 'review' | 'expected' | 'gap';
export interface Seg { kind: SegKind; from: number; to: number; x: number; w: number }
export interface Note { text: string; x: number; end: boolean }
export type Tone = 'bad' | 'run' | 'mute';
export interface Row {
  key: string;
  /** The ids of the units drawn on the line: several when gathered. */
  units: string[];
  brokers: number[];
  kind: 'broker' | 'machine' | 'rack';
  name: string;
  gathered?: boolean;
  tone: Tone;
  word: string;
  /** The middle of the line, from the top of the first one. */
  y: number;
  segs: Seg[];
  note?: Note;
  /** The step from the unit checked above to this one; `ahead`: it has not happened yet. */
  step?: { x0: number; y0: number; x1: number; ahead: boolean };
}
export interface Stairs {
  rows: Row[];
  rowH: number;
  barH: number;
  height: number;
  /** Where the clock starts and ends. */
  x0: number;
  x1: number;
  t0: number;
  t1: number;
  ticks: { at: number; x: number }[];
  /** Absent when nothing has started. */
  nowX?: number;
  deadline?: { at: number; x: number };
  done?: { at: number; x: number };
  /** Why the steps stop: a unit came to its turn and is not checked yet. */
  partial?: string;
}

export interface StairsInput {
  live: OperationsLive;
  now: number;
  x0: number;
  x1: number;
  /** The room given to the lines. */
  height: number;
  textWidth: (text: string) => number;
  words: Words;
}

/** Past this many units, the lines are gathered. */
export const CROWD = 8;
const ROW_MOST = 56, ROW_LEAST = 18;
/** A bar is never narrower: a stop of a minute on a clock of four hours is still seen. */
const BAR_LEAST = 6;
/** A check is never drawn narrower than its mark: the sentence after it starts past it. */
const CHECK_LEAST = 26;
const STEPS = [600, 900, 1800, 3600, 7200, 14_400].map((s) => s * 1000);

interface Line {
  id: string;
  def?: UnitDef;
  brokers: number[];
  unit: Partial<OperationUnit> & { state: NonNullable<OperationUnit['state']> };
  outside?: boolean;
}

const at = (ms: number) => hour(ms / 1000);
const lasted = (ms: number) => span(ms / 1000);
const isDone = (l: Line) => l.unit.state === 'checked' || l.unit.state === 'worse' || l.unit.state === 'marked';
const isRunning = (l: Line) => l.unit.state === 'down' || l.unit.state === 'catching_up';

/** The units of the operation, then the brokers away that are not of it. */
function lines(live: OperationsLive): Line[] {
  const seen: Line[] = awaySeen(live).map((r) => ({
    id: `seen:${r.broker}`, brokers: [r.broker], outside: true,
    unit: { state: r.state === 'down' ? 'down' : 'catching_up', down: r.down, back: r.back, synced: r.synced },
  }));
  const op = live.operation;
  // A restart that nobody declared takes the screen from an operation that has not started.
  if (!op || (op.state !== 'active' && seen.length)) return seen;
  const units = new Map((op.units ?? []).map((u) => [u.unit, u]));
  return [...(op.defs ?? []).map((d) => ({ id: d.id, def: d, brokers: d.brokers, unit: units.get(d.id) ?? { state: 'pending' as const } })), ...seen];
}

export function stairs({ live, now, x0, x1, height, textWidth, words }: StairsInput): Stairs | null {
  const { t, tn } = words;
  const all = lines(live);
  if (!all.length) return null;
  const op = live.operation?.state === 'active' || all.every((l) => !l.outside) ? live.operation : undefined;
  const planned = op?.state === 'programmed';
  const forecast = new Map((live.stale ? [] : (live.forecast?.units ?? [])).map((f) => [f.unit, f]));
  const end = live.stale ? undefined : live.forecast?.end_ms;
  // Frozen: what is measured stops at the latest capture.
  const measured = live.stale && live.at ? live.at : now;
  const downs = all.flatMap((l) => (l.unit.down ? [l.unit.down] : []));
  const start = op ? op.operation.started || op.operation.start : Math.min(...downs, now);
  const t0 = start - 120_000;
  const deadline = op?.operation.end;
  const t1 = op
    ? Math.max(deadline!, end ?? 0, planned ? 0 : now) + (deadline! - start) / 40
    : now + Math.max((now - t0) / 3, 600_000);
  const x = (ms: number) => x0 + ((Math.max(t0, Math.min(t1, ms)) - t0) * (x1 - x0)) / (t1 - t0);

  // The lines drawn: each unit, or in a crowd one per machine or rack, except where a unit is running.
  const gather = (l: Line) => (l.outside || !l.def ? undefined : l.def.kind === 'broker' && l.def.machine ? { kind: 'machine' as const, name: l.def.machine } : { kind: 'rack' as const, name: l.def.rack });
  let drawn: { key: string; lines: Line[]; group?: { kind: 'machine' | 'rack'; name: string } }[] = all.map((l) => ({ key: l.id, lines: [l] }));
  if (all.length > CROWD) {
    const by = (of: (l: Line) => ReturnType<typeof gather>) => {
      const groups = new Map<string, Line[]>();
      for (const l of all) {
        const g = of(l);
        const key = g?.name ? `${g.kind}:${g.name}` : l.id;
        groups.set(key, [...(groups.get(key) ?? []), l]);
      }
      return [...groups].flatMap(([key, ls]) => (ls.length > 1 && !ls.some(isRunning) ? [{ key, lines: ls, group: of(ls[0]) }] : ls.map((l) => ({ key: l.id, lines: [l] }))));
    };
    drawn = by(gather);
    if (drawn.length > CROWD) drawn = by((l) => (l.def?.rack && !l.outside ? { kind: 'rack' as const, name: l.def.rack } : undefined));
  }

  const rowH = Math.max(ROW_LEAST, Math.min(ROW_MOST, Math.floor(height / drawn.length)));
  const barH = Math.min(20, rowH - 5);
  const seg = (kind: SegKind, from: number, to: number): Seg => ({ kind, from, to, x: x(from), w: Math.max(kind === 'checked' || kind === 'review' ? CHECK_LEAST : BAR_LEAST, x(to) - x(from)) });
  // A bar widened to be seen pushes the next one of its line, which would else be drawn over it.
  const apart = (segs: Seg[]) => segs.reduce<Seg[]>((out, g) => {
    const after = out.length ? out[out.length - 1].x + out[out.length - 1].w : g.x;
    out.push(after > g.x ? { ...g, x: after, w: Math.max(g.kind === 'checked' || g.kind === 'review' ? CHECK_LEAST : BAR_LEAST, g.x + g.w - after) } : g);
    return out;
  }, []);

  const segsOf = (l: Line): Seg[] => {
    const u = l.unit, f: UnitForecast | undefined = forecast.get(l.id), out: Seg[] = [];
    if (!u.down) {
      if (f?.down) out.push(seg('expected', f.down, f.checked ?? f.synced ?? f.back ?? f.down));
      return out;
    }
    out.push(seg('down', u.down, u.back || measured));
    if (u.back) out.push(seg('catching', u.back, u.synced || measured));
    const checked = u.checks?.at;
    if (u.synced && checked && isDone(l)) out.push(seg(u.state === 'worse' ? 'review' : 'checked', u.synced, checked));
    const ahead = f?.checked ?? f?.synced ?? f?.back;
    const reached = out[out.length - 1].to;
    if (!isDone(l) && ahead && ahead > reached) out.push(seg('expected', Math.max(reached, now), ahead));
    if (live.stale && isRunning(l)) out.push(seg('gap', measured, now));
    return out;
  };

  const late = live.forecast?.late;
  const lateName = late && all.find((l) => l.id === late.unit);
  const nameOf = (l: Line) => (l.outside ? t('opb.broker', { id: l.brokers[0] }) : unitName(l.def, l.id, words));
  const sentence = (l: Line): string => {
    const u = l.unit, f = forecast.get(l.id);
    if (l.outside && op) return t('opb.stairs.beyond');
    if (u.state === 'pending') {
      if (f?.down) return t('opb.stairs.around', { time: at(f.down) });
      if (live.stale) return t('opb.stairs.frozen');
      return lateName ? t('opb.stairs.waits', { name: nameOf(lateName) }) : '';
    }
    if (u.state === 'down') {
      if (!u.down) return '';
      if (late?.unit === l.id) return t('opb.stairs.late', { span: lasted(now - u.down), usual: lasted(late.usual_ms) });
      const usual = l.outside ? awaySeen(live).find((r) => r.broker === l.brokers[0])?.usual_ms : undefined;
      if (usual) return t('opb.stairs.late', { span: lasted(measured - u.down), usual: lasted(usual) });
      return live.stale || l.outside ? t('opb.stairs.since', { span: lasted(measured - u.down) }) : t('opb.stairs.restarting');
    }
    if (judging(u, live.impact?.[l.id]?.missing.left)) return t('opb.back.judging');
    if (u.state === 'catching_up') {
      const m = live.impact?.[l.id]?.missing;
      const isr = f?.synced;
      return [m ? tn('opb.stairs.missing', m.left, { left: count(m.left), of: count(m.of) }) : '', isr ? t('opb.stairs.isr', { time: at(isr) }) : ''].filter(Boolean).join(', ');
    }
    if (u.deduced) return t('opb.stairs.deduced');
    return [u.down && u.back ? t('opb.stairs.stopped', { span: lasted(u.back - u.down) }) : '', u.checks?.at ? t('opb.stairs.checkedAt', { time: at(u.checks.at) }) : ''].filter(Boolean).join(', ');
  };

  const rows: Row[] = drawn.map(({ key, lines: ls, group }, i) => {
    const l = ls[0];
    const done = ls.filter(isDone).length;
    const bad = ls.some((v) => (v.outside && op) || late?.unit === v.id || v.unit.state === 'worse' || (v.outside && v.unit.state === 'down'));
    const tone: Tone = bad ? 'bad' : ls.some(isRunning) ? 'run' : 'mute';
    return {
      key, units: ls.map((v) => v.id), brokers: ls.flatMap((v) => v.brokers),
      kind: group?.kind ?? l.def?.kind ?? 'broker',
      name: group?.name ?? nameOf(l),
      ...(group ? { gathered: true } : {}),
      tone,
      word: group ? t('opb.stairs.group', { done, of: ls.length }) : t(`opb.stairs.word.${judging(l.unit, live.impact?.[l.id]?.missing.left) ? 'judging' : l.unit.state === 'catching_up' ? 'catching' : l.unit.state}`),
      y: i * rowH + rowH / 2,
      segs: ls.flatMap((v) => apart(segsOf(v))),
    };
  });

  const nowX = planned ? undefined : x(now);
  rows.forEach((row, i) => {
    const prev = drawn[i - 1], cur = drawn[i];
    const first = row.segs[0];
    if (prev && first && !cur.lines[0].outside && prev.lines.every(isDone) && rows[i - 1].segs.length) {
      row.step = { x0: Math.max(...rows[i - 1].segs.map((s) => s.x + s.w)), y0: rows[i - 1].y, x1: first.x + 3, ahead: first.kind === 'expected' };
    }
    if (row.gathered) return;
    const text = sentence(cur.lines[0]);
    if (!text) return;
    // After the bar, after the step that leaves it and after now; before the bar when there is no room left.
    const nextStart = rows[i + 1]?.segs[0];
    const barEnd = first ? Math.max(...row.segs.map((s) => s.x + s.w)) : (nowX ?? x0);
    const after = Math.max(barEnd, nextStart && cur.lines.every(isDone) ? nextStart.x + 4 : 0, nowX === undefined ? 0 : nowX + 2) + 10;
    const right = after + textWidth(text) < x1 || !first;
    row.note = right ? { text, x: after, end: false } : { text, x: first.x - 10, end: true };
  });

  // The steps stop under a unit that is not checked: said, not drawn ahead.
  const ours = all.filter((l) => !l.outside);
  const done = ours.filter(isDone).length;
  const waiting = op?.state === 'active' && done > 0 && ours.some((l) => l.unit.down && !isDone(l));
  const partial = waiting ? tn(`opb.stairs.partial.${ours[0].def?.kind ?? 'broker'}`, done, { done, of: ours.length, next: done + 1 }) : undefined;

  const step = STEPS.find((s) => (s * (x1 - x0)) / (t1 - t0) > 58) ?? STEPS[STEPS.length - 1];
  const ticks: Stairs['ticks'] = [];
  for (let v = Math.ceil(t0 / step) * step; v < t1; v += step) ticks.push({ at: v, x: x(v) });

  return {
    rows, rowH, barH, height: rows.length * rowH + (partial ? 22 : 0), ...(partial ? { partial } : {}), x0, x1, t0, t1, ticks,
    ...(nowX === undefined ? {} : { nowX }),
    ...(deadline ? { deadline: { at: deadline, x: x(deadline) } } : {}),
    ...(end && !planned ? { done: { at: end, x: x(end) } } : {}),
  };
}
