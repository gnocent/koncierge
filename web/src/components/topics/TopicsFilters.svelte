<script lang="ts">
  // The filters of the Topics list in the frame: the line « Filtrer » (the active ones as tokens) and the drawer of toggle blocks, one block
  // per option, never a drop-down list. What is on is in the address (same parameters as v33), so a copied address, an export and the
  // assistant say the same thing.
  import FilterLine from '../frame/FilterLine.svelte';
  import FilterSlider from '../FilterSlider.svelte';
  import { bytes, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { activeFilters, filterPatch, filterTestids, topicGroups, type FilterCounts } from '../../lib/topics/filters';

  let { teams, counts, past }: { teams?: string[]; counts?: FilterCounts; past?: boolean } = $props();

  const say = (key: string, params?: Record<string, string | number>) => t(key as Key, params);
  const groups = $derived(topicGroups({ query: router.query, say, fmt: { bytes, num }, teams, counts, past }));
  const actifs = $derived(activeFilters(router.query));
  const testids = $derived(filterTestids(groups));

  const MIB = 1024 * 1024;
  const KIB = 1024;
  const SIZES = [0, 1, 100, 1024, 10 * 1024, 100 * 1024];
  const LAGS = [0, 1, 100, 1_000, 10_000, 100_000];
  const PARTITIONS = [0, 3, 6, 12, 48, 120];
  const MEANS = [0, 1, 10, 100, 512, 1024];
  const size = (v: number) => bytes(v * MIB);
  const atLeast = (s: string) => t('filter.atLeast', { n: s });

  const change = (next: string[]) => router.set(filterPatch(actifs, next, !!router.query.get('q')));
</script>


<div data-testid="org-filters">
  <FilterLine groupes={groups} {actifs} onchange={change} {testids}>
  <!-- The thresholds also take an exact value between the notches, as in v33. -->
  <FilterSlider label={t('filter.size')} param="min_bytes" marks={SIZES} scale={MIB} short={size} words={(v) => atLeast(size(v))} unit="MiB" decimals name="org-min-bytes" />
  <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => atLeast(num(v))} off={router.query.get('readers') === 'none' ? t('filter.lagOff') : undefined} name="org-min-lag" />
  <FilterSlider label={t('filter.partitions')} param="min_partitions" marks={PARTITIONS} short={(v) => num(v)} words={(v) => atLeast(num(v))} name="org-min-partitions" />
  <FilterSlider label={t('topiclist.filter.meanSize')} param="min_mean_size" marks={MEANS} scale={KIB} short={(v) => bytes(v * KIB)} words={(v) => atLeast(bytes(v * KIB))} unit="KiB" name="org-min-mean-size" />
  </FilterLine>
  {#if past}<p class="note" data-testid="org-read-idle-past">{t('filter.readIdle.past')}</p>{/if}
</div>

<style>
  .note {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
