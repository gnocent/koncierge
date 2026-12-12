<script lang="ts">
  import { t } from '../../lib/i18n';
  import { bytes, num } from '../../lib/format';
  import type { MessageKeys } from '../../lib/api/messages';
  import { middle } from '../../lib/messages/label';

  // Figure 5: the 10 most seen keys (left, bar = share of the window) and the partitions where they are seen (right, one column each;
  // a segment is the part of what was read there that the key makes). Only the partitions of these keys are drawn, the others in one block.
  let { result }: { result: MessageKeys } = $props();

  const KEYS = 10;
  const COLS = 11;
  const STEP = 44;
  const TOP = 40;
  const X0 = 430;
  const AVAIL = 740;
  const top = $derived(result.keys.slice(0, KEYS));
  const H = $derived(Math.max(150, top.length * STEP));
  const seen = $derived.by(() => {
    const m = new Map<number, number>();
    for (const k of top) for (const p of k.partitions) m.set(p.partition, (m.get(p.partition) ?? 0) + (p.count ?? 0));
    return [...m.entries()].sort((a, b) => b[1] - a[1] || a[0] - b[0]);
  });
  const cols = $derived(seen.slice(0, COLS).map(([p]) => p));
  const hiddenPartitions = $derived(seen.length - cols.length);
  const total = $derived(result.partitions.reduce((a, p) => a + (p.offsets ?? 0), 0));
  // The partitions that none of the 10 keys is seen on, and those past the columns: one block, weighed by their offsets.
  const others = $derived(
    result.partitions.filter((p) => !cols.includes(p.partition) && p.state !== 'failed' && p.state !== 'unread').reduce((a, p) => a + (p.offsets ?? 0), 0),
  );
  const n = $derived(cols.length + (others > 0 ? 1 : 0));
  const step = $derived(AVAIL / Math.max(1, n));
  const w = $derived(Math.min(96, step * 0.78));
  const xOf = (i: number) => X0 + i * step;
  const max = $derived(Math.max(0.0001, ...top.map((k) => k.share)));
  // The weight of a partition: its offsets over those of the window, and its column is filled to that weight (the heaviest of the columns drawn fills its own).
  const weight = (p: number) => (total > 0 ? (result.partitions.find((x) => x.partition === p)?.offsets ?? 0) / total : 0);
  const heaviest = $derived(Math.max(0.0001, ...cols.map(weight)));
  const fillOf = (p: number) => (weight(p) > 0 ? Math.max(6, (weight(p) / heaviest) * H) : H);
  const colour = (share: number) => (share >= 0.25 ? 'var(--warn)' : 'var(--accent)');
  const pctOf = (x: number) => `${num(Math.round(x * 100))} %`;
  // The segment of a key in a column: stacked from the bottom, in the order of the keys.
  function segments(p: number) {
    let used = 0;
    return top.flatMap((k, i) => {
      const at = k.partitions.find((x) => x.partition === p);
      if (!at || !at.share) return [];
      const h = Math.max(3, at.share * fillOf(p));
      used += h;
      return [{ i, k, share: at.share, y: TOP + H - used, h }];
    });
  }
</script>

