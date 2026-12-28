<script lang="ts">
  // The filter in the head of the card: the free text in the field, the groups and the thresholds in its drawer. All of it is in the address.
  import FilterLine from '../../components/frame/FilterLine.svelte';
  import FilterSlider from '../../components/FilterSlider.svelte';
  import TopicNatureFilter from '../../components/TopicNatureFilter.svelte';
  import type { NatureCounts } from '../../lib/api';
  import { byteUnit, bytes, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { activeFilters, filterPatch, filterTestids, topicGroups, type FilterCounts } from '../../lib/topics/filters';

  let { teams, counts, hidden, past }: { teams?: string[]; counts?: FilterCounts; hidden?: NatureCounts; past?: boolean } = $props();

  const q = $derived(router.query.get('q') ?? '');
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(v: string) {
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null, offset: null }), 220);
  }
  // Left before the moment: the text must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  const say = (key: string, params?: Record<string, string | number>) => t(key as Key, params);
  // The objects that reduce the list are said in the title (criteres), not as tokens in the field; a team is still picked in the drawer.
  const CHIPS = ['family', 'tag'];
  const groups = $derived(topicGroups({ query: router.query, say, fmt: { bytes, num }, teams, counts, past }).filter((g) => !CHIPS.includes(g.id)));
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

<div class="filters" data-testid="org-filters">
  <FilterLine compact dits={['team']} groupes={groups} {actifs} onchange={change} {testids} libre={{ titre: t('tboard.search'), valeur: q, onchange: search, testid: 'org-filter' }}>
  <!-- The thresholds also take an exact value between the notches, as in v33. -->
  <FilterSlider label={t('filter.size')} param="min_bytes" marks={SIZES} scale={MIB} short={size} words={(v) => atLeast(size(v))} unit={byteUnit(2)} decimals name="org-min-bytes" />
  <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => atLeast(num(v))} off={router.query.get('readers') === 'none' ? t('filter.lagOff') : undefined} name="org-min-lag" />
  <FilterSlider label={t('filter.partitions')} param="min_partitions" marks={PARTITIONS} short={(v) => num(v)} words={(v) => atLeast(num(v))} name="org-min-partitions" />
  <FilterSlider label={t('topiclist.filter.meanSize')} param="min_mean_size" marks={MEANS} scale={KIB} short={(v) => bytes(v * KIB)} words={(v) => atLeast(bytes(v * KIB))} unit={byteUnit(1)} name="org-min-mean-size" />
  <TopicNatureFilter natures={counts?.natures} {hidden} note />
  {#if past}<p class="note" data-testid="org-read-idle-past">{t('filter.readIdle.past')}</p>{/if}
  </FilterLine>
</div>

<style>
  /* One line: a second one would lie over the drawing. The names of the chips give way before the field. */
  .filters {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: var(--s2);
    min-width: 0;
  }
  .note {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
