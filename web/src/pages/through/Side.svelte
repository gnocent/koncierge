<script lang="ts">
  // The right column of an Activity tab: what was chosen in the drawing, its figures and the ways to its other screens, then the ways that
  // hold whatever the choice (its consumer groups, the other brokers of its rack).
  import { untrack, type Snippet } from 'svelte';
  import Deck from '../../components/group/draw/Deck.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { api, type DashboardBlock } from '../../lib/api';
  import type { Cells } from '../../lib/fil';
  import { shortDate } from '../../lib/format';
  import type { Thresholds } from '../../lib/limits';
  import type { Detail } from './side';

  let { detail, cluster, deck, ways }: {
    detail: Detail | null;
    cluster: string;
    /** The disk chosen, when it is full within two months: its last fifteen days and that date. */
    deck?: { broker: number; fullAt: number; limits: Thresholds };
    ways: Snippet;
  } = $props();

  const DAY = 86_400_000;
  let days = $state.raw<{ key: string; from: number; end: number; cells: Cells } | null>(null);
  const key = $derived(deck ? `${cluster}|${deck.broker}` : null);
  $effect(() => {
    const k = key;
    if (!k) return;
    const stop = new AbortController();
    untrack(async () => {
      const [c, id] = k.split('|');
      const end = Date.now();
      try {
        const g = await api.grid(c, 'broker_disk_ratio', { keys: [id] }, end - 15 * DAY, end, 60, undefined, stop.signal);
        days = { key: k, from: g.from * 1000, end: (g.from + g.cols * g.step) * 1000, cells: g.rows[0]?.cells ?? [] };
      } catch {
        // Without its history the disk keeps its figures.
      }
    });
    return () => stop.abort();
  });
  const block = $derived(
    detail?.pin
      ? ({ id: '', form: 'indicator', title: '', w: 0, h: 0, clusters: [cluster], object: detail.pin.object, selection: { mode: 'names', names: [detail.pin.name] }, measure: detail.pin.measure, reduce: 'each', window: 'now' } as DashboardBlock)
      : undefined,
  );
</script>

<div data-testid="through-detail">
  {#if detail}
    {#key `${detail.pin?.object}|${detail.pin?.measure}|${detail.pin?.name}`}
      <ObjectDetail icon={detail.icon} title={detail.title} rows={detail.rows} links={detail.links} pin={block ? { block, testid: 'through-pin' } : undefined}>
        {#snippet children()}
          {#if deck && days && days.key === key}
            <svg viewBox="0 0 251 116" width="100%" aria-hidden="true">
              <Deck cells={days.cells} from={days.from} end={days.end} now={days.end} dates={[{ at: deck.fullAt, words: shortDate(deck.fullAt), level: 'bad' }]} warn={deck.limits.warn} bad={deck.limits.bad} />
            </svg>
          {/if}
        {/snippet}
      </ObjectDetail>
    {/key}
  {/if}
  <div class="ways">{@render ways()}</div>
</div>

<style>
  .ways {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s2);
    margin-top: var(--s3);
    padding-top: var(--s3);
    border-top: 1px solid var(--border);
    font-size: var(--t2);
  }
  .ways > :global(*) {
    align-self: stretch;
    margin: 0;
  }
</style>
