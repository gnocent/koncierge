<script lang="ts">
  // The note the address keeps, in the column of the right of Notes (v34, FI-1): its title, what it is about, who and when, its keywords,
  // how fresh it is, its text (the Markdown shown, the HTML kept as text) and the ways to the team, the cluster and the journal. The list
  // stays visible at its side. The confirmation of a deletion is asked here; the gestures are in the bar of the screen.
  import type { Note } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { freshnessDays } from '../../lib/notesGroups';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import NoteText from '../NoteText.svelte';
  import NoteFreshness from './NoteFreshness.svelte';

  let {
    note,
    status,
    writable,
    asking,
    busy,
    failure,
    about,
    links,
    onask,
    onremove,
  }: {
    note: Note | null;
    status: 'loading' | 'ok' | 'gone' | 'failed';
    /** The person operates the cluster of the note (or, for a note about none, some cluster). */
    writable: boolean;
    asking: boolean;
    busy: boolean;
    failure: string;
    /** What the note is about, in words. */
    about: string;
    links: { close: string; team?: string; cluster?: string; journal: string };
    onask: () => void;
    onremove: () => void;
  } = $props();

  // The instant is read once, with the note: the sheet does not move while it is open.
  const now = Math.floor(Date.now() / 1000);

  // Its three ways leave the screen of the notes: all go under « Open ».
  const ouvrir = $derived<Entree[]>([
    ...(links.team ? [{ key: 'team', picto: 'people' as const, label: t('notes.go.team', { name: note?.team ?? '' }), href: links.team, testid: 'note-team-link' }] : []),
    ...(links.cluster ? [{ key: 'cluster', picto: 'cluster' as const, label: note?.cluster ?? '', href: links.cluster, testid: 'note-cluster-link' }] : []),
    { key: 'journal', picto: 'bell', label: t('notes.go.journal'), href: links.journal, testid: 'note-journal-link' },
  ]);
</script>

<div data-testid="note-sheet">
  <div class="line">
    <b class="kind">{t('notes.sheet')}</b>
    <a class="close" href={links.close} data-testid="notes-back">{t('notes.close')}</a>
  </div>
  {#if status === 'gone'}
    <p class="banner warn" data-testid="note-gone">{t('notes.gone')}</p>
  {:else if status === 'failed'}
    <p class="banner warn">{t('common.error', { msg: t('notes.unreadable') })}</p>
  {:else if note}
    <section data-testid="note">
      <h2 data-testid="note-heading">{note.title}</h2>
      <div class="id">
        <span class="badge" data-testid="note-about">{about}</span>
        <span data-testid="note-by">{t('notes.by', { author: note.author, created: dateTime(note.created), updated: dateTime(note.updated) })}</span>
      </div>
      <div class="id">
        {#each note.keywords as k (k)}<span class="kw">{k}</span>{:else}<span class="kw none">{t('notes.noKeyword')}</span>{/each}
        <NoteFreshness days={freshnessDays(note, now)} wide />
      </div>
      {#if asking}
        <div class="banner warn ask" data-testid="note-ask">
          <span>{t('notes.delete.ask', { title: note.title })}</span>
          <button class="act danger" disabled={busy} onclick={onremove} data-testid="note-delete-confirm">{t('notes.delete.confirm')}</button>
          <button onclick={onask}>{t('notes.delete.keep')}</button>
        </div>
      {/if}
      {#if failure}<p class="banner warn" data-testid="note-failure">{failure}</p>{/if}
      <NoteText text={note.body} testid="note-text" />
      {#if !writable}
        <p class="muted small" data-testid="note-readonly">{note.cluster ? t('notes.readonly.cluster', { cluster: note.cluster }) : t('notes.readonly')}</p>
      {/if}
      <div class="go"><ObjectMenu {ouvrir} titre={`${note.title} · ${t('notes.menu.type')}`} testid="note-menu" /></div>
    </section>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</div>

<style>
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .kind {
    font-size: var(--t3);
  }
  .close {
    margin-left: auto;
  }
  h2 {
    margin: var(--s2) 0;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .id {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin: var(--s1) 0 var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .kw {
    padding: 0 var(--s2);
    border-radius: var(--r2);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  .kw.none {
    background: var(--surface-2);
    color: var(--muted);
  }
  .ask {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
  }
  .small {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
