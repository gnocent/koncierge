<script lang="ts">
  import type { Next } from '../../lib/again.svelte';
  // The topics over the period of the foot of the page, a line each (a family when they are many), each at its own scale: what is produced above the axis and
  // read below it, what waits coloured by its age, or what was gained and lost.
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import { minutesAt } from '../../lib/localDate';
  import TimeRows, { type Band } from '../../components/inventory/TimeRows.svelte';
  import { area, tint, timeAxis, TINTS } from '../../lib/groupDraw';
  import { bytes } from '../../lib/format';
  import { count, per, span as age } from '../../lib/groupSay';
  import { reading, span, type Reading } from '../../lib/readout';
  import { inBytes } from '../../lib/volume';
  import { spanWords } from '../../lib/heat';
  import { t, tk, tnk } from '../../lib/i18n';
  import { periodColumns } from '../../lib/period';
  import type { SaidFact } from './says';
  import { timeRows, type TimeAxisKind, type TimeHeat, type TimeRow } from './time';

  let {
    rows,
    lines: given,
    axis,
    heat,
    period,
    win,
    families,
    chosen,
    family,
    nextOf,
    past,
    w,
    h,
    onpick,
  }: {
    rows?: SaidFact[];
    /** Lines already made (the Families screen makes its own). */
    lines?: TimeRow[];
    axis: TimeAxisKind;
    heat: TimeHeat;
    /** Unix seconds; null until a reading of the period is there. */
    period: { from: number; now: number } | null;
    /** The window of the foot of the page. */
    win: string | null;
    families: boolean;
    /** The name of the chosen topic. */
    chosen: string | undefined;
    /** The family chosen, and whether a second click on one shows it alone. */
    family?: string;
    /** What a second click does on the chosen topic or family: the magnifying glass. */
    nextOf: (kind: 'topic' | 'family', name: string) => Next | undefined;
    past: boolean;
    w: number;
    h: number;
    onpick: (key: string, family: boolean) => void;
  } = $props();

  const lines = $derived(given ?? timeRows({ rows: rows ?? [], axis, heat, families, words: { t: tk, tn: tnk } }));
  const flows = $derived(axis === 'produced' || axis === 'read');
  const marks = $derived(period && ((x0: number, x1: number) => timeAxis({ ...period, past: past && Date.now() / 1000, short: period.now - period.from < 82_800, x0, x1, offsetMin: minutesAt })));
  // A family stands for the topic chosen inside it.
  const picked = $derived.by(() => {
    // Lines already made are held by their key: the one chosen is the line of that key.
    if (given) return family ?? chosen;
    const r = families ? rows?.find((q) => q.name === chosen) : undefined;
    return families ? (family ?? (r && (r.family ?? r.name))) : chosen;
  });
  const length = $derived(periodColumns(win));
  const p = $derived(spanWords(length.cols * length.step));
  const heads = $derived({
    name: t(families ? 'tboard.time.family' : 'tboard.time.topic'),
    value: axis === 'size' ? t('tboard.time.day', { p }) : flows ? t(past ? 'tboard.time.then' : 'tboard.time.now') : t('tboard.axis.lag'),
    share: axis === 'size' && lines.some((l) => l.share) ? t('tboard.time.gainShare') : '',
    band: t(flows ? 'tboard.time.flows' : axis === 'size' ? 'tboard.time.moved' : 'tboard.time.waiting', { p }),
  });
  const got = (key: string) => (axis === 'produced' || axis === 'read' ? [heat.produced?.get(key)?.cells, heat.read?.get(key)?.cells] : [heat[axis]?.get(key)?.cells]);
  const cellsOf = (key: string) => Math.max(1, ...got(key).map((c) => c?.length ?? 0));
  // The value of each column as measured: the drawing repeats the one before for the quarter of an hour under way.
  function said(key: string, col: number): Reading | null {
    if (!period) return null;
    const step = ((period.now - period.from) / cellsOf(key)) * 1000;
    const when = span(period.from * 1000 + col * step, step);
    const means = lines.find((l) => l.key === key)?.means;
    const line = (k: string, colour: string, name: string, v: number | null | undefined, say: (v: number) => string, mean?: number) => ({ key: k, colour, name, value: v === null || v === undefined ? null : say(v), also: inBytes(v, mean) });
    const rate = (v: number) => t('tboard.top.rate', { v: per(v) });
    const [first, second] = got(key);
    if (axis === 'produced' || axis === 'read') return { when, lines: [line('produced', TINTS.produced, t('tboard.detail.produced'), first?.[col], rate, means?.produced), line('read', TINTS.read, t('tboard.detail.read'), second?.[col], rate, means?.read)] };
    if (axis === 'size') return { when, lines: [line('size', TINTS.kept, t('tboard.detail.size'), first?.[col], bytes)] };
    const old = heat.lag?.get(key)?.behind;
    return { when, lines: [line('lag', 'var(--bad)', t('tboard.detail.unread'), first?.[col], count), ...(old ? [line('old', 'var(--bad)', t('tboard.detail.oldest'), old[col], age)] : [])] };
  }
