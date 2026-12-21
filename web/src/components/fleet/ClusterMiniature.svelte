<script lang="ts">
  // The drawing of a cluster: racks, hosts, brokers and a ribbon « produced → read ». The ribbon moves
  // only when the mesh behind the application is on and the browser does not ask for less motion.
  import type { FleetRates, FleetTopology } from '../../lib/api';
  import { lastRate, layoutMiniature, ribbonWidth } from '../../lib/fleetMiniature';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';

  // `gauges` (the dashboard): the disk gauges in gradient, a mark at the mean of the brokers measured, a ring around the brokers over `diskTarget`.
  let { topology, rates, width = 300, gauges = false, diskTarget }: { topology?: FleetTopology; rates?: FleetRates; width?: number; gauges?: boolean; diskTarget?: number } = $props();

  const uid = Math.random().toString(36).slice(2, 8);
  const layout = $derived(topology ? layoutMiniature(topology, width) : undefined);
  const produced = $derived(lastRate(rates?.produced));
  const read = $derived(lastRate(rates?.read));
  const label = $derived.by(() => {
    if (!layout || !topology) return t('miniature.waiting');
    const s = t('miniature.summary', { racks: topology.racks.length, brokers: layout.brokers, off: layout.offline });
    return produced === undefined && read === undefined ? s : `${s} ; ${t('miniature.rates', { produced: num(Math.round(produced ?? 0)), read: num(Math.round(read ?? 0)) })}`;
  });
  // The mean of the disks of the brokers measured (online, with a reading above 0); undefined when none.
  const meanDisk = $derived.by(() => {
    const d = (topology?.racks ?? []).flatMap((r) => r.hosts.flatMap((h) => h.brokers.filter((b) => b.online && !!b.disk).map((b) => b.disk as number)));
    return d.length ? d.reduce((a, b) => a + b, 0) / d.length : undefined;
  });
  const over = (disk?: number) => gauges && diskTarget !== undefined && diskTarget > 0 && disk !== undefined && disk > diskTarget;
  const ry = $derived(layout ? layout.flowY : 0);
  const wp = $derived(ribbonWidth(produced));
  const wr = $derived(ribbonWidth(read));
  const INK = { ok: 'var(--ok-ink)', hot: 'var(--warn-ink)', full: 'var(--bad-ink)', off: 'var(--muted)' } as const;
  const FILL = { ok: 'var(--ok)', hot: 'var(--warn)', full: 'var(--bad)', off: 'var(--muted)' } as const;
  const title = (c: { id?: number; state?: keyof typeof FILL; disk?: number; more?: number }) =>
    c.more !== undefined ? t('miniature.more', { n: c.more }) : `${t('miniature.broker', { id: c.id ?? 0 })} · ${t(`miniature.state.${c.state ?? 'ok'}`, { disk: Math.round(c.disk ?? 0) })}`;
</script>

