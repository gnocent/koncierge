<script lang="ts">
  // What the start did when the current version of the settings did not give a valid configuration (`fallback`): which versions it
  // refused and why, which one is in force instead, and what to do. A refused version is not "waiting for a restart": a restart would
  // refuse it again, so this banner stands in place of the one that asks for it. In the repair mode (no version holds) it says that only
  // the sections of the file are in force and that only an import repairs.
  import { dateTime } from '../lib/format';
  import { t, tk } from '../lib/i18n';
  import type { RefusedVersion, SettingsFallback } from '../lib/settings';

  let { fallback, saved, applied, maskingClosed = false }: { fallback: SettingsFallback; saved: number; applied: number; maskingClosed?: boolean } = $props();

  const mode = $derived(fallback.degraded ? 'degraded' : fallback.current_refused ? 'refused' : 'past');
  const newest = $derived(fallback.refused[0]?.version ?? saved);
  /** Where to correct it: its section, and its line when the version is the current text (an older one has another text). */
  const place = (r: RefusedVersion) => (r.section ? `/settings?section=${encodeURIComponent(r.section)}${r.version === saved && r.line ? `&line=${r.line}` : ''}` : '');
  const name = (key: string) => tk(`settings.name.${key}`);
</script>

<div class="banner bad" role={mode === 'past' ? 'status' : 'alert'} data-testid="settings-fallback" data-mode={mode}>
  <div>
    <b>{tk(`settings.fallback.${mode}.title`, { n: newest })}</b>
    {tk(`settings.fallback.${mode}.inForce`, { applied: fallback.applied, now: applied })}
    {#if maskingClosed}<br /><b data-testid="settings-masking-closed">{t('settings.maskingClosed')}</b>{/if}
    {#if fallback.rescue_only}<br />{t('settings.fallback.rescue')}{/if}
    <ul aria-label={t('settings.fallback.refusedList')}>
      {#each fallback.refused as r (r.version)}
        <li data-refused-version={r.version}>
          <a href="/settings?view=versions&version={r.version}"><b>v{r.version}</b></a>
          <span class="muted">{t('settings.fallback.by', { who: r.actor === 'system' ? t('settings.actor.system') : r.actor, when: dateTime(r.ts) })}</span>
          <br /><span class="mono reason" data-testid="settings-fallback-reason">{r.reason}</span>
          {#if r.section && mode !== 'degraded'}
            <a href={place(r)} data-testid="settings-fallback-go">{r.line ? t('settings.fallback.go', { name: name(r.section), n: r.line }) : t('settings.fallback.goSection', { name: name(r.section) })}</a>
          {/if}
        </li>
      {/each}
    </ul>
    <span class="muted">{tk(`settings.fallback.${mode}.todo`)}</span>
  </div>
</div>

<style>
  .banner {
    display: flex;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    background: color-mix(in srgb, var(--bad) 8%, var(--panel));
    border: 1px solid color-mix(in srgb, var(--bad) 45%, var(--border));
    border-left: 4px solid var(--bad);
    border-radius: var(--r1);
    font-size: var(--t1);
    margin: 0 0 var(--s3);
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .banner[data-mode='past'] {
    background: var(--note);
    border-color: var(--note-border);
    border-left-color: var(--warn);
    color: var(--note-ink);
  }
  ul {
    margin: var(--s1) 0;
    padding-left: var(--s4);
    display: grid;
    gap: var(--s1);
  }
  .reason {
    font-size: var(--t1);
  }
  .muted {
    opacity: 0.85;
  }
</style>
