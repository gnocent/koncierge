<script lang="ts">
  // The filters of a reading, as blocks: each one says what it looks at, how, and what for. The blocks pile up by « ET »: a
  // message is kept when it holds all of them, and, when there is a group « OU » (one, no nesting), at least one block of it.
  // The form writes them to the address; the older five filters are the blocks that say « contient ».
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { LIMITS, any, fault, newBlock, phrase, plain, type Block, type Blocks } from '../../lib/messages/where';
  import FilterBlock from './FilterBlock.svelte';
  import Info from '../Info.svelte';

  let {
    blocks,
    onchange,
    exportOff,
    onexport,
  }: {
    blocks: Blocks;
    onchange: (b: Blocks) => void;
    /** Why the Export button of the form is off, when it is. */
    exportOff?: string;
    /** Takes the focus to the Export button of the form. */
    onexport: () => void;
  } = $props();
  // « Exporter pour traiter à froid »: a condition finer than the blocks is made on the file of an export. The link takes the focus to the
  // Export button when it can be used; when it is off, the note says why and what turns it on.
  let cold = $state(false);
  function goCold() {
    if (exportOff) cold = !cold;
    else {
      cold = false;
      onexport();
    }
  }

  // The first block of an older kind keeps the older names of its zones, for the tests and the links to them.
  const legacyOf = (b: Block, seen: Set<string>): string | undefined => {
    const id = b.on === 'key' && b.op === 'contains' ? 'messages-key' : b.on === 'value' && b.op === 'contains' ? 'messages-value' : b.on === 'value' && b.op === 'fields_contain' ? 'messages-decoded' : b.on === 'header' && (b.op === 'contains' || b.op === 'present') ? 'messages-header' : b.on === 'field' && (b.op === 'contains' || b.op === 'present') ? 'messages-field' : undefined;
    if (!id || seen.has(id)) return undefined;
    seen.add(id);
    return id;
  };
  const names = $derived.by(() => {
    const seen = new Set<string>();
    return blocks.and.map((b) => legacyOf(b, seen));
  });

  type Group = 'and' | 'or';
  const set = (g: Group, i: number, b: Block) => onchange({ ...blocks, [g]: blocks[g].map((x, j) => (j === i ? b : x)) });
  const remove = (g: Group, i: number) => onchange({ ...blocks, [g]: blocks[g].filter((_, j) => j !== i) });
  const add = (g: Group) => onchange({ ...blocks, [g]: [...blocks[g], newBlock()] });
  const sentence = $derived(plain(blocks));
</script>

{#snippet tokens()}
  {#if any(blocks)}
    <p class="tokens" role="group" aria-label={t('donnees.fb.tokens')} data-testid="messages-fb-tokens">
      {#each ['and', 'or'] as const as g (g)}
        {#each blocks[g] as b, i (i)}
          {#if !fault(b)}
            <span class="token" data-testid={`messages-fb-token-${g}${i}`}>{phrase(b)}<button type="button" aria-label={t('donnees.fb.tokenOff', { what: phrase(b) })} onclick={() => remove(g, i)} data-testid={`messages-fb-token-off-${g}${i}`}>✕</button></span>
          {/if}
        {/each}
      {/each}
    </p>
  {/if}
{/snippet}

{#snippet group(g: Group, max: number)}
  {#each blocks[g] as b, i (i)}
    <FilterBlock block={b} id={`messages-fb-${g}${i}`} legacy={g === 'and' ? names[i] : undefined} prefix={i === 0 ? t('messages.fb.if') : t(g === 'and' ? 'messages.fb.and' : 'messages.fb.or')} onchange={(nb) => set(g, i, nb)} onremove={() => remove(g, i)} />
  {/each}
  <div class="row">
    <button type="button" onclick={() => add(g)} disabled={blocks[g].length >= max} data-testid={`messages-fb-${g === 'and' ? 'add' : 'or-add'}`}>{t(g === 'and' ? 'messages.fb.add' : 'messages.fb.addOr')}</button>
    {#if blocks[g].length}<span class="muted small" data-testid={`messages-fb-${g === 'and' ? 'count' : 'or-count'}`}>{t('messages.fb.count', { n: num(blocks[g].length), max: num(max) })}{blocks[g].length >= max ? ` · ${t('messages.fb.full')}` : ''}</span>{/if}
  </div>
{/snippet}

<div class="filters" class:empty={!any(blocks)} data-testid="messages-filters">
  <p class="head">
    <b>{t('messages.filters')}</b> <span class="muted small">{t('messages.fb.optional')}</span>
    <Info text={t('messages.fb.help')} />
  </p>
  {@render tokens()}
  {#if !any(blocks)}
    <p class="muted small" data-testid="messages-fb-none">{t('messages.fb.nothing')}</p>
  {/if}
  {@render group('and', LIMITS.and)}
  {#if blocks.or.length}
    <p class="head orhead" data-testid="messages-fb-or-head"><b>{t('messages.fb.orHead')}</b> <span class="muted small">{t('messages.fb.orNote')}</span></p>
  {/if}
  {@render group('or', LIMITS.or)}
  {#if sentence}<p class="plain" data-testid="messages-fb-plain">{sentence}</p>{/if}
  <p class="row muted small">
    {#if any(blocks)}<button type="button" class="link" onclick={() => onchange({ and: [], or: [] })} data-testid="messages-fb-clear">{t('messages.fb.clear')}</button>{/if}
    <span>{t('messages.fb.cold')} <button type="button" class="link" aria-expanded={exportOff ? cold : undefined} onclick={goCold} data-testid="messages-fb-cold">{t('messages.fb.coldGo')}</button></span>
  </p>
  {#if cold && exportOff}<p class="muted small" data-testid="messages-fb-cold-note">{t('messages.fb.coldOff', { why: exportOff })} {t('messages.fb.coldNote')}</p>{/if}
  <p class="muted small keys" title={t('messages.fb.keys')}>{t('messages.fb.keys')}</p>
</div>

<style>
  .filters {    display: grid;    gap: var(--s1);  }
  .filters p {    margin: 0;  }
  .filters.empty .keys {    flex: 1 1 8rem;    min-width: 0;    white-space: nowrap;    overflow: hidden;    text-overflow: ellipsis;  }
  /* No filter yet: the head, the buttons and the keys on one line (two when narrow), not one line each. */
  .filters.empty {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s3);  }
  .head {    display: flex;    align-items: center;    flex-wrap: wrap;    gap: var(--s1) var(--s1);    font-size: var(--t1);  }
  .row {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s3);  }
  .tokens {    display: flex;    flex-wrap: wrap;    gap: var(--s1);  }
  .token {    display: inline-flex;    align-items: center;    gap: var(--s1);    padding: 0 var(--s1) 0 var(--s2);    border: 1px solid var(--pick-border);    border-radius: var(--r2);    background: var(--surface);    font-size: var(--t1);  }
  .token button {    padding: 0 var(--s1);    border: 0;    background: none;    color: var(--muted);    font-family: inherit; font-size: inherit; line-height: inherit;    cursor: pointer;  }
  .plain {    padding: var(--s1) var(--s2);    border-left: 3px solid var(--accent-ring);    font-size: var(--t1);  }
  .small {    font-size: var(--t1);  }
  button.link {    padding: 0;    border: 0;    background: none;    color: var(--accent);    font-family: inherit; font-size: inherit; line-height: inherit;    cursor: pointer;  }
  button.link:hover {    text-decoration: underline;  }
</style>
