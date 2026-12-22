<script lang="ts">
  // The map of a group under its radiography: one block per value of the axis, one tile per partition in its block. The area is the load
  // (the rate produced, 1 per partition when none is known), the colour the lag in time by step of the scale of the heatmaps, hatched
  // when the partition is stopped, with a small arrow for its slope. The shares of the headers are the server's when it names the value.
  import type { GroupAxes, Position } from '../../lib/api';
  import { duration, num, pct, shortCount } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { unowned, type AxisCtx } from '../../lib/groupAxes';
  import { buildMap } from '../../lib/groupMap';
  import { squarify } from '../../lib/treemap';
  import { MAX_ROWS } from '../../pages/group/shared';

  interface Props {
    positions: Position[];
    by: string;
    ctx: AxisCtx;
    axes?: GroupAxes | null;
    /** The usual read rate of the group, msg/s (`usual.read_p95.value`): without it the tiles are neutral. */
    usualRate?: number | null;
    onPick?: (topic: string, partition: number) => void;
    /** The partitions are assigned by hand by the consumer: every tile carries the sign ✎. */
    manual?: boolean;
    /** The partition whose sheet is open: its tile is outlined. */
    picked?: { topic: string; partition: number } | null;
    /** The retention of the topic read closest to loss (ms): beyond it, a lag is told in messages. */
    retentionMs?: number | null;
    /** The instant the positions are of (ms), to tell since when a partition no longer advances. */
    now?: number;
  }
  let { positions, by, ctx, axes = null, usualRate = null, onPick, manual = false, picked = null, retentionMs = null, now = Date.now() }: Props = $props();

  const W = 760;
  const H = 430;
  const TIER = ['var(--hm-a0)', 'var(--hm-a12)', 'var(--hm-a22)', 'var(--hm-a31)', 'var(--hm-a39)'];
  const NEUTRAL = 'var(--surface-2)';
  const ARROW = { up: '↗', down: '↘', flat: '' };

  const model = $derived(buildMap(positions, by, ctx, axes, usualRate, MAX_ROWS, retentionMs));
  const read = $derived(axes?.mode === 'read');
  // The rate is live only: on a dated view no partition can be said stopped, and the hatching is not in the legend.
  const rateKnown = $derived(positions.some((p) => p.rate !== undefined));
  const blocks = $derived(squarify(model.blocks, (b) => b.w, W, H));
  const inner = (b: (typeof blocks)[number]) => {
    const head = b.h > 60 && b.w > 90 ? 32 : 0;
    return { head, tiles: squarify(b.item.tiles, (x) => x.w, b.w - 8, b.h - head - 8) };
  };
  const pc = (x: number) => pct(x * 100);
  // The particular situations of a tile, as the former map of the partitions told them: a commit past the end of the log, or by hand.
  const signOf = (p: Position) => (p.beyond_end ? 'beyond' : manual ? 'manual' : undefined);
  const lagText = (tile: { p: Position; sec: number | null; beyond: boolean }) => (tile.beyond ? t('group.sum.delayBeyond', { n: shortCount(tile.p.lag ?? 0) }) : tile.sec != null ? duration(tile.sec * 1000) : '');
  const stateOf = (tile: { p: Position; stopped: boolean }) =>
    !tile.stopped ? '' : tile.p.last_advance !== undefined ? t('group.map.axis.stoppedSince', { d: duration(Math.max(0, now - tile.p.last_advance)) }) : t('group.map.axis.stopped');
  const labelOf = (b: { key: string; label: string; tiles: { p: Position }[] }) =>
    by === 'broker' && b.key === '-1' ? '—' : b.key === '' && unowned(b.tiles.map((x) => x.p)) ? t('group.map.axis.noMember') : b.label || t('group.map.axis.noValue');
  const reasons = (p: Position) => [p.beyond_end ? t('group.pg.beyond', { n: num(p.beyond_end) }) : '', manual ? t('group.pg.manual') : ''].filter(Boolean).join(' · ');
</script>

