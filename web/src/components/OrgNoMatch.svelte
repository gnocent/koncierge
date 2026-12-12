<script lang="ts">
  // An empty list: with filters on, nothing cumulates them, and the way out is to take
  // one off; without any, the list is empty and says so.
  import type { VerdictName } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import { listFilters, type ListView } from '../lib/listFilters';
  import { router } from '../lib/router.svelte';
  import FilterChips from './FilterChips.svelte';

  let { view }: { view: ListView } = $props();

  const filtered = $derived(Object.keys(listFilters(router.query, view)).length > 0);
  // Only the manual blocks taken, nothing else: no group of this kind on the cluster, which says so in place of "nothing matches".
  const noManual = $derived(view === 'groups' && !router.query.get('q') && Object.keys(listFilters(router.query, view)).join() === 'coordination' && router.query.get('coordination') === 'manual');
  // Only a verdict block taken: no group has it on this cluster, and the list says which, in place of "nothing matches".
  const noVerdict = $derived(
    view === 'groups' && !router.query.get('q') && Object.keys(listFilters(router.query, view)).join() === 'verdict' ? (router.query.get('verdict') as VerdictName) : undefined,
  );
</script>

{#if noVerdict}
  <div class="none" data-testid="org-no-verdict">
    <p><b>{t(`filter.none.verdict.${noVerdict}` as Key)}</b></p>
  </div>
{:else if noManual}
  <div class="none" data-testid="org-no-manual">
    <p><b>{t('filter.none.manual')}</b></p>
  </div>
{:else if filtered}
  <div class="none" data-testid="org-no-match">
    <p><b>{t(`filter.none.${view}` as Key)}</b></p>
    <p class="muted">{t('filter.none.why')}</p>
    <FilterChips {view} prefix="org-none" count={false} />
  </div>
{:else}
  <p class="muted" data-testid="org-nothing">{t('org.none')}</p>
{/if}

<style>
  .none {
    padding: var(--s1) var(--s1);
  }
  .none p {
    margin: var(--s1) 0;
  }
</style>
