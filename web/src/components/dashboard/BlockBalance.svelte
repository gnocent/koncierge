<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `balance`: one dot per broker on the axis of the measure, one row per rack, with the mean of the brokers that run as a
  // vertical line and the band of ± 20 % as a gradient. A stopped broker is a hollow hatched dot; the brokers out of the band are
  // named under the drawing with their gap. A dot opens the page of its broker.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { thinLabels } from '../../lib/dashboardLabels';
  import { objectPath } from '../../lib/dashboardPage';
  import { fitMiddle } from '../../lib/fitText';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `bl${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state('ui-monospace, monospace');
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const FONT = 12; // the smallest size of the charter
  const AXIS_H = 18;
  const TOP = 4;
  const font = $derived(`${FONT}px ${mono}`);
  const bal = $derived(data.balance);
  const racks = $derived(bal?.racks ?? []);
  const count = $derived(racks.reduce((n, r) => n + r.brokers.length, 0));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(bal?.unit ?? data.unit));
  const exact = (v: number) => figure(v, unit);
  const rackName = (n: string) => (n === '' ? t('dashboard.balance.noRack') : n);
  const percent = (o: number) => `${o < 0 ? '−' : '+'} ${Math.round(Math.abs(o) * 100)} %`;

  const mean = $derived(bal?.mean ?? 0);
  const band = $derived(bal?.band ?? 0.2);
  const top = $derived.by(() => {
    let m = mean * (1 + band);
    for (const r of racks) for (const b of r.brokers) if (b.up && b.value != null) m = Math.max(m, b.value);
    return m > 0 ? m * 1.08 : 1;
  });
  // The names of the racks take a column to the left, at most a third of the width.
  const nameW = $derived(Math.min(Math.round(w / 3), 110));
  const X0 = $derived(nameW + 8);
  const X1 = $derived(Math.max(X0 + 1, w - 10));
  const bodyH = $derived(Math.max(0, h - TOP - AXIS_H));
  const rowH = $derived(racks.length > 0 ? bodyH / racks.length : 0);
  const R = $derived(Math.max(3, Math.min(8, rowH / 4)));
  const x = (v: number) => X0 + ((X1 - X0) * Math.min(Math.max(v, 0), top)) / top;
  const ids = $derived(rowH >= 30);

  type Dot = { id: number; cx: number; cy: number; value: number | null; up: boolean; off: number | null; rack: string; label: boolean };
  const layout = $derived.by(() => {
    const dots: Dot[] = [];
    const heads: { name: string; y: number; shown: boolean }[] = [];
    const shownRack = thinLabels(racks.map((_, i) => TOP + rowH * (i + 0.5)), FONT);
    racks.forEach((r, i) => {
      const mid = TOP + rowH * (i + 0.5);
      heads.push({ name: rackName(r.name), y: mid, shown: shownRack[i] });
      // Dots too close on the axis go to the lanes above and below the middle of the row.
      const sorted = r.brokers.map((b) => ({ b, cx: x(b.up && b.value != null ? b.value : 0) })).sort((a, c) => a.cx - c.cx);
      const lanes = Math.max(1, Math.floor((rowH - (ids ? FONT + 2 : 0)) / (2 * R + 1)));
      const lastX: number[] = [];
      for (const { b, cx } of sorted) {
        let lane = 0;
        while (lane < lanes - 1 && lastX[lane] != null && cx - lastX[lane] < 2 * R + 1) lane++;
        lastX[lane] = cx;
        const shift = lanes > 1 ? (lane - (lanes - 1) / 2) * (2 * R + 1) : 0;
        const crowded = sorted.some((o) => o.b !== b && Math.abs(o.cx - cx) < 22);
        dots.push({ id: b.id, cx, cy: mid + shift - (ids ? (FONT + 2) / 2 - 2 : 0), value: b.value, up: b.up, off: b.off, rack: r.name, label: ids && !crowded });
      }
    });
    return { dots, heads };
  });
  const outside = $derived(layout.dots.filter((d) => d.up && d.off != null && Math.abs(d.off) > band).sort((a, b) => Math.abs(b.off!) - Math.abs(a.off!) || a.id - b.id));
  const offText = $derived(outside.map((d) => `${t('dashboard.balance.broker', { id: d.id })} ${percent(d.off!)}`).join(' · '));
  const tip = (d: Dot) => {
    const head = t('dashboard.balance.broker', { id: d.id });
    const name = `${head.charAt(0).toUpperCase()}${head.slice(1)} · ${rackName(d.rack)}`;
    if (!d.up) return `${name} · ${t('dashboard.balance.stopped')}`;
    return `${name} · ${d.value == null ? '—' : exact(d.value)}${d.off == null ? '' : ` · ${percent(d.off)}`}`;
  };
  const meanText = $derived(t('dashboard.balance.mean', { mean: exact(mean), band: Math.round(band * 100) }));
</script>

<div class="wrap" data-testid="dashboard-balance" data-block-form={block.form}>
  {#if count === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.balance.empty')}</p>
  {:else}
    <div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={meanText}>
          <defs>
            {#each [['ok', 'var(--series-1)'], ['off', 'var(--bad)']] as [k, c]}
              <radialGradient id="{uid}-{k}" cx="0.35" cy="0.3" r="0.8">
                <stop offset="0" style:stop-color="color-mix(in srgb, {c} 55%, white)" />
                <stop offset="1" style:stop-color={c} />
              </radialGradient>
            {/each}
            <linearGradient id="{uid}-band" x1="0" y1="0" x2="1" y2="0">
              <stop offset="0" style="stop-color: var(--ok); stop-opacity: 0.05" />
              <stop offset="0.5" style="stop-color: var(--ok); stop-opacity: 0.24" />
              <stop offset="1" style="stop-color: var(--ok); stop-opacity: 0.05" />
            </linearGradient>
            <radialGradient id="{uid}-stop" cx="0.5" cy="0.5" r="0.7">
              <stop offset="0" style="stop-color: var(--surface)" />
              <stop offset="1" style="stop-color: color-mix(in srgb, var(--muted) 22%, var(--surface))" />
            </radialGradient>
            <pattern id="{uid}-hatch" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="5" style="stroke: var(--muted)" stroke-opacity="0.7" stroke-width="1.5" />
            </pattern>
          </defs>
          {#if mean > 0}
            <rect data-testid="balance-band" x={x(mean * (1 - band))} y={TOP} width={Math.max(0, x(mean * (1 + band)) - x(mean * (1 - band)))} height={bodyH} fill="url(#{uid}-band)" />
          {/if}
          {#each layout.heads as hd, i}
            {#if i > 0}<line class="sep" x1="0" x2={w} y1={TOP + rowH * i} y2={TOP + rowH * i} />{/if}
            {#if hd.shown}<text class="rack" x="2" y={hd.y + 4} font-size={FONT} font-family={mono}>{fitMiddle(hd.name, nameW, font)}<title>{hd.name}</title></text>{/if}
          {/each}
          <line class="axis" x1={X0} x2={X1} y1={TOP + bodyH} y2={TOP + bodyH} />
          <text class="rack" x={X0} y={h - 3} font-size={FONT} font-family={mono}>{exact(0)}</text>
          <text class="rack" x={X1} y={h - 3} font-size={FONT} font-family={mono} text-anchor="end">{exact(top)}</text>
          {#if mean > 0}
            <line class="mean" x1={x(mean)} y1={TOP} x2={x(mean)} y2={TOP + bodyH} data-testid="balance-mean" />
          {/if}
          {#each layout.dots as d}
            {@const bad = d.up && d.off != null && Math.abs(d.off) > band}
            {#snippet dot()}
              <g data-testid="balance-bar" data-broker={d.id} data-up={d.up} data-off={bad}>
                {#if d.up}
                  <circle cx={d.cx} cy={d.cy} r={R} fill="url(#{uid}-{bad ? 'off' : 'ok'})" />
                {:else}
                  <circle cx={d.cx} cy={d.cy} r={R} fill="url(#{uid}-stop)" style="stroke: var(--muted)" stroke-width="1.5" />
                  <circle cx={d.cx} cy={d.cy} r={R} fill="url(#{uid}-hatch)" />
                {/if}
                {#if d.label}<text class="id" x={d.cx} y={d.cy + R + FONT} font-size={FONT} font-family={mono} text-anchor="middle">{d.id}</text>{/if}
                <title>{tip(d)}</title>
              </g>
            {/snippet}
            {#if cluster}
              <a href={objectPath(cluster, 'broker', String(d.id))} data-testid="balance-link" aria-label={tip(d)}>{@render dot()}</a>
            {:else}
              {@render dot()}
            {/if}
          {/each}
        </svg>
      {/if}
    </div>
    <p class="note" data-testid="balance-note">
      <span>{meanText}</span>
      {#if outside.length > 0}<span class="out" data-testid="balance-off" title={t('dashboard.balance.off', { list: offText })}>{t('dashboard.balance.off', { list: offText })}</span>{/if}
    </p>
  {/if}
</div>

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    min-height: 0;
  }
  .fill {
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    display: block;
  }
  .rack {
    fill: var(--muted);
    font-family: var(--mono);
  }
  .mean {
    stroke: var(--ok);
    stroke-width: 1.5;
    stroke-dasharray: 4 3;
  }
  .id {
    fill: var(--muted);
  }
  .sep,
  .axis {
    stroke: var(--muted);
    stroke-opacity: 0.35;
  }
  a {
    cursor: pointer;
  }
  .note {
    margin: 0;
    padding-top: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    max-height: 3.9em;
    overflow: hidden;
  }
  .out {
    color: var(--bad-ink);
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
