<script lang="ts">
  // A list of strings, one per line: each line is a field with its "Remove", and one button adds a line. A list left empty is a key
  // that is not there. An error of the list is said under it, an error of a line under the line.
  import { tick } from 'svelte';
  import FormShell from './FormShell.svelte';
  import { itemPath, type SettingsForm } from '../../lib/settingsForm.svelte';
  import { t } from '../../lib/i18n';

  let {
    form,
    path,
    label,
    yamlKey,
    hint,
    addLabel,
    placeholder,
    mono = true,
  }: {
    form: SettingsForm;
    /** Where the list is in the draft (`topics`, `[2].mail.to`). */
    path: string;
    label: string;
    yamlKey?: string;
    hint?: string;
    /** The button that adds a line (`Add a broker`). */
    addLabel: string;
    placeholder?: string;
    /** Written in the mono font (addresses, patterns). */
    mono?: boolean;
  } = $props();

  const lines = $derived(form.list(path));
  let box = $state<HTMLElement | null>(null);

  async function add() {
    form.insert(path, '');
    await tick();
    box?.querySelectorAll<HTMLInputElement>('input').item(lines.length - 1)?.focus();
  }
</script>

<FormShell {label} {yamlKey} {hint} error={form.error(path)} {path}>
  <div class="lines" bind:this={box} data-testid="settings-list:{path}">
    {#each lines as line, i (i)}
      <div class="ln" class:bad={!!form.error(itemPath(path, i))}>
        <input
          type="text"
          class:mono
          value={String(line ?? '')}
          oninput={(e) => form.set(itemPath(path, i), e.currentTarget.value)}
          {placeholder}
          spellcheck="false"
          autocomplete="off"
          aria-label="{label} {i + 1}"
          aria-invalid={form.error(itemPath(path, i)) ? 'true' : undefined}
          data-testid="settings-field:{itemPath(path, i)}"
        />
        <button type="button" onclick={() => form.remove(path, i)} aria-label="{t('settings.form.remove')} : {label} {i + 1}">{t('settings.form.remove')}</button>
        {#if form.error(itemPath(path, i))}<span class="ferr" role="alert" data-testid="settings-field-error">{form.error(itemPath(path, i))}</span>{/if}
      </div>
    {/each}
    <button type="button" class="addb" onclick={add} data-testid="settings-add:{path}">{addLabel}</button>
  </div>
</FormShell>

<style>
  .lines {
    display: grid;
    gap: var(--s1);
    justify-items: start;
  }
  .ln {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s1);
    width: 100%;
    align-items: center;
  }
  .ln input {
    min-width: 0;
  }
  input.mono {
    font-family: var(--mono);
    font-size: var(--t1);
  }
  .ln.bad input {
    border-color: var(--bad);
  }
  .ferr {
    grid-column: 1 / -1;
    font-size: var(--t1);
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
</style>
