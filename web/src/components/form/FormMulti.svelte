<script lang="ts" module>
  /** One block of a multiple choice: what it is called, its key in the YAML text, and what it covers. */
  export interface MultiChoice {
    value: string;
    text: string;
    /** The value as the YAML text writes it (small, grey). */
    key?: string;
    hint?: string;
  }
</script>

<script lang="ts">
  // Several values among a few, as blocks to tick: a click takes a block or leaves it, never a drop-down list. The values are a list of strings
  // at the path, in the order they were taken; a list left empty is a key that is not there, and a value that is not one of the blocks stays.
  import { getContext } from 'svelte';
  import FormShell from './FormShell.svelte';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let {
    form,
    path,
    label,
    yamlKey,
    hint,
    choices,
    compact = false,
  }: {
    form: SettingsForm;
    path: string;
    label: string;
    yamlKey?: string;
    hint?: string;
    choices: MultiChoice[];
    /** Chips on one line: the key and the hints are said on them, and each one that changed stands on blue. */
    compact?: boolean;
  } = $props();

  const saved = getContext<((path: string) => { was: string } | null) | undefined>('settings-saved');
  const old = $derived(compact ? saved?.(path) : null);

  const taken = $derived(form.list(path).map(String));
  const error = $derived(form.error(path));

  function click(value: string) {
    const next = taken.includes(value) ? taken.filter((v) => v !== value) : [...taken, value];
    // An empty list is a key that is not there.
    form.set(path, next.length > 0 ? next : undefined);
  }
</script>

{#if compact}
  <div data-path={path}>
    <FormShell {label} {error}>
      <div class="chips" role="group" aria-label={label} title="{yamlKey} · {hint}">
        {#each choices as c (c.value)}
          {@const on = taken.includes(c.value)}
          <button type="button" class="chip" class:changed={!!old && old.was.split(', ').includes(c.value) !== on} aria-pressed={on} title="{c.key} · {c.hint}" data-testid="settings-multi:{path}:{c.value}" onclick={() => click(c.value)}><span aria-hidden="true">{on ? '✓' : '☐'}</span> {c.text}</button>
        {/each}
      </div>
    </FormShell>
  </div>
{:else}
  <FormShell {label} {yamlKey} {hint} {error} {path}>
    <div class="grid" role="group" aria-label={label}>
      {#each choices as c (c.value)}
        <button type="button" class="blk" aria-pressed={taken.includes(c.value)} data-testid="settings-multi:{path}:{c.value}" onclick={() => click(c.value)}>
          <span class="top"><b>{c.text}</b>{#if c.key}<span class="key mono">{c.key}</span>{/if}</span>
          {#if c.hint}<span class="sub">{c.hint}</span>{/if}
        </button>
      {/each}
    </div>
  </FormShell>
{/if}

<style>
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .chip {
    flex: 1 0 auto;
    padding: var(--s2) var(--s1);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .chip.changed {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 12rem), 1fr));
    gap: var(--s1);
  }
  .blk {
    display: grid;
    gap: var(--s1);
    text-align: left;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0 var(--s1);
  }
  .key {
    font-size: var(--t1);
    opacity: 0.75;
  }
  .sub {
    font-size: var(--t1);
    opacity: 0.8;
    overflow-wrap: anywhere;
  }
</style>
