<script lang="ts">
  // The detail of an answer that opens with a chart: folded after its first paragraph, unfolded by the person.
  import type { Snippet } from 'svelte';
  import { t } from '../lib/i18n';

  let { children }: { children: Snippet } = $props();
  let open = $state(false);
</script>

<button type="button" class="more" aria-expanded={open} onclick={() => (open = !open)} data-testid="answer-more">{open ? t('assistant.less') : t('assistant.more')}</button>
<div class="rest" hidden={!open}>{@render children()}</div>

<style>
  .more {
    align-self: flex-start;
    border: none;
    background: none;
    box-shadow: none;
    padding: 0;
    font-family: inherit;
    font-size: var(--t1);
    color: var(--muted);
    text-decoration: underline;
    cursor: pointer;
  }
  .rest {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .rest[hidden] {
    display: none;
  }
</style>
