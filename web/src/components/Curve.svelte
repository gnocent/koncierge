<script lang="ts">
  // One curve of the object looked at, over the window of the band and up to its
  // date. Drawn by hand like the band: a line over a fading area and a thin
  // grid, its last point marked, a pointer that reads the nearest point. It
  // carries a pictogram before its title (what it measures) and may carry the
  // thresholds at which the server calls the measure a problem: two dashed
  // lines, and the line turns to the colour of the state where it is past them.
  // The thresholds that the operators wrote (alerts.rules) and that are about this curve are drawn as
  // solid lines in the colour of their severity (the thresholds above are dashed), each with its name,
  // comparator, value and duration written under the drawing. The scale always reaches them.
  // A relative rule (vs) draws no line at a value: it draws the reference, the same series a day or an hour
  // earlier shifted onto this window, and the limit, the reference times 1 + value / 100, in the colour of its
  // severity; the stretches where the value is past the limit are tinted, those where the reference has a hole
  // (the rule says nothing there) or is under its floor (it ignores them) are grey. The reference is read
  // from the same API of curves, on the shifted window.
  // As bars, for a count per slice of time that does not need a fine reading, it
  // draws a bar for each point, lower, on the same band and with the same scale.
  // It can be compared with itself an hour, a day or a week earlier (`cmp` in the address, like `win`, set at the foot of the page,
  // components/frame/CompareFoot.svelte): the same series read on the window moved back, drawn on this one as a dashed line,
  // written in a legend and read at the point the pointer is on. A shift it cannot take while other curves can is said in the legend
  // with its word: the series is not kept at this step, or the cluster has no past that far (lib/curveCompare.ts).
  // The usual (`usual=band` in the address) draws behind the line the usual value of each hour, the median of the same hour over
  // 7 days, ±25 %, as a hatched band read from the server (lib/usualBand.ts): it has one for the rate of a topic and the lag of a
  // group, none for a partition or a broker, and not over more than a day; a cluster too young for it says so once it has read.
  import { untrack } from 'svelte';
  import { api, ApiError, type CurveKind, type CurvePoint } from '../lib/api';
  import { edge, hideReading, showReading, span as covers, type ReadLine } from '../lib/readout';
  import { dateTime, duration, num, shortDate, shortTime, timeOfDay } from '../lib/format';
  import { curvePNG, curveSVG, imageSize, type ImageModel } from '../lib/curveImage';
  import { exportName, snapshotJob, type Format, type Job } from '../lib/export';
  import { t, tn } from '../lib/i18n';
  import { level, type Level, type Thresholds } from '../lib/limits';
  import { alertStart, isShifted, relativeOf, shiftOf, type RuleLine } from '../lib/ruleLines';
  import { asCompare, at as nearest, compareShift, COMPARES, shifted, unavailable, type Compare, type Off } from '../lib/curveCompare';
  import { enc, href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { bandMid, bandOutline, bandRuns, spreadNothing, meanKey, nearestPoint, SPREAD_MIN_WINDOW } from '../lib/latency';
  import type { SpreadCol } from '../lib/api/flow';
  import { bandAt, bandHours, bandOff, type NoBand } from '../lib/usualBand';
  import type { Band } from '../lib/period';
  import { tip } from '../lib/tip';
  import { andBytes, inBytes } from '../lib/volume';
  import { andPhrase, ruleSentence } from '../lib/rules';
  import type { Picto } from '../lib/pictos';
  import { Poll } from '../lib/poll.svelte';
  import { windowHelp, windowWords, type Gesture, type RateWindow } from '../lib/flow';
  import { useMarks } from '../lib/marksRead.svelte';
  import { curveFoot, type Why } from '../lib/curveFoot.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import CurveMarks from './CurveMarks.svelte';
  import CurveActs from './CurveActs.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import ExportButton from './ExportButton.svelte';
  import Rate from './Rate.svelte';
  import { windowMs } from './TimeBand.svelte';

  let {
    cluster,
    kind,
    key,
    title,
    at,
    win,
    format,
    gesture,
    over,
    ceil,
    name,
    icon,
    thresholds,
    rules,
    bars,
    bands,
    msgBytes,
  }: {
    /** The mean size of the messages that a rate counts: the bytes are said beside it. */
    msgBytes?: number;
    /** Spans of the time axis that the screen marks (Unix seconds): tinted over the drawing, hatched up to now when open, with a badge that leads to `href`. */
    bands?: Band[];
    cluster: string;
    kind: CurveKind;
    key: string;
    title: string;
    at: number | undefined;
    win: string | null;
    format: (v: number) => string;
    /** A rate named by its gesture: produced, with an arrow that comes in, or read, with an arrow that goes out. */
    gesture?: Gesture;
    /** What the speed of a point is computed over, said beside the figure of the head. */
    over?: RateWindow;
    /** The least height of the scale, such as 1 for a ratio: a ratio near 1 is drawn near the top of a full scale, not stretched. */
    ceil?: number;
    /** Tells apart the curves of one kind (the metrics of an agent). */
    name?: string;
    /** What the curve measures, as a pictogram before its title. */
    icon: Picto;
    /** Where the measure turns to a warning and to a severe state, as the server judges it. */
    thresholds?: Thresholds;
    /** The thresholds of the operators (alerts.rules) that are about this curve, each drawn as a line at its value. */
    rules?: RuleLine[];
    /** A bar for each point instead of a line, and about 60 % of the height: a count per slice, read at a glance. */
    bars?: boolean;
  } = $props();

  const WIDTH = 600;
  const HEIGHT = 170;
  const GRID = 3;
  // The fading area under the line, and the line itself where it has thresholds: one gradient per curve of the page.
  const uid = $props.id();
  const fade = `curve-fade-${uid}`;
  const stroke = `curve-line-${uid}`;
  const hatch = `curve-hatch-${uid}`;
  const openHatch = `curve-open-${uid}`;

  // The marks that the page of the curve provides (none when it provides none): the page reads them once, the curve draws its window's.
  const pageMarks = useMarks();

  const poll = new Poll();
  let points = $state.raw<CurvePoint[] | null>(null);
  let range = $state.raw({ from: 0, to: 1 });
  let hover = $state<CurvePoint | null>(null);
  /** The point a click chose: it stays marked while its acts (just before, annotate) are open. */
  let picked = $state<CurvePoint | null>(null);
  // A point chosen on another window, date or object is not the one in front of the eyes: it is let go.
  $effect(() => {
    void scope;
    untrack(() => (picked = null));
  });

  $effect(() => {
    const [c, k, n, d, w] = [cluster, kind, key, at, windowMs(win)];
    untrack(() => {
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const r = await api.curve(c, k, n, to - w, to, d, signal);
        if (signal.aborted) return;
        points = r;
        range = { from: (to - w) / 1000, to: to / 1000 };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // The comparison asked for in the address, and the series it reads, by a poll of its own like the references below.
  const cmp = $derived(bars ? undefined : asCompare(router.query.get('cmp')));
  const cmpPoll = new Poll();
  let cmpRead = $state.raw<{ c: Compare; points: CurvePoint[] } | null>(null);
  // The shifts that came back with no point, for the curve and the window they were read on: only that shift is
  // empty, a larger one is judged on its own dates (a hole of the series says nothing of what is before it).
  let empty = $state.raw<{ scope: string; list: Compare[] }>({ scope: '', list: [] });
  const scope = $derived(`${cluster}|${kind}|${key}|${at}|${win}`);
  // What cannot be read at each shift, decided before any reading: the series is not kept so far back, or the history of
  // the cluster starts after the window moved back. Then what a reading found empty.
  const hard = $derived.by(() => {
    const [now, w, from] = [Date.now(), windowMs(win), clusters.byId(cluster)?.history_from];
    return Object.fromEntries(COMPARES.map((c) => [c, unavailable(c, kind, w, at ?? now, now, from)])) as Record<Compare, Off | undefined>;
  });
  const off = $derived(Object.fromEntries(COMPARES.map((c) => [c, hard[c] ?? (empty.scope === scope && empty.list.includes(c) ? 'absent' : undefined)])) as Record<Compare, Why | undefined>);
  const active = $derived(cmp && !hard[cmp] ? cmp : undefined);

  $effect(() => {
    const [c, k, n, d, w, v, sc] = [cluster, kind, key, at, windowMs(win), active, scope];
    untrack(() => {
      if (!v) {
        cmpPoll.stop();
        cmpRead = null;
        return;
      }
      cmpPoll.start(async (signal) => {
        const to = d ?? Date.now();
        const shift = compareShift(v) * 1000;
        const r = await readable(() => api.curve(c, k, n, to - w - shift, to - shift, d === undefined ? undefined : d - shift, signal), signal);
        if (signal.aborted) return;
        cmpRead = { c: v, points: r };
        const list = (empty.scope === sc ? empty.list : []).filter((e) => e !== v);
        empty = { scope: sc, list: r.length ? list : [...list, v] };
      }, d === undefined);
    });
    return () => cmpPoll.stop();
  });

  // What the comparison draws: the series of the shift that is asked for, never one that a former choice read.
  const cmpDrawn = $derived(active && cmpRead?.c === active && cmpRead.points.length ? shifted(cmpRead.points, active) : null);
  const cmpFailed = $derived(!!active && cmpPoll.status === 'failed' && cmpRead?.c !== active);
  // A reading whose network failed says it in the words of the project, not in those of the browser (« Failed to fetch »): what the
  // server answered (an ApiError) is said as it is.
  async function readable<T>(read: () => Promise<T>, signal: AbortSignal): Promise<T> {
    try {
      return await read();
    } catch (e) {
      if (signal.aborted || e instanceof ApiError) throw e;
      throw new Error(t('curve.unreachable'));
    }
  }

  // The usual band asked for in the address, and the hours it read, by a poll of its own that reads again every 5 minutes (it moves by the hour).
  type BandWhy = NoBand | 'absent';
  const bandAsked = $derived(!bars && router.query.get('usual') === 'band');
  const bandHard = $derived(bandOff(kind, key, windowMs(win)));
  const bandPoll = new Poll();
  let bandRead = $state.raw<{ scope: string; points: CurvePoint[] } | null>(null);
  const bandActive = $derived(bandAsked && !bandHard);
  // Read, and with no hour that has a usual: the cluster has less than the 7 days it takes.
  const bandWhy = $derived<BandWhy | undefined>(bandHard ?? (bandRead?.scope === scope && !bandRead.points.length ? 'absent' : undefined));
  const bandDrawn = $derived(bandActive && bandRead?.scope === scope && bandRead.points.length ? bandHours(bandRead.points) : null);
  const bandFailed = $derived(bandActive && bandPoll.status === 'failed' && bandRead?.scope !== scope);

  $effect(() => {
    const [c, k, n, d, w, on, sc] = [cluster, kind, key, at, windowMs(win), bandActive, scope];
    untrack(() => {
      if (!on) {
        bandPoll.stop();
        bandRead = null;
        return;
      }
      bandPoll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await readable(() => api.usualBand(c, k, n, to - w, to, signal), signal);
          if (signal.aborted) return;
          bandRead = { scope: sc, points: r };
        },
        d === undefined,
        300_000,
      );
    });
    return () => bandPoll.stop();
  });

  // What the foot sets and this curve cannot follow while another one can: said in its legend.
  const cmpOff = $derived(cmp && !curveFoot.off[cmp] ? off[cmp] : undefined);
  const usualOff = $derived(!bars && curveFoot.habituel ? bandWhy : undefined);

  // The control of the foot offers what at least one curve on screen takes; bars take none of it.
  const footId = Symbol();
  $effect(() => {
    if (bars) return;
    const says = { off, habituel: !bandWhy, sansHabituel: bandWhy, reperes: !!pageMarks };
    return untrack(() => curveFoot.inscrire(footId, says));
  });

  // The latencies of a broker add two readings in the address: `spread=1` the band of each column (lowest to highest) and `mean=1` the mean of the
  // requests of each interval of measure, the agent's own series. The band is read from 6 h (three measures a column); the mean is greyed
  // where the agent does not export it (read, and nothing there).
  const mean = $derived(bars ? null : meanKey(kind, key));
  const spreadAsked = $derived(!!mean && router.query.get('spread') === '1');
  const meanAsked = $derived(!!mean && router.query.get('mean') === '1');
  const spreadOff = $derived(!!mean && windowMs(win) < SPREAD_MIN_WINDOW);
  const spreadPoll = new Poll();
  const meanPoll = new Poll();
  let spreadRead = $state.raw<{ scope: string; cols: SpreadCol[] } | null>(null);
  let meanRead = $state.raw<{ scope: string; points: CurvePoint[] } | null>(null);
  const spreadOn = $derived(spreadAsked && !spreadOff);
  const spreadDrawn = $derived(spreadOn && spreadRead?.scope === scope ? bandRuns(spreadRead.cols, (range.to - range.from) / 96) : []);
  const spreadWhy = $derived(spreadNothing(spreadOn, spreadPoll.status, spreadRead?.scope === scope, spreadDrawn.length));
  const bandHalf = $derived((range.to - range.from) / 96 / 2);
  const outline = (run: SpreadCol[]) => bandOutline(run, bandHalf).map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(' ');
  const meanDrawn = $derived(meanAsked && meanRead?.scope === scope && meanRead.points.length ? meanRead.points : null);
  const meanAbsent = $derived(meanRead?.scope === scope && !meanRead.points.length);
  $effect(() => {
    const [c, k, d, w, on, sc] = [cluster, key, at, windowMs(win), spreadOn, scope];
    untrack(() => {
      if (!on) {
        spreadPoll.stop();
        spreadRead = null;
        return;
      }
      spreadPoll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await readable(() => api.curveSpread(c, kind, k, to - w, to, d, signal), signal);
          if (!signal.aborted) spreadRead = { scope: sc, cols: r };
        },
        d === undefined,
      );
    });
    return () => spreadPoll.stop();
  });
  // The mean is read as soon as the curve is, to know whether the agent has it: the block is greyed when it does not.
  $effect(() => {
    const [c, mk, d, w, sc, asked] = [cluster, mean, at, windowMs(win), scope, meanAsked];
    untrack(() => {
      if (!mk) {
        meanPoll.stop();
        meanRead = null;
        return;
      }
      meanPoll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await readable(() => api.curve(c, 'broker_metric', mk, to - w, to, d, signal), signal);
          if (!signal.aborted) meanRead = { scope: sc, points: r };
        },
        d === undefined,
        // Read to know whether the agent has the mean, not to follow it: every 10 s only when it is drawn.
        asked ? undefined : 300_000,
      );
    });
    return () => meanPoll.stop();
  });
  const spreadChoices = $derived<Choice<string>[]>([
    { value: 'none', text: t('curve.lat.none') },
    { value: 'on', text: t('curve.lat.band'), tag: spreadOff ? t('curve.lat.off.window') : undefined, off: spreadOff, why: spreadOff ? t('curve.lat.why.window') : undefined },
  ]);
  const meanChoices = $derived<Choice<string>[]>([
    { value: 'none', text: t('curve.lat.none') },
    { value: 'on', text: t('curve.lat.mean'), tag: meanAbsent ? t('curve.lat.off.agent') : undefined, off: meanAbsent, why: meanAbsent ? t('curve.lat.why.agent') : undefined },
  ]);
  const pickSpread = (v: string) => router.set({ spread: v === 'on' ? '1' : null });
  const pickMean = (v: string) => router.set({ mean: v === 'on' ? '1' : null });

  // The relative rules: the reference of each (`1h` or `1d`) is the same series read on the window shifted back,
  // by a poll of its own so that the curve does not wait for it, nor is read again when the rules arrive.
  // A rule against the other brokers of the rack (`peers`) has no earlier time to draw: it is told in the legend, with no reference line.
  const relRules = $derived((rules ?? []).filter(isShifted));
  const lineRules = $derived((rules ?? []).filter((r) => !r.vs));
  const peerRules = $derived((rules ?? []).filter((r) => r.vs === 'peers'));
  const shifts = $derived([...new Set(relRules.map((r) => r.vs))].sort().join(','));
  const refPoll = new Poll();
  let refs = $state.raw<Record<string, CurvePoint[]>>({});

  $effect(() => {
    const [c, k, n, d, w, list] = [cluster, kind, key, at, windowMs(win), shifts];
    untrack(() => {
      if (!list) {
        refPoll.stop();
        refs = {};
        return;
      }
      refPoll.start(async (signal) => {
        const to = d ?? Date.now();
        const got: Record<string, CurvePoint[]> = {};
        for (const vs of list.split(',') as ('1h' | '1d')[]) {
          const shift = shiftOf(vs) * 1000;
          got[vs] = await api.curve(c, k, n, to - w - shift, to - shift, d === undefined ? undefined : d - shift, signal);
        }
        if (signal.aborted) return;
        refs = got;
      }, d === undefined);
    });
    return () => refPoll.stop();
  });

  // What each relative rule draws on this window.
  const drawn = $derived(relRules.map((r) => ({ r, d: relativeOf(r, points ?? [], refs[r.vs ?? '1d'] ?? [], range.to) })));
  const runPath = (run: CurvePoint[]) => run.map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`).join(' ');
  const span = (a: number, b: number) => {
    const [from, to] = [Math.min(Math.max(x(a), 0), WIDTH), Math.min(Math.max(x(b), 0), WIDTH)];
    return { x: from, width: Math.max(to - from, 1.5) };
  };
  // The marked spans inside the window: an open one runs up to now, the right edge.
  const marked = $derived(
    (bands ?? []).flatMap((b) => {
      const [a, z] = [Math.max(b.from, range.from), b.open || b.to === undefined ? range.to : Math.min(b.to, range.to)];
      return z > a ? [{ b, ...span(a, z), say: b.open ? `${b.title} · ${t('heat.band.open')}` : b.title }] : [];
    }),
  );
  // A time inside the window: the hour of the day, with the day first when the window is longer than one.
  const stamp = (s: number) => (range.to - range.from > 86400 * 1.05 ? label(s) : shortTime(s * 1000));
  // Where a crossing began. The time at which the rule rings is the server's, never computed here (it judges a
  // slice once it is over, and then holds it for its `for`): the zone in progress, and only that one, adds it
  // when the state of the rule that the page has says it rings, as the card of the rule says it. A rule that
  // began to ring before the zone did is another episode (or another object of the rule): nothing is said of it.
  const crossWords = (r: RuleLine, slice: number, a: number, b: number) => {
    const s = r.state;
    const over = (points ?? []).filter((p) => p.t + slice <= range.to);
    const ongoing = at === undefined && !!over.length && b >= over[over.length - 1].t;
    if (!ongoing || s?.state !== 'crossed' || !s.since || s.since / 1000 < a) return t('curve.rel.crossFrom', { at: stamp(a) });
    return t(s.since_before ? 'curve.rel.crossSinceBefore' : 'curve.rel.crossSince', { at: stamp(a), ring: timeOfDay(s.since) });
  };
  // A hole of one slice is a moment, and not a range from it to itself.
  const holeAt = ([from, to]: [number, number]) => {
    const [a, b] = [stamp(from), stamp(to)];
    return a === b ? t('curve.rel.absentAt', { at: a }) : t('curve.rel.absentRange', { from: a, to: b });
  };
  const absentWords = (a: [number, number][]) => t('curve.rel.absent', { ranges: a.map(holeAt).join(', ') });
  const factor = (r: RuleLine) => num(Math.round((1 + r.value / 100) * 1000) / 1000);

  // The scale reaches the data, the least height asked for, the thresholds of the operators and what the
  // relative rules draw: a line off the scale would not be seen, and how far the curve is from it is what it is drawn for.
  const top = $derived(
    Math.max(
      ...(points ?? []).map((p) => p.v),
      ceil ?? 0,
      ...lineRules.map((r) => r.value),
      ...drawn.flatMap(({ r, d }) => (d.ignored.length && r.floor ? [r.floor] : [])),
      ...drawn.flatMap(({ d }) => [...d.reference, ...d.limit].flatMap((run) => run.map((p) => p.v))),
      ...(cmpDrawn?.runs.flat() ?? []).map((p) => p.v),
      ...(bandDrawn ?? []).map((h) => h.hi),
      ...spreadDrawn.flat().map((c) => c.hi),
      ...(meanDrawn ?? []).map((p) => p.v),
    ) || 1,
  );
  const x = (s: number) => ((s - range.from) / (range.to - range.from)) * WIDTH;
  const y = (v: number) => HEIGHT - (v / top) * (HEIGHT - 4) - 2;
  const line = $derived((points ?? []).map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`).join(' '));
  // The area under the line, closed on the bottom edge.
  const area = $derived(
    points?.length
      ? [...points.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`), `${x(points[points.length - 1].t).toFixed(1)},${HEIGHT}`, `${x(points[0].t).toFixed(1)},${HEIGHT}`].join(' ')
      : '',
  );
  // The bars. A slice is as long as the least gap between two points (a slice that was not read leaves a
  // hole, which never narrows it), and the bar of a point is the slice that ends at it, a little narrower so
  // that two bars are told apart. A bar stands on the floor of the scale and is a hairline at least: the slice
  // in which nothing happened is not the hole of a slice that was not read.
  const slice = $derived.by(() => {
    const p = points ?? [];
    const gaps = p.slice(1).map((q, i) => q.t - p[i].t);
    return gaps.length ? Math.min(...gaps) : (range.to - range.from) / 100;
  });
  const sliceWidth = $derived((slice / (range.to - range.from)) * WIDTH);
  const bar = (p: CurvePoint) => {
    const [top, floor] = [y(p.v), y(0)];
    return { x: x(p.t) - sliceWidth * 0.9, y: Math.min(top, floor - 1.5), width: sliceWidth * 0.8, height: Math.max(floor - top, 1.5) };
  };
  // What the pointer reads: the nearest point, a bar being the middle of its slice.
  const centre = (p: CurvePoint) => (bars ? p.t - slice / 2 : p.t);
  const last = $derived(points?.length ? points[points.length - 1] : null);
  const shown = $derived(hover ?? last);
  // What the comparison said at the time shown, and how far the value is from it: `veille, même heure : 1 028 msg/s (+9 %)`.
  const compared = $derived(cmpDrawn && shown ? nearest(cmpDrawn, shown.t) : undefined);
  const gap = (ref: number) => {
    if (!shown || ref === 0) return '';
    const d = Math.round(((shown.v - ref) / ref) * 100);
    return ` (${d > 0 ? '+' : d < 0 ? '−' : ''}${num(Math.abs(d))} %)`;
  };
  const variation = $derived(compared ? gap(compared.v) : '');
  // What the usual band says at the time shown: the usual of that hour, and how far the value is from it.
  const usualNow = $derived(bandDrawn && shown ? bandAt(bandDrawn, shown.t) : undefined);
  // The mean of the interval at the time shown.
  const meanNow = $derived(meanDrawn && shown ? nearestPoint(meanDrawn, shown.t, (range.to - range.from) / 48) : undefined);
  const holeWords = $derived(
    cmpDrawn?.holes.length && active
      ? t('curve.cmp.gap', {
          what: t(`curve.cmp.${active}`),
          span: duration(cmpDrawn.holes.reduce((n, [a, b]) => n + b - a + cmpDrawn.slice, 0) * 1000),
          ranges: cmpDrawn.holes.map(holeAt).join(', '),
        })
      : '',
  );
  // A point in percent of the plot: a dot drawn over the stretched drawing stays round.
  const spot = (p: CurvePoint) => ({ left: `${(x(p.t) / WIDTH) * 100}%`, top: `${(y(p.v) / HEIGHT) * 100}%` });
  const label = (s: number) => `${shortDate(s * 1000)} ${shortTime(s * 1000)}`;

  // A ratio is read on a scale in percent: its middle and its foot are written, as its top is.
  const ratio = $derived(ceil === 1);

  // The state of the value shown, and the colour the dot and the line take where they are past a threshold.
  const verdict = $derived<Level>(shown && thresholds ? level(shown.v, thresholds) : 'ok');
  const tone = { ok: 'var(--accent)', warn: 'var(--warn)', bad: 'var(--bad)' } as const;
  // The thresholds drawn: those the scale reaches.
  const limits = $derived(
    thresholds
      ? ([
          { tone: 'warn', v: thresholds.warn },
          { tone: 'bad', v: thresholds.bad },
        ] as const).filter((l) => l.v >= 0 && l.v <= top)
      : [],
  );
  const word = (l: { tone: 'warn' | 'bad'; v: number }) =>
    t(thresholds?.below ? (l.tone === 'warn' ? 'curve.warnUnder' : 'curve.badUnder') : l.tone === 'warn' ? 'curve.warnFrom' : 'curve.badFrom', { value: format(l.v) });

  // The thresholds of the operators, written in the unit of the curve: `> 40 % · for 5 min`.
  const condition = (r: RuleLine) => (r.vs ? ruleSentence(r) : `${r.op} ${format(r.value)}${andPhrase(r.and)}${r.for > 0 ? ' · ' + t('rule.for', { d: duration(r.for) }) : ''}`);
  const ruleTip = (r: RuleLine) =>
    t('curve.rule', { name: r.name, cond: condition(r), lit: t(r.metric === 'group.lag_seconds' ? 'rules.curve.litGroup' : 'rules.curve.lit') }) + (r.and?.length ? ` ${t('rule.and.tip', { metric: r.metric })}` : '');
  // "Alert here": the editor of a rule, filled in for the metric of this curve and its object; the threshold at the value shown, when the curve
  // draws the unit of the metric (not for the end offsets of a topic, which the rule reads as a rate).
  const alertStarts = $derived(at === undefined && session.info?.super ? alertStart(kind, key, name) : null);
  const alertHere = $derived.by(() => {
    if (!alertStarts) return '';
    const value = kind === 'topic_end' || !shown ? undefined : shown.v;
    return href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: alertStarts.metric, scope: alertStarts.scope, object: alertStarts.object, value });
  });
  // What the replay of the rule over the history kept says of it, once the server has made it: `aurait sonné 4 fois sur 15 jours`.
  const replayed = (r: RuleLine) => (r.replay ? tn('rules.legend', r.replay.count, { window: tn('rules.days', r.replay.days) }) : '');

  // The colour zones of the drawing from its top, each to a height: the line and its area are
  // painted by a gradient with hard stops at the thresholds, so that a point past one is in its colour.
  type Tone = 'accent' | 'warn' | 'bad';
  const zones = $derived.by<{ to: number; tone: Tone }[]>(() => {
    if (!thresholds) return [{ to: HEIGHT, tone: 'accent' }];
    const [w, b] = [y(thresholds.warn), y(thresholds.bad)];
    return thresholds.below
      ? [{ to: w, tone: 'accent' }, { to: b, tone: 'warn' }, { to: HEIGHT, tone: 'bad' }]
      : [{ to: b, tone: 'bad' }, { to: w, tone: 'warn' }, { to: HEIGHT, tone: 'accent' }];
  });
  const clamp = (n: number) => Math.min(Math.max(n, 0), 1);
  const lineStops = $derived.by(() => {
    let from = 0;
    return zones.flatMap((z) => {
      const to = Math.max(from, clamp(z.to / HEIGHT));
      const out = [{ offset: from, tone: z.tone }, { offset: to, tone: z.tone }];
      from = to;
      return out;
    });
  });
  // The area fades from its top, under the highest point, to its foot.
  const crest = $derived(y(Math.max(...(points ?? []).map((p) => p.v), 0)));
  const areaStops = $derived.by(() => {
    const span = Math.max(HEIGHT - crest, 1);
    const fading = (o: number) => 0.32 - 0.3 * o;
    let from = 0;
    return zones.flatMap((z) => {
      const to = Math.max(from, clamp((z.to - crest) / span));
      const out = [
        { offset: from, tone: z.tone, opacity: fading(from) },
        { offset: to, tone: z.tone, opacity: fading(to) },
      ];
      from = to;
      return out;
    });
  });

  // --- export ------------------------------------------------------------------------------
  // CSV and JSON: the points as the API served them, for the span the drawing covers. SVG and PNG: the
  // drawing and what is written around it, on a light ground (lib/curveImage.ts).
  let plotEl = $state<SVGSVGElement>();
  const exportView = $derived(`curve-${kind}-${key}`);
  const exportFilters = $derived({ kind, key, from: Math.round(range.from * 1000), to: Math.round(range.to * 1000) });
  const imageModel = (): ImageModel => ({
    title,
    when: t('curve.image.when', { cluster, from: label(range.from), to: label(range.to) }) + (at === undefined ? ` · ${t('curve.image.live')}` : ''),
    max: format(top),
    ticks: ratio
      ? [
          { label: format(top / 2), at: 0.5 },
          { label: format(0), at: 1 },
        ]
      : [],
    limits: limits.map((l) => ({ tone: l.tone, label: format(l.v), at: y(l.v) / HEIGHT })),
    ends: [label(range.from), label(range.to)],
    rules: (rules ?? []).map((r) => ({ text: `${r.name} ${condition(r)}`, severity: r.severity })),
  });
  const imageDims = $derived.by(() => {
    const { width, height } = imageSize(rules?.length ?? 0);
    return `${width * 2} × ${height * 2}`;
  });
  function exportJob(as: Format, when: number): Job {
    if (as === 'csv' || as === 'json') return snapshotJob({ cluster, view: exportView, at: when, filters: exportFilters, format: as, items: () => points ?? [] });
    return {
      async run() {
        if (!plotEl) throw new Error(t('curve.none'));
        const image = curveSVG(plotEl, imageModel());
        const blob = as === 'svg' ? new Blob([image.svg], { type: 'image/svg+xml' }) : await curvePNG(image.svg, image.width, image.height);
        return { name: exportName(cluster, exportView, when, as), blob };
      },
    };
  }

  /** The photo of the curve at the marked point (lot J1a): the image as drawn now, in PNG, and what it shows in two lines. Drawn only when the button is used. */
  async function takePhoto(p: CurvePoint | null) {
    if (!plotEl) throw new Error(t('curve.none'));
    const m = imageModel();
    const image = curveSVG(plotEl, m);
    const png = await curvePNG(image.svg, image.width, image.height);
    return { title: m.title, lines: [m.when, ...(p ? [`${label(p.t)} · ${andBytes(format(p.v), p.v, msgBytes)}`] : [])], png };
  }

  function pickPoint(e: MouseEvent) {
    move(e as PointerEvent);
    picked = hover && picked?.t !== hover.t ? hover : null;
  }

  // From the keyboard: arrows walk the points, Enter picks the one in front, Escape lets it go.
  function onKey(e: KeyboardEvent) {
    const pts = points ?? [];
    if (!pts.length) return;
    pointerY = null;
    const i = hover ? pts.findIndex((p) => p.t === hover!.t) : pts.length;
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      hover = pts[Math.min(pts.length - 1, Math.max(0, i + (e.key === 'ArrowLeft' ? -1 : 1)))];
    } else if (e.key === 'Enter' || e.key === ' ') {
      const p = hover ?? pts[pts.length - 1];
      hover = p;
      picked = picked?.t === p.t ? null : p;
    } else if (e.key === 'Escape' && picked) picked = null;
    else return;
    e.preventDefault();
  }

  // Beside the point read, the bubble says what the head of the curve says (`lib/readout`).
  let pointerY: number | null = null;
  $effect(() => {
    const [el, p] = [plotEl, hover];
    if (!el) return;
    if (!p) return hideReading(el);
    const r = el.getBoundingClientRect();
    const px = r.left + (x(centre(p)) / WIDTH) * r.width;
    const py = r.top + (y(p.v) / HEIGHT) * r.height;
    const one = (colour: string, words: string, v: number, on = false): ReadLine => ({ colour, name: words, value: format(v), also: inBytes(v, msgBytes), on });
    const lines = [
      one(tone[verdict], title, p.v, true),
      ...(active && compared ? [one('var(--muted)', t(`curve.cmp.read.${active}`), compared.v)] : []),
      ...(meanNow ? [one('var(--text)', t('curve.lat.mean.read'), meanNow.v)] : []),
      ...(usualNow ? [one('var(--text)', t('curve.usual.read'), usualNow.v)] : []),
    ];
    showReading(el, { x: px, y: pointerY ?? py, right: edge(r.right, r.width), dots: [{ x: px, y: py, colour: tone[verdict] }] }, { when: bars ? covers((p.t - slice) * 1000, slice * 1000) : covers(p.t * 1000, 0), lines });
  });
  $effect(() => {
    const el = plotEl;
    if (!el) return;
    const gone = () => (hover = null);
    el.addEventListener('readouthide', gone);
    return () => {
      el.removeEventListener('readouthide', gone);
      hideReading(el);
    };
  });

  function move(e: PointerEvent) {
    pointerY = e.clientY;
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const s = range.from + ((e.clientX - box.left) / box.width) * (range.to - range.from);
    hover = (points ?? []).reduce<CurvePoint | null>((best, p) => (best === null || Math.abs(centre(p) - s) < Math.abs(centre(best) - s) ? p : best), null);
  }
</script>

<figure class="curve" class:bars data-testid={name ? `curve-${kind}-${name}` : `curve-${kind}`} data-points={points?.length ?? 0} style:--tone={tone[verdict]}>
  <figcaption>
    <CurveIcon name={icon} />
    <span>{#if gesture}<Rate {gesture} text={title} />{:else}{title}{/if}</span>
    {#if shown}<b class={verdict} data-testid="curve-value" data-level={thresholds ? verdict : undefined}>{format(shown.v)}</b>{#if inBytes(shown.v, msgBytes)}<span class="muted" data-testid="curve-bytes">{inBytes(shown.v, msgBytes)}</span>{/if}{#if over}<span class="muted" data-testid="curve-window" title={windowHelp(over)}>{windowWords(over)}</span>{/if}{/if}
    {#if hover}<span class="muted when" data-testid="curve-when">{dateTime(hover.t * 1000)}</span>{/if}
    {#if alertHere}<a class="alert-here" href={alertHere} title={t('rules.curve.alertHereTip')} data-testid="curve-alert-here">{t('rules.curve.alertHere')}</a>{/if}
    {#if points?.length}
      <span class="export">
        <ExportButton
          {cluster}
          view={exportView}
          title={t('export.title.curve')}
          {at}
          filters={exportFilters}
          formats={[
            { id: 'csv', tag: t('export.tag.points') },
            { id: 'json', tag: t('export.tag.points') },
            { id: 'svg', tag: t('export.tag.image') },
            { id: 'png', tag: imageDims },
          ]}
          start={exportJob}
          probe={async () => points?.length}
          rows={{ label: t('export.points'), text: (n) => (n === undefined ? '' : tn('export.points', n)) }}
          what={t('export.what.curve')}
          compact
        />
      </span>
    {/if}
  </figcaption>
  {#if poll.status === 'failed' && !points}
    <p class="muted none">{t('common.error', { msg: poll.message })}</p>
  {:else if points && !points.length}
    <p class="muted none">{t('curve.none')}</p>
  {:else if points}
    {#if !bars}
      {#if mean}
        <div class="cmpbar" data-testid="curve-cmpbar">
          <Blocks label={t('curve.lat.band')} choices={spreadChoices} value={spreadOn ? 'on' : 'none'} onchange={pickSpread} name="lat-spread" />
          <Blocks label={t('curve.lat.mean')} choices={meanChoices} value={meanAsked && !meanAbsent ? 'on' : 'none'} onchange={pickMean} name="lat-mean" />
          {#if meanAbsent}<a class="muted small" href={href('/settings', { section: 'clusters' })} data-testid="lat-mean-rules">{t('curve.lat.rules')} ↗</a>{/if}
        </div>
      {/if}
      {#if (active && compared) || usualNow || meanNow}
        <p class="reads muted">
          {#if active && compared}<span data-testid="curve-cmp-read" data-value={compared.v}>{t(`curve.cmp.read.${active}`)}&nbsp;: <b>{format(compared.v)}</b>{variation}</span>{/if}
          {#if meanNow}<span data-testid="curve-mean-read" data-value={meanNow.v}>{t('curve.lat.mean.read')}&nbsp;: <b>{format(meanNow.v)}</b></span>{/if}
          {#if usualNow}<span data-testid="curve-usual-read" data-value={usualNow.v}>{t('curve.usual.read')}&nbsp;: <b>{format(usualNow.v)}</b>{gap(usualNow.v)}</span>{/if}
        </p>
      {/if}
      {#if cmpFailed}<p class="gapnote" data-testid="curve-cmp-error">{t('common.error', { msg: cmpPoll.message })}</p>{/if}
      {#if spreadWhy === 'failed'}<p class="gapnote" data-testid="curve-spread-error">{t('common.error', { msg: spreadPoll.message })}</p>{:else if spreadWhy === 'empty'}<p class="gapnote" data-testid="curve-spread-empty">{t('curve.lat.band.empty')}</p>{/if}
      {#if bandFailed}<p class="gapnote" data-testid="curve-usual-error">{t('common.error', { msg: bandPoll.message })}</p>{/if}
    {/if}
    <div class="plot" class:gutter={limits.length > 0} data-top={top}>
      <div class="field">
        <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
        <svg viewBox="0 0 {WIDTH} {HEIGHT}" preserveAspectRatio="none" role="img" tabindex="0" aria-label={title} bind:this={plotEl} onkeydown={onKey} onpointermove={move} onpointerdown={move} onpointerleave={(e) => e.pointerType === 'mouse' && (hover = null)} onfocusout={() => pointerY === null && (hover = null)} onclick={pickPoint}>
          <defs>
            {#if !bars}
              <linearGradient id={fade} gradientUnits="userSpaceOnUse" x1="0" y1={crest} x2="0" y2={HEIGHT}>
                {#each areaStops as s, i (i)}<stop offset={s.offset} stop-opacity={s.opacity} class="s-{s.tone}" />{/each}
              </linearGradient>
            {/if}
            {#if bandDrawn}
              <pattern id={hatch} patternUnits="userSpaceOnUse" width="7" height="7" patternTransform="rotate(45)">
                <line x1="0" y1="0" x2="0" y2="7" class="hatch" />
              </pattern>
            {/if}
            {#if marked.length}
              <pattern id={openHatch} patternUnits="userSpaceOnUse" width="7" height="7" patternTransform="rotate(45)">
                <line x1="0" y1="0" x2="0" y2="7" class="hatch" />
              </pattern>
            {/if}
            {#if thresholds}
              <linearGradient id={stroke} gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="0" y2={HEIGHT}>
                {#each lineStops as s, i (i)}<stop offset={s.offset} class="s-{s.tone}" />{/each}
              </linearGradient>
            {/if}
          </defs>
          {#each drawn as { r, d } (r.name)}
            {#each d.crossing as [a, b] (a)}
              {@const z = span(a, b)}
              <rect class="cross {r.severity}" x={z.x} y="0" width={z.width} height={HEIGHT} data-testid="curve-cross-{r.name}" />
            {/each}
            {#each d.absent as [a, b] (a)}
              {@const z = span(a, b)}
              <rect class="gapz" x={z.x} y="0" width={z.width} height={HEIGHT} data-testid="curve-absent-{r.name}" />
            {/each}
            {#if r.floor && d.ignored.length && r.floor <= top}
              {#each d.ignored as [a, b] (a)}
                {@const z = span(a, b)}
                <rect class="gapz" x={z.x} y={y(r.floor)} width={z.width} height={HEIGHT - y(r.floor)} data-testid="curve-ignored-{r.name}" />
              {/each}
              <line class="floor" x1="0" x2={WIDTH} y1={y(r.floor)} y2={y(r.floor)} data-testid="curve-floor-{r.name}" data-value={r.floor} />
            {/if}
          {/each}
          {#each marked as m, i (i)}
            <rect class="mark" class:open={m.b.open} x={m.x} y="0" width={m.width} height={HEIGHT} fill={m.b.open ? `url(#${openHatch})` : undefined} data-testid="band" data-open={!!m.b.open} />
          {/each}
          {#each { length: GRID } as _, i (i)}
            <line class="grid" x1="0" x2={WIDTH} y1={(HEIGHT * (i + 1)) / (GRID + 1)} y2={(HEIGHT * (i + 1)) / (GRID + 1)} />
          {/each}
          {#each bandDrawn ?? [] as h (h.from)}
            {@const z = span(h.from, h.to)}
            <rect class="band" x={z.x} y={y(h.hi)} width={z.width} height={Math.max(y(h.lo) - y(h.hi), 1.5)} fill={`url(#${hatch})`} data-testid="curve-band" data-usual={h.v} />
          {/each}
          {#each spreadDrawn as run, i (i)}
            <polygon class="spread" points={outline(run)} data-testid="curve-spread" />
            <path class="spreadmid" d={runPath(bandMid(run, bandHalf).map((p) => ({ t: p.t, v: p.v })))} data-testid="curve-spread-mid" />
          {/each}
          {#each limits as l (l.tone)}
            <line class="limit {l.tone}" x1="0" x2={WIDTH} y1={y(l.v)} y2={y(l.v)} />
          {/each}
          {#each lineRules as r (r.name)}
            <line class="rule {r.severity}" x1="0" x2={WIDTH} y1={y(r.value)} y2={y(r.value)} data-testid="curve-rule-{r.name}" data-value={r.value} data-severity={r.severity}>
              <title>{ruleTip(r)}</title>
            </line>
          {/each}
          {#each drawn as { r, d } (r.name)}
            {#each d.reference as run, i (i)}
              <path class="refline" d={runPath(run)} data-testid="curve-ref-{r.name}" />
            {/each}
            {#each d.limit as run, i (i)}
              <path class="lim {r.severity}" d={runPath(run)} data-testid="curve-lim-{r.name}"><title>{ruleTip(r)}</title></path>
            {/each}
          {/each}
          {#each cmpDrawn?.runs ?? [] as run, i (i)}
            <path class="cmpline" d={runPath(run)} data-testid="curve-cmp-line" />
          {/each}
          {#if meanDrawn}<path class="meanline" d={runPath(meanDrawn)} data-testid="curve-mean" />{/if}
          {#if bars}
            {#each points as p (p.t)}
              {@const b = bar(p)}
              <rect class="bar" class:on={hover?.t === p.t} x={b.x} y={b.y} width={b.width} height={b.height} style:fill={thresholds ? `url(#${stroke})` : undefined} />
            {/each}
          {:else}
            <polygon class="area" points={area} fill={`url(#${fade})`} />
            <path class="line" d={line} style:stroke={thresholds ? `url(#${stroke})` : undefined} />
            {#if hover || picked}<line class="at" x1={x((hover ?? picked)!.t)} x2={x((hover ?? picked)!.t)} y1="0" y2={HEIGHT} />{/if}
          {/if}
        </svg>
        <span class="max muted" data-testid="curve-max">{format(top)}</span>
        {#if pageMarks && pageMarks.marks.length}<CurveMarks marks={pageMarks.marks} from={range.from} to={range.to} />{/if}
        {#each marked as m, i (i)}
          {@const left = `${((m.x + m.width / 2) / WIDTH) * 100}%`}
          {#if m.b.href}
            <a class="pill" href={m.b.href} style:left aria-label={m.say} use:tip={m.say} data-testid="band-pill"></a>
          {:else}
            <span class="pill" role="img" style:left aria-label={m.say} use:tip={m.say} data-testid="band-pill"></span>
          {/if}
        {/each}
        <!-- Where the latest crossing of a relative rule began, written beside its zone (on the left of it when the zone is on the right half). -->
        {#each drawn as { r, d } (r.name)}
          {#if d.crossing.length}
            {@const [a, b] = d.crossing[d.crossing.length - 1]}
            {@const z = span(a, b)}
            {@const late = z.x > WIDTH / 2}
            <span class="crossat {r.severity}" class:late style:left={`${((late ? z.x : z.x + z.width) / WIDTH) * 100}%`} data-testid="curve-crossat-{r.name}">{crossWords(r, d.slice, a, b)}</span>
          {/if}
        {/each}
        {#if ratio}
          <span class="tick mid muted" data-testid="curve-tick">{format(top / 2)}</span>
          <span class="tick foot muted" data-testid="curve-tick">{format(0)}</span>
        {/if}
        {#if !bars}
          {#if last && !hover}<i class="dot" style:left={spot(last).left} style:top={spot(last).top}></i>{/if}
          {#if hover}<i class="dot on" style:left={spot(hover).left} style:top={spot(hover).top}></i>{/if}
        {/if}
      </div>
      <!-- The thresholds are written in the gutter, level with their line: the curve never runs over them. -->
      {#each limits as l (l.tone)}
        <span class="limit-label {l.tone}" style:top={`${(y(l.v) / HEIGHT) * 100}%`} title={word(l)} data-testid="curve-limit-{l.tone}" data-at={l.v}>{format(l.v)}</span>
      {/each}
    </div>
    <div class="ends muted" class:gutter={limits.length > 0}><span>{label(range.from)}</span><span>{label(range.to)}</span></div>
    {#if (cmpDrawn && active) || bandDrawn || spreadDrawn.length || meanDrawn}
      <ul class="legend" data-testid="curve-cmp-legend">
        <li class="main"><i></i>{t('curve.cmp.now', { from: label(range.from), to: label(range.to) })}</li>
        {#if cmpDrawn && active}<li class="cmp"><i></i>{t(`curve.cmp.line.${active}`, { from: label(range.from - compareShift(active)), to: label(range.to - compareShift(active)) })}</li>{/if}
        {#if spreadDrawn.length}<li class="spreadkey" data-testid="curve-spread-legend"><i></i>{t('curve.lat.band.line')}</li>{/if}
        {#if meanDrawn}<li class="meankey" data-testid="curve-mean-legend"><i></i>{t('curve.lat.mean.line')}</li>{/if}
        {#if bandDrawn}<li class="usual" data-testid="curve-usual-legend"><i></i>{t('curve.usual.line')}</li>{/if}
      </ul>
      {#if holeWords && cmpDrawn}<p class="gapnote" data-testid="curve-cmp-gap">{holeWords}</p>{/if}
    {/if}
    {#if cmpOff || usualOff}
      <ul class="legend">
        {#if cmp && cmpOff}<li data-testid="curve-compare-off">{t(`curve.cmp.${cmp}`)}&nbsp;: {t(`curve.cmp.off.${cmpOff}`)}</li>{/if}
        {#if usualOff}<li data-testid="curve-usual-off">{t('curve.usual.label')}&nbsp;: {t(`curve.usual.off.${usualOff}`)}</li>{/if}
      </ul>
    {/if}
    {#if lineRules.length || peerRules.length}
      <ul class="rules" data-testid="curve-rules">
        {#each [...lineRules, ...peerRules] as r (r.name)}
          <li class={r.severity} title={ruleTip(r)} data-rule={r.name}><i></i><span>{r.name} {condition(r)}{#if r.replay} · <span data-testid="curve-replay">{replayed(r)}</span>{/if}</span></li>
        {/each}
      </ul>
    {/if}
    {#each drawn as { r, d } (r.name)}
      <div class="rel" data-testid="curve-rel-{r.name}" data-state={d.now?.ignored ? 'ignored' : d.absent.length ? 'absent' : 'ok'} data-crossings={d.crossing.length}>
        <ul class="key">
          <li class="v"><i></i>{t('curve.rel.value')}</li>
          <li class="r"><i></i>{t(r.vs === '1h' ? 'curve.rel.ref.1h' : 'curve.rel.ref.1d')}</li>
          <li class="l {r.severity}"><i></i>{t('curve.rel.limit', { f: factor(r) })}</li>
          <li class="z {r.severity}"><i></i>{t('curve.rel.cross')}</li>
          {#if r.floor && d.ignored.length}<li class="f"><i></i>{t('curve.rel.floor', { v: format(r.floor) })}</li>{/if}
        </ul>
        <p class="note">
          <b class="mono">{r.name}</b> · <span data-testid="curve-rel-condition-{r.name}">{condition(r)}</span>
          {#if r.replay}· <span data-testid="curve-replay-{r.name}">{replayed(r)}</span>{/if}
          {#if d.absent.length}· <b class="warn" data-testid="curve-rel-absent-{r.name}">{absentWords(d.absent)}</b>{t('curve.rel.absentNote')}{/if}
          {#if d.now?.ignored && r.floor}· <b class="warn" data-testid="curve-rel-ignored-{r.name}">{t('curve.rel.ignored', { ref: format(d.now.reference) })}</b>{t('curve.rel.ignoredNote', { floor: format(r.floor) })}{/if}
        </p>
      </div>
    {/each}
  {:else}
    <p class="muted loading none">{t('common.loading')}</p>
  {/if}
{#if picked && pageMarks?.cluster}<CurveActs cluster={pageMarks.cluster} kind={pageMarks.kind} name={pageMarks.name} sub={kind === 'group_lag' ? key.split('|').slice(1).join('|') : ''} at={picked.t * 1000} take={() => takePhoto(picked)} onclose={() => (picked = null)} />{/if}
</figure>

<style>
  .curve {
    --gutter: 2.6rem;
    margin: 0;
    min-width: 0;
  }
  figcaption {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    font-size: 0.82rem;
    color: var(--muted);
  }
  figcaption b {
    color: var(--text);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  figcaption b.warn {
    color: var(--warn-ink);
  }
  figcaption b.bad {
    color: var(--bad-ink);
  }
  .when {
    font-size: 0.76rem;
  }
  .export {
    margin-left: auto;
    flex: none;
  }
  .plot {
    position: relative;
    margin-top: 0.2rem;
  }
  /* The drawing and what sits on it, in percent of the drawing. */
  .field {
    position: relative;
  }
  /* A curve with thresholds writes them to the right of its drawing. */
  .plot.gutter,
  .ends.gutter {
    padding-right: var(--gutter);
  }
  svg {
    display: block;
    width: 100%;
    height: 13rem;
    background: linear-gradient(180deg, var(--layer), transparent 85%);
    border: 1px solid var(--border);
    border-radius: 6px;
    touch-action: none;
  }
  /* Bars read at a glance: about 60 % of the height of a line (13 rem). */
  .bars svg {
    height: 7.8rem;
  }
  .bar {
    fill: var(--accent);
    opacity: 0.85;
  }
  .bar.on {
    opacity: 1;
    stroke: var(--text);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
  }
  .grid {
    stroke: var(--border);
    stroke-width: 1;
    stroke-dasharray: 3 4;
    vector-effect: non-scaling-stroke;
  }
  .limit {
    stroke-width: 1;
    stroke-dasharray: 6 4;
    vector-effect: non-scaling-stroke;
    opacity: 0.85;
  }
  .limit.warn {
    stroke: var(--warn);
  }
  .limit.bad {
    stroke: var(--bad);
  }
  /* The thresholds of the operators are solid, those of the server dashed; info is plain, not a warning. */
  .rule {
    stroke: var(--muted);
    stroke-width: 1.6;
    vector-effect: non-scaling-stroke;
  }
  .rule.warn {
    stroke: var(--warn);
  }
  .rule.severe {
    stroke: var(--bad);
  }
  /* A relative rule: the reference is dotted and faint, the limit dashed in the colour of the severity. */
  .refline {
    fill: none;
    stroke: var(--muted);
    stroke-opacity: 0.55;
    stroke-width: 1.6;
    stroke-dasharray: 2 4;
    vector-effect: non-scaling-stroke;
  }
  .lim {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.6;
    stroke-dasharray: 7 4;
    vector-effect: non-scaling-stroke;
  }
  .lim.warn {
    stroke: var(--warn);
  }
  .lim.severe {
    stroke: var(--bad);
  }
  .cross {
    fill: color-mix(in srgb, var(--muted) 24%, transparent);
  }
  .cross.warn {
    fill: color-mix(in srgb, var(--warn) 24%, transparent);
  }
  .cross.severe {
    fill: color-mix(in srgb, var(--bad) 24%, transparent);
  }
  /* The comparison: dashed, in the colour of the text, never by its colour alone (the legend draws the same dashes). */
  .cmpline {
    fill: none;
    stroke: var(--text);
    stroke-opacity: 0.72;
    stroke-width: 1.6;
    stroke-dasharray: 7 4;
    vector-effect: non-scaling-stroke;
  }
  /* The band and the mean of a latency stand side by side; their notes never set the width of their choice. */
  .cmpbar {
    display: flex;
    flex-wrap: wrap;
    align-items: start;
    gap: 0.3rem 0.5rem;
    margin: 0.2rem 0 0.3rem;
  }
  .cmpbar :global(.note) {
    contain: inline-size;
  }
  .cmpbar :global(.block) {
    min-width: 1.5rem;
    padding: 0 0.2rem;
    font-size: 0.78rem;
  }
  /* The usual band: hatched, never a colour alone (the legend draws the same hatching). */
  .band {
    stroke: none;
  }
  .mark {
    stroke: none;
  }
  .mark:not(.open) {
    fill: color-mix(in srgb, var(--accent) 14%, transparent);
  }
  .pill {
    position: absolute;
    top: 0.3rem;
    width: 0.7rem;
    height: 0.7rem;
    transform: translateX(-50%);
    border-radius: 50%;
    background: var(--accent);
    border: 2px solid var(--layer);
    box-sizing: border-box;
    cursor: help;
  }
  a.pill {
    cursor: pointer;
  }
  .hatch {
    stroke: var(--accent);
    stroke-opacity: 0.5;
    stroke-width: 1.4;
  }
  .reads {
    display: flex;
    flex-wrap: wrap;
    gap: 0 1rem;
    margin: 0.1rem 0 0.2rem;
    font-size: 0.8rem;
    font-variant-numeric: tabular-nums;
  }
  .reads b {
    color: var(--text);
    font-weight: 600;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.1rem 1rem;
    margin: 0.3rem 0 0;
    padding: 0;
    list-style: none;
    font-size: 0.74rem;
    color: var(--muted);
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }
  .legend i {
    flex: none;
    width: 1.5rem;
    height: 0;
    border-top: 2px solid var(--accent);
  }
  .legend .cmp i {
    border-top: 2px dashed var(--text);
    opacity: 0.72;
  }
  .legend .usual i {
    height: 0.6rem;
    border: 1px solid color-mix(in srgb, var(--accent) 55%, transparent);
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--accent) 55%, transparent) 0 1.5px, transparent 1.5px 4px);
  }
  .spread {
    fill: color-mix(in srgb, var(--accent) 22%, transparent);
    stroke: none;
  }
  .spreadmid {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  .meanline {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.5;
    stroke-dasharray: 4 3;
    opacity: 0.8;
    vector-effect: non-scaling-stroke;
  }
  .legend .spreadkey i {
    height: 0.6rem;
    background: color-mix(in srgb, var(--accent) 22%, transparent);
  }
  .legend .meankey i {
    border-top: 2px dashed var(--text);
    opacity: 0.8;
  }
  .gapnote {
    margin: 0.3rem 0 0;
    font-size: 0.76rem;
    color: var(--warn-ink);
  }
  .gapz {
    fill: color-mix(in srgb, var(--muted) 20%, transparent);
  }
  .floor {
    stroke: var(--accent);
    stroke-width: 1.4;
    stroke-dasharray: 7 4;
    vector-effect: non-scaling-stroke;
  }
  .rel {
    margin: 0.25rem 0 0;
    font-size: 0.74rem;
    color: var(--muted);
  }
  .key,
  .note {
    margin: 0;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 0.1rem 0.9rem;
    padding: 0;
    list-style: none;
  }
  .key li {
    display: flex;
    align-items: center;
    gap: 0.3rem;
  }
  .key i {
    flex: none;
    width: 0.9rem;
    height: 0;
    border-top: 2px solid var(--accent);
  }
  .key .r i {
    border-top: 2px dotted var(--muted);
  }
  .key .l i {
    border-top: 2px dashed var(--muted);
  }
  .key .l.warn i {
    border-color: var(--warn);
  }
  .key .l.severe i {
    border-color: var(--bad);
  }
  .key .f i {
    border-top: 2px dashed var(--accent);
  }
  .key .z i {
    height: 0.6rem;
    border: 0;
    background: color-mix(in srgb, var(--muted) 30%, transparent);
  }
  .key .z.warn i {
    background: color-mix(in srgb, var(--warn) 30%, transparent);
  }
  .key .z.severe i {
    background: color-mix(in srgb, var(--bad) 30%, transparent);
  }
  .note {
    margin-top: 0.15rem;
  }
  .note b.warn {
    color: var(--warn-ink);
  }
  .rules {
    display: flex;
    flex-wrap: wrap;
    gap: 0.1rem 0.9rem;
    margin: 0.2rem 0 0;
    padding: 0;
    list-style: none;
    font-size: 0.74rem;
    color: var(--muted);
  }
  .rules li {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    min-width: 0;
  }
  .rules i {
    flex: none;
    width: 0.9rem;
    height: 0;
    border-top: 2px solid var(--muted);
  }
  .rules li.warn {
    color: var(--warn-ink);
  }
  .rules li.warn i {
    border-color: var(--warn);
  }
  .rules li.severe {
    color: var(--bad-ink);
  }
  .rules li.severe i {
    border-color: var(--bad);
  }
  .s-accent {
    stop-color: var(--accent);
  }
  .s-warn {
    stop-color: var(--warn);
  }
  .s-bad {
    stop-color: var(--bad);
  }
  .area {
    stroke: none;
  }
  .line {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2.2;
    stroke-linejoin: round;
    stroke-linecap: round;
    vector-effect: non-scaling-stroke;
  }
  .max,
  .tick {
    position: absolute;
    left: 0.45rem;
    font-size: 0.72rem;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }
  .max {
    top: 0.15rem;
    line-height: 1.2;
  }
  .crossat {
    position: absolute;
    top: 0.15rem;
    margin: 0 0.3rem;
    font-size: 0.72rem;
    line-height: 1.2;
    white-space: nowrap;
    pointer-events: none;
    color: var(--muted);
  }
  .crossat.warn {
    color: var(--warn-ink);
  }
  .crossat.severe {
    color: var(--bad-ink);
  }
  .crossat.late {
    transform: translateX(-100%);
  }
  .tick {
    top: 50%;
    transform: translateY(-100%);
    line-height: 1.2;
  }
  .tick.foot {
    top: 100%;
    transform: translateY(calc(-100% - 0.25rem));
  }
  .limit-label {
    position: absolute;
    right: 0;
    width: var(--gutter);
    padding-left: 0.3rem;
    transform: translateY(-50%);
    font-size: 0.7rem;
    line-height: 1.2;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .limit-label::before {
    content: '';
    display: inline-block;
    width: 0.25rem;
    height: 1px;
    margin-right: 0.2rem;
    vertical-align: middle;
    background: currentColor;
  }
  .limit-label.warn {
    color: var(--warn-ink);
  }
  .limit-label.bad {
    color: var(--bad-ink);
  }
  .dot {
    position: absolute;
    width: 9px;
    height: 9px;
    margin: -4.5px 0 0 -4.5px;
    border-radius: 50%;
    background: var(--tone, var(--accent));
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--tone, var(--accent)) 22%, transparent);
    pointer-events: none;
  }
  .dot.on {
    background: var(--surface);
    border: 2px solid var(--tone, var(--accent));
  }
  .at {
    stroke: var(--muted);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
  }
  .ends {
    display: flex;
    justify-content: space-between;
    font-size: 0.74rem;
  }
  .none {
    margin: 0.3rem 0;
    font-size: 0.82rem;
  }
  .alert-here {
    margin-left: auto;
    font-size: 0.78rem;
    color: var(--accent);
    white-space: nowrap;
  }
</style>
