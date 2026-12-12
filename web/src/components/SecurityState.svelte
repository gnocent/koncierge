<script lang="ts">
  // Why a part of the security is not there: an empty list would pass for "no
  // ACL", and it is not. A cluster without an authorizer, an account that may not
  // read, a request the cluster does not know, a reading that failed.
  import type { SecurityState } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import Icon from './Icon.svelte';

  let { state, message }: { state: SecurityState; message?: string } = $props();
</script>

{#if state !== 'ok'}
  <div class="banner warn state" role="status" data-testid={`security-state-${state}`}>
    <Icon name="lock" size={16} />
    <div>
      <span>{t(`security.state.${state}` as Key)}</span>
      {#if message && state !== 'no_authorizer'}<div class="detail mono muted">{t('security.state.detail', { msg: message })}</div>{/if}
    </div>
  </div>
{/if}

<style>
  .state {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
  }
  .detail {
    margin-top: var(--s1);
    font-size: var(--t1);
    word-break: break-word;
  }
</style>