<svg class="mini" data-testid="fleet-miniature" viewBox="0 0 {width} {layout?.height ?? 110}" role="img" aria-label={label}>
  {#if layout}
    <defs>
      <linearGradient id="fl{uid}" x1="0" x2="1"><stop offset="0" stop-color="var(--accent)" /><stop offset="1" stop-color="var(--accent-2)" /></linearGradient>
      {#if gauges}
        {#each ['ok', 'hot', 'full'] as const as k}
          <linearGradient id="gd{k}{uid}" x1="0" x2="0" y1="1" y2="0"><stop offset="0" stop-color="color-mix(in srgb, {FILL[k]} 30%, var(--surface))" /><stop offset="1" stop-color={FILL[k]} /></linearGradient>
        {/each}
      {/if}
      <pattern id="hatch{uid}" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="4" height="4" fill="var(--surface-2)" /><rect width="1.6" height="4" fill="var(--muted)" opacity=".5" /></pattern>
    </defs>
    {#each layout.racks as r}
      <g transform="translate({r.x} {r.y})">
        <title>{r.name ? t('miniature.rack', { name: r.name }) : ''}</title>
        <rect width={r.w} height={r.h} rx="9" fill="color-mix(in srgb, var(--surface-2) 62%, transparent)" stroke="var(--border-strong)" />
        {#if r.name}<text x="8" y="12" class="rk">{r.name}</text>{/if}
        {#if r.name}<circle cx={r.w - 8} cy="8" r="2.2" fill={r.hosts.some((h) => h.cells.some((c) => c.state === 'off')) ? 'var(--bad)' : 'var(--ok)'} />{/if}
        {#if r.hosts.length > 1}
          {#each r.hosts as h}
            <rect x={h.x - r.x} y={h.y - r.y} width={h.w} height={h.h} rx="6" fill="none" stroke="var(--border-strong)" stroke-dasharray="3 2" opacity=".7"><title>{h.name ? t('miniature.host', { name: h.name }) : ''}</title></rect>
          {/each}
        {/if}
      </g>
    {/each}
    <g class="ribbon" data-testid="fleet-miniature-ribbon">
      <path d="M1 {ry - wp / 2} C{width * 0.35} {ry - wp / 2} {width * 0.65} {ry - wr / 2} {width - 1} {ry - wr / 2} V{ry + wr / 2} C{width * 0.65} {ry + wr / 2} {width * 0.35} {ry + wp / 2} 1 {ry + wp / 2} Z" fill="url(#fl{uid})" opacity=".6" />
      <path class="dash" d="M1 {ry} C{width * 0.35} {ry} {width * 0.65} {ry} {width - 1} {ry}" stroke="var(--surface)" stroke-width={Math.max(1, Math.min(wp, wr) * 0.32)} stroke-linecap="round" fill="none" opacity=".9" />
    </g>
    {#each layout.racks as r}
      {#each r.hosts as h}
        {#each h.cells as c}
          <g transform="translate({c.x} {c.y})">
            <title>{title(c)}</title>
            {#if c.more !== undefined}
              <rect width={c.size} height={c.size} rx="3" fill="var(--surface)" stroke="var(--muted)" stroke-dasharray="2 1.5" />
              {#if c.size >= 12}<text x={c.size / 2} y={c.size / 2 + 3} text-anchor="middle" class="more">+{c.more}</text>{/if}
            {:else}
              {@const st = c.state ?? 'ok'}
              {@const bar = c.size >= 22 && st !== 'off' && c.disk !== undefined}
              <rect width={c.size} height={c.size} rx={Math.min(7, c.size / 4)} fill={st === 'off' ? `url(#hatch${uid})` : `color-mix(in srgb, ${FILL[st]} ${st === 'ok' ? 16 : 26}%, var(--surface))`} stroke={FILL[st]} stroke-width={st === 'ok' ? 1.1 : 1.8} stroke-dasharray={st === 'off' ? '3 2' : undefined} data-state={st} />
              {#if st !== 'off' && over(c.disk)}<rect x="-1.8" y="-1.8" width={c.size + 3.6} height={c.size + 3.6} rx={Math.min(8, c.size / 4 + 1.8)} fill="none" stroke="var(--warn)" stroke-width="2.4" stroke-dasharray="5 2" data-testid="fleet-miniature-over" />{/if}
              {#if bar}
                <rect x={c.size - 7} y="3" width="3.6" height={c.size - 6} rx="1.4" fill="var(--surface)" stroke={FILL[st]} stroke-opacity=".35" stroke-width=".7" />
                <rect x={c.size - 7} y={c.size - 3 - (c.size - 6) * Math.min(1, (c.disk ?? 0) / 100)} width="3.6" height={(c.size - 6) * Math.min(1, (c.disk ?? 0) / 100)} rx="1.4" fill={gauges ? `url(#gd${st}${uid})` : FILL[st]} />
                {#if gauges && meanDisk !== undefined}<line x1={c.size - 8.4} x2={c.size - 2.2} y1={c.size - 3 - (c.size - 6) * Math.min(1, meanDisk / 100)} y2={c.size - 3 - (c.size - 6) * Math.min(1, meanDisk / 100)} stroke="var(--text)" stroke-width="1" data-testid="fleet-miniature-mean" />{/if}
              {:else if st !== 'off' && c.disk !== undefined && c.size < 14}
                <rect x="2" y={c.size - 2 - (c.size - 4) * Math.min(1, c.disk / 100)} width={c.size - 4} height={(c.size - 4) * Math.min(1, c.disk / 100)} rx="1" fill={gauges ? `url(#gd${st}${uid})` : FILL[st]} opacity=".75" />
              {/if}
              {#if c.size >= 18}
                <text x={bar ? (c.size - 7) / 2 : c.size / 2} y={c.size / 2 + 4} text-anchor="middle" class="id" style:fill={INK[st]}>{c.id}</text>
              {/if}
            {/if}
          </g>
        {/each}
      {/each}
    {/each}
  {:else}
    <rect x="8" y="8" width={width - 16} height="94" rx="8" fill="none" stroke="var(--border-strong)" stroke-dasharray="4 3" />
    <text x={width / 2} y="59" text-anchor="middle" class="more">{label}</text>
  {/if}
</svg>

<style>
  .mini { display: block; width: 100%; }
  .rk { font-family: var(--mono); font-size: var(--t1); fill: var(--muted); }
  .id { font-family: var(--mono); font-weight: 600; }
  .more { font-family: var(--mono); font-size: var(--t1); fill: var(--muted); }
  .dash { stroke-dasharray: 3 9; }
</style>
