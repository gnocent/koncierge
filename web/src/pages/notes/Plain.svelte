<script lang="ts">
  // Nothing written yet: what a note is for, the one gesture, and where to start.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { t } from '../../lib/i18n';
  import { second, type GridObject } from './grid';
  import type { Words } from './top';

  let {
    objects,
    words,
    writes,
    past,
    onwrite,
    link,
  }: {
    /** Those of the board: already ranked, the alerts first. */
    objects: GridObject[];
    words: Words;
    writes: boolean;
    past: boolean;
    onwrite: () => void;
    link: (o: GridObject) => string;
  } = $props();

  const first = $derived(objects.filter((o) => o.level === 'alert' || o.level === 'critical').slice(0, 3));
</script>

<div class="plain" data-testid="notes-empty">
  <!-- The sheet nobody has written yet: dashed, its corner turned. -->
  <svg class="sheet" width="68" height="84" viewBox="-1 -1 70 86" aria-hidden="true">
    <path d="M9 0H46L68 22V75a9 9 0 0 1-9 9H9a9 9 0 0 1-9-9V9a9 9 0 0 1 9-9Z" />
    <path d="M46 0v15a7 7 0 0 0 7 7h15" />
    <path d="M14 36h34M14 50h40M14 64h24" />
  </svg>
  <p class="say"><b>{t('fi.plain.say')}</b></p>
  {#if !past}
    <button type="button" class="go" disabled={!writes} onclick={onwrite} data-testid="note-first">{t('fi.plain.write')}</button>
    {#if !writes}<span class="muted" data-testid="notes-readonly">{t('fi.missing.reserved')}</span>{/if}
  {/if}
  {#if first.length}
    <p class="muted">{t('fi.plain.start')}</p>
    <ul>
      {#each first as o (`${o.kind}:${o.name}`)}
        <li class:alert={o.level === 'alert'}>
          <a href={link(o)} title={o.name}>
            <svg width="24" height="24" aria-hidden="true"><DrawPicto name={o.kind === 'group' ? 'people' : 'queue'} x={0} y={0} size={24} /></svg>
            <span><b>{o.name}</b><span>{o.level === 'alert' ? second(o, words.t) : t('fi.key.critical')}</span></span>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .plain {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    flex: 1;
    gap: var(--s3);
    min-width: 0;
    min-height: 320px;
    padding: var(--s4);
    text-align: center;
  }
  .sheet {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.6;
    stroke-dasharray: 5 4;
    stroke-linejoin: round;
    opacity: 0.6;
  }
  p {
    margin: 0;
  }
  .say {
    font-size: var(--t3);
  }
  ul {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: var(--s3);
    width: 100%;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    flex: 0 1 300px;
    min-width: 0;
    border: 2px solid var(--warn);
    border-radius: var(--r2);
  }
  li.alert {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  a {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    text-align: left;
    color: inherit;
  }
  svg {
    flex: none;
  }
  a > span {
    display: grid;
    min-width: 0;
  }
  b {
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .go {
    font-weight: 500;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
</style>
