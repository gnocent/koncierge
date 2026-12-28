<script lang="ts">
  // The search at the head of the lists of the alerts. The object whose alerts alone are shown stands in the title.
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';

  let { q, testid }: { q: string; testid: string } = $props();
</script>

<input type="search" placeholder={t('apast.search')} aria-label={t('apast.search')} value={q} oninput={(e) => router.set({ q: e.currentTarget.value || null })} data-testid={testid} />
