<script lang="ts">
  // The flow of an answer: the topics that feed an object (a broker's leaders, a group's lag) as curved
  // bands, each as thick as its share of the total, flowing into a block that carries the total. The
  // thickness is the share, with no floor but one pixel; the rest of the topics is one grey band.
  import { internal } from '../lib/assistant.svelte';
  import { short, unitWord, value, type Chart } from '../lib/chart';
  import { t, tn } from '../lib/i18n';

  let { chart }: { chart: Chart } = $props();

  const W = 340;
  const src = 150; // where the bands leave, after the labels
  const dst = 252; // where they enter the block
  const top = 8;
  const span = 80; // height of the block
  const gap = 6; // between two bands where they leave
  const row = 14; // what a label needs
  const colors = ['var(--accent)', 'var(--accent-2)', 'var(--ok)', 'var(--series-3)', 'var(--series-4)'];
  const cut = (s: string, n: number) => (s.length > n ? `${s.slice(0, Math.max(n - 1, 1))}…` : s);

  const unit = $derived(unitWord(chart.unit));
  // The object as it is named on its screen: a broker is known by its number alone.
  const target = $derived(chart.measure === 'leaders_by_topic' ? `broker ${chart.object ?? ''}` : (chart.object ?? ''));
  const total = $derived(chart.total ?? 0);
  const geo = $derived.by(() => {
    const items = (chart.items ?? []).map((it, i) => ({ name: it.label, v: it.value, link: it.link, color: colors[i % colors.length] }));
    const sum = items.reduce((s, b) => s + b.v, 0);
    const rest = total - sum;
    const base = Math.max(total, sum);
    const more = chart.others ?? 0;
    if (more > 0) items.push({ name: tn('chart.flow.others', more), v: Math.max(rest, 0), link: undefined, color: 'var(--muted)' });
    const hs = items.map((b) => (base > 0 ? Math.max((b.v / base) * span, 1) : 1));
    // Where they leave, the bands stand apart, each in a row as tall as its label; where they arrive, they pile up.
    let l = top;
    const rows = hs.map((h) => {
      const y = l + (Math.max(h, row) - h) / 2;
      l += Math.max(h, row) + gap;
      return y;
    });
    const H = Math.max(top * 2 + span, l - gap + top);
    const by = (H - span) / 2;
    let r = by;
    const out = items.map((b, i) => {
      const o = { ...b, l0: rows[i], r0: r, h: hs[i], ly: rows[i] + hs[i] / 2 + 4 };
      r += hs[i];
      return o;
    });
    return { out, H, by };
  });
  const bands = $derived(geo.out);
  const H = $derived(geo.H);
  const by = $derived(geo.by);
  const mx = (src + dst) / 2;
  const d = (b: { l0: number; r0: number; h: number }) =>
    `M${src},${b.l0} C${mx},${b.l0} ${mx},${b.r0} ${dst},${b.r0} L${dst},${b.r0 + b.h} C${mx},${b.r0 + b.h} ${mx},${b.l0 + b.h} ${src},${b.l0 + b.h} Z`;
</script>

<svg class="flow" viewBox="0 0 {W} {H}" data-testid="answer-flow" role="group" aria-label={t('chart.flow.label', { value: value(total, chart.unit), unit, target })}>
  {#each bands as b, i (i)}
    {@const go = b.link ? internal(b.link) : null}
    {@const amount = value(b.v, chart.unit)}
    {#snippet band()}
      <path d={d(b)} fill={b.color} opacity=".6" />
      <text x={src - 6} y={b.ly} text-anchor="end"><title>{b.name} · {amount}</title>{cut(b.name, Math.max(22 - amount.length - 3, 6))} · {amount}</text>
    {/snippet}
    {#if go}
      <a href={go} class="band" aria-label={t('chart.flow.band', { name: b.name, value: amount, unit })} data-testid="flow-band">{@render band()}</a>
    {:else}
      <g class="band" role="img" aria-label={t('chart.flow.band', { name: b.name, value: amount, unit })} data-testid="flow-band">{@render band()}</g>
    {/if}
  {/each}
  <rect x={dst} y={by} width="12" height={span} rx="3" fill="var(--text)" opacity=".8" />
  <text class="big" x={dst + 18} y={by + 36}>{short(total, chart.unit)}</text>
  <text class="sm" x={dst + 18} y={by + 52}>{unit}</text>
  <text class="sm" x={dst + 18} y={by + 67}><title>{target}</title>{cut(target, 11)}</text>
</svg>

<style>
  .flow {
    display: block;
    width: 100%;
    height: auto;
    margin-top: var(--s1);
  }
  text {
    font-family: var(--font);
    font-size: var(--t1);
    fill: var(--text);
    font-variant-numeric: tabular-nums;
  }
  .big {
    font-size: var(--t4);
    font-weight: 600;
  }
  .sm {
    fill: var(--muted);
  }
  a.band:hover text,
  a.band:focus-visible text {
    fill: var(--accent);
    text-decoration: underline;
  }
  a.band:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
</style>
