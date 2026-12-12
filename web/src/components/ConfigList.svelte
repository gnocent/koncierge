<script lang="ts">
  // A configuration, of a topic or of a broker: what is set on the object comes
  // first and stands out, the rest is folded. What the API marks as sensitive
  // is never shown.
  import type { ConfigEntry } from '../lib/api';
  import { t, tn, tk } from '../lib/i18n';
  import { readableText } from '../lib/configReadable';
  import { timeOfDay } from '../lib/format';
  import { tip } from '../lib/tip';
  import ConfigOrigin from './ConfigOrigin.svelte';
  import Icon from './Icon.svelte';

  let {
    items,
    set,
    nothingSet,
    onedit,
    staleAt,
  }: {
    items: ConfigEntry[];
    /** Whether a source means set on the object. */
    set: (source: string) => boolean;
    /** Said when nothing is set on the object. */
    nothingSet: string;
    /** Hands a setting over to be changed, where that is possible. */
    onedit?: (e: ConfigEntry) => void;
    /** The cluster did not answer: the entries are what the collection knew at this date, and the origin of a value is not known. */
    staleAt?: number;
  } = $props();

  let q = $state('');
  let opened = $state(false);
  /** The lines unfolded (a click on the key): where the value comes from. */
  let unfolded = $state<Record<string, boolean>>({});

  const word = $derived(q.trim().toLowerCase());
  const shown = $derived(word ? items.filter((e) => e.key.toLowerCase().includes(word) || (!e.sensitive && e.value.toLowerCase().includes(word))) : items);
  const own = $derived(shown.filter((e) => set(e.source)));
  const rest = $derived(shown.filter((e) => !set(e.source)));
  // A search looks everywhere: nothing it finds stays folded.
  const open = $derived(opened || !!word);

  // What the collection keeps has no source, only a date.
  const source = (s: string) => (s ? tk(`config.source.${s}`, {}, s) : staleAt ? t('config.source.collected', { time: timeOfDay(staleAt) }) : '');
  /** The description of a setting that the catalogue knows; none for another (its readable value is shown all the same). */
  const doc = (key: string) => tk(`configdoc.${key}`, {}, '');
  /** Set on the object to something other than what Kafka would apply by default (only when Kafka told the default). */
  // The two are compared as the server reads them (a default in hours is the same as a value in milliseconds), the raw text when it gave none.
  const differs = (e: ConfigEntry) => {
    const d = e.default;
    if (!set(e.source) || !d) return false;
    const [a, b] = [e.readable, d.readable];
    return a && b && a.kind === b.kind && (a.value !== undefined || b.value !== undefined) ? a.value !== b.value || a.code !== b.code : d.value !== e.value;
  };
  /** The default of Kafka, in its form to read, with the name the broker gives it. */
  const defaultText = (e: ConfigEntry) => (e.default ? readableText(e.default.readable, e.key) || e.default.value : '');
</script>

