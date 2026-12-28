<script lang="ts">
  // Names to pick among many, topics or groups, as blocks: a filter narrows
  // them as one types, « tous » and « aucun » take or leave every name the
  // filter keeps. Past a few hundred, the first ones only, the filter finding
  // the others. Single takes one at most; free takes a name typed that is not
  // in the list, as a new one.
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';

  let {
    names,
    picked,
    onchange,
    title,
    name,
    single = false,
    free = false,
    marked,
    markWord,
    unknown,
    unknownWord,
  }: {
    names: string[];
    picked: string[];
    onchange: (picked: string[]) => void;
    title: string;
    /** Names the pieces for the tests: `${name}-<name>`, `-filter`, `-all`, `-none`, `-new`, `-picked`. */
    name: string;
    single?: boolean;
    free?: boolean;
    /** Names to point out, in the colour of a state, with what it means. */
    marked?: Set<string>;
    markWord?: string;
    /** Names whose mark could not be read: said in grey. */
    unknown?: Set<string>;
    unknownWord?: string;
  } = $props();

  // The blocks drawn; past this many names, a filter.
  const SHOWN = 200;
  const FILTER = 8;

  let q = $state('');

  const typed = $derived(q.trim());
  const needle = $derived(typed.toLowerCase());
  const found = $derived(needle ? names.filter((n) => n.toLowerCase().includes(needle)) : names);
  const on = $derived(new Set(picked));
  const fresh = $derived(free && typed && !names.includes(typed) ? typed : null);

  function flip(n: string) {
    if (single) onchange(on.has(n) ? [] : [n]);
    else onchange(on.has(n) ? picked.filter((x) => x !== n) : [...picked, n]);
  }

  const all = () => onchange([...new Set([...picked, ...found])]);
  function none() {
    const out = new Set(found);
    onchange(picked.filter((n) => !out.has(n)));
  }

  // Enter in the filter takes the new name, it does not send the form.
  function key(e: KeyboardEvent) {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    if (fresh) flip(fresh);
    else if (single && found.length === 1) flip(found[0]);
  }
</script>

<div class="names" data-testid={name}>
  <div class="top">
    <span class="title">{title}</span>
    {#if free || names.length > FILTER}
      <input type="search" autocomplete="off" spellcheck="false" placeholder={t(free ? 'names.typeNew' : 'names.filter')} aria-label={t(free ? 'names.typeNew' : 'names.filter')} bind:value={q} onkeydown={key} data-testid={`${name}-filter`} />
    {/if}
    <span class="spacer"></span>
    {#if single}
      <span class="count" data-testid={`${name}-picked`}>{picked[0] ?? t('names.noneChosen')}</span>
    {:else}
      <button type="button" class="bulk" onclick={all} data-testid={`${name}-all`}>{needle ? t('names.allFound', { n: num(found.length) }) : t('names.all')}</button>
      <button type="button" class="bulk" onclick={none} data-testid={`${name}-none`}>{t('names.none')}</button>
      <span class="count" data-testid={`${name}-picked`}>{tn('names.picked', picked.length, { total: num(names.length) })}</span>
    {/if}
  </div>
  <div class="grid" class:long={found.length > 30} role="group" aria-label={title}>
    {#if fresh}
      <button type="button" class="name fresh" aria-pressed={on.has(fresh)} onclick={() => fresh && flip(fresh)} data-testid={`${name}-new`}>{t('names.new', { name: fresh })}</button>
    {/if}
    {#each found.slice(0, SHOWN) as n (n)}
      {@const mark = !!marked?.has(n)}
      {@const unread = !!unknown?.has(n)}
      <button type="button" class="name" class:marked={mark} aria-pressed={on.has(n)} title={mark ? markWord : unread ? unknownWord : undefined} onclick={() => flip(n)} data-testid={`${name}-${n}`} data-marked={mark || undefined}>{n}{#if mark}<span class="tag">{markWord}</span>{:else if unread}<span class="tag unread">{unknownWord}</span>{/if}</button>
    {:else}
      {#if !fresh}<p class="muted nothing">{t('names.nothing')}</p>{/if}
    {/each}
  </div>
  {#if found.length > SHOWN}<p class="muted more" data-testid={`${name}-more`}>{t('names.more', { n: num(found.length - SHOWN) })}</p>{/if}
</div>

<style>
  .names {
    flex: 1 1 100%;
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.2rem 0.8rem;
    margin-bottom: 0.25rem;
    font-size: 0.74rem;
    color: var(--muted);
  }
  .top input {
    width: 16rem;
    font-size: 0.84rem;
    color: var(--text);
  }
  .bulk {
    padding: 0 0.45rem;
    font-size: 0.74rem;
  }
  .count {
    font-variant-numeric: tabular-nums;
    color: var(--text);
    font-weight: 500;
  }
  .grid {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
  }
  /* Many names: a box of its own height that scrolls. */
  .grid.long {
    max-height: 11.5rem;
    overflow-y: auto;
    padding: 2px;
    border-radius: var(--radius);
    background: var(--well);
  }
  /* A name each, square corners: not to be taken for a partition. */
  .name {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.1rem 0.5rem;
    border-radius: 4px;
    font-size: 0.78rem;
    font-weight: 500;
    background: var(--surface);
    border-color: var(--border-strong);
  }
  .name[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .name.fresh {
    border-style: dashed;
  }
  .name.marked {
    border-color: var(--warn);
    box-shadow: inset 0 0 0 1.5px var(--warn);
  }
  .tag {
    font-size: 0.66rem;
    font-weight: 600;
    color: var(--warn-ink);
  }
  .tag.unread {
    color: var(--muted);
  }
  .name[aria-pressed='true'] .tag {
    color: inherit;
  }
  .nothing,
  .more {
    margin: 0.15rem 0 0;
    font-size: 0.78rem;
  }
</style>
