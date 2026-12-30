// The screen « Gaps »: what the answer of `/brokers/lot` says, set for the drawing. Nothing is judged here: `out`, `times`, `level` and `odd`
// are the server's; this file only picks, sorts and gathers them.
import type { BrokerLot, ConfigGaps, LotBroker, LotCell, LotGroup, LotMeasure, LotMeasureId } from '../../lib/api/home.ts';

/** The columns of the drawing, in the order of the screen. */
export const COLUMNS = ['replicas', 'leaders', 'disk', 'bytes_in', 'bytes_out', 'cpu', 'ram'] as const satisfies readonly LotMeasureId[];
export type Column = (typeof COLUMNS)[number];
export const isShare = (m: LotMeasureId) => m === 'disk' || m === 'cpu' || m === 'ram';
export const isFlow = (m: LotMeasureId) => m === 'bytes_in' || m === 'bytes_out' || m === 'copied_in';

/** A median above zero that is written as zero: « times more » than it would be a figure nobody can read. */
export const faint = (m: LotMeasureId, median: number | undefined): boolean => !!median && Math.round(isShare(m) ? median * 100 : median) === 0;

/** The word of `measure=` in the address for a column: the two throughputs keep the names they had. */
export const measureWord = (m: Column): string => (m === 'bytes_in' ? 'produced' : m === 'bytes_out' ? 'read' : m);

/** The curves in time of a column, on the map: the rates are its axis by default. */
export const evolutionQuery = (m: Column): { as: 'time'; by: 'leaders' | 'disk' | 'load' | undefined } => ({
  as: 'time',
  by: m === 'replicas' || m === 'leaders' ? 'leaders' : m === 'disk' ? 'disk' : m === 'cpu' || m === 'ram' ? 'load' : undefined,
});

/** The column a word of `measure=` asks for; none for another word. */
export const columnOf = (word: string | null): Column | undefined => COLUMNS.find((m) => measureWord(m) === word);

export interface Col {
  id: Column;
  measure: LotMeasure | undefined;
  /** The mean of the brokers compared, drawn beside the median they are judged by. */
  mean?: number;
  /** The top of the scale of the column: the highest served, with room over the median. */
  most: number;
}

export interface Line extends LotBroker {
  odd: boolean;
  /** The settings on which this broker differs from the others. */
  settings: string[];
  /** Out for the copy it receives alone, which has no column: said in its bubble, not counted. */
  copied?: LotCell;
}

export interface Worst {
  id: number;
  measure: Column;
  cell: LotCell;
  median: number | undefined;
  /** Its part of the sum of the throughput; absent for another measure. */
  share?: number;
  leaders: number | undefined;
}

export interface SpreadFacts {
  cols: Col[];
  racks: { name: string; lines: Line[] }[];
  /** `lost`: a broker is gone; `worst`: one stands out above; `same`: none does; `few`: not enough neighbours to say. */
  kind: 'lost' | 'worst' | 'same' | 'few';
  level: 'bad' | 'warn' | 'ok' | 'mute';
  worst: Worst | undefined;
  lost: Line[];
  empty: Line[];
  /** Those that answer and hold half as much or less. */
  under: Line[];
  /** Compared and not under. */
  peers: number;
  /** Set aside, or compared without one of the measures that could be read. */
  unread: number;
  out: number;
  /** Of the brokers set aside, those present that are over a threshold and nothing else: no company to compare them with. */
  high: number;
  brokers: number;
  /** Settings compared and settings that differ; absent while they are not read. */
  settings: { tracked: number; differ: number } | undefined;
}

/** The columns on which a broker holds half as much as the others or less. */
export const underOn = (l: LotBroker): Column[] => COLUMNS.filter((m) => l.cells[m]?.out === 'under');

/** A measure shown alone of which no broker has a value: nothing is compared, so nothing is said to be well. */
export const blind = (f: SpreadFacts, m: Column | undefined): boolean => !!m && f.racks.every((r) => r.lines.every((l) => !l.cells[m]));

