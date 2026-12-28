<script lang="ts">
  // The frame of a field of a form: its label, its key in the YAML file (small, grey: the people who know the file find it), the help
  // under it and, in line, what is wrong with it. The bricks of the forms (FormField, FormToggle, FormList, FormSecret) all stand in it.
  import { getContext, type Snippet } from 'svelte';
  import { t } from '../../lib/i18n';

  let {
    label,
    yamlKey,
    hint,
    error = '',
    labelFor,
    id,
    path,
    children,
  }: {
    label: string;
    /** The key of the field in the YAML text, as the people who write the file know it (`teams[].name`). */
    yamlKey?: string;
    /** What helps, under the field. */
    hint?: string;
    /** What is wrong, in line, under the field. */
    error?: string;
    /** The id of the input that the label names; without it the label names the group of the field. */
    labelFor?: string;
    /** The id of the label (for the group that it names). */
    id?: string;
    /** The path of the field in the draft, for the tests. */
    path?: string;
    children: Snippet;
  } = $props();

  // A changed field stands on pale blue, its saved value struck out.
  const saved = getContext<((path: string) => { was: string } | null) | undefined>('settings-saved');
  const old = $derived(path === undefined ? null : (saved?.(path) ?? null));

  const uid = $props.id();
  const lid = $derived(id ?? `${uid}-l`);
  const hid = $derived(`${uid}-h`);
</script>

<div class="fld" class:bad={!!error} class:changed={!!old} data-path={path} role={labelFor ? undefined : 'group'} aria-labelledby={labelFor ? undefined : lid}>
  <span class="head">
    {#if labelFor}<label class="l" for={labelFor}>{label}</label>{:else}<span class="l" id={lid}>{label}</span>{/if}
    {#if yamlKey}<span class="key mono">{yamlKey}</span>{/if}
    {#if old?.was}<s class="was" title={t('settingsFrame.values.was')}>{old.was === 'true' || old.was === 'false' ? t(`settingsFrame.values.${old.was}`) : old.was}</s>{/if}
  </span>
  {@render children()}
  {#if error}<span class="ferr" role="alert" id={hid} data-testid="settings-field-error">{error}</span>{/if}
  {#if hint}<span class="hint">{hint}</span>{/if}
</div>

<style>
  .changed {
    padding: var(--s2);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: var(--accent-soft);
  }
  .was {
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .fld {
    display: grid;
    gap: var(--s1);
    min-width: 0;
    align-content: start;
  }
  .head {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .l {
    font-size: var(--t1);
    font-weight: 600;
  }
  .key {
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .hint {
    font-size: var(--t1);
    color: var(--muted);
  }
  .ferr {
    font-size: var(--t1);
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  .fld.bad :global(input) {
    border-color: var(--bad);
  }
</style>
