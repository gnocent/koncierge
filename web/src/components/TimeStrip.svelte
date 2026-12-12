<script lang="ts" module>
  import type { OffsetChange, TimelineCommit, TimelineItem } from '../lib/api';
  import { offsetAt } from '../lib/localDate';

  /** The height of a line and the gap between two, in pixels: a topic of many partitions draws the lines on screen only. */
  export const LINE = 26;
  export const PITCH = LINE + 3;
  /** The height of the area, in the 26 units of the viewBox of a line. */
  const AREA = 24;
  const BASE = LINE;

  /** The area of a series of steps: one subpath per run of steps read (-1: not read), all in one path. */
  export function areaOf(vals: ArrayLike<number>, top: number): string {
    let d = '';
    let start = -1;
    for (let i = 0; i <= vals.length; i++) {
      const v = i < vals.length ? vals[i] : -1;
      if (v >= 0) {
        if (start < 0) {
          start = i;
          d += `M${i},${BASE}`;
        }
        d += `L${i + 0.5},${(BASE - (AREA * Math.min(v, top)) / top).toFixed(1)}`;
      } else if (start >= 0) {
        d += `L${i},${BASE}Z`;
        start = -1;
      }
    }
    return d;
  }

  /** The common top of the lines: the biggest production of a step, at least 1. */
  export function topOf(items: TimelineItem[]): number {
    let top = 1;
    for (const it of items) for (const v of it.produced) if (v > top) top = v;
    return top;
  }

  /** What a whole topic produced in each step: the sum, and the least and the most loaded partition (-1 where none was read). */
  export function sumOf(items: TimelineItem[]): { sum: number[]; low: number[]; high: number[] } {
    const n = items[0]?.produced.length ?? 0;
    const sum = new Array<number>(n).fill(-1);
    const low = new Array<number>(n).fill(-1);
    const high = new Array<number>(n).fill(-1);
    for (const it of items) {
      for (let i = 0; i < n; i++) {
        const v = it.produced[i];
        if (v < 0) continue;
        if (sum[i] < 0) {
          sum[i] = v;
          low[i] = v;
          high[i] = v;
        } else {
          sum[i] += v;
          if (v < low[i]) low[i] = v;
          if (v > high[i]) high[i] = v;
        }
      }
    }
    return { sum, low, high };
  }

  /** The area between two series, to scale: the band the partitions stand in. */
  export function bandOf(low: number[], high: number[], top: number, times: number): string {
    let d = '';
    let start = -1;
    const y = (v: number) => (BASE - (AREA * Math.min(v * times, top)) / top).toFixed(1);
    for (let i = 0; i <= high.length; i++) {
      const ok = i < high.length && high[i] >= 0;
      if (ok) {
        if (start < 0) start = i;
      } else if (start >= 0) {
        let up = '';
        let down = '';
        for (let j = start; j < i; j++) {
          up += `${up ? 'L' : 'M'}${j + 0.5},${y(high[j])}`;
          down = `L${j + 0.5},${y(low[j])}${down}`;
        }
        d += up + down + 'Z';
        start = -1;
      }
    }
    return d;
  }

  /** Where the message at the commit of a group stands on the axis, in percent of it, and what is left of the range of its delay. */
  export function bracketOf(c: TimelineCommit, from: number, to: number): { left: number; width: number; open: boolean; before: boolean } {
    const x = (t: number) => ((t - from) / (to - from)) * 100;
    if (c.until < from) return { left: 0, width: 100, open: true, before: true };
    const left = c.since === null ? 0 : Math.max(0, x(c.since));
    return { left, width: Math.min(100, x(c.until)) - left, open: c.since === null || c.since < from, before: false };
  }

  /** The date a group stands at: the middle of the bracket of its position (its known bound when it is open). */
  export function standsAt(c: TimelineCommit, from: number): number {
    const lo = c.since === null ? c.until : Math.max(c.since, from);
    return (lo + c.until) / 2;
  }

  /** The dates of the ticks of the axis, one every `every` ms on the clock of the zone chosen. */
  export function ticksOf(from: number, to: number, every: number): number[] {
    const off = -offsetAt(from);
    const out: number[] = [];
    for (let t = Math.ceil((from - off) / every) * every + off; t <= to; t += every) out.push(t);
    return out;
  }

  /** A tick every 10 minutes on an hour, every hour on 6, every 4 on a day, every 12 on 3 days, every day on 7, every 2 on 15: 6 to 8 ticks. */
  export const tickEvery = (spanMs: number) =>
    spanMs <= 3_600_000
      ? 600_000
      : spanMs <= 6 * 3_600_000
        ? 3_600_000
        : spanMs <= 24 * 3_600_000
          ? 4 * 3_600_000
          : spanMs <= 72 * 3_600_000
            ? 12 * 3_600_000
            : spanMs <= 7 * 24 * 3_600_000
              ? 24 * 3_600_000
              : 48 * 3_600_000;
