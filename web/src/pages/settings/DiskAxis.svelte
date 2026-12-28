<script lang="ts">
  // The disks of every cluster on one axis, a dot per broker, the objective a line across them; a cluster with its own has its own tick.
  // It follows what is chosen: nothing is dragged.
  import { fitMiddle } from '../../lib/fitText';
  import { t } from '../../lib/i18n';

  export interface AxisRow {
    id: string;
    name: string;
    dots: { broker: number; percent: number }[];
    own?: number;
  }
  let { rows, target }: { rows: AxisRow[]; target: number } = $props();

  const W = 240;
  const X0 = 132;
  const X1 = W - 6;
  const RH = 16;
  const Y0 = 38;
  const at = (v: number) => X0 + (Math.min(100, v) / 100) * (X1 - X0);
  const sorted = $derived([...rows].sort((a, b) => Math.max(-1, ...b.dots.map((d) => d.percent)) - Math.max(-1, ...a.dots.map((d) => d.percent))));
  const height = $derived(Y0 + RH * rows.length + 4);
  const say = (r: AxisRow) => {
    const limit = r.own ?? target;
    const over = r.dots.filter((d) => d.percent >= limit).sort((a, b) => b.percent - a.percent);
    if (!r.dots.length) return `${r.name} : ${t('settingsLimits.limits.axis.unread')}`;
    return `${r.name} : ${over.length ? t('settingsLimits.limits.axis.over', { n: limit, list: over.map((d) => `${d.broker} (${d.percent} %)`).join(', ') }) : t('settingsLimits.limits.axis.under', { n: limit })}`;
  };
</script>

<svg class="axis" viewBox="0 0 {W} {height}" width="100%" role="img" aria-label={t('settingsLimits.limits.axis', { n: target })} data-testid="settings-disk-axis">
  <rect class="beyond" x={at(target)} y={Y0} width={X1 - at(target)} height={RH * rows.length} />
  <text class="m" x={X0} y={Y0 - 6}>0</text>
  {#each sorted as r, i (r.id)}
    {@const y = Y0 + (i + 0.5) * RH}
    {@const limit = r.own ?? target}
    <g data-cluster={r.id}>
      <title>{say(r)}</title>
      <rect class="hit" x="0" y={y - RH / 2} width={W} height={RH} />
      <text class:full={r.dots.some((d) => d.percent >= limit)} class="m" x="0" y={y + 4}>{fitMiddle(r.name, X0 - 8, '12px sans-serif')}</text>
      {#if r.dots.length}
        <line class="rail" x1={X0} x2={X1} y1={y} y2={y} />
        {#each r.dots as d (d.broker)}
          <circle class:over={d.percent >= limit} cx={at(d.percent)} cy={y} r="3.5" />
        {/each}
        {#if r.own !== undefined}<line class="own" x1={at(r.own)} x2={at(r.own)} y1={y - 7} y2={y + 7} />{/if}
      {:else}
        <text class="m none" x={X0} y={y + 4}>{t('settingsLimits.limits.axis.unread')}</text>
      {/if}
    </g>
  {/each}
  <line class="target" x1={at(target)} x2={at(target)} y1="20" y2={height - 2} />
  <rect class="tag" x={at(target) - 24} y="2" width="40" height="19" rx="9.5" />
  <text class="b" x={at(target) - 4} y="16" text-anchor="middle">{target} %</text>
</svg>

<style>
  .axis {
    display: block;
    max-width: 22rem;
    font-size: var(--t1);
  }
  text {
    fill: var(--text);
  }
  text.m {
    fill: var(--muted);
  }
  text.full,
  text.b {
    fill: var(--text);
    font-weight: 600;
  }
  .none {
    font-style: italic;
  }
  .hit {
    fill: transparent;
  }
  .beyond {
    fill: color-mix(in srgb, var(--warn) 16%, transparent);
  }
  .rail {
    stroke: var(--border);
  }
  circle {
    fill: color-mix(in srgb, var(--accent) 35%, transparent);
    stroke: var(--accent);
  }
  circle.over {
    fill: color-mix(in srgb, var(--warn) 55%, transparent);
    stroke: var(--warn-ink);
  }
  .own,
  .target {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .tag {
    fill: var(--surface);
    stroke: var(--text);
  }
</style>
