<script lang="ts">
  // Koncierge itself, at the right of its clusters: what each writes a day, a ribbon as thick as it into the volume that holds
  // what Koncierge keeps, the day that volume is full or why it cannot be said, and what failed since the start.
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitEnd, fitLines, textWidth } from '../../lib/fitText';
  import { ribbon } from '../../lib/groupDraw';
  import { t, tk, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { HealthSource, KonciergeHealth } from '../../lib/api/platform';
  import Tank from '../place/board/Tank.svelte';
  import { arrivals, FAILURE, fullPhrase, HEAD, merged, ownTip, tankRoom, thickness, wrap, type Cause, type ClusterRow, type Columns, type lines, type Say } from './shape';

  let { data, all, causes, at, placed, height, say, top, gathered, onfails, onpick }: { data: KonciergeHealth; all: ClusterRow[]; causes: Cause[][]; at: Columns; placed: ReturnType<typeof lines>; height: number; say: Say; top: number; /** The clusters in boxes: one ribbon for all of them, at `y`. */ gathered?: { count: number; perDay: number; y: number }; onfails: () => void; onpick: (cluster: string, source: HealthSource) => void } = $props();

  const keyed = (go: () => void) => (e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    go();
  };

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const plain = `13px ${family}`;
  const res = $derived(data.resources);
  const measured = $derived(!!res.at && res.volume_known);
  const full = $derived(fullPhrase(res, say));
  const failures = $derived(merged(data));
  const room = $derived(tankRoom(height, failures.length, at.large));
  const kw = $derived(at.K1 - at.K0);
  const cx = $derived(at.K0 + kw / 2);
  const tw = $derived(at.large ? 150 : kw < 240 ? 84 : 104);
  const tx = $derived(at.K0 + 14);
  const ty = HEAD + 56;
  const th = $derived(room.tank);
  // The liquid, as the cylinder draws it.
  const rr = $derived(Math.min(9, tw / 7));
  const level = $derived(ty + rr + (th - 2 * rr) * (1 - (measured ? Math.min(1, res.used_ratio) : 0.5)));
  const centre = (n: number) => placed.tops[n] + placed.base / 2;

  const flows = $derived.by(() => {
    const own = all.map((r, n) => ({ id: r.c.id, name: r.c.name, perDay: r.perDay, stopped: r.stopped, y: centre(n), w: r.perDay === null ? 0 : thickness(r.perDay, top, placed.base - 6) }));
    const boxed = gathered?.perDay ? [{ id: '', name: tn('kb.clusters', gathered.count), perDay: gathered.perDay, stopped: false, y: gathered.y, w: Math.min(3 * placed.base, thickness(gathered.perDay, top, placed.base - 6)) }] : [];
    const list = [...own, ...boxed].filter((f) => f.w);
    // Those that write no more do not reach the cylinder.
    const running = list.filter((f) => !f.stopped);
    const to = arrivals(running.map((f) => f.w), level, ty, ty + th);
    return list.map((f) => ({ ...f, to: f.stopped ? undefined : to[running.indexOf(f)] }));
  });

  // Its own share of what is taken: often a thin layer at the bottom.
  const taken = $derived(res.volume_total - res.volume_free);
  const own = $derived(taken > 0 ? Math.max(2.5, (ty + th - rr - level) * Math.min(1, res.own_bytes / taken)) : 0);
  const textY = $derived.by(() => {
    const used = Math.min(Math.max((level + ty + th) / 2, ty + 62), ty + th - 50);
    return { used, free: Math.min(Math.max(ty + 22, (ty + level) / 2), used - 42) };
  });
  const bottom = $derived(ty + th - rr);
  const layer = $derived(`M${tx} ${bottom - own}A${tw / 2} ${rr} 0 0 0 ${tx + tw} ${bottom - own}V${bottom}A${tw / 2} ${rr} 0 0 1 ${tx} ${bottom}Z`);

  const big = $derived(textWidth(full.value, `600 24px ${family}`) > kw - 20 ? 'mid' : 'big');
  const words = $derived([full.words, full.sub].flatMap((s) => wrap(s, kw - 24, (l) => textWidth(l, plain))));
  const figureY = $derived(ty + th + 34);
  const failY = $derived(figureY + 26 + words.length * 17);
  const bubble = $derived([full.tip, t('kb.full.tip.rest')].filter(Boolean).join('\n'));
</script>

<DrawDefs />
<defs>
  <linearGradient id="pb-glass" x1="0" x2="1"><stop offset="0" class="shade" /><stop offset="0.4" class="paper" /><stop offset="1" class="shade" /></linearGradient>
  {#each [['', 'kept', 78, 42], ['-warn', 'warn', 55, 16], ['-bad', 'bad', 48, 13]] as const as [suffix, tone, edge, middle] (tone)}
    <linearGradient id="pb-tank{suffix}" x1="0" x2="1">
      <stop offset="0" style="stop-color: color-mix(in srgb, var(--{tone}) {edge}%, var(--surface))" />
      <stop offset="0.45" style="stop-color: color-mix(in srgb, var(--{tone}) {middle}%, var(--surface))" />
      <stop offset="1" style="stop-color: color-mix(in srgb, var(--{tone}) {edge}%, var(--surface))" />
    </linearGradient>
  {/each}
  <linearGradient id="kb-own" x1="0" x2="1"><stop offset="0" class="own" /><stop offset="0.45" class="own-mid" /><stop offset="1" class="own" /></linearGradient>
  <linearGradient id="kb-flow" x1="0" x2="1"><stop offset="0" class="flow-from" /><stop offset="1" class="flow-to" /></linearGradient>
  <linearGradient id="kb-body" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="body-top" /><stop offset="1" class="paper" /></linearGradient>
</defs>

<rect class="body" x={at.K0} y="8" width={kw} height={height - 16} rx="10" />

{#each flows as f (f.id)}
  {@const cy = f.y}
  <g class={f.perDay === top ? 'main' : 'other'} use:tip={t('kb.row.day', { name: f.name, size: say.size(f.perDay ?? 0) })}>
    {#if f.to !== undefined}
      <path class="ribbon" d={ribbon([{ x: at.R0, y: cy, w: f.w }, { x: tx, y: f.to, w: f.w }]).body} />
    {:else}
      {@const stop = at.R0 + (at.K0 - at.R0) * 0.6}
      <path class="ribbon" d={ribbon([{ x: at.R0, y: cy, w: f.w }, { x: stop, y: cy, w: f.w }]).body} />
      <rect class="cut" x={stop} y={cy - Math.max(9, f.w) / 2 - 2} width="3" height={Math.max(9, f.w) + 4} rx="1.5" />
    {/if}
  </g>
{/each}

{#each all as r, n (r.c.id)}
  <text class={r.stopped ? 'b bad stopped' : r.perDay === top && top ? 'b' : 'm'} x={at.DAY} y={centre(n) + 4.5} text-anchor="end">{r.stopped ? t('kb.stopped') : r.perDay === null ? '—' : say.size(r.perDay)}</text>
  {#each causes[n].filter((c) => !c.source) as c (c.text)}
    {@const by = centre(n) + placed.cell / 2 + 6}
    <!-- The reason of a refused write may be long: cut here, whole in the bubble. -->
    {@const short = fitLines(c.text, 220, plain, 1)}
    {@const wide = textWidth(short, plain) + 20}
    <g use:tip={c.text}>
      <rect class="cause" x={at.DAY - wide} y={by} width={wide} height="21" rx="6" />
      <text x={at.DAY - wide + 10} y={by + 15}>{short}</text>
    </g>
  {/each}
{/each}

<DrawPicto name="controller" x={at.K0 + 14} y={HEAD - 18} size={24} />
<text class="b head" x={at.K0 + 46} y={HEAD}>Koncierge</text>
<text class="m" x={at.K0 + 14} y={HEAD + 28}>{t('kb.vol.title')}</text>

<g data-testid="health-volume" use:tip={measured ? t('kb.vol.tip', { pct: Math.round(res.used_ratio * 100) }) : full.value}>
  <Tank x={tx} y={ty} w={tw} h={th} v={measured ? res.used_ratio : null} tone={full.level} mark />
</g>
{#if measured}
  {@const ax = tx + tw + 8}
  <path class="layer" d={layer} use:tip={ownTip(res, say)} />
  <text class="b large {full.level}" x={ax} y={textY.free}>{say.size(res.volume_free)}</text>
  <text class="m" x={ax} y={textY.free + 17}>{t('kb.vol.free')}</text>
  <text class="b large" x={ax} y={textY.used - 8}>{say.size(taken)}</text>
  <text class="m" x={ax} y={textY.used + 9}>{t('kb.vol.taken', { pct: Math.round(res.used_ratio * 100) })}</text>
  <text class="b" x={ax} y={ty + th - 19}>{t('kb.vol.own', { size: say.size(res.own_bytes) })}</text>
  <text class="m" x={ax} y={ty + th - 3}>{t(res.scope === 'yours' ? 'kb.vol.own.yours' : 'kb.vol.own.all')}</text>
{/if}

<g use:tip={bubble} data-testid="health-days">
  <text class="b {big} {full.level}" x={cx} y={figureY} text-anchor="middle">{full.value}</text>
  {#each words as w, i (i)}
    <text class="m" x={cx} y={figureY + 20 + i * 17} text-anchor="middle">{w}</text>
  {/each}
</g>

{#if room.shown}
  {@const x = at.K0 + 12}
  {@const w = kw - 24}
  <g data-testid="health-errors">
    <text class="b" {x} y={failY + 10}>{t('kb.fails.title')}</text>
    {#if failures.length > room.shown}<text class="more" x={x + w} y={failY + 10} text-anchor="end" role="button" tabindex="0" onclick={onfails} onkeydown={keyed(onfails)}>{t('kb.fails.of', { shown: room.shown, total: failures.length })}</text>{/if}
    {#each failures.slice(0, room.shown) as e, i (`${e.cluster}|${e.sample}`)}
      {@const y = failY + 19 + i * FAILURE}
      {@const times = tn('kb.fails.times', e.count, { n: say.num(e.count) })}
      <g class="pick" role="button" tabindex="0" onclick={() => onpick(e.cluster, e.sources[0])} onkeydown={keyed(() => onpick(e.cluster, e.sources[0]))} use:tip={`${e.cluster}, ${e.sources.map((s) => tk(`kh.source.${s}`)).join(', ')}\n${e.sample}\n${times}, ${t('kb.fails.last', { time: say.time(e.last_at) })}`}>
        <rect class="failure" class:red={e.bad} {x} {y} width={w} height={FAILURE - 6} rx="8" />
        <text class="b" x={x + 10} y={y + 17}>{fitEnd(e.cluster, w - textWidth(times, plain) - 28, `600 ${plain}`)}</text>
        <text class="m" x={x + w - 10} y={y + 17} text-anchor="end">{times}</text>
        <text class="m" x={x + 10} y={y + 34}>{fitLines(e.sample, w - 20, plain, 1)}</text>
      </g>
    {/each}
  </g>
{/if}

<style>
  text {
    fill: var(--text);
    font-size: var(--t2);
  }
  .m {
    fill: var(--muted);
  }
  .b {
    font-weight: 600;
  }
  .head,
  .large {
    font-size: var(--t3);
  }
  .stopped {
    font-size: var(--t1);
  }
  .big {
    font-size: var(--t5);
  }
  .mid {
    font-size: var(--t4);
  }
  text.warn {
    fill: var(--warn-ink);
  }
  text.bad {
    fill: var(--bad-ink);
  }
  text.more {
    fill: var(--accent);
    cursor: pointer;
  }
  .shade {
    stop-color: color-mix(in srgb, var(--border-strong) 55%, var(--surface));
  }
  .paper {
    stop-color: var(--surface);
  }
  .body-top {
    stop-color: var(--accent-soft);
  }
  .body {
    fill: url(#kb-body);
    stroke: var(--border-strong);
  }
  .own {
    stop-color: var(--series-1);
  }
  .own-mid {
    stop-color: color-mix(in srgb, var(--series-1) 62%, var(--surface));
  }
  .flow-from {
    stop-color: var(--series-1);
    stop-opacity: 0.35;
  }
  .flow-to {
    stop-color: var(--series-1);
    stop-opacity: 0.95;
  }
  .layer {
    fill: url(#kb-own);
  }
  .ribbon {
    fill: url(#kb-flow);
  }
  .other {
    opacity: 0.6;
  }
  .cut {
    fill: var(--bad);
  }
  .cause {
    fill: var(--surface);
    stroke: var(--bad);
  }
  .pick {
    cursor: pointer;
  }
  .failure {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .failure.red {
    stroke: var(--bad);
  }
</style>
