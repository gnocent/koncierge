<script lang="ts">
  // The partitions that a plan of moves could not place, grouped by reason: the sentence, a bar, how many, the first three named, and
  // one export (CSV, JSON) with the partitions that the server names (20 by reason). The line above the list, in the blockers, stays.
  import { snapshotJob, type Format } from '../lib/export';
  import { num } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import type { RefusedGroup } from '../lib/api';
  import ExportButton from './ExportButton.svelte';

  let { cluster, groups, at }: { cluster: string; groups: RefusedGroup[]; at: number } = $props();

  const NAMED = 3;
  const total = $derived(groups.reduce((n, g) => n + g.n, 0));
  const named = $derived(groups.reduce((n, g) => n + g.partitions.length, 0));
  // A reason may carry its detail: brokers_without_rack:13,14.
  const phrase = (reason: string) => {
    const [why, detail = ''] = reason.split(/:(.*)/s);
    return tk(`action.refused.${why}`, { detail }, reason);
  };
  const rows = () => groups.flatMap((g) => g.partitions.map((p) => ({ reason: g.reason.split(':')[0], phrase: phrase(g.reason), topic: p.topic, partition: p.partition, partitions_in_reason: g.n })));
  const job = (format: Format, when: number) => snapshotJob({ cluster, view: 'plan-refusals', at: when, filters: {}, format: format === 'csv' ? 'csv' : 'json', items: rows });
</script>

<div class="refusals" data-testid="plan-refusals">
  <ol class="rg">
    {#each groups as g (g.reason)}
      <li data-testid="plan-refusal" data-reason={g.reason.split(':')[0]}>
        <div class="rh">
          <b>{phrase(g.reason)}</b>
          <span class="hb" aria-hidden="true"><i style:width={`${Math.max(4, (g.n / Math.max(total, 1)) * 100)}%`}></i></span>
          <span class="num">{num(g.n)}</span>
        </div>
        <span class="muted small" data-testid="plan-refusal-names">{g.partitions.slice(0, NAMED).map((p) => `${p.topic}/${p.partition}`).join(', ')}{g.n > NAMED ? ` ${tn('refusal.more', g.n - NAMED)}` : ''}</span>
      </li>
    {/each}
  </ol>
  <div class="gline" data-testid="plan-refusals-export">
    <ExportButton {cluster} view="plan-refusals" title={tn('refusal.export', total)} {at} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={job} what={named < total ? t('refusal.export.cut', { named: num(named), total: num(total) }) : t('refusal.export.what')} />
  </div>
</div>

<style>
  .refusals {
    margin: var(--s1) 0 var(--s2);
  }
  .rg {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .rg > li {
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    padding: var(--s1) var(--s2);
    background: var(--surface);
    font-size: var(--t1);
  }
  .rh {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 9rem auto;
    gap: var(--s1) var(--s2);
    align-items: center;
  }
  .hb {
    display: block;
    height: 0.5rem;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .hb i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--bad);
  }
  .num {
    font-variant-numeric: tabular-nums;
    font-weight: 600;
  }
  .small {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .gline {
    margin-top: var(--s2);
  }
</style>