{#snippet entry(e: ConfigEntry)}
  <div class="entry" class:editable={!!onedit} class:own={set(e.source)} data-testid={`config-entry-${e.key}`} data-sensitive={!!e.sensitive}>
    <span class="key" use:tip={doc(e.key) || e.key}><button class="unfold" aria-expanded={!!unfolded[e.key]} onclick={() => (unfolded[e.key] = !unfolded[e.key])} data-testid={`config-unfold-${e.key}`}>{e.key}</button>{#if differs(e)}<span class="differs" data-testid={`config-differs-${e.key}`} use:tip={t('config.differs.tip')}>{t('config.differs')}</span>{/if}</span>
    {#if e.sensitive}
      <span class="value masked" use:tip={t('config.sensitive')}>••••••••</span>
      <span class="readable"></span>
    {:else}
      <span class="value" use:tip={e.value}>{e.value || t('config.empty')}</span>
      <span class="readable" data-testid={`config-readable-${e.key}`}>{readableText(e.readable, e.key)}</span>
    {/if}
    <span class="source">{source(e.source)}</span>
    <span class="default" data-testid={`config-default-${e.key}`} use:tip={e.default ? `${e.default.name} = ${e.default.value}` : ''}>{defaultText(e) || '—'}</span>
    {#if onedit}<button class="pen" aria-label={t('action.config.editKey', { key: e.key })} use:tip={t('action.config.editKey', { key: e.key })} onclick={() => onedit(e)} data-testid={`config-pen-${e.key}`}><Icon name="pencil" size={13} /></button>{/if}
  </div>
  {#if unfolded[e.key]}<ConfigOrigin entry={e} stale={!!staleAt} />{/if}
{/snippet}

<div class="config" data-testid="config-list">
  <input type="search" placeholder={t('config.search')} aria-label={t('config.search')} bind:value={q} data-testid="config-search" />
  {#if own.length || rest.length}
    <div class="entry head" class:editable={!!onedit} aria-hidden="true">
      <span>{t('config.col.key')}</span><span>{t('config.col.raw')}</span><span>{t('config.col.readable')}</span><span>{t('config.col.origin')}</span><span>{t('config.col.default')}</span>{#if onedit}<span></span>{/if}
    </div>
  {/if}
  {#if own.length}
    <div class="list">
      {#each own as e (e.key)}{@render entry(e)}{/each}
    </div>
  {:else if !word}
    <p class="muted none" data-testid="config-nothing-set">{nothingSet}</p>
  {/if}
  {#if rest.length}
    <button class="fold" aria-expanded={open} onclick={() => (opened = !opened)} data-testid="config-rest">
      {open ? '▾' : '▸'}
      {tn('config.rest', rest.length)}
    </button>
    {#if open}
      <div class="list quiet">
        {#each rest as e (e.key)}{@render entry(e)}{/each}
      </div>
    {/if}
  {/if}
  {#if word && !shown.length}<p class="muted none">{t('org.none')}</p>{/if}
</div>

<style>
  .config {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  input {
    width: 20rem;
    max-width: 100%;
    font-size: var(--t1);
  }
  .list {
    display: grid;
    min-width: 0;
  }
  .entry {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 1.6fr) minmax(0, 1.4fr) minmax(0, 1fr) minmax(0, 1fr);
    gap: 0 var(--s2);
    align-items: baseline;
    padding: var(--s1) var(--s1);
    border-bottom: 1px solid var(--tile-border);
    font-size: var(--t1);
  }
  .entry.editable {
    grid-template-columns: minmax(0, 2fr) minmax(0, 1.6fr) minmax(0, 1.4fr) minmax(0, 1fr) minmax(0, 1fr) 1.6rem;
  }
  .entry.head {
    color: var(--muted);
    font-size: var(--t1);
    text-transform: none;
    padding-bottom: var(--s1);
  }
  .readable,
  .default {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .default {
    color: var(--muted);
    font-size: var(--t1);
  }
  .differs {
    margin-left: var(--s1);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: var(--layer);
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 400;
  }
  .unfold {
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    color: inherit;
    font-family: inherit;
    font-size: inherit;
    text-align: left;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .unfold:hover {
    color: var(--accent);
  }
  .unfold:active {
    transform: none;
  }
  .pen {
    padding: 0 var(--s1);
    border: none;
    background: none;
    box-shadow: none;
    color: var(--muted);
    line-height: 1;
  }
  .pen:hover {
    color: var(--accent);
  }
  .entry.own {
    background: var(--layer);
    font-weight: 500;
  }
  .key,
  .value {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .value {
    font-family: var(--mono);
    font-size: var(--t1);
  }
  .masked {
    letter-spacing: 0.08em;
    color: var(--muted);
  }
  .source {
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 400;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .quiet .entry {
    color: var(--muted);
  }
  .quiet .value {
    color: var(--text);
  }
  .fold {
    justify-self: start;
    border: none;
    background: none;
    box-shadow: none;
    padding: var(--s1) var(--s1);
    color: var(--muted);
    font-size: var(--t1);
  }
  .fold:hover {
    color: var(--accent);
  }
  .fold:active {
    transform: none;
  }
  .none {
    margin: 0;
    font-size: var(--t1);
  }
</style>
