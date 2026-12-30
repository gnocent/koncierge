<script lang="ts">
  // The racks of a cluster as boxes in boxes, in the colour of their rack: the machines in them, the brokers in the machines. A broker is
  // amber or red from the disk objective of its cluster, and stopped with a cross. Not read: hatched, dashed. No topology: a hatched box.
  import type { FleetTopology } from '../../lib/api/home';
  import { fitMiddle } from '../../lib/fitText';
  import { rackPaint, rackTint } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import type { Size } from './cards';
  import { params, racks as lay } from './racks';

  interface Props {
    topology: FleetTopology | undefined;
    width: number;
    height: number;
    size: Size;
    /** The width of the card: a big card of more than 600 px has bigger brokers. */
    card: number;
    /** The cluster is not read. */
    lost?: boolean;
    /** The share of the disk from which a broker turns amber, 0 to 1. */
    objective?: number;
    /** What the drawing holds, in words. */
    label: string;
  }

  let { topology, width, height, size, card, lost = false, objective, label }: Props = $props();

  const names = $derived((topology?.racks ?? []).map((r) => r.name).filter(Boolean).sort());
  const fit = (s: string, avail: number) => fitMiddle(s, avail, '600 12px sans-serif');
  const out = $derived(lay(topology, width, height, { ...params(size, card), lost, objective, fit }));
  const tone = (rack: string) => rackTint(rack, names);
  const paint = (rack: string) => (lost ? 'var(--muted)' : rackPaint(rack, names));
</script>

{#if out.empty}
  <svg class="tp" {width} {height} aria-hidden="true">
    <rect class="none" x="0.5" y="2.5" width={width - 1} height={height - 5} rx="6" fill="url(#gd-missing)" />
  </svg>
{:else}
  <svg class="tp" {width} height={out.height} role="img" aria-label={label}>
    {#each out.racks as r, i (i)}
      <g>
        <title>{r.name}</title>
        <rect class="rack" class:lost x={r.x + 0.5} y={r.y + 0.5} width={r.w - 1} height={r.h - 1} rx="5" fill={lost ? 'var(--surface-2)' : `url(#gd-box-${tone(r.name)})`} style:stroke="color-mix(in srgb, {paint(r.name)} 55%, var(--surface))" />
        {#if r.label}
          <text x={r.x + r.w / 2} y={r.y + 11.5} text-anchor="middle" font-size="12" font-weight="600" style:fill="color-mix(in srgb, {paint(r.name)} 78%, var(--text))">{r.label}</text>
        {/if}
      </g>
      {#each r.machines as m (m.name + m.x)}
        <g>
          <title>{t('park.machine', { name: m.name })}</title>
          <rect class="machine" x={m.x} y={m.y} width={m.w} height={m.h} rx={m.rx} style:stroke="color-mix(in srgb, {paint(r.name)} 38%, var(--surface))" />
        </g>
      {/each}
      {#each r.brokers as b (b.id)}
        {@const k = b.tone === 'down' ? 'down' : b.tone === 'ok' ? tone(r.name) : b.tone}
        {@const c = b.z * 0.28}
        <g>
          <title>{t(!b.online ? 'park.broker.down' : b.disk === undefined ? 'park.broker.unknown' : 'park.broker.disk', { id: b.id, v: Math.round(b.disk ?? 0) })}</title>
          {#if !b.online && !lost}
            <rect class="stopped" x={b.x + 0.5} y={b.y + 0.5} width={b.z - 1} height={b.z - 1} rx={b.rx} />
            <path class="cross" d="M{b.x + c} {b.y + c}L{b.x + b.z - c} {b.y + b.z - c}M{b.x + b.z - c} {b.y + c}L{b.x + c} {b.y + b.z - c}" stroke-width={b.z > 14 ? 2 : 1.5} />
          {:else}
            <rect x={b.x} y={b.y} width={b.z} height={b.z} rx={b.rx} fill={lost ? 'url(#gd-missing)' : `url(#gd-unit-${k})`} />
            {#if b.gauge}
              <rect class="track" x={b.gauge.x} y={b.gauge.y} width={b.z * 0.68} height={b.gauge.h} rx="1.3" />
              <rect class="level" x={b.gauge.x} y={b.gauge.y} width={b.gauge.fill} height={b.gauge.h} rx="1.3" />
            {/if}
            {#if b.label}<text class="id" x={b.x + b.z / 2} y={b.label.y} text-anchor="middle" font-size="12" font-weight="600" style:stroke="color-mix(in srgb, {b.tone === 'ok' ? paint(r.name) : `var(--${b.tone})`} 58%, #000)">{b.id}</text>{/if}
          {/if}
        </g>
      {/each}
    {/each}
    {#if out.more}
      <g>
        <title>{tn('park.racks.more', out.more.n)}</title>
        <rect class="rest" x={out.more.x + 0.5} y={out.more.y + 0.5} width={out.more.w - 1} height={out.more.h - 1} rx="5" fill="url(#gd-box-rackn)" />
        <text x={out.more.x + out.more.w / 2} y={out.more.y + out.more.h / 2 + 4} text-anchor="middle" font-size="12" font-weight="600" fill="var(--muted)">+{out.more.n}</text>
      </g>
    {/if}
  </svg>
{/if}

<style>
  .none {
    stroke: var(--border-strong);
    stroke-dasharray: 4 3;
  }
  .rack,
  .rest {
    stroke-width: 1;
  }
  .rack.lost {
    stroke-dasharray: 3 2;
  }
  .rest {
    stroke: var(--border-strong);
    stroke-dasharray: 3 2;
  }
  .machine {
    fill: var(--surface);
    stroke-width: 0.9;
  }
  .stopped {
    fill: color-mix(in srgb, var(--bad) 14%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.2;
  }
  .cross {
    stroke: var(--bad);
    stroke-linecap: round;
  }
  .track {
    fill: #fff;
    fill-opacity: 0.34;
  }
  .level {
    fill: #fff;
  }
  /* White on the colour of a rack does not hold 4.5 to 1 on all of them: a thin halo in the dark of the colour of the broker. */
  .id {
    fill: #fff;
    stroke-width: 2px;
    stroke-linejoin: round;
    paint-order: stroke;
  }
</style>
