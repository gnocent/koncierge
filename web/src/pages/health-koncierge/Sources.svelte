<script lang="ts">
  // The clusters, one line each, with their six sources: the age of the last reading, how far it is from its limit, and under
  // the line why a source is not in time. Green is only for what was read and found in time.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitEnd, textWidth } from '../../lib/fitText';
  import { cellBubble } from '../../lib/healthText';
  import { t, tk } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { HealthCell, HealthSource } from '../../lib/api/platform';
  import { cellGauge, cellText, SOURCES, type Cause, type ClusterRow, type Columns, type lines, type Say } from './shape';

  let { all, causes, at, placed, say, down, crowd, read, onpick }: { all: ClusterRow[]; causes: Cause[][]; at: Columns; placed: ReturnType<typeof lines>; say: Say; down: boolean; crowd: boolean; read?: { id: string; source?: HealthSource }; onpick: (cluster: string, source?: HealthSource) => void } = $props();

  const keyed = (go: () => void) => (e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    go();
  };

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const bold = `600 13px ${family}`;
  // The narrowest drawing keeps its room for the names.
  const icon = $derived(at.S0 - at.A >= 160 ? 22 : 0);
  const colX = (i: number) => at.S0 + i * at.SW;
  const mid = (i: number) => colX(i) + (at.SW - 7) / 2;
  // A server that no longer answers leaves its last drawing, without green.
  const look = (c: HealthCell, quiet: boolean) => (quiet ? (c.state === 'never' ? 'wait' : 'off') : c.level === 'warn' || c.level === 'bad' ? c.level : c.level === 'ok' && !down ? 'ok' : 'wait');
  const causeW = (s: string) => textWidth(s, `13px ${family}`) + 20;
</script>

