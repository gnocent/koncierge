<script lang="ts">
  // The search in the page that was read: it does not read again, it looks in the text on the screen, which is the text the server sent (masked
  // where a rule hides it), and jumps from one message that holds it to the next.
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import Icon from '../Icon.svelte';

  let { text = $bindable(''), found, at, total, onstep }: { text: string; found: number; at: number; total: number; onstep: (by: 1 | -1) => void } = $props();
</script>

<div class="search" data-testid="page-search-box">
  <input type="search" bind:value={text} placeholder={t('messages.search.ph')} aria-label={t('messages.search.label')} data-testid="page-search" onkeydown={(e) => e.key === 'Enter' && onstep(e.shiftKey ? -1 : 1)} />
  {#if text.trim()}
    <span class="count muted small" data-testid="page-search-count">{found ? t('messages.search.count', { at: num(at + 1), found: num(found), n: tn('messages.search.of', found), total: num(total) }) : t('messages.search.none')}</span>
    <button type="button" disabled={found < 2} onclick={() => onstep(-1)} aria-label={t('messages.search.prev')} data-testid="page-search-prev"><Icon name="chevron" size={12} /></button>
    <button type="button" disabled={found < 2} onclick={() => onstep(1)} aria-label={t('messages.search.next')} data-testid="page-search-next"><Icon name="chevron" size={12} /></button>
    <button type="button" onclick={() => (text = '')} aria-label={t('messages.search.clear')} data-testid="page-search-clear">×</button>
  {/if}
</div>

<style>
  .search {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  input {
    width: 14rem;
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  button {
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .count {
    white-space: nowrap;
  }
  button:nth-of-type(1) :global(svg) {
    transform: rotate(-90deg);
  }
  button:nth-of-type(2) :global(svg) {
    transform: rotate(90deg);
  }
</style>