/** A verdict that no longer follows a reading says nothing of now. */
export const verdictLevel = (level: SpreadFacts['level'], failed: boolean): SpreadFacts['level'] => (failed ? 'mute' : level);

/** Whether a value is a floor: messages of unknown size are left out, or a sum misses some of its brokers (`missing`). */
export const floored = (m: Column, cell: LotCell | undefined, missing?: number): boolean => !!cell && (!!cell.partial || (!!missing && !isShare(m)));

export function spreadFacts(lot: BrokerLot, gaps: ConfigGaps | null): SpreadFacts {
  const measures = new Map(lot.measures.map((m) => [m.id, m]));
  const cols: Col[] = COLUMNS.map((id) => {
    const measure = measures.get(id);
    const most = Math.max(measure?.max ?? 0, (measure?.median ?? 0) * 1.6);
    return { id, measure, most: most > 0 ? most : 1 };
  });
  const gone = (b: LotBroker) => b.state === 'lost' || b.state === 'fenced';
  // A broker the server names only for a measure without a column would be counted out with nothing to show for it.
  const seen = (b: LotBroker) => gone(b) || b.state === 'empty' || COLUMNS.some((m) => b.cells[m]?.out);
  const named = new Set(lot.odd);
  const odd = new Set((lot.brokers ?? []).filter((b) => named.has(b.id) && seen(b)).map((b) => b.id));
  const differs = (id: number) => (gaps?.gaps ?? []).filter((g) => g.differ.some((p) => p.broker === id)).map((g) => g.key);
  const copied = (b: LotBroker) => (named.has(b.id) && !odd.has(b.id) && b.cells.copied_in?.out ? b.cells.copied_in : undefined);
  const lines: Line[] = (lot.brokers ?? []).map((b) => ({ ...b, odd: odd.has(b.id), settings: differs(b.id), copied: copied(b) })).sort((a, b) => a.id - b.id);
  for (const c of cols) c.mean = range(counted(lines, c.id))?.mean;
  const racks = [...new Set(lines.map((l) => l.rack))].sort().map((name) => ({ name, lines: lines.filter((l) => l.rack === name) }));

  const overs = lines.flatMap((l) => COLUMNS.flatMap((m) => (l.cells[m]?.out === 'over' ? [{ line: l, measure: m, cell: l.cells[m]! }] : [])));
  const rank = (o: (typeof overs)[number]) => (o.cell.level === 'bad' ? 1e9 : 0) + (o.cell.times ?? 0);
  // The server names the worst; a measure that has no column here gives its place to the highest of those drawn.
  const found = overs.find((o) => o.line.id === lot.worst?.id && o.measure === lot.worst?.measure) ?? [...overs].sort((a, b) => rank(b) - rank(a))[0];
  let worst: Worst | undefined;
  if (found) {
    const { line, measure, cell } = found;
    const total = lines.reduce((s, l) => s + (l.cells[measure]?.value ?? 0), 0);
    // A broker without the value, or with a floor of it, leaves the sum short: no share of it is told.
    const short = lines.some((l) => l.state !== 'empty' && (!l.cells[measure] || l.cells[measure]!.partial));
    worst = { id: line.id, measure, cell, median: measures.get(measure)?.median, share: isFlow(measure) && total > 0 && !short ? cell.value / total : undefined, leaders: line.cells.leaders?.value };
  }
  const lost = lines.filter(gone);
  const few = !cols.some((c) => c.measure?.median !== undefined);
  const kind = lost.length ? 'lost' : worst ? 'worst' : few ? 'few' : 'same';
  const under = lines.filter((l) => l.state === 'ok' && COLUMNS.some((m) => l.cells[m]?.out === 'under'));
  // A measure that has its reason (no agent) is said by it, not broker by broker. It is expected of a broker when another
  // has it, or when none could be counted at all.
  const expected = cols.filter((c) => c.measure && !c.measure.why && (c.measure.counted === 0 || lines.some((l) => l.cells[c.id])));
  const lacks = (l: Line) => expected.some((c) => !l.cells[c.id]);
  // A broker missing an expected measure is not said to hold a close share.
  const peers = lines.filter((l) => l.state === 'ok' && !under.includes(l) && !lacks(l)).length;
  const unread = lines.filter((l) => l.state === 'stale' || (l.state === 'ok' && lacks(l))).length;
  const level = kind === 'lost' || worst?.cell.level === 'bad' ? 'bad' : kind === 'few' ? 'mute' : odd.size ? 'warn' : unread ? 'mute' : 'ok';
  const settings = gaps ? { tracked: gaps.tracked, differ: (gaps.gaps ?? []).length } : undefined;
  // Over a threshold and no more: no column is over by the lot (`uneven`) or under it. Six disks alike and full are not outliers.
  const high = lines.filter((l) => l.odd && !gone(l) && l.state !== 'empty' && COLUMNS.some((m) => l.cells[m]?.out === 'over') && !COLUMNS.some((m) => l.cells[m]?.uneven || l.cells[m]?.out === 'under')).length;
  return { cols, racks, kind, level, worst, lost, empty: lines.filter((l) => l.state === 'empty'), under, peers, unread, out: odd.size - high, high, brokers: lines.length, settings };
}

