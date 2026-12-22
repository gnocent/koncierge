<script lang="ts">
  // The body of a block of the form matrix: a row per consumer group, a column per topic, a bubble per pair whose area is the lag (a ring for
  // no lag, red when messages went unread). Bubbles are radial gradients, never flat. A click on a row opens the page of the group. The layout
  // is dashboardMatrix.ts.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { layoutMatrix, type MatrixBubble } from '../../lib/dashboardMatrix';
  import { objectPath } from '../../lib/dashboardPage';
  import { duration, rate } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { hideTip, showTip } from '../../lib/tip';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `mx${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);

  const layout = $derived(layoutMatrix(data.matrix, { w, h }));
  const cluster = $derived(block.clusters[0] ?? '');
  const rows = $derived(layout.groups.map((g, i) => ({ ...g, i, href: objectPath(cluster, 'group', g.full), bubbles: layout.bubbles.filter((b) => b.g === i) })));
  // The measure of the time (group_topic_delay): the colour follows the lag in seconds, on a gradient of LEVELS steps up to the largest.
  const LEVELS = 6;
  const byTime = $derived(data.matrix?.measure === 'group_topic_delay');
  const delays = $derived(new Map((data.matrix?.pairs ?? []).map((p) => [`${p.g}/${p.t}`, p.delay ?? null])));
  const maxDelay = $derived(Math.max(0, ...(data.matrix?.pairs ?? []).map((p) => p.delay ?? 0)));
  const delayOf = (b: MatrixBubble) => delays.get(`${b.g}/${b.t}`) ?? null;
  // 'unknown' (no series), else 'd0'..'d5'; 'ok' / 'lost' with the measure of the messages
  const tone = (b: MatrixBubble) => {
    if (!byTime) return b.lost ? 'lost' : 'ok';
    const d = delayOf(b);
    if (d == null) return 'unknown';
    return `d${maxDelay > 0 ? Math.min(LEVELS - 1, Math.floor((d / maxDelay) * LEVELS)) : 0}`;
  };
  const toneColor = (k: string) => (k === 'ok' ? 'var(--series-1)' : k === 'lost' ? 'var(--bad)' : k === 'unknown' ? 'var(--muted)' : `color-mix(in srgb, var(--series-1) ${100 - (Number(k.slice(1)) * 100) / (LEVELS - 1)}%, var(--bad))`);
  const levels = Array.from({ length: LEVELS }, (_, i) => `d${i}`);
  // 3 min 20 s: a lag in time under an hour to the second, above it the usual duration
  const span = (s: number) => {
    const n = Math.max(0, Math.round(s));
    if (n < 60) return `${n} s`;
    if (n >= 3600) return duration(n * 1000);
    return `${Math.floor(n / 60)} min${n % 60 ? ` ${n % 60} s` : ''}`;
  };
  const said = (b: MatrixBubble) => {
    const g = layout.groups[b.g]?.full ?? '';
    const tp = layout.topics[b.t]?.full ?? '';
    let time = '';
    if (byTime) {
      const d = delayOf(b);
      time = ` · ${d == null ? t('dashboard.matrix.delayUnknown') : `${t('dashboard.matrix.delay')} ${span(d)}`}`;
    }
    return `${t('dashboard.matrix.group')} ${g} · ${t('dashboard.matrix.topic')} ${tp} · ${t('dashboard.matrix.lag')} ${rate(b.lag)}${time} · ${b.lost ? t('dashboard.matrix.lost') : t('dashboard.matrix.safe')}`;
  };
  const footY = $derived(h - 4);
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-matrix" data-form={block.form} data-id={block.id}>
  {#if layout.empty}
    <p class="muted" data-testid="dashboard-matrix-empty">{t('dashboard.matrix.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.matrix')}>
      <defs>
        <radialGradient id="{uid}-ok" cx="35%" cy="30%" r="75%">
          <stop offset="0" style="stop-color: color-mix(in srgb, var(--series-1) 55%, white)" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--series-1) 90%, var(--surface))" />
        </radialGradient>
        {#each ['lost', 'unknown', ...levels] as k (k)}
          <radialGradient id="{uid}-{k}" cx="35%" cy="30%" r="75%">
            <stop offset="0" style="stop-color: color-mix(in srgb, {toneColor(k)} 55%, white)" />
            <stop offset="1" style="stop-color: color-mix(in srgb, {toneColor(k)} 90%, var(--surface))" />
          </radialGradient>
        {/each}
      </defs>
      {#each layout.topics as tp, i (i)}
        <text class="head" transform="translate({tp.x} {tp.y}) rotate(-45)" data-testid="dashboard-matrix-topic"><title>{tp.full}</title>{tp.text}</text>
      {/each}
      {#each rows as r (r.i)}
        <a href={r.href} aria-label={r.full} data-testid="dashboard-matrix-row" data-group={r.full}>
          <rect class="band" x="0" y={r.y - layout.rowH / 2} width={w} height={layout.rowH} fill="transparent" />
          {#if r.shown}<text class="name" x={r.x} y={r.y + 4} text-anchor="end"><title>{r.full}</title>{r.text}</text>{/if}
          {#each r.bubbles as b (b.t)}
            <circle
              class="bubble"
              cx={b.cx}
              cy={b.cy}
              r={b.r}
              fill={b.ring ? 'none' : `url(#${uid}-${tone(b)})`}
              style={b.ring ? `stroke: ${toneColor(tone(b))}; stroke-width: 1.6` : byTime && b.lost ? 'stroke: var(--bad); stroke-width: 2' : undefined}
              role="img"
              data-testid="dashboard-matrix-bubble"
              data-g={b.g}
              data-t={b.t}
              data-lost={b.lost ? '1' : undefined}
              aria-label={said(b)}
              onpointerenter={(e) => showTip(e.currentTarget, said(b))}
              onpointerleave={(e) => hideTip(e.currentTarget)}
            />
          {/each}
        </a>
      {/each}
      {#if layout.moreGroups > 0}
        <text class="more" x="4" y={footY} data-testid="dashboard-matrix-more-groups">{t('dashboard.matrix.moreGroups', { n: layout.moreGroups })}</text>
      {/if}
      {#if layout.moreTopics > 0}
        <text class="more" x={w - 4} y={footY} text-anchor="end" data-testid="dashboard-matrix-more-topics">{t('dashboard.matrix.moreTopics', { n: layout.moreTopics })}</text>
      {/if}
    </svg>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  text {
    fill: var(--text);
    font-size: var(--t1);
  }
  .head,
  .more {
    fill: var(--muted);
  }
  a {
    cursor: pointer;
    outline: none;
  }
  a:hover .band,
  a:focus-visible .band {
    fill: color-mix(in srgb, var(--series-1) 8%, transparent);
  }
  .bubble:hover {
    stroke: var(--text);
    stroke-width: 1.2;
  }
</style>
