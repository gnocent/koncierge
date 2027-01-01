<script lang="ts">
  // Past five readers: a line for each other one that is not up to date, then those that are, together in one sheaf.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Strip from '../../../components/group/draw/Strip.svelte';
  import type { Cells } from '../../../lib/fil';
  import { textWidth } from '../../../lib/fitText';
  import { pct } from '../../../lib/format';
  import { agePaint } from '../../../lib/groupDraw';
  import { kilo, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { membersOf, type Facts, type Reader } from './facts';
  import { bodyPaths, type Frame, type Line } from './frame';
  import { allRead, crowdReadSay } from './say';

  let { f, facts, produced, ages, onpick, onmore, zoom }: {
    f: Frame;
    facts: Facts;
    produced?: number;
    /** The age of the oldest unread of a reader over the period (s), a column each; absent: not read. */
    ages: (group: string) => Cells | undefined;
    onpick: (group: string) => void;
    /** The corner of the chosen one, when a second click shows it alone. */
    zoom: (group: string, x: number, y: number) => { x: number; y: number; name: string } | undefined;
    /** The readers of this kind that have no room, as a table. */
    onmore: (only: 'late' | 'unknown') => void;
  } = $props();

  const cols = $derived(f.cols);
  const a1 = $derived(cols.a1);
  const nameRoom = $derived(cols.a0 - cols.name - 45);
  const strip0 = $derived(cols.lag + 74);
  function cut(name: string): string {
    const fits = (s: string) => textWidth(s, '600 13px sans-serif') <= nameRoom;
    if (fits(name)) return name;
    let text = name;
    while (text.length > 1 && !fits(`${text}…`)) text = text.slice(0, -1);
    return `${text}…`;
  }
  const paints = (g: Reader) => ages(g.group)?.map((v) => agePaint(v));
  const share = (g: Reader) => (g.from.rate_unknown || g.from.type === 'share' || !produced ? null : g.from.rate / produced);
  const worstOf = (list: Reader[]) => (list.some((g) => g.tone === 'bad') ? 'bad' : 'warn');
  const x0 = $derived(f.scale.x(facts.limit?.age ?? f.scale.span));

  const sheaf = $derived.by(() => {
    if (!f.sheaf) return null;
    const list = [...f.sheaf.readers].sort((a, b) => (b.age ?? 0) - (a.age ?? 0));
    const known = list.flatMap((g) => (g.age === null ? [] : [g.age]));
    return {
      list,
      p: f.sheaf.h / list.length,
      c: f.sheaf.y + f.sheaf.h / 2,
      none: known.length > 0 && Math.max(...known) === 0,
      from: span(Math.min(...known)),
      to: span(Math.max(...known)),
      all: allRead(list),
      members: list.reduce((n, g) => n + (membersOf(g.from) ?? 0), 0),
      earlier: list.filter((g) => ages(g.group)?.some((v) => v !== null && v >= 60)).length,
    };
  });
</script>

{#snippet line(l: Line, g: Reader)}
  {@const c = l.y + l.h / 2}
  {@const h = Math.min(12, l.h * 0.72)}
  {@const s = share(g)}
  <rect x="0" y={l.y} width={cols.w} height={l.h} fill="transparent" />
  <DrawPicto name="people" x={cols.name + 7} y={c - 6.5} size={13} />
  <text class="b" x={cols.name + 35} y={c + 4.5}><title>{g.group}</title>{cut(g.group)}</text>
  {#if l.kind === 'unmeasured'}
    <rect class="unknown" x={x0} y={c - h / 2} width={a1 - x0} height={h} rx="3" fill="url(#gd-missing)" />
    <text class="m" x={cols.lag} y={c + 4.5}>{t(`tread.word.${g.word === 'unread' || g.word === 'pastEnd' ? g.word : 'unmeasured'}`)}</text>
  {:else}
    {#if g.rows?.length}
      {@const body = bodyPaths(g.rows, f.scale, a1, c - h / 2, h)}
      <path class="read" d={body.read} fill="url(#tr-read)" />
      <path class="left" d={body.left} fill="url(#tr-left)" />
      <path class="edge" d={body.edge} />
      <path class="unknown" d={body.unknown} fill="url(#gd-missing)" />
      <path d={body.lost} fill="url(#gd-stuck)" />
    {:else}
      {@const here = f.scale.x(g.age ?? f.scale.span)}
      <rect class="read" x={x0} y={c - h / 2} width={Math.max(0, here - x0)} height={h} rx="3" fill="url(#tr-read)" />
      <rect class="left" x={here} y={c - h / 2} width={Math.max(0, a1 - here)} height={h} rx="3" fill="url(#tr-left)" />
    {/if}
    {#if g.kind === 'stopped'}
      <text class="b bad" x={cols.read} y={c + 4.5}>{t('tread.read.none')}</text>
    {:else if s === null}
      <text class="m" x={cols.read} y={c + 4.5}>{t('tread.read.unmeasured')}</text>
    {:else}
      {@const got = 46 * Math.min(1, s)}
      <rect class="read" x={cols.read} y={c - 4.5} width={got} height="9" rx="3" fill="url(#tr-read)" />
      {#if got < 45}<rect class="left" x={cols.read + got} y={c - 4.5} width={46 - got} height="9" rx="2" fill="url(#tr-left)" />{/if}
      <text class={s < 1 && g.from.catchup?.state !== 'eta' ? 'bad' : 'm'} x={cols.read + 54} y={c + 4.5}>{crowdReadSay(g, s, { t, tn })}</text>
    {/if}
    <text class={g.tone === 'warn' ? 'b warn' : 'b bad'} x={cols.lag} y={c + 4.5}>{g.age === null ? '' : `${g.atLeast ? '≥ ' : ''}${span(g.age)}`}</text>
    {#if paints(g)}<Strip paints={paints(g)} x0={strip0} x1={cols.h1} y={c - h / 2 + 0.5} h={h - 1} />{/if}
    {#if g.lost}<text class="b bad said" x={a1 - 8} y={c + 4.5} text-anchor="end">{t('tread.lag.erased', { n: kilo(g.lost) })}</text>{/if}
  {/if}
{/snippet}

{#if f.lines.length}<path class="rule" d={`M${cols.name} ${f.lines[0].y - 1}H${cols.h1}`} />{/if}
{#each f.lines as l (l.reader?.group ?? `more-${l.kind}`)}
  {#if l.reader}
    {@const g = l.reader}
    <DrawPick label={t('tread.pick', { group: g.group })} pressed={false} onpick={() => onpick(g.group)} zoom={zoom(g.group, cols.name - 5, l.y + l.h / 2)}>
      <g data-testid={`consumer-${g.group}`} data-state={g.word}>{@render line(l, g)}</g>
    </DrawPick>
  {:else}
    {@const key = l.kind === 'behind' ? 'tread.crowd.moreLate' : 'tread.crowd.moreUnmeasured'}
    <DrawPick label={tn(key, l.more.length)} pressed={false} onpick={() => onmore(l.kind === 'behind' ? 'late' : 'unknown')}>
      <rect x="0" y={l.y} width={cols.w} height={l.h} fill="transparent" />
      <text class={l.kind === 'behind' ? `b ${worstOf(l.more)}` : 'm'} x={cols.name + 35} y={l.y + l.h / 2 + 4.5}>{tn(key, l.more.length)}</text>
    </DrawPick>
  {/if}
{/each}

{#if sheaf && f.sheaf}
  <path class="rule" d={`M${cols.name} ${f.sheaf.y - 3}H${cols.h1}`} />
  {#each sheaf.list as g, i (g.group)}
    {@const y = f.sheaf.y + (i + 0.5) * sheaf.p}
    {@const x = f.scale.x(g.age ?? 0)}
    <g>
      <title>{g.group}&nbsp;: {span(g.age ?? 0)}</title>
      <path class="thread" d={`M${x0} ${y}H${x}`} stroke-width={sheaf.p * 0.62} />
      <rect class="tip" x={x - 1.2} y={y - sheaf.p * 0.45} width="2.4" height={sheaf.p * 0.9} />
    </g>
    {#if paints(g)}<Strip paints={paints(g)} x0={strip0} x1={cols.h1} y={f.sheaf.y + i * sheaf.p} h={sheaf.p * 0.72} r={1} />{/if}
  {/each}
  <DrawPicto name="people" x={cols.name + 2} y={sheaf.c - 18} size={24} />
  <text class="b" x={cols.name + 35} y={sheaf.c - 3} font-size="15">{tn('tread.crowd.ok', sheaf.list.length)}</text>
  {#if !sheaf.none}<text class="m" x={cols.name + 35} y={sheaf.c + 15}>{t('tread.crowd.range', { from: sheaf.from, to: sheaf.to })}</text>{/if}
  <text class="b" x={cols.read} y={sheaf.c - 3} font-size="15">{t(sheaf.all ? 'tread.crowd.readAll' : 'tread.read.unmeasured')}</text>
  <text class="m" x={cols.read} y={sheaf.c + 15}>{tn('tread.members', sheaf.members)}</text>
  <text class="ok" x={cols.lag} y={sheaf.c - 3}>{t('tread.lag.upToDate')}</text>
  {#if sheaf.earlier}<text class="m" x={cols.lag} y={sheaf.c + 15}>{t('tread.crowd.earlier', { n: sheaf.earlier })}</text>{/if}
{/if}

<style>
  .rule {
    stroke: var(--border);
  }
  .read {
    stroke: var(--series-2);
    stroke-width: 0.8;
  }
  .left {
    stroke: var(--bad);
    stroke-width: 0.8;
  }
  .edge {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.8;
  }
  .unknown {
    stroke: var(--muted);
    stroke-width: 0.8;
  }
  .said {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
  .thread {
    stroke: var(--series-2);
    opacity: 0.42;
  }
  .tip {
    fill: var(--series-2);
  }
  .ok {
    fill: var(--ok-ink);
  }
</style>