/** What the head of the screen is written from: nothing while the brokers are read or after that reading failed, so that no figure is told. */
export const readFacts = (lot: BrokerLot | null, gaps: ConfigGaps | null): SpreadFacts | null => (lot ? spreadFacts(lot, gaps) : null);

export interface RackFacts {
  cols: Col[];
  rows: LotGroup[];
}

/** The racks against one another, as `by=rack` serves them: each column has the scale of its highest. */
export function rackFacts(lot: BrokerLot): RackFacts {
  const measures = new Map(lot.measures.map((m) => [m.id, m]));
  const rows = [...(lot.groups ?? [])].sort((a, b) => a.name.localeCompare(b.name));
  const cols: Col[] = COLUMNS.map((id) => {
    const measure = measures.get(id);
    const most = Math.max(measure?.median ?? 0, ...rows.map((r) => r.cells[id]?.value ?? 0));
    return { id, measure, most: most > 0 ? most : 1 };
  });
  return { cols, rows };
}

export interface Row {
  /** Of the machine for a row that gathers its brokers, else empty. */
  machine: string;
  lines: Line[];
  cells: Partial<Record<LotMeasureId, LotCell>>;
  settings: string[];
  state: LotBroker['state'];
}

export interface CrowdRack {
  name: string;
  rows: Row[];
  /** The brokers nothing sets apart: a dot each on one line. */
  rest: Line[];
}

const apart = (l: Line) => l.odd || l.state !== 'ok' || l.settings.length > 0;
const signature = (l: Line) => [...COLUMNS.map((m) => l.cells[m]?.out ?? (l.cells[m] ? '' : '-')), ...l.settings].join();
const alone = (l: Line): Row => ({ machine: '', lines: [l], cells: l.cells, settings: l.settings, state: l.state });

// The brokers of a machine that all stand out alike: their mean, out as each of them is; nothing is judged again.
function gathered(machine: string, lines: Line[]): Row {
  const cells: Row['cells'] = {};
  for (const m of COLUMNS) {
    const all = lines.flatMap((l) => (l.cells[m] ? [l.cells[m]!] : []));
    if (all.length !== lines.length) continue;
    const mean = (l: number[]) => l.reduce((a, v) => a + v, 0) / l.length;
    cells[m] = {
      value: mean(all.map((c) => c.value)),
      estimated: all.some((c) => c.estimated),
      times: all.every((c) => c.times !== undefined) ? mean(all.map((c) => c.times!)) : undefined,
      out: all[0]!.out,
      uneven: all.every((c) => c.uneven),
      level: all.some((c) => c.level === 'bad') ? 'bad' : all.find((c) => c.level)?.level,
    };
  }
  return { machine, lines, cells, settings: lines[0]!.settings, state: 'ok' };
}

