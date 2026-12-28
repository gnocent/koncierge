<script lang="ts">
  // What is not read, in messages, at the colour of its age, and its two possible ends: at the rate of the moment and, when the server
  // gives it, at the strong rate of the group. Its scale never goes under 1 000 messages: a handful of them looks like a handful.
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import type { CatchHypothesis } from '../../../lib/api/groups';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes, duration, locale, shortCount } from '../../../lib/format';
  import { area } from '../../../lib/groupDraw';
  import { keepsUp, paceOf } from '../../../lib/groupFacts';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { reading } from '../../../lib/readout';
  import type { DayFrame } from './frame';
  import Holes from './Holes.svelte';
  import { backlogLine, band, lagLine, when } from './read';
  import { colTime, count, DASH, hour, per } from './say';

  let {
    f,
    hyp = null,
    stable = false,
    loss = null,
    size = null,
    lostServed = null,
  }: {
    f: DayFrame;
    hyp?: CatchHypothesis | null;
    /** The server says that the group keeps pace: a lag that hovers has no slope. */
    stable?: boolean;
    /** The time left before the retention deletes what is not read, ms; `open`: at most that. */
    loss?: { ms: number; open: boolean } | null;
    size?: number | null;
    /** What is lost, column by column, when the rows have no column of their own. */
    lostServed?: (number | null)[] | null;
  } = $props();

  const total = $derived(f.model.total);
  const cells = $derived(total.lagCells);
  const lag = $derived(total.lag);
  const late = $derived(total.late > 0);
  const gone = $derived(total.lost ?? 0);
  const top = $derived(f.y.tank.y);
  const h = $derived(f.y.tank.h);
  const base = $derived(top + h);
  // Short: the figures of the two ends keep their first line only.
  const short = $derived(h < 66);

  const known = $derived(cells.filter((v): v is number => v !== null));
  const peak = $derived(known.length ? Math.max(...known) : null);
  // As the tab Lag says it: on the late partitions, else on all.
  const pace = $derived.by(() => {
    const of = paceOf(f.story.late) ?? (total.produced === null || total.read === null ? null : { read: total.read, produced: total.produced });
    return of === null ? null : stable && keepsUp(of.read, of.produced) ? 0 : of.produced - of.read;
  });
  const end = $derived(late && f.ahead && lag !== null && pace !== null ? Math.max(0, lag + pace * f.ahead) : null);
  const max = $derived(Math.max(1000, lag ?? 0, end ?? 0, peak ?? 0));
  const head = $derived(late ? end === null || lag === null || end < 1.3 * lag : (peak ?? 0) > 0.6 * max);
  const k = $derived((h - 4 - (head ? 20 : 0)) / max);
  const yn = $derived(base - (lag ?? 0) * k);
  const mark = $derived(
    [1, 2, 3, 5]
      .flatMap((v) => [2, 3, 4, 5, 6, 7, 8, 9].map((e) => v * 10 ** e))
      .sort((a, b) => a - b)
      .filter((v) => v <= max)
      .at(-1)!,
  );
  const markY = $derived(base - mark * k + 4);
  const markShown = $derived(!loss || !loss.ms || (Math.abs(markY - (base - 2)) > 14 && (h < 46 || Math.abs(markY - (base - 18)) > 14)));

  // What the retention has already deleted, column by column.
  const lost = $derived(
    lostServed ?? cells.map((_, i) => {
      const v = f.model.rows.map((r) => r.lostCells[i]).filter((x): x is number => x !== null && x !== undefined);
      return v.length ? v.reduce((a, x) => a + x, 0) : null;
    }),
  );

  /** 9 800, 125 k, 1,7 M. */
  const brief = (n: number) => (n < 1e4 ? count(n) : n < 1e6 ? `${Math.round(n / 1e3)} k` : shortCount(n));
  /** A number of messages whose change over a few hours has to show: 1,82 M. */
  const fine = (n: number) => (n >= 1e6 && n < 1e8 ? `${(n / 1e6).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })} M` : brief(n));

  const eta = $derived(hyp?.eta_ms === undefined ? null : hyp.eta_ms / 1000);
  const caught = $derived(eta !== null && eta <= 86_400 ? eta : null);
  const green = $derived.by(() => {
    if (!late || !f.ahead || !hyp || caught === null || lag === null) return null;
    const x = Math.min(f.x.x1, f.axis.x(f.model.now + caught));
    return { x, y: caught > f.ahead ? base - lag * (1 - f.ahead / caught) * k : base, done: caught <= f.ahead };
  });

  // The rise or the beginning of the lag, when its line stands close before now: the crest keeps clear of it.
  const near = $derived.by(() => {
    const spell = f.story.spell;
    const at = f.rises ?? (spell && spell.until === undefined ? spell.since : undefined);
    return at === undefined || at === null ? null : f.axis.x(at);
  });
  const unread = $derived(lag === null ? `${DASH} ${t('gactivity.tank.unreadWord.other')}` : t(lag > 1 ? 'gactivity.tank.unread.other' : 'gactivity.tank.unread.one', { n: fine(lag) }));
  // The label stands before now; when the room since the line of the beginning does not hold it, on two lines, and else left of that line.
  const crest = $derived.by(() => {
    const y = Math.max(top + 13, yn - 7);
    const wide = (s: string) => textWidth(s, '600 15px sans-serif');
    const room = near === null ? Infinity : f.x.xn - near - 16;
    if (near === null || wide(unread) <= room) return { x: f.x.xn - 12, lines: [unread], y };
    const two = [lag === null ? DASH : fine(lag), t((lag ?? 2) > 1 ? 'gactivity.tank.unreadWord.other' : 'gactivity.tank.unreadWord.one')];
    if (Math.max(...two.map(wide)) <= room) return { x: f.x.xn - 10, lines: two, y: Math.max(top + 13, yn - 26) };
    return { x: near - 10, lines: [unread], y };
  });

  // Up to date: the most that waited over the period, and when.
  const most = $derived.by(() => {
    if (peak === null) return null;
    const i = cells.indexOf(peak);
    const flat = peak === Math.min(...known);
    const n = brief(peak);
    const said = !peak
      ? t('gactivity.tank.none')
      : t(flat ? (peak > 1 ? 'gactivity.tank.most.other' : 'gactivity.tank.most.one') : 'gactivity.tank.mostAt', { n, time: colTime(f, i) });
    const w = textWidth(said, '600 13px sans-serif');
    const at = f.x.x0 + ((i + 0.5) * (f.x.xe - f.x.x0)) / f.model.win.cols;
    const y = base - peak * k;
    const spell = f.story.spell;
    let x = flat ? f.x.x0 + 8 : Math.max(f.x.x0 + 8, Math.min(at - w / 2, f.x.xn - 8 - w));
    let ty = Math.max(top + 13, y - 9);
    if (spell?.until !== undefined && !flat) {
      const after = f.axis.x(spell.until) + 10;
      const before = f.axis.x(spell.since ?? f.model.win.from) - 10 - w;
      if (after + w <= f.x.xn - 4) [x, ty] = [after, top + 24];
      else if (before >= f.x.x0) [x, ty] = [before, top + 24];
    }
    return { said, x, y: ty, dot: peak && !flat ? { x: at, y, i } : null };
  });

  const paceSaid = $derived(pace === null ? DASH : Math.abs(pace * 3600) < 1 ? t('gactivity.tank.stable') : t('gactivity.tank.pace', { v: `${pace < 0 ? '−' : '+'}${brief(Math.abs(Math.round(pace * 3600)))}` }));
  const legible = $derived(lag === null ? DASH : size ? bytes(Math.max(0, lag - gone) * size) : brief(Math.max(0, lag - gone)));
  const caughtSaid = $derived.by(() => {
    if (!hyp) return null;
    if (caught !== null) return { head: t('gactivity.tank.caught', { time: hour(f.model.now + caught) }), sub: t('gactivity.tank.ifReads', { v: per(hyp.read_p95) }), ok: true };
    return { head: t(eta === null ? 'gactivity.tank.never' : 'gactivity.tank.notInDay'), sub: t('gactivity.tank.even', { v: per(hyp.read_p95) }), ok: false };
  });
  const lossSaid = $derived(loss ? `${loss.open ? '≤ ' : ''}${duration(loss.ms)}` : '');
  const read = (i: number) => ({
    when: when(f.model.win, i),
    lines: [
      backlogLine(cells[i], total.behindCells[i]),
      lagLine(total.behindCells[i]),
      ...((lost[i] ?? 0) > 0 ? [{ colour: 'var(--muted)', name: t('gactivity.line.deleted'), value: count(lost[i]!) }] : []),
    ],
  });
  // The plate of what is deleted, under the crest.
  const plate = $derived.by(() => {
    if (!gone || !lag || !late) return null;
    const said = t('gactivity.tank.deleted', { p: Math.round((100 * gone) / lag) });
    const w = textWidth(said, '600 13px sans-serif') + 18;
    const y = base - (gone * k) / 2 + 5;
    return y - 15 > crest.y + 4 + (crest.lines.length - 1) * 17 && y < base - 4 ? { said, w, y } : null;
  });
  const width = $derived(f.x.v1 - f.x.v0);
