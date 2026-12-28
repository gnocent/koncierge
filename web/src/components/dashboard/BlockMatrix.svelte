<script lang="ts">
  // The body of a block of the form matrix: a row per consumer group, a column per topic, a bubble per pair whose area is the lag (a ring for
  // no lag, red when messages went unread). Bubbles are radial gradients, never flat. A click on a row opens the page of the group. The layout
  // is dashboardMatrix.ts.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { layoutMatrix, type MatrixBubble } from '../../lib/dashboardMatrix';
  import { objectPath } from '../../lib/dashboardPage';
  import { duration, rate } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { hideTip, showTip, tip as bubble } from '../../lib/tip';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `mx${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);

  const layout = $derived(layoutMatrix(data.matrix, { w, h }));
  const cluster = $derived(block.clusters[0] ?? '');
  const rows = $derived(layout.groups.map((g, i) => ({ ...g, i, href: objectPath(cluster, 'group', g.full), bubbles: layout.bubbles.filter((b) => b.g === i) })));
  // The colour says the time behind: amber from a minute, red from five or when messages are being lost. Up to date is a small grey dot.
  const byTime = $derived(data.matrix?.measure === 'group_topic_delay');
  const delays = $derived(new Map((data.matrix?.pairs ?? []).map((p) => [`${p.g}/${p.t}`, p.delay ?? null])));
  const delayOf = (b: MatrixBubble) => delays.get(`${b.g}/${b.t}`) ?? null;
  type Tone = 'done' | 'plain' | 'warn' | 'bad' | 'unknown';
  const tone = (b: MatrixBubble): Tone => {
    if (b.lost) return 'bad';
    if (b.ring) return 'done';
    const d = byTime ? delayOf(b) : null;
    if (byTime && d == null) return 'unknown';
    return d != null && d >= 300 ? 'bad' : d != null && d >= 60 ? 'warn' : 'plain';
  };
  const KEYS = $derived(byTime ? (['done', 'plain', 'warn', 'bad'] as const) : (['done', 'plain', 'bad'] as const));
  /** On a phone the thresholds alone: the four words do not fit on their line. */
  const keyWord = (k: (typeof KEYS)[number]) => (k === 'done' ? t('dashboard.matrix.key.done') : byTime && w < 400 ? t(`dashboard.matrix.short.${k}`) : t(`dashboard.matrix.key.${k === 'plain' && !byTime ? 'waiting' : k}`));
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
  // The time behind, written from a minute on beside its bubble: to its right, or to its left against the edge.
  const written = (b: MatrixBubble) => {
    const d = byTime ? delayOf(b) : null;
    if (d == null || d < 60) return null;
    const n = Math.round(d);
    const text = n >= 3600 ? duration(n * 1000) : `${Math.floor(n / 60)} min`;
    const left = b.cx + b.r + 4 + text.length * 7 > w;
    return { text, x: left ? b.cx - b.r - 4 : b.cx + b.r + 4, end: left };
  };
  const gridRight = $derived(Math.max(0, ...layout.topics.map((tp) => tp.x)));
  const gridBottom = $derived(Math.max(0, ...layout.groups.map((g) => g.y)));
  const moreY = $derived(layout.legend ? h - 18 : h - 4);
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-matrix" data-form={block.form} data-id={block.id}>
  {#if layout.empty}
    <p class="muted" data-testid="dashboard-matrix-empty">{t('dashboard.matrix.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.matrix')}>
      {#each layout.topics as tp, i (i)}
        <line class="guide" x1={tp.x} x2={tp.x} y1={tp.y + 2} y2={gridBottom} />
        <text class="head" transform="translate({tp.x} {tp.y}) rotate({layout.level ? 0 : -45})" text-anchor={layout.level ? 'middle' : 'start'} data-testid="dashboard-matrix-topic"><title>{tp.full}</title>{tp.text}</text>
      {/each}
      {#each rows as r (r.i)}
        <a href={r.href} aria-label={r.full} data-testid="dashboard-matrix-row" data-group={r.full}>
          <rect class="band" x="0" y={r.y - layout.rowH / 2} width={w} height={layout.rowH} fill="transparent" />
          <line class="guide" x1={r.x + 4} x2={gridRight} y1={r.y} y2={r.y} />
          {#if r.shown}<text class="name" x={r.x} y={r.y + 4} text-anchor="end"><title>{r.full}</title>{r.text}</text>{/if}
          {#each r.bubbles as b (b.t)}
            <circle
              class="bubble {tone(b)}"
              cx={b.cx}
              cy={b.cy}
              r={b.r}
              role="img"
              data-testid="dashboard-matrix-bubble"
              data-g={b.g}
              data-t={b.t}
              data-lost={b.lost ? '1' : undefined}
              aria-label={said(b)}
              onpointerenter={(e) => showTip(e.currentTarget, said(b))}
              onpointerleave={(e) => hideTip(e.currentTarget)}
            />
            {@const tm = written(b)}
            {#if tm}<text class="time {tone(b)}" x={tm.x} y={b.cy + 4} text-anchor={tm.end ? 'end' : 'start'}>{tm.text}</text>{/if}
          {/each}
        </a>
      {/each}
      {#if layout.moreGroups > 0}
        <text class="more" x="4" y={moreY} data-testid="dashboard-matrix-more-groups">{t('dashboard.matrix.moreGroups', { n: layout.moreGroups })}</text>
      {/if}
      {#if layout.moreTopics > 0}
        <text class="more" x={w - 4} y={moreY} text-anchor="end" data-testid="dashboard-matrix-more-topics">{t('dashboard.matrix.moreTopics', { n: layout.moreTopics })}</text>
      {/if}
    </svg>
    {#if layout.legend}
      <div class="legend" data-testid="dashboard-matrix-legend" use:bubble={t('dashboard.matrix.legend')}>
        {#each KEYS as k (k)}<i class={k}></i><span>{keyWord(k)}</span>{/each}
        <span class="size">{t('dashboard.matrix.legend')}</span>
      </div>
    {/if}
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
  .guide {
    stroke: var(--border);
    stroke-opacity: 0.6;
  }
  .time {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
  }
  .time.warn {
    fill: var(--warn-ink);
  }
  .time.bad {
    fill: var(--bad-ink);
  }
  .bubble {
    fill: var(--rack-n);
    fill-opacity: 0.75;
    stroke: var(--rack-n);
  }
  .bubble.done {
    fill: var(--muted);
    stroke: none;
  }
  .bubble.warn {
    fill: var(--warn);
    stroke: var(--warn);
  }
  .bubble.bad {
    fill: var(--bad);
    stroke: var(--bad);
  }
  .bubble.unknown {
    fill: transparent;
    stroke: var(--muted);
    stroke-dasharray: 2 2;
  }
  .legend {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    display: flex;
    /* One line, whatever the global `.legend` says: the last words shorten. */
    flex-wrap: nowrap;
    margin: 0;
    align-items: center;
    gap: var(--s1);
    height: 16px;
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
    overflow: hidden;
  }
  .legend i {
    flex: none;
    width: 9px;
    height: 9px;
    margin-left: var(--s2);
    border-radius: 50%;
    background: var(--rack-n);
  }
  .legend i.done {
    width: 5px;
    height: 5px;
    background: var(--muted);
  }
  .legend i.warn {
    background: var(--warn);
  }
  .legend i.bad {
    background: var(--bad);
  }
  .legend span {
    flex: none;
  }
  .legend .size {
    flex: 0 1 auto;
    min-width: 0;
    margin-left: auto;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .bubble:hover {
    stroke: var(--text);
    stroke-width: 1.2;
  }
</style>