/** A crowd: in each rack a row for who stands out, those of one machine together when alike, and all the others on one line. */
export function crowdFacts(f: SpreadFacts): CrowdRack[] {
  return f.racks.map((rack) => {
    const rows = [...new Set(rack.lines.map((l) => l.machine))].flatMap((machine) => {
      const all = rack.lines.filter((l) => l.machine === machine);
      const out = all.filter(apart);
      const together = all.length > 1 && out.length === all.length && out.every((l) => l.state === 'ok' && signature(l) === signature(out[0]!));
      return together ? [gathered(machine, all)] : out.map(alone);
    });
    return { name: rack.name, rows, rest: rack.lines.filter((l) => !apart(l)) };
  });
}

/** The mean, the lowest and the highest of values; none without a value. */
export function range(values: number[]): { mean: number; min: number; max: number } | undefined {
  if (!values.length) return undefined;
  return { mean: values.reduce((a, v) => a + v, 0) / values.length, min: Math.min(...values), max: Math.max(...values) };
}

/** The values a measure is averaged over: the brokers the server compares, with the whole of it. */
export const counted = (lines: Line[], m: Column): number[] => lines.flatMap((l) => (l.state === 'ok' && l.cells[m] && !l.cells[m]!.partial ? [l.cells[m]!.value] : []));

export type Advice =
  | { kind: 'rebalance'; id: number; empty: number }
  | { kind: 'move'; id: number; cpu: number | undefined; urgent?: true }
  | { kind: 'look'; id: number; measure: 'cpu' | 'ram'; value: number };

/** What to do about the worst. Moving a partition is not advised for memory or processor; an empty broker takes a copy in its rack alone. */
export function advice(f: SpreadFacts): Advice | undefined {
  const w = f.worst;
  if (!w) return undefined;
  if (w.measure === 'cpu' || w.measure === 'ram') return { kind: 'look', id: w.id, measure: w.measure, value: w.cell.value };
  const line = f.racks.flatMap((r) => r.lines).find((l) => l.id === w.id);
  const empty = f.empty.find((l) => l.rack === line?.rack && !l.drained_at);
  if (empty) return { kind: 'rebalance', id: w.id, empty: empty.id };
  // A full disk or a red measure presses whatever the processor does.
  const urgent = w.measure === 'disk' || w.cell.level === 'bad';
  return { kind: 'move', id: w.id, cpu: line?.cells.cpu?.value, ...(urgent && { urgent }) };
}

/** A processor under its amber mark is no reason to move anything: the advice then says nothing presses. */
export const CPU_AMBER = 0.7;

/** The sentence that advises a move, and the names it cites; `topic` when a loaded partition of the broker is known. */
export function moveSaid(to: { id: number; cpu: number | undefined; urgent?: true }, topic: string | undefined, t: (key: 'spreadScreen.advice.move' | 'spreadScreen.advice.moveTopic' | 'spreadScreen.advice.moveCpu' | 'spreadScreen.advice.moveIdle' | 'spreadScreen.advice.moveIdleTopic', params: Record<string, string | number>) => string, pct: (share: number) => string): { texte: string; names: string[] } {
  const calm = to.cpu !== undefined && to.cpu < CPU_AMBER;
  const key = calm && !to.urgent
    ? topic ? 'spreadScreen.advice.moveIdleTopic' : 'spreadScreen.advice.moveIdle'
    // An idle processor is not the reason of an urgent move: it is not cited.
    : to.cpu !== undefined && !calm ? 'spreadScreen.advice.moveCpu' : topic ? 'spreadScreen.advice.moveTopic' : 'spreadScreen.advice.move';
  return { texte: t(key, { id: to.id, topic: topic ?? '', v: to.cpu === undefined ? '' : pct(to.cpu) }), names: [`broker ${to.id}`, ...(topic ? [topic] : [])] };
}

/** « +38 % »: how far a value is from the mean; none around a mean of zero. */
export function gapText(value: number, mean: number): string | undefined {
  if (!mean) return undefined;
  const g = Math.round((value / mean - 1) * 100);
  return `${g > 0 ? '+' : g < 0 ? '−' : ''}${Math.abs(g)} %`;
}
