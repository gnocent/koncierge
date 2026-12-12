<script lang="ts">
  // The file of a secret or of a certificate, chosen among those of the folder of the secrets (`server.secrets_dir`): never a path typed.
  // The value written is the path of the file in that folder. A value that is not one of them (a file that is gone, another folder) is shown
  // as it is and kept until another is chosen.
  import { onMount } from 'svelte';
  import FormShell from './FormShell.svelte';
  import { secretFiles, type SettingsForm } from '../../lib/settingsForm.svelte';
  import { t } from '../../lib/i18n';

  let {
    form,
    path,
    label,
    yamlKey,
    hint,
  }: {
    form: SettingsForm;
    /** Where the path of the file is in the draft (`tls.ca_file`). */
    path: string;
    label: string;
    yamlKey?: string;
    hint?: string;
  } = $props();

  const value = $derived(typeof form.get(path) === 'string' ? (form.get(path) as string) : '');
  const files = $derived(secretFiles.files);
  const asPath = (name: string) => `${files?.dir ?? ''}/${name}`;
  const current = $derived(files?.files.find((f) => asPath(f) === value));
  let choosing = $state(false);

  onMount(() => void secretFiles.load());

  function pick(v: string) {
    form.set(path, v);
    choosing = false;
  }
</script>

<FormShell {label} {yamlKey} {hint} error={form.error(path)} {path}>
  <div class="pick" data-testid="settings-secret:{path}">
    <div class="pickf">
      {#if !value}
        <span class="f none">{t('settings.form.secret.none')}</span>
      {:else if current}
        <span class="f mono">{current}</span>
      {:else}
        <span class="f mono" title={value}>{value}</span>
        <span class="tg">{t('settings.form.secret.outside')}</span>
      {/if}
      <button type="button" aria-expanded={choosing} onclick={() => (choosing = !choosing)}>{value ? t('settings.form.secret.change') : t('settings.form.secret.choose')}</button>
    </div>
    {#if choosing}
      <div class="files" role="group" aria-label={label}>
        {#if secretFiles.failure}
          <span class="ferr" role="alert">{secretFiles.failure}</span>
        {:else if !files}
          <span class="muted">{t('common.loading')}</span>
        {:else if files.files.length === 0}
          <span class="muted">{t('settings.form.secret.empty')}</span>
        {:else}
          {#each files.files as f (f)}
            <button type="button" class="mono" aria-pressed={current === f} data-testid="settings-secret-file:{f}" onclick={() => pick(asPath(f))}>{f}</button>
          {/each}
          {#if files.truncated}<span class="muted">{t('settings.form.secret.truncated')}</span>{/if}
        {/if}
        {#if value}<button type="button" class="none" onclick={() => pick('')}>{t('settings.form.secret.clear')}</button>{/if}
      </div>
    {/if}
  </div>
</FormShell>

<style>
  .pick {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .pickf {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .f {
    font-size: var(--t1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .f.none {
    color: var(--muted);
    font-style: italic;
  }
  .tg {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--warn) 55%, var(--border));
    background: color-mix(in srgb, var(--warn) 18%, var(--surface));
    color: var(--warn-ink);
  }
  .files {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .files button {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .files .none {
    border-style: dashed;
  }
  .ferr {
    font-size: var(--t1);
    color: var(--bad-ink);
  }
</style>
