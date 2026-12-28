<script lang="ts">
  // The bar above the list: search in what was read, what every message says the same, compare two, choose the columns, keep the reading.
  import ViewSwitch from '../../../components/frame/ViewSwitch.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Message } from '../../../lib/api/messages';
  import { num } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import type { ReadView } from '../../../lib/messages/columns.svelte';
  import { messagesHolding } from '../../../lib/messages/find';
  import type { Facts } from './facts';

  let { items, facts, fields, shown, picked, comparing, saving, onfound, oncompare, onhandled, onprevious, oncolumn, onsave, live, onfreeze, view, onview }: {
    /** In the order of the lines. */
    items: Message[];
    facts: Facts | null;
    /** Every field that can be a column. */
    fields: string[];
    /** Those that are one now. */
    shown: string[];
    picked: number;
    comparing: boolean;
    saving: boolean;
    /** The message the search stands on. */
    onfound: (m: Message) => void;
    oncompare: () => void;
    /** Each is absent when the page does not hold both messages. */
    onhandled?: () => void;
    onprevious?: () => void;
    oncolumn: (name: string) => void;
    onsave: () => void;
    /** The list follows the topic: it can be held, and there is nothing to keep. */
    live?: { running: boolean; frozen: boolean };
    onfreeze: () => void;
    /** Columns or JSON text; absent when no value read is JSON. */
    view?: ReadView;
    onview: (view: ReadView) => void;
  } = $props();

  let query = $state('');
  let at = $state(0);
  let choosing = $state(false);
  let comparingWith = $state(false);
  const pickOne = (go: () => void) => {
    comparingWith = false;
    go();
  };
  const hits = $derived(messagesHolding(items, query));
  function go(to: number) {
    if (!hits.length) return;
    at = (to + hits.length) % hits.length;
    onfound(items[hits[at]]);
  }
</script>

<label class="find">
  <svg width="15" height="15" aria-hidden="true"><DrawPicto name="magnifier" x={0} y={0} size={15} /></svg>
  <input autocomplete="off" bind:value={query} oninput={() => go(0)} onkeydown={(e) => e.key === 'Enter' && !e.ctrlKey && (e.preventDefault(), go(at + (e.shiftKey ? -1 : 1)))} placeholder={tn('mread.list.find', items.length, { n: num(items.length) })} aria-label={tn('mread.list.find', items.length, { n: num(items.length) })} data-testid="messages-find" />
</label>
{#if query.trim()}
  <span class="muted" role="status" data-testid="messages-find-count">{t('mread.list.found', { i: num(hits.length ? Math.min(at, hits.length - 1) + 1 : 0), total: num(hits.length) })}</span>
  <button type="button" class="btn" disabled={!hits.length} onclick={() => go(at - 1)} aria-label={t('mread.list.previous')}>↑</button>
  <button type="button" class="btn" disabled={!hits.length} onclick={() => go(at + 1)} aria-label={t('mread.list.next')}>↓</button>
{/if}
{#if facts?.same.length}
  <p class="same" title={facts.same.map((s) => `${s.name} ${s.text}`).join(', ')}>{t('mread.list.same')} {#each facts.same.slice(0, 3) as s, i (s.name)}{i ? ', ' : ''}{s.name.slice(s.name.lastIndexOf('.') + 1)} <b>{s.text}</b>{/each}</p>
{/if}
<span class="gap"></span>
{#if live?.running}
  <button type="button" class="btn" aria-pressed={live.frozen} onclick={onfreeze} data-testid="tail-freeze">{t('mread.list.freeze')}</button>
{/if}
<button type="button" class="btn" disabled={picked !== 2} title={picked === 2 ? undefined : t('mread.list.compareWhy')} aria-expanded={comparing} onclick={oncompare} data-testid="messages-compare">{t('mread.list.compare')}{picked ? ` ${picked}` : ''}</button>
{#if onhandled || onprevious}
  <div class="cols">
    <button type="button" class="btn" aria-expanded={comparingWith} aria-label={t('mread.list.compareMore')} title={t('mread.list.compareMore')} onclick={() => (comparingWith = !comparingWith)} data-testid="messages-compare-more">▾</button>
    {#if comparingWith}
      <div class="pop" role="group" aria-label={t('mread.list.compareMore')}>
        {#if onhandled}<button type="button" class="btn" onclick={() => pickOne(onhandled)} data-testid="selection-compare-last">{t('msgcmp.last')}</button>{/if}
        {#if onprevious}<button type="button" class="btn" onclick={() => pickOne(onprevious)} data-testid="shape-previous">{t('msgshape.previous')}</button>{/if}
      </div>
    {/if}
  </div>
{/if}
{#if view}
  <ViewSwitch noms valeur={view} onchange={(id) => onview(id as ReadView)} items={[
    { id: 'columns', titre: t('mread.view.columns'), picto: 'table', testid: 'messages-view-columns' },
    { id: 'json', titre: t('mread.view.json'), picto: 'note', testid: 'messages-view-json' },
  ]} />
{/if}
{#if fields.length > 1 && view !== 'json'}
  <div class="cols">
    <button type="button" class="btn" aria-expanded={choosing} onclick={() => (choosing = !choosing)} data-testid="messages-columns">{t('mread.list.columns', { n: shown.length, total: fields.length })}</button>
    {#if choosing}
      <div class="pop" role="group" aria-label={t('messages.cols')}>
        {#each fields as f (f)}
          <label><input type="checkbox" checked={shown.includes(f)} onchange={() => oncolumn(f)} data-testid={`messages-column-${f}`} />{f}</label>
        {/each}
      </div>
    {/if}
  </div>
{/if}
{#if !live}
  <button type="button" class="btn" aria-expanded={saving} onclick={onsave} data-testid="messages-save-action">{t('mread.list.save')}</button>
{/if}

<style>
  .find {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .find input {
    width: 16rem;
    border: 0;
    background: none;
  }
  .same {
    min-width: 0;
    margin: 0;
    overflow: hidden;
    color: var(--muted);
    font-size: var(--t2);
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .same b {
    color: var(--text);
    font-weight: 600;
  }
  .gap {
    flex: 1;
  }
  .cols {
    position: relative;
  }
  .pop {
    position: absolute;
    top: 100%;
    right: 0;
    z-index: 5;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    max-height: 320px;
    overflow: auto;
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    white-space: nowrap;
  }
</style>
