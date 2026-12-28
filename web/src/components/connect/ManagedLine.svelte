<script lang="ts">
  // The line that every preview of a gesture on Kafka Connect carries while the Connect cluster does not say whether a repository
  // (Strimzi, Terraform, kcctl) drives its connectors: a change made here may be overwritten at its next synchronisation. With
  // "managed" set (a repository, or nobody) the server says it itself, as a warning, or says nothing: this line is not drawn.
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import See from '../frame/See.svelte';

  let { managed }: { managed?: string } = $props();
</script>

{#if !managed}
  <div class="managed" data-testid="connect-managed-line">
    <p class="muted">{t('connect.managed.line')}</p>
    <See href={href('/settings', { section: 'clusters' })} more={t('connect.managed.about')} testid="connect-managed-link" />
  </div>
{/if}

<style>
  .managed {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  p {
    margin: 0 0 var(--s1);
  }
</style>
