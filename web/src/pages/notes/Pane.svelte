<script lang="ts">
  // The note opened, on a sheet of paper beside the drawing: it alone scrolls. With several notes on an object, a line to go from one
  // to the other.
  import type { Snippet } from 'svelte';
  import NoteText from '../../components/NoteText.svelte';
  import { timeOfDay } from '../../lib/format';
  import { date } from '../../lib/groupSay';
  import type { Note } from '../../lib/api';
  import type { BoardNote } from '../../lib/api/flow';
  import { t } from '../../lib/i18n';

  let {
    note,
    status,
    listed,
    others,
    object,
    links,
    dead,
    readAt,
    onpick,
    scene,
    missing,
  }: {
    note: Note | null;
    status: 'loading' | 'ok' | 'gone' | 'failed';
    /** The note as the board lists it: why it is to be read again. */
    listed?: BoardNote;
    /** The notes of the object chosen. */
    others: BoardNote[];
    /** The object chosen, when nothing is opened. */
    object?: string;
    links: ReadonlyMap<string, string>;
    dead: ReadonlySet<string>;
    /** When the objects were read, ms, if the cluster no longer answers. */
    readAt?: number;
    onpick: (id: number) => void;
    /** The object of the note and what it reads, above the paper. */
    scene?: Snippet;
    /** Shown in place of the paper when no note speaks of the object. */
    missing?: Snippet;
  } = $props();

  const where = (n: Note) => n.cluster || n.team || t('fi.shelf.general');
  const stale = $derived(listed?.stale);
</script>

<div class="pane" data-testid="notes-pane">
  <div class="head" class:warn={readAt !== undefined}>
    {readAt !== undefined ? t('fi.pane.readAt', { time: timeOfDay(readAt) }) : note || !object ? t('fi.pane.open') : t('fi.pane.missing')}
  </div>
  {@render scene?.()}
  {#if others.length > 1}
    <div class="several" role="group" aria-label={t('fi.pane.several')}>
      {#each others as n (n.id)}
        <button type="button" aria-pressed={n.id === note?.id} title={n.title} onclick={() => onpick(n.id)} data-testid="notes-pane-note">{n.title}</button>
      {/each}
    </div>
  {/if}
  {#if note}
    <article class="paper">
      {#if stale}
        <p class="stale" data-testid="notes-pane-stale">
          {stale.kind === 'gone' ? t(`fi.pane.gone.${stale.object}`, { date: stale.at === undefined ? '' : date(stale.at / 1000) }) : t('fi.pane.moved', { team: stale.team ?? '' })}
        </p>
      {/if}
      <header>
        <h2 data-testid="note-heading">{note.title}</h2>
        <p class="muted">{t('fi.pane.by', { where: where(note), date: date(note.updated) })}</p>
      </header>
      <!-- A part that scrolls is a stop of the keyboard. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div class="text" tabindex="0" role="region" aria-label={note.title}>
        <NoteText text={note.body} testid="note-text" {links} {dead} />
      </div>
      {#if note.keywords.length}
        <ul class="kw">{#each note.keywords as k (k)}<li>{k}</li>{/each}</ul>
      {/if}
    </article>
  {:else if missing && !others.length && status !== 'gone'}
    {@render missing()}
  {:else}
    <div class="paper none">
      {#if status === 'loading' && others.length}
        <p class="muted loading">{t('common.loading')}</p>
      {:else if status === 'gone'}
        <p>{t('notes.gone')}</p>
      {:else if status === 'failed' && others.length}
        <p>{t('common.error', { msg: t('notes.unreadable') })}</p>
      {:else}
        <p><b>{object ? t('fi.pane.none') : t('fi.pane.pick')}</b></p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .pane {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    min-height: 0;
  }
  .head {
    min-height: 26px;
    /* The search of the card stands at its right. */
    width: calc(100% - 140px);
    line-height: 26px;
    font-size: var(--t2);
    color: var(--muted);
  }
  .head.warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .several {
    display: flex;
    gap: var(--s1);
    overflow-x: auto;
  }
  .several button {
    flex: 0 1 auto;
    min-width: 4rem;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: var(--t1);
  }
  .several button[aria-pressed='true'] {
    border-color: var(--accent);
    color: var(--accent);
    font-weight: 600;
  }
  .paper {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    min-height: 0;
    overflow: hidden;
    background: var(--surface);
    border: 2px solid var(--accent);
    border-radius: var(--r2);
    border-top-right-radius: 22px;
  }
  .none {
    justify-content: center;
    align-items: center;
    padding: var(--s3);
    text-align: center;
    border: 2px dashed var(--border-strong);
  }
  .stale {
    margin: 0;
    padding: var(--s2) var(--s4);
    background: color-mix(in srgb, var(--warn) 10%, var(--surface));
    border-bottom: 1px solid var(--warn);
    color: var(--warn-ink);
    font-weight: 600;
    font-size: var(--t2);
  }
  header {
    padding: var(--s3) var(--s4) 0;
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  header p {
    margin: var(--s1) 0 0;
    font-size: var(--t2);
  }
  .text {
    flex: 1 1 0;
    min-height: 0;
    overflow: auto;
    padding: var(--s2) var(--s4);
  }
  .text :global(.name) {
    color: var(--accent);
  }
  .text :global(s.name) {
    color: var(--bad-ink);
  }
  .kw {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0;
    padding: var(--s2) var(--s4) var(--s3);
    list-style: none;
    font-size: var(--t1);
  }
  .kw li {
    padding: 0 var(--s2);
    border: 1px solid color-mix(in srgb, var(--series-1) 60%, var(--surface));
    border-radius: 999px;
  }
</style>
