<script lang="ts">
  // The gaps as bars (v34 P5c q7): one line per broker or per rack, the bar starts from the mean (to the left below it, to the right above it), the pale band
  // is the ± 25 % of the tolerance, orange from 25 %, red from 50 % (the thresholds of the code). The value and the gap are also said in text.
  import { t, tn } from '../../lib/i18n';
  import type { SpreadRow } from '../../lib/brokerSpread';
  import { gapBars } from '../../lib/physique/spread';
  import { tip } from '../../lib/tip';

  let {
    rows,
    by,
    fmt,
    label,
    href,
    evoHref,
    onopen,
    openId,
  }: {
    rows: SpreadRow[];
    by: 'broker' | 'rack';
    fmt: (v: number) => string;
    label: (r: SpreadRow) => string;
    href: (r: SpreadRow) => string | null;
    evoHref: string;
    /** A click on the label of a broker opens its card; without it the label stays the link of v33. */
    onopen?: (id: number) => void;
    openId?: number | null;
  } = $props();

  const bars = $derived(new Map(gapBars(rows).map((b) => [b.key, b])));
  const gapText = (g: number | null) => (g === null ? '—' : `${g > 0 ? '+' : g < 0 ? '−' : ''}${Math.abs(Math.round(g * 100))} %`);
  const click = (e: MouseEvent, r: SpreadRow) => {
    if (!onopen || r.id === undefined || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onopen(r.id);
  };
</script>

<div class="sb h"><span>{by === 'rack' ? t('spread.col.rack') : t('spread.col.broker')}</span><span>{t('phys.spread.bars.col')}</span><span class="v">{t('spread.col.value')}</span><span class="v">{t('spread.col.gap')}</span><span class="x"></span></div>
{#each rows as r (r.key)}
  {@const to = href(r)}
  {@const bar = bars.get(r.key)}
  <div class="sb" class:off={!r.online || r.value === null} class:open={openId !== undefined && openId !== null && r.id === openId} data-testid="spread-row" data-key={r.key} data-gap={r.gap === null ? '' : r.gap.toFixed(4)} data-level={bar?.level}>
    <span>{#if to}<a href={to} onclick={(e) => click(e, r)} data-menu-node={onopen && r.id !== undefined ? `b:${r.id}` : undefined} data-testid="spread-open">{label(r)}</a>{:else}{label(r)}{/if}</span>
    <span class="t" aria-hidden="true">
      <b class="band"></b>
      {#if bar && bar.side}<i class="{bar.side} {bar.level}" style:width="{bar.width * 50}%"></i>{/if}
      <s></s>
    </span>
    <span class="v">{#if !r.online}{t('spread.lost')}{:else if r.value === null}{t('spread.noFigure')}{:else}{#if r.missing}{t('spread.atLeast', { v: fmt(r.value) })}{:else}{r.estimated ? '≈ ' : ''}{fmt(r.value)}{/if}{/if}</span>
    <span class="v" data-testid="spread-gap" use:tip={r.missing ? tn('spread.partial', r.missing) : ''}>{gapText(r.gap)}</span>
    <span class="x">{#if r.online}<a href={evoHref} use:tip={t('spread.evolution')} data-testid="spread-evolution">↗</a>{/if}</span>
  </div>
{/each}
<p class="muted small" data-testid="spread-legend">{t('phys.spread.legend')}</p>

<style>
  .sb {
    display: grid;
    grid-template-columns: 8.5rem minmax(0, 1fr) 7rem 5.5rem 2rem;
    gap: var(--s1) var(--s2);
    align-items: center;
    font-size: var(--t2);
    padding: var(--s1) 0;
  }
  .sb.h {
    font-size: var(--t1);
    color: var(--muted);
    border-bottom: 1px solid var(--border);
  }
  .sb.open {
    background: var(--layer);
  }
  .t {
    position: relative;
    height: 12px;
    background: var(--well, var(--border));
    border-radius: var(--r1);
  }
  .t .band {
    position: absolute;
    inset: 0 auto 0 37.5%;
    width: 25%;
    background: color-mix(in srgb, var(--muted) 22%, transparent);
  }
  .t i {
    position: absolute;
    top: 0;
    bottom: 0;
    border-radius: var(--r1);
    background: var(--series-1, var(--accent));
  }
  .t i.over {
    left: 50%;
  }
  .t i.under {
    right: 50%;
  }
  .t i.warm {
    background: var(--warn);
  }
  .t i.hot {
    background: var(--bad);
  }
  .t s {
    position: absolute;
    top: -3px;
    bottom: -3px;
    left: 50%;
    width: 0;
    border-left: 2px dashed var(--muted);
  }
  .v {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .sb.off {
    opacity: 0.65;
  }
  .small {
    font-size: var(--t1);
  }
  @media (max-width: 640px) {
    .sb {
      grid-template-columns: 6rem minmax(0, 1fr) 5.5rem 4.5rem;
    }
    .sb > .x {
      display: none;
    }
  }
</style>