<svg class="flow" viewBox="0 0 1180 {TOP + H + 74}" role="img" aria-label={t('msgkeys.flow')} data-testid="keys-flow">
  <text class="cb" x="0" y="16">{t('msgkeys.flow.keys')}</text>
  <text class="cb" x={X0} y="16">{t('msgkeys.flow.partitions')}</text>
  {#each cols as p, c (p)}
    <g data-testid="keys-col" data-partition={p}>
      <rect x={xOf(c)} y={TOP} width={w} height={H} rx="10" fill="var(--layer)" stroke="var(--border)" />
      <rect x={xOf(c)} y={TOP + H - fillOf(p)} width={w} height={fillOf(p)} rx="10" fill="none" stroke="var(--muted)" stroke-dasharray="3 3" opacity=".6" data-testid="keys-fill" data-weight={weight(p)} />
      {#if weight(p) > 0}<text class="cl2" x={xOf(c) + w / 2} y={TOP + H - fillOf(p) - 6} text-anchor="middle" data-testid="keys-weight">{pctOf(weight(p))}</text>{/if}
      {#each segments(p) as s (s.i)}
        <rect x={xOf(c)} y={s.y} width={w} height={s.h} rx="5" fill={colour(s.k.share)} opacity=".5" stroke="var(--surface)" />
        <path d="M300 {TOP + s.i * STEP + 22}C{(300 + xOf(c)) / 2} {TOP + s.i * STEP + 22} {(300 + xOf(c)) / 2} {s.y + s.h / 2} {xOf(c)} {s.y + s.h / 2}" fill="none" stroke={colour(s.k.share)} stroke-width={Math.max(2, s.share * 10)} opacity=".4" />
      {/each}
      <text class="cx" x={xOf(c) + w / 2} y={TOP + H + 20} text-anchor="middle">p{p}</text>
    </g>
  {/each}
  {#if others > 0}
    <g data-testid="keys-others">
      <rect x={xOf(cols.length)} y={TOP} width={w} height={H} rx="10" fill="var(--layer)" stroke="var(--border)" stroke-dasharray="4 3" />
      <text class="cx" x={xOf(cols.length) + w / 2} y={TOP + H + 20} text-anchor="middle">{t('msgkeys.flow.others', { n: num(result.partitions.filter((p) => !cols.includes(p.partition) && p.state !== 'failed' && p.state !== 'unread').length) })}</text>
      <text class="cl2" x={xOf(cols.length) + w / 2} y={TOP + H / 2} text-anchor="middle">{total > 0 ? pctOf(others / total) : ''}</text>
      <text class="cl2" x={xOf(cols.length) + w / 2} y={TOP + H + 42} text-anchor="middle">{hiddenPartitions > 0 ? t('msgkeys.flow.some', { n: num(hiddenPartitions) }) : t('msgkeys.flow.none')}</text>
    </g>
  {/if}
  {#each top as k, i (i)}
    <g data-testid="keys-row" data-key={k.key} data-only={k.only_on ?? ''}>
      <text class="cf" x="0" y={TOP + i * STEP + 14}>{middle(k.key, 24)}{#if k.key.length > 24}<title>{k.key}</title>{/if}</text>
      <rect x="0" y={TOP + i * STEP + 20} width={Math.max(6, (k.share / max) * 200)} height="16" rx="5" fill={colour(k.share)} />
      <text class="cl2" x={Math.max(6, (k.share / max) * 200) + 8} y={TOP + i * STEP + 33}>≈ {pctOf(k.share)}{k.size !== undefined ? ` · ${bytes(k.size)}` : ''}</text>
    </g>
  {/each}
  {#if result.rest_share}<text class="cl2" x="0" y={TOP + H + 20} data-testid="keys-rest">{t('msgkeys.flow.rest', { n: num(result.rest_keys ?? 0), share: pctOf(result.rest_share) })}</text>{/if}
  <text class="cl2" x="0" y={TOP + H + 58}>{t('msgkeys.flow.distinct', { n: num(result.distinct ?? top.length), none: pctOf(result.messages > 0 ? result.without_key / result.messages : 0) })}</text>
</svg>

<style>
  .flow {    width: 100%;    height: auto;    display: block;  }
  .cb {    font-weight: 600; font-size: var(--t1); font-family: var(--font);    fill: var(--muted);  }
  .cf {    font-weight: 600; font-size: var(--t1); font-family: var(--mono);    fill: var(--text);  }
  .cx {    font-weight: 600; font-size: var(--t1); font-family: var(--mono);    fill: var(--text);  }
  .cl2 {    font-size: var(--t1); font-family: var(--font);    fill: var(--muted);  }
</style>
