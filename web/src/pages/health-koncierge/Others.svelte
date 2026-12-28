<script lang="ts">
  // The clusters that have no line of their own, a box each: its name and its six sources as small squares.
  import { fitEnd } from '../../lib/fitText';
  import { t, tk, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { BOX, boxes, outside, readInTime, SOURCES, type ClusterRow, type Columns, type Say } from './shape';

  let { rest, at, y, say, down, onpick }: { rest: ClusterRow[]; down: boolean; at: Columns; y: number; say: Say; onpick: (cluster: string) => void } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const cols = $derived(boxes(rest.length, at.large).cols);
  const w = $derived((at.DAY - at.A - 6 * (cols - 1)) / cols);
  const sum = $derived(rest.reduce((a, r) => a + (r.perDay ?? 0), 0));
  const well = $derived(!down && readInTime(rest));
</script>

<path class="sep" d="M{at.A} {y}H{at.DAY}" />
<text class="b" x={at.A} y={y + 19}>{well ? tn('kb.others', rest.length) : tn('kb.clusters', rest.length)}</text>
<text class="m" x={at.DAY} y={y + 19} text-anchor="end">{say.size(sum)}</text>
{#each rest as r, i (r.c.id)}
  {@const x = at.A + (i % cols) * (w + 6)}
  {@const by = y + 28 + Math.floor(i / cols) * (BOX + 6)}
  <g class="pick" role="button" tabindex="0" onclick={() => onpick(r.c.id)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick(r.c.id))} data-testid={`health-card-${r.c.id}`} use:tip={t('kb.row.day', { name: r.c.name, size: r.perDay === null ? '—' : say.size(r.perDay) })}>
    <rect class="box {r.worst}" {x} y={by} width={w} height={BOX} rx="7" />
    <text x={x + 9} y={by + BOX / 2 + 4.5}>{fitEnd(r.c.name.replace(/^kafka-/, ''), w - 70, `13px ${family}`)}</text>
    {#each SOURCES as s, q (s)}
      {@const c = r.c.cells.find((z) => z.source === s)}
      {#if c}
        <rect class="square {outside(c) ? c.level : c.state === 'ok' && c.level === 'ok' && !down ? 'ok' : 'off'}" x={x + w - 57 + q * 8.5} y={by + BOX / 2 - 5} width="6.5" height="10" rx="2"><title>{tk(`kh.source.${s}`)}</title></rect>
      {/if}
    {/each}
  </g>
{/each}

<style>
  text {
    fill: var(--text);
    font-size: var(--t2);
  }
  .m {
    fill: var(--muted);
  }
  .b {
    font-weight: 600;
  }
  .pick {
    cursor: pointer;
  }
  .sep {
    stroke: var(--border);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.warn,
  .square.warn {
    stroke: var(--warn);
  }
  .box.bad,
  .square.bad {
    stroke: var(--bad);
  }
  .square.ok {
    fill: url(#kb-calm);
    stroke: var(--ok);
  }
  .square.warn {
    fill: url(#kb-warn);
  }
  .square.bad {
    fill: url(#kb-bad);
  }
  .square.off {
    fill: transparent;
    stroke: var(--border-strong);
    stroke-dasharray: 2 1.5;
  }
</style>