<defs>
  <linearGradient id="kb-calm" x1="0" x2="0" y1="0" y2="1">
    <stop offset="0" style="stop-color: color-mix(in srgb, var(--ok) 6%, var(--surface))" />
    <stop offset="1" style="stop-color: color-mix(in srgb, var(--ok) 22%, var(--surface))" />
  </linearGradient>
  {#each ['warn', 'bad'] as tone (tone)}
    <linearGradient id="kb-{tone}" x1="0" x2="0" y1="0" y2="1">
      <stop offset="0" style="stop-color: color-mix(in srgb, var(--{tone}) 5%, var(--surface))" />
      <stop offset="1" style="stop-color: color-mix(in srgb, var(--{tone}) 17%, var(--surface))" />
    </linearGradient>
  {/each}
</defs>

{#each SOURCES as s, i (s)}
  <text class="m small" x={mid(i)} y="24" text-anchor="middle">{tk(`kb.col.${s}`)}<title>{tk(`kh.source.${s}`)}</title></text>
{/each}
{#if !crowd}<text class="m" x={at.A} y="24">{t('kb.col.cluster')}</text>{/if}
<text class="m" x={at.DAY} y="24" text-anchor="end">{t('kb.col.day')}</text>

{#each all as r, n (r.c.id)}
  {@const y = placed.tops[n]}
  {@const cy = y + placed.base / 2}
  <g data-testid={`health-row-${r.c.id}`}>
    {#if n}<path class="sep" d="M{at.A} {y}H{at.DAY}" />{/if}
    {#if icon}<DrawPicto name="cluster" x={at.A} y={cy - 8} />{/if}
    <text class="b pick" x={at.A + icon} y={cy + 4.5} role="button" tabindex="0" onclick={() => onpick(r.c.id)} onkeydown={keyed(() => onpick(r.c.id))}>{fitEnd(r.c.name, at.S0 - at.A - 8 - icon, bold)}<title>{r.c.name} ({r.c.id})</title></text>
    {#each SOURCES as s, i (s)}
      {@const c = r.c.cells.find((x) => x.source === s)}
      {#if c}
        {@const said = cellText(c, say)}
        {@const gauge = placed.cell > 21 && !said.quiet ? cellGauge(c) : null}
        {@const tone = look(c, said.quiet)}
        {@const x = colX(i)}
        {@const top = cy - placed.cell / 2}
        {@const w = at.SW - 7}
        <g class="pick" role="button" tabindex="0" aria-label={cellBubble(r.c, c)} onclick={() => onpick(r.c.id, s)} onkeydown={keyed(() => onpick(r.c.id, s))} data-testid={`health-cell-${r.c.id}-${s}`} data-state={c.state} data-level={c.level} use:tip={[cellBubble(r.c, c), c.paced_ms && c.every_ms && c.paced_ms > c.every_ms ? t('kh.cell.paced', { every: say.age(c.paced_ms) }) : ''].filter(Boolean).join('\n')}>
          {#if read?.id === r.c.id && read.source === s}<rect class="ring" x={x - 3.5} y={top - 3.5} width={w + 7} height={placed.cell + 7} rx="9" />{/if}
          <rect class="cell {tone}" {x} y={top} width={w} height={placed.cell} rx="6" />
          {#if said.text}<text class={tone === 'warn' || tone === 'bad' ? `b ${tone}` : tone === 'ok' ? '' : 'm small'} x={x + w / 2} y={cy + (gauge ? 1.5 : 4.5)} text-anchor="middle">{said.text}</text>{/if}
          {#if gauge}
            <rect class="track" x={x + 7} y={top + placed.cell - 7} width={w - 14} height="3" rx="1.5" />
            <rect class="far {tone}" x={x + 7} y={top + placed.cell - 7} width={(w - 14) * gauge.far} height="3" rx="1.5" />
            <path class="pace" d="M{x + 7 + (w - 14) * gauge.pace} {top + placed.cell - 9}v7" />
          {/if}
        </g>
      {/if}
    {/each}
    {#each causes[n].filter((k) => k.source) as k, j (k.source)}
      {@const i = SOURCES.indexOf(k.source!)}
      {@const by = cy + placed.cell / 2 + 6}
      {@const wide = causeW(k.text)}
      <!-- Under its source; the second one gives way to the right of the first. -->
      {@const before = j ? causes[n].find((c) => c.source) : undefined}
      {@const bx = Math.min(Math.max(colX(i), before ? colX(SOURCES.indexOf(before.source!)) + causeW(before.text) + 6 : 0), at.DAY - wide)}
      <path class="stem {k.level}" d="M{mid(i)} {cy + placed.cell / 2}V{by}" />
      <rect class="cause {k.level}" x={bx} y={by} width={wide} height="21" rx="6" />
      <text x={bx + 10} y={by + 15}>{k.text}</text>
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
  .small {
    font-size: var(--t1);
  }
  .b {
    font-weight: 600;
  }
  text.warn {
    fill: var(--warn-ink);
  }
  text.bad {
    fill: var(--bad-ink);
  }
  .pick {
    cursor: pointer;
  }
  .ring {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .sep {
    stroke: var(--border);
  }
  .cell.ok {
    fill: url(#kb-calm);
    stroke: color-mix(in srgb, var(--ok) 70%, var(--surface));
  }
  .cell.warn {
    fill: url(#kb-warn);
    stroke: var(--warn);
    stroke-width: 2;
  }
  .cell.bad {
    fill: url(#kb-bad);
    stroke: var(--bad);
    stroke-width: 2;
  }
  .cell.off,
  .cell.wait {
    fill: transparent;
    stroke: var(--border-strong);
    stroke-dasharray: 3 3;
  }
  .cell.wait {
    stroke-dasharray: none;
  }
  .track {
    fill: var(--surface);
  }
  .far {
    fill: var(--muted);
  }
  .far.ok {
    fill: var(--ok);
  }
  .far.warn {
    fill: var(--warn);
  }
  .far.bad {
    fill: var(--bad);
  }
  .pace {
    stroke: var(--text);
    stroke-opacity: 0.55;
  }
  .stem {
    stroke-width: 2;
  }
  .stem.warn,
  .cause.warn {
    stroke: var(--warn);
  }
  .stem.bad,
  .cause.bad {
    stroke: var(--bad);
  }
  .cause {
    fill: var(--surface);
  }
</style>
