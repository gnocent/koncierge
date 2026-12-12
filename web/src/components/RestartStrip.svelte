<script lang="ts">
  // A thin reminder at the head of the pages, for the super administrators only: a saved version asks for a restart. The page of the
  // settings says more, and has no strip of its own.
  import { untrack } from 'svelte';
  import { t, tk } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import { waitingOf } from '../lib/settings';
  import { settingsState } from '../lib/settingsState.svelte';

  $effect(() => {
    untrack(() => void settingsState.refresh());
  });

  const o = $derived(settingsState.overview);
</script>

{#if o?.fallback && router.route.name !== 'settings'}
  <div class="strip bad" role="status" data-testid="fallback-strip">
    <span><b>{o.fallback.degraded ? t('settings.fallback.strip.degraded') : t('settings.fallback.strip', { n: o.fallback.refused[0]?.version ?? o.saved, applied: o.fallback.applied })}</b></span>
    <a href="/settings">{t('settings.title')}</a>
  </div>
{/if}
{#if o?.restart_required && !o.fallback?.current_refused && router.route.name !== 'settings'}
  <div class="strip" role="status" data-testid="restart-strip">
    <span><b>{t('settings.restart.title')}</b> {t('settings.restart.strip', { n: o.saved, names: waitingOf(o).map((k) => tk(`settings.name.${k}`)).join(', ') })}</span>
    <a href="/settings?view=versions&version={o.saved}{o.applied ? `&against=${o.applied}` : ''}">{t('settings.title')}</a>
  </div>
{/if}

<style>
  .strip {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
    padding: 0.3rem 1.25rem;
    background: var(--note);
    border-bottom: 1px solid var(--note-border);
    color: var(--note-ink);
    font-size: 0.8rem;
  }
  .strip.bad {
    background: color-mix(in srgb, var(--bad) 10%, var(--panel));
    border-bottom-color: color-mix(in srgb, var(--bad) 45%, var(--border));
    color: inherit;
  }
  .strip a {
    margin-left: auto;
    font-weight: 500;
  }
</style>