</script>

<g data-testid="activity-tank" data-anchor="reservoir">
<line class="grid" x1={f.x.x0} x2={f.x.x1} y1={markY - 4} y2={markY - 4} />
{#if markShown}<text class="m" x={f.x.l - 8} y={markY} font-size="12" text-anchor="end">{brief(mark)}</text>{/if}
<g use:reading={band(f, cells.length, read)}>
  <rect class="hit" x={f.x.x0} y={top} width={Math.max(0, f.x.xe - f.x.x0)} height={h} />
  <AgedArea curve="lag" {cells} ages={total.behindCells} x0={f.x.x0} x1={f.x.xe} {base} {k} />
  {#each gone ? area(lost, { x0: f.x.x0, x1: f.x.xe, base, k }) : [] as s (s.line)}
    <path d={s.fill} fill="url(#gd-stuck)" />
  {/each}
  <Holes {cells} x0={f.x.x0} x1={f.x.xe} y={top} {h} />
</g>
<line class="base" x1={f.x.x0} x2={f.x.x1} y1={base} y2={base} />
<text class="b" x="14" y={top + 13}>{t('gactivity.tank')}</text>
{#if loss && loss.ms > 0}
  <g data-testid="activity-loss" use:tip={t('gactivity.tank.lossTip', { d: lossSaid })}>
    {#if h >= 46}
      <text class="b" x="14" y={base - 18}>{t('gactivity.tank.before', { d: lossSaid })}</text>
      <text class="m" x="14" y={base - 2} font-size="12">{t('gactivity.tank.ifStops')}</text>
    {:else}
      <text class="m" x="14" y={base - 2} font-size="12">{t('gactivity.tank.lossIn', { d: lossSaid })}</text>
    {/if}
  </g>
{/if}

{#if late}
  {#if end !== null}
    <line class="ahead late" x1={f.x.xn} x2={f.x.x1} y1={yn} y2={base - end * k} />
    <g use:tip={`${t('gactivity.tank.at', { n: fine(end), time: hour(f.model.now + f.ahead) })}\n${paceSaid}`}>
      <text class="b bad" x={f.x.v0} y={top + 13}>{t('gactivity.tank.at', { n: fine(end), time: hour(f.model.now + f.ahead) })}</text>
      {#if !short || !caughtSaid}<text class="m" x={f.x.v0} y={short ? base - 2 : top + 29}>{fitMiddle(paceSaid, width, '13px sans-serif')}</text>{/if}
    </g>
  {/if}
  {#if green}
    <line class="ahead strong" x1={f.x.xn} x2={green.x} y1={yn} y2={green.y} />
    {#if green.done}<circle class="caught" cx={green.x} cy={base} r="4" />{/if}
  {/if}
  {#if f.ahead && caughtSaid}
    <g use:tip={`${caughtSaid.head}\n${caughtSaid.sub}`}>
      <text class="b" class:good={caughtSaid.ok} class:bad={!caughtSaid.ok} x={f.x.v0} y={short ? base - 2 : base - 18}>{caughtSaid.head}</text>
      {#if !short}<text class="m" x={f.x.v0} y={base - 2}>{caughtSaid.sub}</text>{/if}
    </g>
  {:else if gone}
    {#if short}
      {#if !end}<text class="b" x={f.x.v0} y={base - 2}>{t('gactivity.p.readable', { n: legible })}</text>{/if}
    {:else}
      <text class="b" x={f.x.v0} y={base - 18}>{legible}</text>
      <text class="m" x={f.x.v0} y={base - 2}>{t('gactivity.tank.stillReadable')}</text>
    {/if}
  {/if}
  {#each crest.lines as line, i (i)}
    <text class="b bad over" x={crest.x} y={crest.y + i * 17} font-size={i ? 13 : 15} text-anchor="end">{line}</text>
  {/each}
  {#if plate}
    <rect class="plate" x={f.x.xn - 12 - plate.w} y={plate.y - 15} width={plate.w} height="21" rx="6" />
    <text class="b bad" x={f.x.xn - 12 - plate.w / 2} y={plate.y} text-anchor="middle">{plate.said}</text>
  {/if}
{:else}
  {#if f.ahead && lag !== null}
    <line class="ahead strong" x1={f.x.xn} x2={f.x.x1} y1={yn} y2={yn} />
    <text class="m" x={f.x.v0} y={base - 2}>{t('gactivity.tank.stable')}</text>
  {/if}
  {#if most}
    <text class="b" x={most.x} y={most.y}>{most.said}</text>
    {#if most.dot}<circle class="dot" cx={most.dot.x} cy={most.dot.y} r="3.5" />{/if}
  {/if}
{/if}
</g>

<style>
  .grid {
    stroke: var(--border);
  }
  .base {
    stroke: var(--border-strong);
  }
  .hit {
    fill: transparent;
  }
  .ahead {
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }
  .ahead.late {
    stroke: var(--bad);
  }
  .ahead.strong {
    stroke: var(--ok);
  }
  .caught {
    fill: var(--surface);
    stroke: var(--ok);
    stroke-width: 2;
  }
  .dot {
    fill: var(--surface);
    stroke: var(--text);
    stroke-width: 2;
  }
  .plate {
    fill: var(--surface);
    opacity: 0.93;
  }
  /* A halo of the surface keeps the figure legible over the curve. */
  text.over {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
  text.good {
    fill: var(--ok-ink);
  }
</style>
