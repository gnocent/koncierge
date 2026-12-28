<script lang="ts">
  // « No note speaks of it »: what is already known of the object, the questions to answer, and the button that writes it.
  import { t } from '../../lib/i18n';
  import type { GridObject } from './grid';
  import { asks, facts, type Links } from './missing';
  import type { Words } from './top';

  let {
    object,
    links,
    now,
    words,
    writes,
    past,
    onwrite,
  }: {
    object: GridObject;
    /** What it reads or who reads it; a part not read is absent. */
    links: Links;
    now: number;
    words: Words;
    writes: boolean;
    past: boolean;
    onwrite: () => void;
  } = $props();
</script>

<div class="paper" class:alert={object.level === 'alert'} data-testid="notes-missing">
  <p class="head"><b>{t('fi.pane.none')}</b></p>
  <p class="muted">{t('fi.missing.known')}</p>
  <dl>
    {#each facts(object, links, now, words) as [name, value] (name)}
      <dt>{name}</dt>
      <dd>{value}</dd>
    {/each}
  </dl>
  <p class="muted">{t('fi.missing.toWrite')}</p>
  <ul>
    {#each asks(object.kind, words) as a (a)}<li>{a}</li>{/each}
  </ul>
  {#if !past}
    <div class="write">
      <button type="button" class="go" disabled={!writes} onclick={onwrite} data-testid="notes-missing-write">{t('fi.missing.write')}</button>
      {#if !writes}<span class="muted">{t('fi.missing.reserved')}</span>{/if}
    </div>
  {/if}
</div>

<style>
  .paper {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    gap: var(--s2);
    min-height: 0;
    overflow: auto;
    padding: var(--s3) var(--s4);
    background: var(--surface);
    border: 2px dashed var(--warn);
    border-radius: var(--r2);
    border-top-right-radius: 22px;
    position: relative;
    font-size: var(--t2);
  }
  /* The corner folded, as of a sheet not yet written. */
  .paper::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    width: 22px;
    height: 22px;
    background: linear-gradient(225deg, var(--surface) 50%, color-mix(in srgb, var(--series-1) 25%, var(--surface)) 50%);
    border-left: 2px dashed var(--warn);
    border-bottom: 2px dashed var(--warn);
    border-bottom-left-radius: 9px;
  }
  .paper.alert::after,
  .paper.alert {
    border-color: var(--bad);
  }
  p {
    margin: 0;
  }
  .head {
    font-size: var(--t3);
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
  }
  dd {
    margin: 0;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  ul {
    display: grid;
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    padding: var(--s2) var(--s3);
    border: 1px dashed var(--accent);
    border-radius: var(--r2);
  }
  .write {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3);
    margin-top: auto;
  }
  .go {
    font-weight: 500;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
</style>
