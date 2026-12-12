<script lang="ts">
  // The banner above a form that "what to do" opened: where the proposal comes from, the room that Koncierge estimates it takes (its estimate,
  // which the preview does not recalculate), and the states that say it is stale: the problem is closed, or the gesture is gone.
  import { originSize, remedyOrigin } from '../../lib/plan.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';

  const o = $derived(remedyOrigin.current);
  // The banner goes with the page it opened on.
  $effect(() => {
    if (remedyOrigin.current && router.path !== remedyOrigin.current.path) remedyOrigin.current = null;
  });
</script>

{#if o}
  <div class="ban {o.gone ? 'warn' : 'info'}" role="status" data-testid="remedy-origin" data-gone={o.gone ? 'true' : undefined} data-closed={o.closed ? 'true' : undefined}>
    <CurveIcon name="note" size={18} testid="remedy-origin-icon" />
    <span>
      {#if o.closed && o.gone}
        <span data-testid="remedy-origin-closed">{t('remedy.origin.closedGone')}</span>
      {:else if o.reason}
        <span data-testid="remedy-origin-notprepared">{t('remedy.origin.notPrepared', { why: t(`remedy.reason.${o.reason}` as Key) })}</span>
      {:else if o.gone}
        {t('remedy.origin.gone')}
      {:else}
        {t('remedy.origin', { issue: o.title || t('remedy.title'), item: o.item || '·' })}
        {#if o.size !== undefined}{t('remedy.origin.size', { size: originSize(o) })}{:else}{t('remedy.origin.check')}{/if}
        {#if o.closed}<b data-testid="remedy-origin-closed">{t('remedy.origin.closed')}</b>{/if}
      {/if}
    </span>
    <button onclick={() => (remedyOrigin.current = null)} aria-label={t('common.close')} data-testid="remedy-origin-close">×</button>
  </div>
{/if}

<style>
  .ban {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent);
    border-radius: var(--r1);
    background: var(--tint);
    font-size: var(--t1);
  }
  .ban.warn {
    border-left-color: var(--warn);
  }
  span {
    flex: 1;
    min-width: 0;
  }
  button {
    flex: none;
    padding: 0 var(--s1);
  }
</style>
