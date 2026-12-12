<script lang="ts">
  // What a save did, as the server says it: a version that is saved is not always in force. Each section that it changes says whether
  // it was put in force at once, waits for a restart (and, for the alerts, which keys), or failed to be put in force: the version is
  // then saved all the same, and the setting in force is the one before. A failure of the application is not a failure of the save.
  import SettingsMaskingNote from './SettingsMaskingNote.svelte';
  import { t, tk } from '../lib/i18n';
  import { maskingHot, type ImportResult, type SettingsSection, type WriteResult } from '../lib/settings';

  let { result, head, testid }: { result: WriteResult | ImportResult; head: string; testid: string } = $props();

  const failed = $derived(result.applies === 'failed');
  const states = $derived(result.sections_state ?? []);
  const masking = $derived(maskingHot(result.diff) && states.find((s) => s.key === 'masking')?.state !== 'failed');

  function words(s: SettingsSection): string {
    switch (s.state) {
      case 'failed':
        return t('settings.applied.failed', { error: s.error ?? '' });
      case 'pending':
        return s.waiting?.length ? t('settings.applied.pendingKeys', { keys: s.waiting.join(', ') }) : t('settings.applied.pending');
      case 'partial':
        return t('settings.applied.partial', { keys: (s.waiting ?? []).join(', ') });
      default:
        return s.apply === 'restart' ? t('settings.applied.inForce') : t('settings.applied.hot');
    }
  }
</script>

<div class="toast" class:bad={failed} role="status" data-testid={testid} data-applies={result.applies}>
  <div>
    <b>{head}</b>
    {#if failed}
      {t('settings.applied.failedHead')}
      {#if result.apply_error}<span class="mono" data-testid="settings-apply-error">{result.apply_error}</span>{/if}
    {:else if result.repair_mode}
      <span data-testid="settings-applied-repair">{t('settings.applied.repair')}</span>
    {:else if result.applies === 'hot'}
      {t('settings.saved.hot')}
    {:else}
      {t('settings.saved.restart')}
    {/if}
    {#if result.replaces}<br /><span data-testid="settings-applied-replaces">{t('settings.applied.replaces', { m: result.replaces })}</span>{/if}
    {#if states.length}
      <ul data-testid="settings-applied">
        {#each states as s (s.key)}
          <li data-applied={s.key} data-state={s.state}><span class="chip">{tk(`settings.name.${s.key}`)}</span> {words(s)}</li>
        {/each}
      </ul>
    {/if}
    {#if masking}<SettingsMaskingNote diff={result.diff} done={true} notice={result.notice} />{/if}
  </div>
</div>

<style>
  .toast {
    display: flex;
    gap: var(--s2);
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 9%, var(--panel));
    border: 1px solid color-mix(in srgb, var(--ok) 40%, var(--border));
    font-size: var(--t1);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .toast.bad {
    background: color-mix(in srgb, var(--bad) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }
  .toast > div {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  ul {
    margin: 0;
    padding-left: var(--s4);
    display: grid;
    gap: var(--s1);
  }
  .chip {
    display: inline-block;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
  }
</style>