</script>

<script lang="ts">
  // The partitions of a topic on an axis of time: a small area each, whose height is what it produced in
  // each step, on an axis they share. The position of a group is bracketed by two dates (the message at
  // its commit was produced between them). A cursor common to all the lines gives the date; a click
  // reads the messages at that date, as a click on the strip of offsets reads at an offset.
  import type { TopicTimeline } from '../lib/api';
  import { dateTime, duration, num, shortDate, shortTime } from '../lib/format';
  import { spanWords } from '../lib/heat';
  import { t } from '../lib/i18n';
  import { prefs } from '../lib/prefs.svelte';
  import type { GroupState } from './LogStrip.svelte';

  let {
    tl,
    commits,
    colours,
    stateOf,
    lags,
    aggregate,
    canRead,
    maxLines,
    fixed,
    reset,
    emphasis = false,
    onpick,
  }: {
    tl: TopicTimeline;
    /** The position of each group drawn, by partition: null when it commits nothing there. */
    commits: Map<string, Map<number, TimelineCommit | null>>;
    colours: Map<string, string>;
    /** Whether a group is up to date, behind or stopped on a partition. */
    stateOf: (group: string, partition: number) => GroupState | undefined;
    /** The messages each group has left to read, for the words under the chart. */
    lags: Map<string, number>;
    /** One line for all the partitions in place of one each. */
    aggregate: boolean;
    canRead: boolean;
    /** The most lines drawn before the area scrolls (a screen that shares its first page with a form keeps the strip short). */
    maxLines?: number;
    /** The date being read, Unix ms. */
    fixed?: number;
    /** A reset to the date fixed: the date is the one of the reset, and each line says where the group goes (by partition). */
    reset?: Map<number, OffsetChange>;
    /** One group, set above the rest (the reading of a topic by a group): its position is a thick line, the unread beside it is lit, and a hook says the range of its delay. */
    emphasis?: boolean;
    /** A click: the date under the cursor, and the partition of the line when it is one. */
    onpick?: (ms: number, partition?: number) => void;
  } = $props();

  const groups = $derived([...commits.keys()]);
  const spanMs = $derived(tl.to - tl.from);
  // The span in the words of the screens: hours, whole days from four days (« 24 h », « 15 j »).
  const hours = $derived(spanWords(Math.round(spanMs / 1000)));
  const x = (ms: number) => ((ms - tl.from) / spanMs) * 100;
  const top = $derived(aggregate ? 1 : topOf(tl.items));
  const whole = $derived(aggregate ? sumOf(tl.items) : null);
  // The scale of the aggregate: the top of the band that the most loaded partition would make, times the partitions.
  const wholeTop = $derived(whole ? Math.max(1, ...whole.high) * tl.items.length : 1);
  const sumPath = $derived(whole ? areaOf(whole.sum, wholeTop) : '');
  const bandPath = $derived(whole ? bandOf(whole.low, whole.high, wholeTop, tl.items.length) : '');
  const steps = $derived(tl.items[0]?.produced.length ?? 0);
  // The first date the data hold, when they begin later than the range by a step or more.
  const missingTo = $derived(tl.data_from && tl.data_from - tl.from >= tl.step * 1000 ? tl.data_from : undefined);
  const empty = $derived(tl.data_from === undefined);

  // --- the lines on screen ----------------------------------------------------------------
  let scrollTop = $state(0);
  let viewHeight = $state(340);
  let rowsWidth = $state(0);
  let rowsClient = $state(0);
  const rows = $derived(aggregate ? [] : tl.items);
  const first = $derived(Math.max(0, Math.floor(scrollTop / PITCH) - 4));
  const last = $derived(maxLines && rows.length <= 60 ? rows.length : Math.min(rows.length, Math.ceil((scrollTop + viewHeight) / PITCH) + 4));
  const shown = $derived(rows.slice(first, last));
  const height = $derived(Math.min(maxLines ? maxLines * PITCH : 340, Math.max(1, aggregate ? 1 : rows.length) * PITCH));
  // The room the scrollbar takes at the right of the lines: the axis leaves it free too.
  const bar = $derived(Math.max(0, rowsWidth - rowsClient));

  // --- the axis ---------------------------------------------------------------------------
  const ticks = $derived(ticksOf(tl.from, tl.to, tickEvery(spanMs)));
  const tickText = (ms: number) => (spanMs > 24 * 3_600_000 ? `${shortDate(ms)} ${shortTime(ms)}` : shortTime(ms));
  const stepText = $derived(
    tl.step < 60 ? `${tl.step} s` : `${(tl.step / 60).toLocaleString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { maximumFractionDigits: 1 })} min`,
  );

  // --- the cursor -------------------------------------------------------------------------
  let plot: HTMLElement | undefined = $state();
  let cursor = $state<number | null>(null);

  /** The date under the pointer, to the second, when it is within the data. */
  function dateAt(e: PointerEvent | MouseEvent): number | null {
    if (!plot) return null;
    const box = plot.getBoundingClientRect();
    const f = (e.clientX - box.left) / box.width;
    if (!(f >= 0 && f <= 1)) return null;
    const ms = Math.round((tl.from + f * spanMs) / 1000) * 1000;
    return missingTo !== undefined && ms < missingTo ? null : ms;
  }

  const move = (e: PointerEvent) => (cursor = dateAt(e));
  // The date that was said under the cursor, not one computed again: the axis moves with each reading.
  const pick = (e: MouseEvent, partition?: number) => {
    const ms = cursor ?? dateAt(e);
    if (canRead && ms !== null) onpick?.(ms, partition);
  };

  // --- what each line says on the right ----------------------------------------------------
  function rtText(c: TimelineCommit | null | undefined): string {
    if (c === undefined) return '';
    if (c === null) return t('time.noPosition');
    if (c.until < tl.from) return `≥ ${hours}`;
    return c.since === null ? t('time.lagFrom', { lo: duration(tl.to - c.until) }) : t('time.lag', { lo: duration(tl.to - c.until), hi: duration(tl.to - c.since) });
  }
  const unread = (it: TimelineItem) => it.produced.every((v) => v < 0);
  const offset = (v: number) => (v < 0 ? '–' : num(v));
  const edge = (ms: number) => Math.min(100, Math.max(0, x(ms)));

  // Where the one group stands over its partitions: the dates the messages at its commits were produced, from the earliest to the latest,
  // whichever the partition. Said only when it is behind on some partition: a group up to date everywhere stands at the end.
  const hook = $derived.by(() => {
    if (!emphasis || groups.length !== 1) return undefined;
    const g = groups[0];
    if (tl.items.every((it) => stateOf(g, it.partition) === 'ok')) return undefined;
    const cs = [...(commits.get(g)?.values() ?? [])].filter((c): c is TimelineCommit => !!c && c.until >= tl.from);
    if (!cs.length) return undefined;
    return { group: g, from: Math.min(...cs.map((c) => c.since ?? c.until)), to: Math.max(...cs.map((c) => c.until)) };
  });

  // A group that stopped before the range, on the partitions it is on.
  const before = $derived(
    groups.length === 1 && [...(commits.get(groups[0])?.values() ?? [])].some((c) => c && c.until < tl.from) ? groups[0] : undefined,
  );
