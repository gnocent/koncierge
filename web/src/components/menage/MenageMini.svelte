<script lang="ts">
  // The small drawing of each tile of the cleanup band (0.50), what the figure counts: the share of the bytes, the topics one by one,
  // the partitions, the consumer groups. Decorative (the figure says the same). Past a few marks, each part keeps its share
  // (`proportion`), so a cluster of 4000 topics is still drawn as ten squares.
  import { TOPIC_REASONS, type Menage } from '../../lib/menage';
  import { bytesByReason, colorKey, partitionsByReason, proportion } from '../../lib/menageMap';
  import type { CleanupReason } from '../../lib/api/cleanup';

  let { kind, m }: { kind: 'bytes' | 'topics' | 'partitions' | 'groups'; m: Menage } = $props();

  const key = (r: CleanupReason | 'keep') => (r === 'keep' ? 'sert' : colorKey(r));
  const topics = $derived(proportion(m.topicsTotal, 10, TOPIC_REASONS.map((r) => [r, m.byReason[r]] as [CleanupReason, number])));
  const parts = $derived.by(() => {
    const by = partitionsByReason(m);
    return proportion(m.partitionsTotal, 45, TOPIC_REASONS.map((r) => [r, by[r] ?? 0] as [CleanupReason, number]));
  });
  const groups = $derived(proportion(m.groupsTotal, 5, [['no_members', m.groupsCount] as [CleanupReason, number]]));
  // Right to left, the reasons that give back bytes: each as wide as its share of the bytes of the cluster.
  const bars = $derived.by(() => {
    if (m.clusterBytes <= 0) return [];
    const by = bytesByReason(m);
    let right = 91.5;
    return [...TOPIC_REASONS].reverse().flatMap((r) => {
      const n = by[r] ?? 0;
      if (n <= 0) return [];
      const w = Math.max(2.5, (n / m.clusterBytes) * 91);
      right -= w;
      return [{ r, x: right, w }];
    });
  });
</script>

<svg viewBox="0 0 92 34" aria-hidden="true" data-testid="menage-mini-{kind}">
  {#if kind === 'bytes'}
    <rect x=".5" y="10.5" width="91" height="13" rx="4" fill="url(#mg-g-sert)" class="mg-k-sert" stroke-opacity=".45" />
    {#each bars as b (b.r)}
      {@const k = colorKey(b.r)}
      <rect x={b.x} y="10.5" width={b.w} height="13" rx="2" fill="url(#mg-g-{k})" />
      <rect x={b.x} y="10.5" width={b.w} height="13" rx="2" fill="url(#mg-p-{k})" />
      <rect x={b.x} y="10.5" width={b.w} height="13" rx="2" fill="none" class="mg-k-{k}" />
    {/each}
  {:else if kind === 'topics'}
    {#each topics as r, i (i)}
      {@const k = key(r)}
      {@const x = 8 + 16 * (i % 5)}
      {@const y = i < 5 ? 2 : 18}
      <rect {x} {y} width="13" height="13" rx="3" fill="url(#mg-g-{k})" />
      {#if r !== 'keep'}<rect {x} {y} width="13" height="13" rx="3" fill="url(#mg-p-{k})" />{/if}
      <rect {x} {y} width="13" height="13" rx="3" fill="none" class="mg-k-{k}" stroke-opacity={r === 'keep' ? 0.45 : 0.8} />
    {/each}
  {:else if kind === 'partitions'}
    {#each parts as r, i (i)}
      {@const k = key(r)}
      <rect x={1 + 6 * (i % 15)} y={7 + 7 * Math.floor(i / 15)} width="4.6" height="5.4" rx="1.2" fill="url(#mg-g-{k})" class="mg-k-{k}" stroke-width=".8" stroke-opacity={r === 'keep' ? 0.4 : 0.9} />
    {/each}
  {:else}
    {#each groups as r, i (i)}
      {@const k = key(r)}
      {#if m.groupsUnjudged}
        <circle cx={12 + 17 * i} cy="17" r="6.5" fill="url(#mg-g-sert)" class="mg-k-sert" stroke-opacity=".6" stroke-dasharray="3 2" />
      {:else}
        <circle cx={12 + 17 * i} cy="17" r="6.5" fill="url(#mg-g-{k})" />
        {#if r !== 'keep'}<circle cx={12 + 17 * i} cy="17" r="6.5" fill="url(#mg-p-{k})" />{/if}
        <circle cx={12 + 17 * i} cy="17" r="6.5" fill="none" class="mg-k-{k}" stroke-opacity={r === 'keep' ? 0.45 : 0.85} />
      {/if}
    {/each}
  {/if}
</svg>
