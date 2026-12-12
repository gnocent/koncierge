<script lang="ts">
  // One partition of the corridor of retention, drawn by hand like the curves of the app: the time on X (the 24 hours
  // before the view, from the first reading when the history is shorter, then the hours of the projection greyed), the
  // offsets on Y. The corridor between the oldest offset still in the log and the newest is a coloured band; its lower limit (what the retention purges) climbs by steps; the
  // black line is the position of the group. The trends of the day go on in dashes, and where they meet is the catch,
  // marked by a dot. Vertical zones: yellow from 6 h to 1 h before it, orange in the last hour, red after (in the
  // past too, for a partition already caught). Without a projection (a short history, a view at a date) there is no future.
  import type { RetentionPartition } from '../lib/api';
  import { shortTime } from '../lib/format';
  import { t } from '../lib/i18n';
  import { HOUR, axisLabel, lastKnown, projected, runs, slopeOf } from '../lib/retention';

  let {
    item,
    from,
    to,
    horizon,
    step,
  }: {
    item: RetentionPartition;
    /** The window of the series, Unix ms. */
    from: number;
    to: number;
    /** How far a catch is projected, seconds. */
    horizon: number;
    /** The step of the series, seconds. */
    step: number;
  } = $props();

  // The frame, in the units of the viewBox.
  const W = 300;
  const H = 160;
  const LEFT = 44;
  const RIGHT = 290;
  const TOP = 14;
  const BOTTOM = 134;

  const stepMs = $derived(step * 1000);
  const future = $derived(projected(item));
  const hours = $derived(future ? horizon / 3600 : 0);
  const stop = $derived(to + (future ? horizon * 1000 : 0));
  const endOf = (i: number) => from + (i + 1) * stepMs;
  // The axis starts at the first reading, by whole hours (1 h at least, the window at most): a history of 20 minutes
  // (a group just seen, Koncierge just started) is not squeezed against the right edge of 24 hours.
  const span = $derived.by(() => {
    const firsts = [item.start, item.end, item.commit].map((s) => s.findIndex((v) => v >= 0)).filter((i) => i >= 0);
    const window = Math.max(1, Math.round((to - from) / HOUR));
    if (!firsts.length) return window;
    return Math.min(window, Math.max(1, Math.ceil((to - endOf(Math.min(...firsts))) / HOUR)));
  });
  const left = $derived(Math.max(from, to - span * HOUR));
  const x = (ms: number) => LEFT + ((ms - left) / (stop - left)) * (RIGHT - LEFT);

  const iStart = $derived(lastKnown(item.start));
  const iEnd = $derived(lastKnown(item.end));
  const iCommit = $derived(lastKnown(item.commit));
  const start0 = $derived(iStart < 0 ? undefined : item.start[iStart]);
  const end0 = $derived(iEnd < 0 ? undefined : item.end[iEnd]);
  const commit0 = $derived(iCommit < 0 ? undefined : item.commit[iCommit]);

  // The lines that are projected: where each stands at the end of the horizon (the end is fitted here, the server gives the other two).
  const endRate = $derived(future ? slopeOf(item.end, stepMs) : undefined);
  // By age the start says nothing (it climbs by segments): its line is not projected.
  const aheadStart = $derived(future && start0 !== undefined && item.purge_rate !== undefined ? start0 + item.purge_rate * hours : undefined);
  const aheadEnd = $derived(future && end0 !== undefined && endRate !== undefined ? end0 + endRate * hours : undefined);
  const aheadRead = $derived(future && commit0 !== undefined && item.zone !== 'overrun' ? commit0 + (item.read_rate ?? 0) * hours : undefined);

  const scale = $derived.by(() => {
    const all = [...item.start, ...item.end, ...item.commit, aheadStart ?? -1, aheadEnd ?? -1, aheadRead ?? -1].filter((v) => v >= 0);
    const lo = all.length ? Math.min(...all) : 0;
    const hi = all.length ? Math.max(...all) : 1;
    return { lo, hi: hi > lo ? hi : lo + 1 };
  });
  const y = (v: number) => BOTTOM - (Math.min(Math.max(v, scale.lo), scale.hi) - scale.lo) / (scale.hi - scale.lo) * (BOTTOM - TOP);
  const p = (ms: number, v: number) => `${x(ms).toFixed(1)},${y(v).toFixed(1)}`;

  // The corridor, one polygon for each stretch where both its ends are read.
  const bands = $derived(
    runs(item.start, item.end).map(([a, b]) => {
      const up = [];
      const down = [];
      for (let i = a; i <= b; i++) {
        up.push(p(endOf(i), item.end[i]));
        down.push(p(endOf(i), item.start[i]));
      }
      return [...up, ...down.reverse()].join(' ');
    }),
  );
  // The lower limit climbs by steps: a reading holds until the next one.
  const lows = $derived(
    runs(item.start).map(([a, b]) => {
      let d = `M${p(endOf(a), item.start[a])}`;
      for (let i = a + 1; i <= b; i++) d += `H${x(endOf(i)).toFixed(1)}V${y(item.start[i]).toFixed(1)}`;
      return d;
    }),
  );
  const reads = $derived(runs(item.commit).map(([a, b]) => item.commit.slice(a, b + 1).map((v, k) => p(endOf(a + k), v)).join(' ')));

  // The zones hang on the date of the catch: its projection for danger and risk, its estimate for an overrun.
  const at = $derived(item.zone ? item.overrun_at : undefined);
  const zones = $derived.by(() => {
    if (at === undefined) return [];
    const bar = (kind: string, a: number, b: number) => {
      const [l, r] = [Math.max(a, left), Math.min(b, stop)];
      return r > l ? [{ kind, x: x(l), w: x(r) - x(l) }] : [];
    };
    // A catch older than what is known (overrun_open) has no yellow and orange hours that anyone saw: red from the first reading.
    return item.overrun_open ? bar('zr', at, stop) : [...bar('zy', at - 6 * HOUR, at - HOUR), ...bar('zo', at - HOUR, at), ...bar('zr', at, stop)];
  });
  // By age, from the earliest date to the latest one, a segment later: a bar at the foot of the chart, as far as it goes.
  const late = $derived.by(() => {
    if (!future || item.eta_late === undefined) return undefined;
    const [a, b] = [Math.max(item.eta !== undefined ? item.eta : to, to), Math.min(item.eta_late, stop)];
    return b > a ? { x: x(a), w: x(b) - x(a) } : undefined;
  });
  // A catch the group has recovered from: the date of the last reading where it was caught.
  const seen = $derived(item.overrun_seen_at !== undefined && item.overrun_seen_at >= left ? x(item.overrun_seen_at) : undefined);
  const hit = $derived(item.zone && item.zone !== 'overrun' && at !== undefined && commit0 !== undefined ? { cx: x(at), cy: y(commit0 + (item.read_rate ?? 0) * ((at - to) / HOUR)) } : undefined);

  const range = $derived(scale.hi - scale.lo);
  const hoursAgo = (n: number) => t('retention.tick.past', { n });
