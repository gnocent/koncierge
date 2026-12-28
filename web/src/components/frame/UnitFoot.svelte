<script lang="ts">
  // « En messages/s » at the foot, beside « Comparer à »: the unit of the screen, one button and its choices above it. It is the address
  // (`unit`); shown only where a screen declares its units (`lib/unitFoot`).
  import { PANEL, onEscape } from '../../lib/keys';
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { unitFoot } from '../../lib/unitFoot.svelte';
  import Blocks from '../Blocks.svelte';

  const uid = $props.id();
  let button = $state<HTMLButtonElement>();
  let panel = $state<HTMLDivElement>();
  let open = $state(false);

  const says = $derived(unitFoot.on);
  const taken = $derived(says?.options.find((o) => o.value === says.value) ?? says?.options[0]);

  function pick(v: string) {
    router.set({ unit: v === says?.options[0].value ? null : v });
    panel?.hidePopover();
  }

  // Above the button, and inside the window.
  function toggled(e: ToggleEvent) {
    open = e.newState === 'open';
    if (!open || !button || !panel) return;
    const at = button.getBoundingClientRect();
    panel.style.left = `${Math.max(8, Math.min(at.left, document.documentElement.clientWidth - panel.offsetWidth - 8))}px`;
    panel.style.bottom = `${window.innerHeight - at.top + 4}px`;
  }

  // Escape closes the panel alone, and not the time band open under it.
  $effect(() =>
    onEscape(PANEL, () => {
      if (!open) return false;
      panel?.hidePopover();
      button?.focus();
      return true;
    }),
  );
</script>

{#if says && taken}
  <div class="unit">
    <button type="button" class="say" bind:this={button} popovertarget={uid} aria-haspopup="dialog" aria-expanded={open} data-testid="foot-unit-button">
      {t('frame.unit', { what: taken.text })} ▾
    </button>
    <div class="panel" id={uid} popover="auto" role="dialog" aria-label={t('frame.unit.label')} bind:this={panel} ontoggle={toggled} data-testid="foot-unit-panel">
      <Blocks label={t('frame.unit.label')} choices={says.options} value={taken.value} onchange={pick} name="foot-unit" bare />
    </div>
  </div>
{/if}

<style>
  .unit {
    min-width: 0;
  }
  .say {
    max-width: 100%;
    padding: var(--s1) var(--s3);
    border-radius: 999px;
    font-size: var(--t2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .panel {
    position: fixed;
    inset: auto;
    margin: 0;
    max-width: calc(100vw - var(--s4));
    max-height: calc(100vh - var(--s4));
    overflow: auto;
    padding: var(--s2) var(--s3);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
  }
</style>
