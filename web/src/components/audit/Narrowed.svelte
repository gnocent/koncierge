<script lang="ts">
  // What narrows the drawing of the Journal or of the Audit, each taken off by one press.
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
</script>

{#each ['object', 'actor'] as key (key)}
  {@const value = router.query.get(key)}
  {#if value}<button type="button" onclick={() => router.set({ [key]: null })} aria-label={t('filter.remove', { name: value })} data-testid="narrowed-{key}">{value} <span aria-hidden="true">×</span></button>{/if}
{/each}

<style>
  button {
    max-width: 16rem;
    overflow: hidden;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--panel);
    font-size: var(--t1);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