</script>

<svg viewBox="0 0 {W} {H}" class="rc" role="img" aria-label={t('retention.chart', { p: item.partition, topic: item.topic })} data-testid="retention-chart">
  {#if future}<rect x={x(to)} y={TOP} width={RIGHT - x(to)} height={BOTTOM - TOP} class="fut" />{/if}
  {#each zones as z (z.kind)}<rect x={z.x} y={TOP} width={z.w} height={BOTTOM - TOP} class={z.kind} data-testid="retention-zone" data-zone={z.kind} />{/each}
  {#if late}<rect x={late.x} y={BOTTOM - 5} width={late.w} height="5" class="late" data-testid="retention-late"><title>{t('retention.late')}</title></rect>{/if}
  {#each bands as points, i (i)}<polygon {points} class="band" />{/each}
  {#each lows as d, i (i)}<path {d} class="low" />{/each}
  {#if future && start0 !== undefined && aheadStart !== undefined}
    <line x1={x(to)} y1={y(start0)} x2={RIGHT} y2={y(aheadStart)} class="lowp" />
  {/if}
  {#if future && end0 !== undefined && aheadEnd !== undefined}
    <line x1={x(to)} y1={y(end0)} x2={RIGHT} y2={y(aheadEnd)} class="highp" />
  {/if}
  {#if future && commit0 !== undefined && aheadRead !== undefined}
    <line x1={x(to)} y1={y(commit0)} x2={RIGHT} y2={y(aheadRead)} class="readp" />
  {/if}
  {#each reads as points, i (i)}<polyline {points} class="read" />{/each}
  {#if seen !== undefined}<line x1={seen} y1={TOP} x2={seen} y2={BOTTOM} class="seen" data-testid="retention-seen" />{/if}
  {#if hit}<circle cx={hit.cx} cy={hit.cy} r="4.5" class="hit" data-testid="retention-hit" />{/if}
  <line x1={LEFT} y1={BOTTOM} x2={RIGHT} y2={BOTTOM} class="ax" />
  <text x={LEFT} y={H - 12} class="tk" text-anchor="start">{hoursAgo(span)}</text>
  {#if span >= 2}<text x={x(to - Math.floor(span / 2) * HOUR)} y={H - 12} class="tk" text-anchor="middle">{hoursAgo(Math.floor(span / 2))}</text>{/if}
  <text x={x(to)} y={H - 12} class="tk" text-anchor={future ? 'middle' : 'end'}>{shortTime(to)}</text>
  {#if future}<text x={RIGHT} y={H - 12} class="tk" text-anchor="end">{t('retention.tick.ahead', { n: hours })}</text>{/if}
  <text x={LEFT - 4} y={TOP + 4} class="tk" text-anchor="end">{axisLabel(scale.hi, range)}</text>
  <text x={LEFT - 4} y={BOTTOM} class="tk" text-anchor="end">{axisLabel(scale.lo, range)}</text>
</svg>

<style>
  .rc {
    display: block;
    width: 100%;
    height: auto;
  }
  .band {
    fill: color-mix(in srgb, var(--series-4) 22%, transparent);
    stroke: var(--series-4);
    stroke-width: 1;
  }
  .low {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .lowp {
    stroke: var(--bad);
    stroke-width: 1.2;
    stroke-dasharray: 4 3;
  }
  .highp {
    stroke: var(--series-4);
    stroke-width: 1;
    stroke-dasharray: 4 3;
  }
  .read {
    fill: none;
    stroke: var(--text);
    stroke-width: 2.2;
  }
  .readp {
    stroke: var(--text);
    stroke-width: 1.4;
    stroke-dasharray: 4 3;
  }
  .hit {
    fill: var(--bad);
    stroke: var(--panel);
    stroke-width: 1.5;
  }
  .fut {
    fill: var(--layer);
  }
  .late {
    fill: color-mix(in srgb, var(--bad) 45%, transparent);
  }
  .seen {
    stroke: var(--bad);
    stroke-width: 1.2;
  }
  .zy {
    fill: color-mix(in srgb, #e8c51a 26%, transparent);
  }
  .zo {
    fill: color-mix(in srgb, var(--warn) 34%, transparent);
  }
  .zr {
    fill: color-mix(in srgb, var(--bad) 22%, transparent);
  }
  .ax {
    stroke: var(--border-strong);
  }
  .tk {
    fill: var(--muted);
    font-family: var(--font);
    font-size: var(--t1);
  }
</style>
