<script lang="ts" module>
  /** One block of a toggle: what it says, and optionally what it means under it. */
  export interface ToggleChoice {
    value: string | number | boolean;
    text: string;
    /** `''` stands for the key that is not there (a field left empty). */
    hint?: string;
    /** The block is orange: taking it opens or weakens something (the server asks to confirm it at the diff). */
    warn?: boolean;
  }
</script>

<script lang="ts">
  // One value among a few, as blocks: a click takes one, never a drop-down list. The value is written at the path.
  import FormShell from './FormShell.svelte';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let {
    form,
    path,
    label,
    yamlKey,
    hint,
    choices,
    fallback,
    current: shown,
    onpick,
  }: {
    form: SettingsForm;
    path: string;
    label: string;
    yamlKey?: string;
    hint?: string;
    choices: ToggleChoice[];
    /** What a key that is not there means (`false`, `''`): the block of that value shows as taken. */
    fallback?: string | number | boolean;
    /** The block that shows as taken, when the choice is not the value at the path (a mode that is deduced from several keys). */
    current?: string | number | boolean;
    /** What a click does, when it is not to write the value at the path. */
    onpick?: (value: string | number | boolean) => void;
  } = $props();

  const current = $derived(shown !== undefined ? shown : (form.get(path) ?? fallback));
  const error = $derived(form.error(path));
  const said = $derived(choices.find((c) => c.value === current)?.hint ?? '');
</script>

<FormShell {label} {yamlKey} hint={said || hint} {error} {path}>
  <div class="opt" role="group" aria-label={label}>
    {#each choices as c (c.value)}
      <button
        type="button"
        class:warn={c.warn}
        aria-pressed={current === c.value}
        data-testid="settings-toggle:{path}:{String(c.value)}"
        onclick={() => (onpick ? onpick(c.value) : form.set(path, c.value))}>{c.text}</button>
    {/each}
  </div>
</FormShell>

<style>
  .opt {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .opt button {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .opt button.warn {
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
  }
  .opt button.warn[aria-pressed='true'] {
    background: color-mix(in srgb, var(--warn) 22%, var(--surface));
    color: var(--warn-ink);
    font-weight: 600;
  }
</style>
