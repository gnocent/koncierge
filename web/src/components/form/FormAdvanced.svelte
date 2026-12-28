<script lang="ts">
  // The settings of a section that its form does not know: they stay as they are when it is saved, and are changed in "YAML (expert)".
  // The note counts them, and names them for whoever opens it.
  import type { SettingsForm } from '../../lib/settingsForm.svelte';
  import { tn } from '../../lib/i18n';

  let { form }: { form: SettingsForm } = $props();
</script>

{#if form.advanced.length > 0}
  <details class="adv" data-testid="settings-advanced">
    <summary>{tn('settings.form.advanced', form.advanced.length)}</summary>
    <ul>
      {#each form.advanced as p (p)}<li class="mono">{p}</li>{/each}
    </ul>
  </details>
{/if}

<style>
  .adv {
    font-size: var(--t1);
    color: var(--muted);
    padding: var(--s1) var(--s2);
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
  }
  summary {
    cursor: pointer;
  }
  ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
</style>
