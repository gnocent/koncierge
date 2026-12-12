<script lang="ts">
  // The search in one value: how many times the text is there, on which lines, and a jump from one to the next. It looks in the text that is
  // shown (masked where a rule hides it); a value cut at 64 KiB for the screen is searched as far as it is shown, and says so.
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import Icon from '../Icon.svelte';

  let { query = $bindable(''), count, at, lines, truncated, size, onstep }: { query: string; count: number; at: number; /** The line of each occurrence, from 1. */ lines: number[]; truncated: boolean; size: string; onstep: (by: 1 | -1) => void } = $props();

  const where = $derived(lines.length > 6 ? `${lines.slice(0, 6).map(num).join(', ')}…` : lines.length > 1 ? `${lines.slice(0, -1).map(num).join(', ')} ${t('messages.vsearch.and')} ${num(lines[lines.length - 1])}` : lines.map(num).join(''));
</script>

<div class="vs" data-testid="value-search-box">
  <input type="search" bind:value={query} placeholder={t('messages.vsearch.ph')} aria-label={t('messages.vsearch.label')} data-testid="value-search" onkeydown={(e) => e.key === 'Enter' && onstep(e.shiftKey ? -1 : 1)} />
  {#if query}
    <span class="muted small" data-testid="value-search-count">{count ? t('messages.vsearch.count', { at: num(at + 1), n: num(count) }) : t('messages.vsearch.none')}</span>
    <button type="button" disabled={count < 2} onclick={() => onstep(-1)} aria-label={t('messages.search.prev')} data-testid="value-search-prev"><Icon name="chevron" size={12} /></button>
    <button type="button" disabled={count < 2} onclick={() => onstep(1)} aria-label={t('messages.search.next')} data-testid="value-search-next"><Icon name="chevron" size={12} /></button>
    <button type="button" onclick={() => (query = '')} aria-label={t('messages.search.clear')} data-testid="value-search-clear">×</button>
  {/if}
  {#if query && count}<span class="muted small" data-testid="value-search-lines">{t('messages.vsearch.lines', { where })}</span>{/if}
  {#if truncated}<span class="muted small" data-testid="value-search-cut">{t('messages.vsearch.cut', { size })}</span>{/if}
</div>

<style>
  .vs {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    margin: var(--s1) 0;
  }
  input {
    width: 12rem;
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  button {
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  button:nth-of-type(1) :global(svg) {
    transform: rotate(-90deg);
  }
  button:nth-of-type(2) :global(svg) {
    transform: rotate(90deg);
  }
</style>
