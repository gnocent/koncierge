<script lang="ts">
  // VP-12 (v34 P6 w7): « Déplacements », the replicas that went from a broker to another between the two dates, as a sankey of two columns:
  // the broker of before on the left, the broker of after on the right; a ribbon is as thick as the replicas that went that way. A replica added
  // or removed with no counterpart stands under « no broker ». A ribbon that leaves a broker gone is drawn in red and dashed, and told in words.
  // Presentation only: the parent gives the moves of `api.diff`; a click on a broker asks the parent to open its sheet.
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { DiffMove } from '../../lib/api';
  import { tip } from '../../lib/tip';

  let { moves, gone = [], open = null, onopen }: { moves: DiffMove[]; gone?: number[]; open?: number | null; onopen?: (id: number) => void } = $props();

  const ROW = 44;
  const NODE = 150;
  const W = 600;
  const sources = $derived([...new Set(moves.map((m) => m.from))].sort((a, b) => (a < 0 ? 1 : b < 0 ? -1 : a - b)));
  const targets = $derived([...new Set(moves.map((m) => m.to))].sort((a, b) => (a < 0 ? 1 : b < 0 ? -1 : a - b)));
  const height = $derived(Math.max(sources.length, targets.length) * ROW);
  const top = (list: number[], id: number) => (height - list.length * ROW) / 2 + list.indexOf(id) * ROW;
  const widest = $derived(Math.max(1, ...moves.map((m) => m.count)));
  const total = (side: 'from' | 'to', id: number) => moves.filter((m) => m[side] === id).reduce((n, m) => n + m.count, 0);
  const name = (id: number) => (id < 0 ? t('compare.flow.none') : t('compare.flow.broker', { id }));
  const path = (m: DiffMove) => {
    const y1 = top(sources, m.from) + ROW / 2;
    const y2 = top(targets, m.to) + ROW / 2;
    const x1 = NODE;
    const x2 = W - NODE;
    const mid = (x1 + x2) / 2;
    return `M${x1},${y1} C${mid},${y1} ${mid},${y2} ${x2},${y2}`;
  };
  const bubble = (m: DiffMove) => t('compare.flow.tip', { n: num(m.count), from: name(m.from), to: name(m.to) });
</script>

<div class="flow" data-testid="compare-flow">
  <div class="cols"><span>{t('compare.flow.before')}</span><span>{t('compare.flow.after')}</span></div>
  <svg viewBox="0 0 {W} {height}" width="100%" role="group" aria-label={t('compare.moves')}>
    {#each moves as m (`${m.from}:${m.to}`)}
      <g class="ribbon" class:gone={gone.includes(m.from)} data-from={m.from} data-to={m.to} data-count={m.count} use:tip={bubble(m)} data-testid={`compare-move-${m.from}-${m.to}`}>
        <path d={path(m)} stroke-width={3 + (m.count / widest) * 14} fill="none" />
      </g>
    {/each}
    {#each [sources, targets] as list, side}
      {#each list as id (id)}
        <g transform="translate({side ? W - NODE : 0},{top(list, id)})">
          <foreignObject width={NODE} height={ROW}>
            <button type="button" class="node" class:on={open === id} class:gone={side === 0 && gone.includes(id)} disabled={id < 0} aria-pressed={open === id} onclick={() => onopen?.(id)} data-testid={`compare-flow-${side ? 'to' : 'from'}-${id}`}>
              <b>{name(id)}</b>
              <span>{t(side ? 'compare.flow.in' : 'compare.flow.out', { n: num(total(side ? 'to' : 'from', id)) })}{side === 0 && gone.includes(id) ? ` · ${t('compare.b.left')}` : ''}</span>
            </button>
          </foreignObject>
        </g>
      {/each}
    {/each}
  </svg>
  <p class="legend muted">{t('compare.flow.legend')}</p>
</div>

<style>
  .cols {
    display: flex;
    justify-content: space-between;
    margin-bottom: var(--s2);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .ribbon path {
    stroke: color-mix(in srgb, var(--role-moving) 55%, transparent);
  }
  .ribbon.gone path {
    stroke: var(--bad);
    stroke-dasharray: 6 4;
  }
  .node {
    display: flex;
    flex-direction: column;
    justify-content: center;
    width: 100%;
    height: calc(100% - 8px);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: inherit;
    font-family: inherit;
    font-size: var(--t2);
    text-align: left;
    cursor: pointer;
  }
  .node:disabled {
    cursor: default;
    border-style: dashed;
  }
  .node.on {
    border-color: var(--accent);
  }
  .node.gone {
    border-color: var(--bad);
  }
  .node span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
</style>