<div data-testid="group-axis-map">
  <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={t('group.map.axis.title')}>
    <defs>
      <linearGradient id="gam-sheen" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".34" /><stop offset=".45" stop-color="#fff" stop-opacity=".06" /><stop offset="1" stop-color="#000" stop-opacity=".10" /></linearGradient>
      <pattern id="gam-hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="none" /><line x1="0" y1="0" x2="0" y2="6" stroke="#fff" stroke-opacity=".55" stroke-width="2" /></pattern>
    </defs>
    {#each blocks as b (b.item.key)}
      {@const lay = inner(b)}
      <g data-testid="group-axis-map-block" data-value={b.item.key}>
        <rect x={b.x + 1} y={b.y + 1} width={Math.max(0, b.w - 2)} height={Math.max(0, b.h - 2)} rx="7" class="blk" class:exc={b.item.excess} />
        {#if lay.head}
          <text x={b.x + 9} y={b.y + 15} class="gt">{labelOf(b.item)}</text>
          <text x={b.x + 9} y={b.y + 28} class="gs">{read ? t('group.map.axis.headRead', { n: b.item.n, read: pc(b.item.read), load: pc(b.item.load) }) : t('group.map.axis.head', { n: b.item.n, lag: pc(b.item.lag), load: pc(b.item.load) })}</text>
        {/if}
        {#each lay.tiles as ti (`${ti.item.p.topic}/${ti.item.p.partition}`)}
          {@const x = b.x + 4 + ti.x}
          {@const y = b.y + lay.head + 4 + ti.y}
          {@const tw = Math.max(0, ti.w - 2)}
          {@const th = Math.max(0, ti.h - 2)}
          {@const tile = ti.item}
          {@const sign = signOf(tile.p)}
          {@const on = picked?.topic === tile.p.topic && picked.partition === tile.p.partition}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <g class="tile" data-testid="group-axis-map-tile" data-topic={tile.p.topic} data-partition={tile.p.partition} data-sign={sign} data-picked={on ? 'true' : undefined} onclick={() => onPick?.(tile.p.topic, tile.p.partition)}>
            <rect x={x + 1} y={y + 1} width={tw} height={th} rx="3" fill={tile.tier == null ? NEUTRAL : TIER[tile.tier]} />
            <rect x={x + 1} y={y + 1} width={tw} height={th} rx="3" fill="url(#gam-sheen)" />
            {#if tile.stopped}<rect x={x + 1} y={y + 1} width={tw} height={th} rx="3" fill="url(#gam-hatch)" />{/if}
            {#if tw > 30 && th > 16}<text x={x + 5} y={y + 14} class="tl">p{tile.p.partition}{ARROW[tile.trend] ? ` ${ARROW[tile.trend]}` : ''}</text>{/if}
            {#if on}<rect x={x + 1} y={y + 1} width={tw} height={th} rx="3" class="pick" />{/if}
            {#if sign && tw > 14 && th > 12}<text x={x + tw - 3} y={y + 13} class="sg" text-anchor="end">{sign === 'beyond' ? '»' : '✎'}</text>{/if}
            {#if tw > 52 && th > 30 && lagText(tile)}<text x={x + 5} y={y + 27} class="ts">{lagText(tile)}</text>{/if}
            <title>{t('group.map.axis.tile', { topic: tile.p.topic, partition: tile.p.partition, lag: lagText(tile) || String(tile.p.lag ?? 0), state: stateOf(tile) })}{sign ? ` · ${reasons(tile.p)}` : ''}</title>
          </g>
        {/each}
      </g>
    {/each}
  </svg>
  <div class="legend" data-testid="group-map-legend">
    <span><i class="ramp"></i>{t('group.map.legend.lag')}</span>
    {#if rateKnown}<span><i class="hatch"></i>{t('group.map.legend.stopped')}</span>{/if}
    <span>{t('group.map.legend.trend')}</span>
  </div>
  {#if model.dropped > 0}<p class="note" data-testid="group-axis-map-more">{t('group.map.axis.more', { n: model.dropped })}</p>{/if}
</div>

<style>
  svg {
    width: 100%;
    height: auto;
    display: block;
  }
  .blk {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .blk.exc {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .tile {
    cursor: pointer;
  }
  .pick {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2.5;
  }
  .sg {
    font-size: var(--t1);
    font-weight: 700;
    fill: var(--text);
  }
  .gt {
    font-size: var(--t1);
    font-weight: 600;
    fill: var(--text);
  }
  .gs {
    font-size: var(--t1);
    fill: var(--muted);
  }
  /* The labels of a tile sit on the colour of the lag, not on the page: dark ink on both themes, the palette staying mid-bright. */
  .tl,
  .ts {
    font-size: var(--t1);
    fill: var(--text);
    pointer-events: none;
  }
  :global(:root[data-theme='dark']) .tl,
  :global(:root[data-theme='dark']) .ts,
  :global(:root[data-theme='dark']) .sg {
    fill: var(--bg);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s3);
    color: var(--muted);
    font-size: var(--t2);
    margin: var(--s2) 0;
  }
  .legend i {
    display: inline-block;
    width: 28px;
    height: 10px;
    border-radius: var(--r1);
    margin-right: var(--s1);
    vertical-align: middle;
  }
  .ramp {
    background: linear-gradient(90deg, var(--hm-a0), var(--hm-a12), var(--hm-a22), var(--hm-a31), var(--hm-a39));
  }
  .hatch {
    background: repeating-linear-gradient(45deg, var(--bad) 0 3px, color-mix(in srgb, var(--bad) 30%, var(--surface)) 3px 6px);
  }
  .note {
    color: var(--muted);
    font-size: var(--t2);
    margin: 0;
  }
</style>
