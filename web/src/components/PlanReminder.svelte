<script lang="ts">
  // The reminder in the right column: the gesture under way, its cluster, and the way back to its preview. Nothing here decides or launches.
  import { t } from '../lib/i18n';
  import type { Rappel } from '../lib/apercu.svelte';
  import Icon from './Icon.svelte';

  let { rappel }: { rappel: Rappel } = $props();
</script>

<div class="rappel" data-testid="side-preview-action">
  <span class="muted">{t('frame.reminder.label')}</span>
  <span class="tt" data-testid="side-preview-title">{rappel.titre}</span>
  <span class="cl" data-testid="side-preview-cluster"><Icon name="cluster" size={16} /> {rappel.cluster}</span>
  <button type="button" class="link" onclick={rappel.voir} data-testid="side-preview-see">{t('frame.reminder.see')}</button>
</div>

<style>
  .rappel {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    font-size: var(--t2);
  }
  .tt {
    font-weight: 600;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .cl {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .link {
    align-self: flex-start;
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--accent);
    cursor: pointer;
    text-decoration: underline;
  }
</style>
