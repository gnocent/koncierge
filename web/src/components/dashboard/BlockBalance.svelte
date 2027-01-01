<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `balance`: one dot per broker on the axis of the measure, one row per rack and in its colour, with the median of the brokers
  // that run as a line and the band of ± 20 % around it. A dot is amber from twice the median, a stopped broker hatched red. The worst are
  // said under the drawing. A dot opens the page of its broker.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { thinLabels } from '../../lib/dashboardLabels';
  import { objectPath } from '../../lib/dashboardPage';
  import { rackPaint } from '../../lib/groupDraw';
  import { fitMiddle } from '../../lib/fitText';
  import { locale } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `bl${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const FONT = 12; // the smallest size of the charter
  const AXIS_H = 18;
  const TOP = 4;
  const bold = $derived(`600 13px ${face}`);
  const bal = $derived(data.balance);
  const racks = $derived(bal?.racks ?? []);
  const count = $derived(racks.reduce((n, r) => n + r.brokers.length, 0));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(bal?.unit ?? data.unit));
  const exact = (v: number) => figure(v, unit);
  const rackName = (n: string) => (n === '' ? t('dashboard.balance.noRack') : n);
  const rackNames = $derived(racks.map((r) => r.name).filter(Boolean).sort());

  const mean = $derived(bal?.mean ?? 0);
  const median = $derived.by(() => {
    const v = racks.flatMap((r) => r.brokers.flatMap((b) => (b.up && b.value != null && b.value > 0 ? [b.value] : []))).sort((a, z) => a - z);
    return v.length === 0 ? 0 : (v[(v.length - 1) >> 1] + v[v.length >> 1]) / 2;
  });
  const times = (n: number) => n.toLocaleString(locale(), { maximumFractionDigits: n < 3 ? 1 : 0 });
  const band = $derived(bal?.band ?? 0.2);
  const top = $derived.by(() => {
    let m = median * (1 + band);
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

  type Dot = { id: number; cx: number; cy: number; value: number | null; up: boolean; off: number | null; out?: string; empty?: boolean; rack: string; label: boolean };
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
        dots.push({ id: b.id, cx, cy: mid + shift - (ids ? (FONT + 2) / 2 - 2 : 0), value: b.value, up: b.up, off: b.off, out: b.out, empty: b.empty, rack: r.name, label: ids && !crowded });
      }
    });
    return { dots, heads };
  });
  // Who is apart from the lot is what the server says; by how many times is read against the median.
  const gapOf = (d: Dot) => (d.value == null || !d.value || median <= 0 ? 1 : d.out === 'under' ? median / d.value : d.value / median);
  const outside = $derived(layout.dots.filter((d) => d.up && d.out && !d.empty).sort((a, b) => Number(a.out === 'under') - Number(b.out === 'under') || gapOf(b) - gapOf(a) || a.id - b.id));
  const brokerName = (id: number) => t('dashboard.balance.broker', { id });
  const gap = (d: Dot) => t(d.out === 'under' ? 'dashboard.balance.under' : 'dashboard.balance.over', { n: times(gapOf(d)) });
  const gapText = (d: Dot) => t('dashboard.balance.named', { who: brokerName(d.id), what: gap(d) });
  const offTitle = $derived(outside.map(gapText).join(' · '));
  // A broker that holds nothing is not out of the band by a gap: it is told apart, never lost.
  const vacant = $derived(layout.dots.filter((d) => d.up && d.empty).sort((a, b) => a.id - b.id));
  const vacantText = $derived(vacant.map((d) => brokerName(d.id)).join(' · '));
  const stopped = $derived(layout.dots.filter((d) => !d.up).sort((a, b) => a.id - b.id));
  const tip = (d: Dot) => {
    const head = brokerName(d.id);
    const name = `${head.charAt(0).toUpperCase()}${head.slice(1)} · ${rackName(d.rack)}`;
    if (!d.up) return `${name} · ${t('dashboard.balance.stopped')}`;
    if (d.empty) return `${name} · ${t('dashboard.balance.vacantOne')}`;
    return [name, d.value == null ? '—' : exact(d.value), d.out && median > 0 && d.value ? gap(d) : ''].filter(Boolean).join(' · ');
  };
  const medianText = $derived(t('dashboard.balance.median', { median: exact(median), band: Math.round(band * 100) }));
  const paintOfDot = (d: Dot) => (d.out === 'over' ? 'var(--warn)' : rackPaint(d.rack, rackNames));
  const colours = $derived([...rackNames.map((n) => rackPaint(n, rackNames)), 'var(--rack-n)', 'var(--warn)'].filter((c, i, all) => all.indexOf(c) === i));
</script>

<div class="wrap" data-testid="dashboard-balance" data-block-form={block.form}>
  {#if count === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.balance.empty')}</p>
  {:else}
    <div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={medianText}>
          <defs>
            {#each colours as c, i}
              <radialGradient id="{uid}-c{i}" cx="0.35" cy="0.3" r="0.8">
                <stop offset="0" style:stop-color="color-mix(in srgb, {c} 55%, white)" />
                <stop offset="1" style:stop-color={c} />
              </radialGradient>
            {/each}
            <linearGradient id="{uid}-band" x1="0" y1="0" x2="1" y2="0">
              <stop offset="0" style="stop-color: var(--muted); stop-opacity: 0.08" />
              <stop offset="0.5" style="stop-color: var(--muted); stop-opacity: 0.18" />
              <stop offset="1" style="stop-color: var(--muted); stop-opacity: 0.08" />
            </linearGradient>
            <pattern id="{uid}-hatch" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="5" style="stroke: var(--bad)" stroke-width="2.5" />
            </pattern>
          </defs>
          {#if median > 0}
            <rect data-testid="balance-band" x={x(median * (1 - band))} y={TOP} width={Math.max(0, x(median * (1 + band)) - x(median * (1 - band)))} height={bodyH} fill="url(#{uid}-band)" />
          {/if}
          {#each layout.heads as hd, i}
            {#if i > 0}<line class="sep" x1="0" x2={w} y1={TOP + rowH * i} y2={TOP + rowH * i} />{/if}
            {#if hd.shown}<text class="rack named" x="2" y={hd.y + 4.5} style:fill={rackPaint(racks[i].name, rackNames)}>{fitMiddle(hd.name, nameW, bold)}<title>{hd.name}</title></text>{/if}
          {/each}
          <line class="axis" x1={X0} x2={X1} y1={TOP + bodyH} y2={TOP + bodyH} />
          <text class="rack" x={X0} y={h - 3} font-size={FONT}>{exact(0)}</text>
          <text class="rack" x={X1} y={h - 3} font-size={FONT} text-anchor="end">{exact(top)}</text>
          {#if median > 0}
            <line class="median" x1={x(median)} y1={TOP} x2={x(median)} y2={TOP + bodyH} data-testid="balance-mean" />
          {/if}
          {#each layout.dots as d}
            {@const bad = d.up && !!d.out}
            {#snippet dot()}
              <g data-testid="balance-bar" data-broker={d.id} data-up={d.up} data-off={bad}>
                {#if d.up}
                  <circle cx={d.cx} cy={d.cy} r={R} fill="url(#{uid}-c{colours.indexOf(paintOfDot(d))})" />
                  {#if d.empty}<circle data-testid="balance-empty" cx={d.cx} cy={d.cy} r={R + 2.5} fill="none" style="stroke: var(--text)" stroke-width="1.5" stroke-dasharray="3 2" />{/if}
                {:else}
                  <circle cx={d.cx} cy={d.cy} r={R} fill="url(#{uid}-stop)" style="stroke: var(--bad)" stroke-width="1.5" />
                  <circle cx={d.cx} cy={d.cy} r={R} fill="url(#{uid}-hatch)" />
                {/if}
                {#if d.label}<text class="id" x={d.cx} y={d.cy + R + FONT} font-size={FONT} text-anchor="middle">{d.id}</text>{/if}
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
      {#if stopped.length > 0}<span class="gone">{stopped.map((d) => t('dashboard.balance.named', { who: brokerName(d.id), what: t('dashboard.balance.stopped') })).join(' · ')}</span>{/if}
      {#if outside.length > 0}
        <span class="outs" data-testid="balance-off" title={offTitle}>
          {#each outside.slice(0, 2) as d}<span class:out={d.out === 'over'}>{gapText(d)}</span>{/each}
          {#if outside.length > 2}<span>{tn('dashboard.balance.more', outside.length - 2)}</span>{/if}
        </span>
      {/if}
      {#if vacant.length > 0}<span data-testid="balance-vacant">{t('dashboard.balance.vacant', { list: vacantText })}</span>{/if}
      <span title={t('dashboard.balance.mean', { mean: exact(mean) })}>{medianText}</span>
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
    font-family: var(--font);
  }
  .named {
    font-size: var(--t2);
    font-weight: 600;
  }
  .median {
    stroke: var(--muted);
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
    gap: 0 var(--s3);
  }
  .outs {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
  }
  .out {
    color: var(--warn-ink, var(--warn));
  }
  .gone {
    color: var(--bad-ink, var(--bad));
  }
</style>
