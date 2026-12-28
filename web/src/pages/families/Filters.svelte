<script lang="ts">
  // The filter in the head of the card: the name in the field, the state and the two thresholds in its drawer. All of it is in the address.
  import FilterSlider from '../../components/FilterSlider.svelte';
  import FilterLine from '../../components/frame/FilterLine.svelte';
  import { byteUnit, bytes, num } from '../../lib/format';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { familyActive, familyGroups, familyTestids, filterPatch } from '../../lib/topics/familyFilters';

  const q = $derived(router.query.get('q') ?? '');
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(v: string) {
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null }), 220);
  }
  // Left before the moment: the text must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  const say = (key: string, params?: Record<string, string | number>, n?: number) => (n === undefined ? t(key as Key, params) : tn(key as PluralKey, n, params));
  const groups = $derived(familyGroups(router.query, say, { bytes, num }));
  const actifs = $derived(familyActive(router.query));
  const testids = $derived(familyTestids(groups));

  const MIB = 1024 * 1024;
  const SIZES = [0, 1, 100, 1024, 10 * 1024, 100 * 1024];
  const LAGS = [0, 1, 100, 1_000, 10_000, 100_000];
  const change = (next: string[]) => router.set(filterPatch(actifs, next, !!router.query.get('q')));
</script>

<div data-testid="org-filters">
  <FilterLine compact groupes={groups} {actifs} onchange={change} {testids} libre={{ titre: t('fboard.search'), valeur: q, onchange: search, testid: 'org-filter' }}>
    <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => t('filter.atLeast', { n: num(v) })} name="org-min-lag" />
    <FilterSlider label={t('filter.size')} param="min_bytes" marks={SIZES} scale={MIB} short={(v) => bytes(v * MIB)} words={(v) => t('filter.atLeast', { n: bytes(v * MIB) })} unit={byteUnit(2)} decimals name="org-min-bytes" />
  </FilterLine>
</div>
