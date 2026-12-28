// « Comparer à » and the usual band for a whole consumer group, for the tabs of its page: the series of a shift earlier and the usual of
// the hour, on the columns of the period. It says at the foot what it can show, and leaves it when the tab is left. A read that fails
// keeps the drawing and is told (`failed`).
import { untrack } from 'svelte';
import { api, type CurvePoint } from './api';
import { clusters } from './clusters.svelte';
import { asCompare, compareShift, COMPARES, shifted, unavailable, type Compare, type Off } from './curveCompare';
import { curveFoot, type Why } from './curveFoot.svelte';
import type { Cells, Win } from './fil';
import { bandColumns, onColumns, sumCells } from './groupCompare';
import { readPeriod } from './groupRead';
import { Poll } from './poll.svelte';
import { router } from './router.svelte';
import { bandHours, bandOff, type NoBand } from './usualBand';

export interface CompareSource {
  cluster: string;
  name: string;
  at: number | undefined;
  win: string | null;
  /** `read`: what the group reads, summed over its topics; `lag`: its total lag. */
  what: 'read' | 'lag';
  topics: string[];
  /** The columns drawn; null: nothing is drawn yet. */
  columns: Win | null;
  /** A large group: what it read a shift earlier is one reading of the whole (`read` only), and it has no usual band. */
  crowd?: boolean;
  /** The filter of the page, for that reading. */
  query?: string;
  /** False where the drawing traces no mark: the foot does not offer them. */
  marks?: boolean;
}

interface Read { key: string; series: CurvePoint[][] }

export class GroupCompare {
  #d!: { choice: () => Compare | undefined; cmp: () => Cells | null; usual: () => Cells | null; failed: () => boolean };

  /** The shift asked for. */
  get choice() { return this.#d.choice(); }
  /** The shifted series on the columns, when one is drawn. */
  get cmp() { return this.#d.cmp(); }
  get usual() { return this.#d.usual(); }
  get failed() { return this.#d.failed(); }

  /** `source` is an object of getters. */
  constructor(source: CompareSource) {
    const kind = $derived(source.what === 'read' ? ('group_commit' as const) : ('group_total' as const));
    // A string: the list of the topics is made again at each reading of the page.
    const whole = $derived(!!source.crowd && source.what === 'read');
    const keys = $derived(source.what === 'lag' || whole ? source.name : source.topics.map((tp) => `${source.name}|${tp}`).join('\n'));
    const scope = $derived(`${source.cluster}|${kind}|${keys}|${source.at}|${source.win}|${whole ? source.query : ''}`);
    const span = () => {
      const p = readPeriod(source.win, source.at ?? Date.now());
      return p.to - p.from;
    };

    const asked = $derived(asCompare(router.query.get('cmp')));
    // The shifts that came back with a series without a point.
    let empty = $state.raw<{ scope: string; list: Compare[] }>({ scope: '', list: [] });
    const hard = $derived.by(() => {
      const [now, w, from] = [Date.now(), span(), clusters.byId(source.cluster)?.history_from];
      return Object.fromEntries(COMPARES.map((c) => [c, unavailable(c, kind, w, source.at ?? now, now, from)])) as Record<Compare, Off | undefined>;
    });
    const off = $derived(Object.fromEntries(COMPARES.map((c) => [c, hard[c] ?? (empty.scope === scope && empty.list.includes(c) ? 'absent' : undefined)]).filter(([, why]) => why)) as Partial<Record<Compare, Why>>);
    const active = $derived(asked && !hard[asked] && keys ? asked : undefined);

    const cmpPoll = new Poll();
    let cmpRead = $state.raw<(Read & { c: Compare; cells?: Cells }) | null>(null);
    $effect(() => {
      const [c, list, d, k, v, sc] = [source.cluster, keys, source.at, kind, active, scope];
      untrack(() => {
        if (!v) {
          cmpPoll.stop();
          cmpRead = null;
          return;
        }
        cmpPoll.start(async (signal) => {
          const shift = compareShift(v) * 1000;
          const { from, to } = readPeriod(source.win, d ?? Date.now());
          if (whole) {
            const period = { ...readPeriod(source.win, d ?? Date.now()) };
            period.from -= shift;
            period.to -= shift;
            const s = await api.lagGridAll(c, source.name, { period, at: d === undefined ? undefined : d - shift, q: source.query || undefined, lines: 10 }, signal);
            if (signal.aborted) return;
            cmpRead = { key: sc, c: v, series: [], cells: s.total.read };
            const others = (empty.scope === sc ? empty.list : []).filter((e) => e !== v);
            empty = { scope: sc, list: s.total.read.some((x) => x !== null) ? others : [...others, v] };
            return;
          }
          const series = await Promise.all(list.split('\n').map((key) => api.curve(c, k, key, from - shift, to - shift, d === undefined ? undefined : d - shift, signal)));
          if (signal.aborted) return;
          cmpRead = { key: sc, c: v, series };
          const others = (empty.scope === sc ? empty.list : []).filter((e) => e !== v);
          empty = { scope: sc, list: series.every((s) => s.length) ? others : [...others, v] };
        }, d === undefined);
      });
      return () => cmpPoll.stop();
    });

    const bandAsked = $derived(router.query.get('usual') === 'band');
    const bandHard = $derived<NoBand | undefined>(whole ? 'window' : bandOff(kind, keys, span()));
    const bandActive = $derived(bandAsked && !bandHard && !!keys);
    const bandPoll = new Poll();
    let bandRead = $state.raw<Read | null>(null);
    $effect(() => {
      const [c, list, d, k, on, sc] = [source.cluster, keys, source.at, kind, bandActive, scope];
      untrack(() => {
        if (!on) {
          bandPoll.stop();
          bandRead = null;
          return;
        }
        // It moves by the hour.
        bandPoll.start(
          async (signal) => {
            const { from, to } = readPeriod(source.win, d ?? Date.now());
            const series = await Promise.all(list.split('\n').map((key) => api.usualBand(c, k, key, from, to, signal)));
            if (!signal.aborted) bandRead = { key: sc, series };
          },
          d === undefined,
          300_000,
        );
      });
      return () => bandPoll.stop();
    });
    const bandWhy = $derived<NoBand | 'absent' | undefined>(bandHard ?? (bandRead?.key === scope && bandRead.series.some((s) => !s.length) ? 'absent' : undefined));

    const some = (cells: Cells | null) => (cells?.some((v) => v !== null) ? cells : null);
    const cmp = $derived.by(() => {
      const [win, r] = [source.columns, cmpRead];
      if (!win || !active || r?.key !== scope || r.c !== active) return null;
      // The same columns, a shift earlier: the head left out of the drawing is left out here too.
      if (r.cells) return some(r.cells.slice(r.cells.length - win.cols));
      return some(sumCells(r.series.map((s) => onColumns(shifted(s, r.c).runs.flat(), win)), win.cols));
    });
    const usual = $derived.by(() => {
      const [win, r] = [source.columns, bandRead];
      if (!win || !bandActive || r?.key !== scope) return null;
      return some(sumCells(r.series.map((s) => bandColumns(bandHours(s), win)), win.cols));
    });
    const failed = $derived((!!active && cmpPoll.status === 'failed') || (bandActive && bandPoll.status === 'failed'));
    this.#d = { choice: () => active, cmp: () => cmp, usual: () => usual, failed: () => failed };

    const footId = Symbol();
    $effect(() => {
      if (!keys) return;
      const says = { off, habituel: !bandWhy, sansHabituel: bandWhy, reperes: source.marks !== false };
      return untrack(() => curveFoot.inscrire(footId, says));
    });
  }
}