</script>

<div class="time" class:solo={emphasis} data-testid="time-strip" data-step={tl.step} data-steps={steps} data-from={tl.from} data-to={tl.to} data-mode={aggregate ? 'aggregate' : 'lines'}>
  {#if empty}
    <p class="muted" data-testid="time-nodata">{t('time.noData')}</p>
  {:else}
    {#if hook}
      <p class="hook small" data-testid="time-hook" data-from={hook.from} data-to={hook.to}>
        {t('time.hook', { group: hook.group, from: shortTime(hook.from), to: shortTime(hook.to) })}
      </p>
    {/if}
    <div class="chart" onpointermove={move} onpointerleave={() => (cursor = null)} role="presentation">
      <div
        class="rows"
        style:height={`${height}px`}
        style:--bar={`${bar}px`}
        bind:clientHeight={viewHeight}
        bind:offsetWidth={rowsWidth}
        bind:clientWidth={rowsClient}
        onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
        data-testid="time-rows"
      >
        {#if aggregate}
          <div class="r">
            <span class="p">∑</span>
            <button type="button" class="lane" class:readable={canRead} disabled={!canRead} onclick={(e) => pick(e)} aria-label={t('time.lane', { p: '∑' })} data-testid="time-aggregate">
              <svg viewBox={`0 0 ${steps} ${LINE}`} preserveAspectRatio="none" aria-hidden="true">
                <path class="env" d={bandPath} />
                <path class="area" d={sumPath} data-testid="time-area" />
              </svg>
            </button>
            <span class="rt"><b>{num(tl.items.length)}</b> {t('time.parts').toLowerCase()}</span>
          </div>
        {:else}
          <div class="pile" style:height={`${rows.length * PITCH}px`}>
            {#each shown as it, k (it.partition)}
              {@const gone = unread(it)}
              {@const lone = groups.length === 1 ? commits.get(groups[0])?.get(it.partition) : undefined}
              {@const mv = reset?.get(it.partition)}
              <div class="r" style:top={`${(first + k) * PITCH}px`}>
                <span class="p">{it.partition}</span>
                <button type="button" class="lane" class:readable={canRead && !gone} class:hatch={gone} disabled={!canRead} onclick={(e) => pick(e, it.partition)} aria-label={t('time.lane', { p: it.partition })} data-testid={`time-line-${it.partition}`}>
                  {#if gone}
                    <span class="say" data-testid={`time-unread-${it.partition}`}>{t('time.unread')}</span>
                  {:else}
                    <svg viewBox={`0 0 ${steps} ${LINE}`} preserveAspectRatio="none" aria-hidden="true">
                      <path class="area" d={areaOf(it.produced, top)} data-testid={`time-area-${it.partition}`} />
                    </svg>
                    {#each groups as g, i (g)}
                      {@const c = commits.get(g)?.get(it.partition)}
                      {#if c}
                        {@const b = bracketOf(c, tl.from, tl.to)}
                        {@const s = stateOf(g, it.partition)}
                        {@const place = `top:${(i / groups.length) * 100}%;bottom:${((groups.length - i - 1) / groups.length) * 100}%;--g:${colours.get(g) ?? 'var(--accent)'}`}
                        {#if b.before}
                          <i class="unread stopped" style={`left:0;${place}`} data-testid={`time-before-${it.partition}`}></i>
                          {#if groups.length === 1}<span class="say right">{t('time.beforeRange')}</span>{/if}
                        {:else}
                          {#if s && s !== 'ok'}<i class="unread" class:stopped={s === 'stopped'} style={`left:${x(c.until)}%;${place}`}></i>{/if}
                          <i
                            class="band"
                            class:open={b.open}
                            style={`left:${b.left}%;width:${b.width}%;${place}`}
                            data-testid={`time-band-${it.partition}-${g}`}
                            data-since={c.since ?? ''}
                            data-until={c.until}
                          ></i>
                        {/if}
                      {/if}
                    {/each}
                    {#if mv && fixed !== undefined && lone && lone.until >= tl.from}
                      {@const a = edge(standsAt(lone, tl.from))}
                      {@const b = edge(fixed)}
                      <i class={['shift', mv.new > mv.old ? 'ahead' : 'behind']} style:left={`${Math.min(a, b)}%`} style:width={`${Math.abs(b - a)}%`}></i>
                      <i class="ghost" style:left={`${a}%`}></i>
                      <i class="mv" style:left={`${b}%`}></i>
                    {/if}
                  {/if}
                </button>
                <span class="rt" data-testid={`time-lag-${it.partition}`}>
                  {#if reset}
                    {#if mv}<b data-testid={`move-old-${it.partition}`} data-offset={mv.old}>{offset(mv.old)}</b> → <b data-testid={`move-new-${it.partition}`} data-offset={mv.new}>{offset(mv.new)}</b>{/if}
                  {:else}{rtText(lone)}{/if}
                </span>
              </div>
            {/each}
          </div>
        {/if}
      </div>
      <div class="axis" style:--bar={`${bar}px`}>
        <span></span>
        <div class="ax" class:readable={canRead} onclick={(e) => pick(e)} role="presentation">
          {#each ticks as tk (tk)}<span style:left={`${x(tk)}%`}>{tickText(tk)}</span>{/each}
        </div>
        <span class="rt small" data-testid="time-step">{t('time.step', { step: stepText })}</span>
      </div>
      <div class="ov" style:--bar={`${bar}px`} bind:this={plot} aria-hidden="true">
        {#each ticks as tk (tk)}<i class="g" style:left={`${x(tk)}%`}></i>{/each}
        {#if missingTo !== undefined}
          <div class="nodata" style:width={`${x(missingTo)}%`} data-testid="time-missing">
            <b class:in={x(missingTo) >= 45}>{t('time.noDataBefore', { date: dateTime(missingTo) })}</b>
          </div>
        {/if}
        {#if fixed !== undefined && fixed >= tl.from && fixed <= tl.to}
          <i class="fix" style:left={`${x(fixed)}%`} data-testid="time-fixed" data-at={fixed}></i>
          <b class="lab f" style:left={`${x(fixed)}%`}>{t(reset ? 'time.resetAt' : 'time.readAt', { date: dateTime(fixed, true) })}</b>
        {/if}
        {#if cursor !== null}
          <i class="cur" style:left={`${x(cursor)}%`} data-testid="time-cursor"></i>
          <b class="lab" style:left={`${x(cursor)}%`} data-testid="time-cursor-date" data-at={cursor}>{dateTime(cursor, true)}</b>
        {/if}
      </div>
    </div>
    {#if aggregate}<p class="muted small" data-testid="time-say">{t('time.aggSay', { n: num(tl.items.length) })}</p>{/if}
    <div class="leg">
      <span><i class="key produced"></i>{t('time.legend.produced')}</span>
      {#if groups.length}
        <span><i class="key brace"></i>{t('time.legend.band')}</span>
        <span><i class="key behind"></i>{t('time.legend.unread')}</span>
        <span><i class="key halt"></i>{t('time.legend.stopped')}</span>
      {/if}
      {#if !reset}<span class="muted">{t('time.clocks')}</span>{/if}
    </div>
    {#if !tl.live}
      <p class="banner info small" data-testid="time-past">{t('time.past', { date: dateTime(tl.at, true) })}</p>
    {/if}
    {#if before}
      <p class="banner warn small" data-testid="time-before">{t('time.stoppedBefore', { group: before, range: hours, lag: num(lags.get(before) ?? 0) })}</p>
    {/if}
  {/if}
</div>

<style>
  .time {
    --side: 2rem;
    --right: 10.5rem;
    --gap: var(--s2);
  }
  .chart {
    position: relative;
  }
  .rows {
    overflow-y: auto;
    scrollbar-gutter: stable;
    scrollbar-width: thin;
  }
  .pile {
    position: relative;
  }
  .r,
  .axis {
    display: grid;
    grid-template-columns: var(--side) minmax(0, 1fr) var(--right);
    gap: 0 var(--s2);
    align-items: center;
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .pile .r {
    position: absolute;
    left: 0;
    right: 0;
  }
  .axis {
    width: calc(100% - var(--bar));
    margin-top: var(--s1);
  }
  .p {
    text-align: right;
    font-weight: 600;
  }
  .rt {
    color: var(--muted);
    white-space: nowrap;
    text-align: right;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .rt b {
    color: var(--text);
    font-weight: 500;
  }
  /* A line: a plain well; the production is a neutral area, the groups bring the colour. */
  .lane {
    position: relative;
    display: block;
    width: 100%;
    height: 26px;
    padding: 0;
    border: none;
    border-radius: var(--r1);
    box-shadow: none;
    background: var(--well);
    outline: 1px solid var(--tile-border);
    outline-offset: -1px;
    overflow: hidden;
    cursor: default;
    transition: none;
  }
  .lane:disabled {
    opacity: 1;
  }
  .lane.readable {
    cursor: crosshair;
  }
  .lane:active {
    transform: none;
  }
  .lane svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
  }
  .area {
    fill: color-mix(in srgb, var(--muted) 36%, transparent);
    stroke: var(--muted);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
  }
  .env {
    fill: color-mix(in srgb, var(--muted) 14%, transparent);
    stroke: none;
  }
  .lane i {
    position: absolute;
  }
  .band {
    border-left: 2px solid var(--g);
    border-right: 2px solid var(--g);
    background: color-mix(in srgb, var(--g) 32%, transparent);
    min-width: 5px;
    pointer-events: none;
  }
  /* The reading of a topic by one group: its position is the line, thick, and the unread beside it is lit. */
  .solo .band {
    border-left-width: 4px;
    border-right-width: 4px;
    background: color-mix(in srgb, var(--g) 18%, transparent);
  }
  .solo .unread:not(.stopped) {
    background: color-mix(in srgb, var(--warn) 38%, transparent);
  }
  .hook {
    margin: 0 0 var(--s1) auto;
    width: calc(100% - var(--side));
    padding: 0 var(--s2);
    border-left: 2px solid var(--accent);
    color: var(--muted);
  }
  .band.open {
    border-left: none;
    background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--g) 32%, transparent));
  }
  .unread {
    right: 0;
    background: color-mix(in srgb, var(--warn) 24%, transparent);
    pointer-events: none;
  }
  .unread.stopped {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--bad) 30%, transparent) 0 4px, transparent 4px 8px);
  }
  /* A reset: where the group stands (dashed), where it goes (solid), and what lies between, as in the strip of offsets. */
  .shift.ahead {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 34%, transparent) 0 4px, transparent 4px 8px);
    top: 0;
    bottom: 0;
    pointer-events: none;
  }
  .shift.behind {
    background: color-mix(in srgb, var(--accent) 26%, transparent);
    top: 0;
    bottom: 0;
    pointer-events: none;
  }
  .ghost,
  .mv {
    top: 0;
    bottom: 0;
    width: 7px;
    margin-left: calc(-1 * var(--s1));
    border-radius: 0;
    pointer-events: none;
  }
  .ghost {
    border: 1.5px dashed var(--text);
  }
  .mv {
    background: var(--accent);
  }
  .hatch {
    background-image: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 30%, transparent) 0 4px, transparent 4px 8px);
  }
  .say {
    position: absolute;
    left: 0.4rem;
    top: 0;
    line-height: 26px;
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
    background: color-mix(in srgb, var(--well) 85%, transparent);
    padding: 0 var(--s1);
    border-radius: var(--r1);
  }
  .say.right {
    left: auto;
    right: 0.4rem;
  }
  .ax {
    position: relative;
    height: 1.1rem;
  }
  .ax.readable {
    cursor: crosshair;
  }
  .ax span {
    position: absolute;
    transform: translateX(-50%);
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  /* Over the lines, exactly on their column: the grid lines, what is missing, the cursor. */
  .ov {
    position: absolute;
    top: 0;
    bottom: 0;
    left: calc(var(--side) + var(--gap));
    right: calc(var(--right) + var(--gap) + var(--bar));
    pointer-events: none;
  }
  .ov .g {
    position: absolute;
    top: 0;
    bottom: 1.25rem;
    border-left: 1px dotted var(--border-strong);
  }
  .nodata {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 1.25rem;
    background-image: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 30%, transparent) 0 4px, transparent 4px 8px);
    border-right: 2px solid var(--muted);
  }
  .nodata b {
    position: absolute;
    left: 100%;
    top: 0.3rem;
    margin-left: var(--s1);
    font-size: var(--t1);
    font-weight: 500;
    background: var(--panel);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    white-space: nowrap;
  }
  /* A hatched zone that takes most of the axis holds its label; a narrow one has it beside it, in the room that is left. */
  .nodata b.in {
    left: 0.4rem;
    margin: 0;
    max-width: calc(100% - 0.8rem);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .cur,
  .fix {
    position: absolute;
    top: 0;
    bottom: 1.25rem;
    border-left: 1.5px solid var(--text);
  }
  .fix {
    border-left: 2.5px solid var(--accent);
  }
  .lab {
    position: absolute;
    bottom: 0;
    transform: translateX(-50%);
    padding: 0 var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 400;
    white-space: nowrap;
    background: var(--text);
    color: var(--bg);
  }
  .lab.f {
    background: var(--accent);
    color: #fff;
    bottom: 1.5rem;
  }
  .leg {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    font-size: var(--t1);
    color: var(--muted);
    margin-top: var(--s1);
  }
  .key {
    display: inline-block;
    width: 1.1rem;
    height: 0.6rem;
    margin-right: var(--s1);
    vertical-align: -0.05rem;
    border-radius: var(--r1);
  }
  .key.produced {
    background: color-mix(in srgb, var(--muted) 40%, transparent);
    border: 1px solid var(--muted);
  }
  .key.brace {
    border-left: 2px solid var(--series-1);
    border-right: 2px solid var(--series-1);
    background: color-mix(in srgb, var(--series-1) 30%, transparent);
  }
  .key.behind {
    background: color-mix(in srgb, var(--warn) 24%, transparent);
  }
  .key.halt {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--bad) 30%, transparent) 0 4px, transparent 4px 8px);
  }
  .small {
    font-size: var(--t1);
  }
  p.small {
    margin: var(--s1) 0;
  }
</style>
