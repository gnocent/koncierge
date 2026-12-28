<script lang="ts">
  // The rights of the cluster, a tile each with its switch: shut to the left, open to the right. What opening one means is said on it, and
  // the server asks to confirm it at the diff (a weakening).
  import { getContext } from 'svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import { t } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();

  const rights = [
    { g: 'enabled', key: 'write', picto: 'gesture' },
    { g: 'security', key: 'security', picto: 'shield' },
    { g: 'produce', key: 'produce', picto: 'messages' },
  ] as const satisfies readonly { g: string; key: string; picto: Picto }[];
  const saved = getContext<((path: string) => { was: string } | null) | undefined>('settings-saved');
  const word = (open: boolean) => t(open ? 'settingsForms.right.open' : 'settingsForms.right.shut');
</script>

<div class="tiles">
  {#each rights as r (r.g)}
    {@const path = `${at}.actions.${r.g}`}
    {@const value = form.get(path) ?? false}
    {@const old = saved?.(path)}
    {@const changed = !!old && (old.was === 'true') !== (value === true)}
    <div class="tile" class:on={value === true} class:changed data-path={path}>
      <CurveIcon name={r.picto} size={32} />
      <div class="what">
        <b title="actions.{r.g}">{t(`settingsFrame.side.${r.key}`)}</b>
        <span class="muted">{t(`settingsForms.right.${r.key}`)}</span>
        <span class="word">{#if changed}<s title={t('settingsFrame.values.was')}>{word(old!.was === 'true')}</s>{' '}{/if}<b>{word(value === true)}</b></span>
        {#if form.error(path)}<span class="ferr" role="alert" data-testid="settings-field-error">{form.error(path)}</span>{/if}
      </div>
      <div class="switch" role="group" aria-label={t(`settings.form.clusters.gesture.${r.g}`)}>
        <button type="button" aria-pressed={value === false} aria-label={t('settings.form.clusters.closed')} title={t(`settings.form.clusters.gesture.${r.g}.closed`)} data-testid="settings-toggle:{path}:false" onclick={() => form.set(path, false)}></button>
        <button type="button" aria-pressed={value === true} aria-label={t('settings.form.clusters.opened')} title="{t(`settings.form.clusters.gesture.${r.g}.opened`)} {t('settings.form.clusters.toConfirm')}" data-testid="settings-toggle:{path}:true" onclick={() => form.set(path, true)}></button>
      </div>
    </div>
  {/each}
</div>

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 14rem), 1fr));
    gap: var(--s2);
  }
  .tile {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s2);
    padding: var(--s3) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    min-width: 0;
  }
  .tile.on {
    background: var(--layer);
  }
  .tile.changed {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .what {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .what > b {
    font-size: var(--t2);
  }
  .muted,
  s {
    color: var(--muted);
  }
  .changed .word b {
    color: var(--accent);
  }
  .ferr {
    color: var(--bad-ink);
  }
  /* Two halves of one pill: the one taken carries the knob. */
  .switch {
    display: flex;
    align-self: start;
    border-radius: 999px;
    background: var(--border-strong);
    padding: var(--s1);
  }
  .tile.on .switch {
    background: var(--muted);
  }
  .tile.changed.on .switch {
    background: var(--accent);
  }
  .switch button {
    width: 1.1rem;
    height: 1.1rem;
    min-height: 0;
    padding: 0;
    border: none;
    border-radius: 999px;
    background: transparent;
    box-shadow: none;
    cursor: pointer;
  }
  .switch button[aria-pressed='true'] {
    background: var(--surface);
  }
</style>
