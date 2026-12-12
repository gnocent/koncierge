<script lang="ts">
  // A text or number field of a form, bound to a path of its draft. An empty field is a key that is not there.
  import FormShell from './FormShell.svelte';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let {
    form,
    path,
    label,
    yamlKey,
    hint,
    type = 'text',
    placeholder,
    min,
    max,
    maxlength,
    mono = false,
    scale = 1,
  }: {
    form: SettingsForm;
    /** Where the value is in the draft (`name`, `[2].webhook.url`). */
    path: string;
    label: string;
    yamlKey?: string;
    hint?: string;
    type?: 'text' | 'number';
    placeholder?: string;
    min?: number;
    max?: number;
    maxlength?: number;
    /** Written in the mono font (addresses, patterns). */
    mono?: boolean;
    /** A number kept in the draft in a smaller unit than the one shown (bytes for MiB: 1048576). */
    scale?: number;
  } = $props();

  const id = $props.id();
  const raw = $derived(form.get(path));
  const value = $derived(typeof raw === 'number' && scale !== 1 ? Math.round((raw / scale) * 1000) / 1000 : raw);
  const error = $derived(form.error(path));

  function input(raw: string) {
    if (type === 'number') form.set(path, raw === '' || !Number.isFinite(Number(raw)) ? undefined : Number(raw) * scale);
    else form.set(path, raw);
  }
</script>

<FormShell {label} {yamlKey} {hint} {error} {path} labelFor={id}>
  <input
    {id}
    {type}
    class:mono
    value={value === undefined || value === null ? '' : String(value)}
    oninput={(e) => input(e.currentTarget.value)}
    {placeholder}
    {min}
    {max}
    {maxlength}
    spellcheck="false"
    autocomplete="off"
    aria-invalid={error ? 'true' : undefined}
    data-testid="settings-field:{path}"
  />
</FormShell>

<style>
  input {
    width: 100%;
    min-width: 0;
  }
  input.mono {
    font-family: var(--mono);
    font-size: var(--t1);
  }
</style>
