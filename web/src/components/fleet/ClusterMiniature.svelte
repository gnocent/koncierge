<script lang="ts">
  // A cluster as the fleet draws it: racks, hosts and its brokers as small squares filled as their disks are. No number and no gauge on a
  // square: its number, and its bubble says the rest. The line across the squares is the mean of the disks.
  import type { FleetRates, FleetTopology } from '../../lib/api';
  import { lastRate, layoutMiniature } from '../../lib/fleetMiniature';
  import { fullRate, num } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';

  // `diskTarget`: the objective of the cluster; a broker over it is ringed in amber.
  let { topology, rates, width = 300, diskTarget, room }: { topology?: FleetTopology; rates?: FleetRates; width?: number; diskTarget?: number; room?: number } = $props();

  const BIG = 56;
  const layout = $derived(topology ? layoutMiniature(topology, width, diskTarget ? diskTarget / 100 : undefined, ...(room ? [BIG, room] : [])) : undefined);
  const produced = $derived(lastRate(rates?.produced));
  const read = $derived(lastRate(rates?.read));
  const said = (v: number | undefined) => (v === undefined ? '–' : fullRate(v));
  const label = $derived.by(() => {
    if (!layout || !topology) return t('miniature.waiting');
    const s = t('miniature.summary', { racks: topology.racks.length, brokers: layout.brokers, off: layout.offline });
    return produced === undefined && read === undefined ? s : `${s} ; ${t('miniature.rates', { produced: said(produced), read: said(read) })}`;
  });
  const meanDisk = $derived.by(() => {
    const d = (topology?.racks ?? []).flatMap((r) => r.hosts.flatMap((h) => h.brokers.filter((b) => b.online && !!b.disk).map((b) => b.disk as number)));
    return d.length ? d.reduce((a, b) => a + b, 0) / d.length : undefined;
  });
  const over = (disk?: number) => diskTarget !== undefined && diskTarget > 0 && disk !== undefined && disk >= diskTarget;
  const TONE = { ok: 'kept', hot: 'warn', full: 'bad' } as const;
  const title = (c: { id?: number; state?: 'ok' | 'hot' | 'full' | 'off'; disk?: number; more?: number }) =>
    c.more !== undefined ? t('miniature.more', { n: c.more }) : `${t('miniature.broker', { id: c.id ?? 0 })} · ${t(`miniature.state.${c.state ?? 'ok'}`, { disk: Math.round(c.disk ?? 0) })}`;
</script>

<svg class="mini" data-testid="fleet-miniature" viewBox="0 0 {width} {layout?.height ?? 110}" role="img" aria-label={label}>
  {#if layout}
    {#each layout.racks as r}
      <g transform="translate({r.x} {r.y})">
        <title>{r.name ? t('miniature.rack', { name: r.name }) : ''}</title>
        <rect class="rack" width={r.w} height={r.h} rx="7" />
        {#if r.name}<text x="8" y="12" class="rk">{r.name}</text>{/if}
        {#if r.name}<circle cx={r.w - 8} cy="8" r="2.2" fill={r.hosts.some((h) => h.cells.some((c) => c.state === 'off')) ? 'var(--bad)' : 'var(--ok)'} />{/if}
        {#if r.hosts.length > 1}
          {#each r.hosts as h}
            <rect class="host" x={h.x - r.x} y={h.y - r.y} width={h.w} height={h.h} rx="6"><title>{h.name ? t('miniature.host', { name: h.name }) : ''}</title></rect>
          {/each}
        {/if}
      </g>
    {/each}
    {#each layout.racks as r}
      {#each r.hosts as h}
        {#each h.cells as c}
          {@const rx = Math.min(4, c.size / 4)}
          <g transform="translate({c.x} {c.y})">
            <title>{title(c)}</title>
            {#if c.more !== undefined}
              <rect class="rest" width={c.size} height={c.size} {rx} />
              {#if c.size >= 12}<text x={c.size / 2} y={c.size / 2 + 4} text-anchor="middle" class="more">+{c.more}</text>{/if}
            {:else}
              {@const st = c.state ?? 'ok'}
              <rect class="paper" width={c.size} height={c.size} {rx} />
              {#if st !== 'off'}
                {#if c.disk === undefined}<rect width={c.size} height={c.size} {rx} fill="url(#gd-missing)" />
                {:else}<rect y={c.size * (1 - Math.max(0.06, Math.min(1, c.disk / 100)))} width={c.size} height={c.size * Math.max(0.06, Math.min(1, c.disk / 100))} rx={Math.min(rx, 3)} fill={tint(TONE[st], 'bed')} />{/if}
              {/if}
              <rect class="edge {st}" width={c.size} height={c.size} {rx} data-state={st} />
              {#if st !== 'off' && c.disk !== undefined && meanDisk !== undefined}<line class="mean" x1="2" x2={c.size - 2} y1={c.size * (1 - meanDisk / 100)} y2={c.size * (1 - meanDisk / 100)} data-testid="fleet-miniature-mean" />{/if}
              {#if c.size >= 18}<text class="id" x={c.size / 2} y={c.size / 2 + 4} text-anchor="middle">{c.id}</text>{/if}
              {#if st !== 'off' && over(c.disk)}<rect class="over" x="-2" y="-2" width={c.size + 4} height={c.size + 4} rx={rx + 2} data-testid="fleet-miniature-over" />{/if}
              {#if st === 'off'}
                {@const k = c.size / 5}
                <path class="cross" transform="translate(0 {c.size >= 18 ? c.size / 4 : 0})" d="M{c.size / 2 - k} {c.size / 2 - k}l{2 * k} {2 * k}M{c.size / 2 + k} {c.size / 2 - k}l{-2 * k} {2 * k}" />
              {/if}
            {/if}
          </g>
        {/each}
      {/each}
    {/each}
  {:else}
    <rect x="8" y="8" width={width - 16} height="94" rx="8" fill="url(#gd-missing)" />
    <text x={width / 2} y="59" text-anchor="middle" class="more">{label}</text>
  {/if}
</svg>

<style>
  .mini { display: block; width: 100%; }
  .rack { fill: var(--muted); opacity: 0.08; }
  .host { fill: none; stroke: var(--border-strong); stroke-dasharray: 3 2; }
  .paper { fill: var(--surface); }
  .edge { fill: none; stroke: var(--kept); }
  .edge.hot { stroke: var(--warn); stroke-width: 1.5; }
  .edge.full { stroke: var(--bad); stroke-width: 1.5; }
  .edge.off { stroke: var(--bad); stroke-width: 2; stroke-dasharray: 4 3; }
  .id { font-size: var(--t1); fill: var(--text); paint-order: stroke; stroke: var(--surface); stroke-width: 3px; stroke-linejoin: round; }
  .mean { stroke: var(--muted); stroke-dasharray: 3 2; }
  .over { fill: none; stroke: var(--warn); stroke-width: 1.5; }
  .cross { stroke: var(--bad); stroke-width: 1.7; stroke-linecap: round; }
  .rest { fill: var(--surface); stroke: var(--muted); stroke-dasharray: 2 1.5; }
  .rk, .more { font-size: var(--t1); fill: var(--muted); }
</style>