</script>

{#snippet band(r: TimeRow, b: Band)}
  {@const d = r.draw}
  {@const m = Math.max(1, b.h * 0.06)}
  {@const thin = b.fine ? 1 : 1.5}
  <g use:reading={{ n: period ? cellsOf(r.key) : 1, x0: b.x0, x1: b.x1, top: b.y, bottom: b.y + b.h, read: (col) => said(r.key, col) }}>
  <rect x={b.x0} y={b.y} width={b.x1 - b.x0} height={b.h} fill="transparent" />
  {#if d?.kind === 'flows'}
    {@const c = b.y + b.h / 2}
    {@const k = (b.h / 2 - m) / Math.max(0.001, d.most)}
    {#each d.up ? area(d.up, { x0: b.x0, x1: b.x1, base: c, k }) : [] as s (s.line)}
      <path d={s.fill} fill="url(#gd-produced)" /><path data-curve="produced" d={s.line} fill="none" stroke="var(--series-1)" stroke-width={thin} />
    {/each}
    {#each d.down ? area(d.down, { x0: b.x0, x1: b.x1, base: c, k: -k }) : [] as s (s.line)}
      <path d={s.fill} fill="url(#gd-read)" /><path data-curve="read" d={s.line} fill="none" stroke="var(--series-2)" stroke-width={thin} />
    {/each}
    <line class="zero" x1={b.x0} x2={b.x1} y1={c} y2={c} />
  {:else if d?.kind === 'lag'}
    {@const base = b.y + b.h - m - 1}
    {@const k = Math.max(1, b.h - 2 * m - 3) / d.most}
    {#if d.late && d.ages}
      <AgedArea curve="lag" cells={d.cells} ages={d.ages} x0={b.x0} x1={b.x1} {base} {k} />
    {:else}
      {#each area(d.cells, { x0: b.x0, x1: b.x1, base, k }) as s (s.line)}
        <path d={s.fill} fill={tint('ok', 'bed')} /><path data-curve="lag" d={s.line} fill="none" stroke="var(--ok)" stroke-width="1.2" />
      {/each}
    {/if}
  {:else if d?.kind === 'size'}
    {@const room = Math.max(1, b.h - 2 * m - 4)}
    {@const k = room / Math.max(1, d.reach, d.hi - d.lo)}
    {@const base = d.lo < 0 ? (d.hi > 0 ? b.y + m + 2 + d.hi * k + (room - (d.hi - d.lo) * k) / 2 : b.y + m + 4) : b.y + b.h - m - 2}
    {#each area(d.delta, { x0: b.x0, x1: b.x1, base, k }) as s (s.line)}
      <path d={s.fill} fill={tint('kept', 'bed')} /><path data-curve="size" d={s.line} fill="none" stroke="var(--kept)" stroke-width={thin} />
    {/each}
    <line class="zero" x1={b.x0} x2={b.x1} y1={base} y2={base} />
  {/if}
  </g>
{/snippet}

<TimeRows rows={lines} {w} {h} {heads} axis={marks} chosen={picked} zoom={(key) => nextOf(families ? 'family' : 'topic', key)} onpick={(key) => onpick(key, families)} {band} />

<style>
  .zero {
    stroke: var(--border-strong);
  }
</style>
