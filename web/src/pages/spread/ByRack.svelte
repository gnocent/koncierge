<script module lang="ts">
  export const rackHeight = (racks: number) => 62 + racks * 150;
</script>

<script lang="ts">
  // The racks against one another: what their brokers add up to, or the share the server gives them; a dashed line says the usual.
  import Zone from '../../components/group/draw/Zone.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { num, times } from '../../lib/format';
  import { rackTint, tint, TINTS } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { faint, floored, type Col, type Column, type RackFacts } from './facts';
  import type { LotGroup } from '../../lib/api/home';

  interface Props {
    facts: RackFacts;
    w: number;
    h: number;
    say: (m: Column, v: number | undefined) => string;
    rackHref: (rack: string) => string;
  }

  let { facts, w, h, say, rackHref }: Props = $props();

  const TOP = 62;
  const GAP = 10;
  const x0 = 140;
  const cw = $derived((w - 14 - x0) / facts.cols.length);
  const rowH = $derived(Math.max(140, (h - TOP - GAP * (facts.rows.length - 1) - 2) / Math.max(1, facts.rows.length)));
  const names = $derived(facts.rows.map((r) => r.name));
  const bw = $derived(Math.max(20, cw - 40));
  const tall = $derived(rowH - 60);
  const told = (r: LotGroup, c: Col) => {
    const cell = r.cells[c.id];
    const what = t(`spreadScreen.col.${c.id}`).toLowerCase();
    const words = t('spreadScreen.rackCell', { rack: r.name, what, v: cell ? atLeast(r, c, say(c.id, cell.value)) : t('spreadScreen.notRead') });
    const missing = r.partial?.[c.id];
    return missing ? `${words} (${tn('spreadScreen.partial', missing)})` : words;
  };
  const atLeast = (r: LotGroup, c: Col, v: string) => (floored(c.id, r.cells[c.id], r.partial?.[c.id]) ? t('spreadScreen.floor', { v }) : v);
  const word = (r: LotGroup, c: Col) => {
    const cell = r.cells[c.id]!;
    const v = atLeast(r, c, say(c.id, cell.value));
    return cell.out === 'over' && cell.times !== undefined && cell.times >= 2 && !faint(c.id, c.measure?.median) ? `${v}, ×${num(Math.floor(cell.times))}` : cell.out === 'under' && cell.times && cell.value && !faint(c.id, cell.value) ? `${v}, ÷${times(1 / cell.times).slice(1)}` : v;
  };
</script>

<text class="m" x="14" y="41" font-size="13">{t('spreadScreen.usual')}</text>
{#each facts.cols as c, k (c.id)}
  <g font-size="13" data-testid="spread-head-{c.id}">
    <text class="b" x={x0 + k * cw} y="22">{t(`spreadScreen.col.${c.id}`)}</text>
    <text class="m" x={x0 + k * cw} y="41">{say(c.id, c.measure?.median)}</text>
  </g>
{/each}

{#each facts.rows as r, i (r.name)}
  {@const y = TOP + i * (rowH + GAP)}
  {@const base = y + rowH - 30}
  <g data-testid="spread-rack-{r.name}" font-size="13">
    <Zone x={4} {y} w={w - 8} h={rowH} tint={rackTint(r.name, names)} icon="rack" />
    <a href={rackHref(r.name)} data-testid="spread-open-rack-{r.name}" use:tip={r.name}><text class="b link" x="38" y={y + 21}>{fitMiddle(r.name, x0 - 60, '600 13px sans-serif')} ↗</text></a>
    <text class="m" x="18" y={y + 46}>{tn('spreadScreen.brokers', r.brokers.length)}</text>
    {#each facts.cols as c, k (c.id)}
      {@const x = x0 + k * cw}
      {@const cell = r.cells[c.id]}
      <g use:tip={told(r, c)} data-out={cell?.out ?? ''}>
        {#if !cell}
          <rect x={x} y={y + 30} width={bw} height={tall} rx="4" fill="url(#gd-missing)" />
          <text class="m" {x} y={base + 20}>{t('spreadScreen.notRead')}</text>
        {:else}
          {@const bh = Math.max(2, (cell.value / c.most) * tall)}
          {@const out = cell.out === 'over' ? (cell.level === 'bad' ? 'bad' : 'warn') : cell.out === 'under' ? 'plain' : null}
          {@const paint = out ?? rackTint(r.name, names)}
          <rect {x} y={base - bh} width={bw} height={bh} rx="4" fill={tint(paint, 'chip')} stroke={TINTS[paint]} stroke-width="1.2" />
          {#if c.measure?.median !== undefined}
            {@const uy = base - (c.measure.median / c.most) * tall}
            <path class="usual" d="M{x - 5} {uy}H{x + bw + 5}" />
          {/if}
          <text class={out === 'bad' ? 'b bad' : out === 'warn' ? 'b warn' : out ? 'b m' : ''} {x} y={base + 20}>{word(r, c)}</text>
        {/if}
      </g>
    {/each}
  </g>
{/each}

<style>
  .link {
    fill: var(--accent);
  }
  .usual {
    stroke: var(--text);
    stroke-width: 1.4;
    stroke-dasharray: 3 3;
  }
</style>
