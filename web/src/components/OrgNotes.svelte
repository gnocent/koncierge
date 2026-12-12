<script lang="ts">
  // The notes of the organization, in the organization's tabs: a list (title, keywords,
  // what each is about, who, when) with a search and a filter by what they are about, as
  // blocks; one note read, with its Markdown shown and its HTML kept as text; and, for
  // whoever operates a cluster, the writing, the change and the deletion. A note has
  // its own address (?note=): the assistant and people link to it. The list is the
  // person's own: a note about a cluster they have no role on is not there.
  import { untrack, type Snippet } from 'svelte';
  import { api, type Note, type NoteItem, type NoteQuery } from '../lib/api';
  import { dateTime, utc } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import NoteEditor from './NoteEditor.svelte';
  import NoteKeywordCards from './organisation/NoteKeywordCards.svelte';
  import NoteFreshness from './organisation/NoteFreshness.svelte';
  import NoteSubjects from './organisation/NoteSubjects.svelte';
  import { freshnessDays, keywordGroups, subjectGroups } from '../lib/notesGroups';
  import ViewSwitch, { type ViewItem } from './frame/ViewSwitch.svelte';

  let {
    cluster,
    views,
    mode,
    onview,
    filter,
    note,
    teams,
    canWrite,
    link,
    aboutWords,
    refresh,
    creating = $bindable(),
    editing = $bindable(),
    draft = $bindable(),
    onsaved,
  }: {
    cluster: string;
    views: ViewItem[];
    mode: string;
    onview: (id: string) => void;
    /** The line « Filtrer » of the page, drawn under the views (not while a note is written). */
    filter?: Snippet;
    /** The note the address keeps, read by the page (it shows it at the right); here, only to change it. */
    note: Note | null;
    teams: string[];
    canWrite: boolean;
    link: (id: number | null) => string;
    aboutWords: (n: { cluster?: string; team?: string }) => string;
    /** Changes with each note written, changed or deleted: the list is read again. */
    refresh: number;
    creating: boolean;
    editing: boolean;
    /** The text and the state of the editor, for the preview and the buttons that the page draws at the right. */
    draft: { body: string; ready: boolean; busy: boolean };
    onsaved: (n: Note) => void;
  } = $props();

  const PAGE = 50;

  const q = $derived(router.query.get('q') ?? '');
  const about = $derived(router.query.get('about') ?? '');
  /** The keyword the notes read are kept to: the API has no filter for it, so it is applied to what was read. */
  const kw = $derived(router.query.get('kw') ?? '');

  /** What the filter by what a note is about asks of the API. */
  function scope(a: string): NoteQuery {
    if (a === 'general') return { general: true };
    if (a.startsWith('team:')) return { team: a.slice(5) };
    if (a.startsWith('cluster:')) return { cluster: a.slice(8) };
    return {};
  }

  // --- the list --------------------------------------------------------------------------
  let list = $state.raw<{ total: number; items: NoteItem[] } | null>(null);
  let limit = $state(PAGE);
  let listError = $state('');
  const shown = $derived((list?.items ?? []).filter((n) => !kw || n.keywords.includes(kw)));

  $effect(() => {
    // Read again each time one comes back to the list: what was written or deleted shows.
    if (creating || editing) return;
    const [text, a, max, again] = [q, about, limit, refresh];
    void again;
    const ctrl = new AbortController();
    api
      .notes({ q: text || undefined, ...scope(a), limit: max }, ctrl.signal)
      .then((r) => {
        list = { total: r.total, items: r.items ?? [] };
        listError = '';
      })
      .catch((e: Error) => {
        if (!ctrl.signal.aborted) listError = e.message;
      });
    return () => ctrl.abort();
  });

  // A new search, subject or keyword starts again at the first page.
  $effect(() => {
    void [q, about, kw];
    untrack(() => (limit = PAGE));
  });
</script>

<div class="viewbar" data-testid="viewbar">
  <ViewSwitch items={views} valeur={mode} onchange={onview} />
</div>
{#if !creating && !editing}{@render filter?.()}{/if}

{#if creating}
  <NoteEditor note={null} {cluster} {teams} bind:draft {onsaved} oncancel={() => (creating = false)} />
{:else if note && editing}
  <NoteEditor {note} {cluster} {teams} bind:draft {onsaved} oncancel={() => (editing = false)} />
{:else if list}
  {#if list.total === 0 && !q && !about && !kw}
    <div class="panel empty" data-testid="notes-empty">
      <CurveIcon name="note" size={36} testid="notes-empty-icon" />
      <p><b>{t('notes.empty')}</b></p>
      <p class="muted">{t('notes.empty.help')}</p>
      {#if canWrite}
        <p><button class="act" onclick={() => (creating = true)} data-testid="note-first">{t('notes.first')}</button></p>
      {:else}
        <p class="muted small" data-testid="notes-readonly">{t('notes.readonly.any')}</p>
      {/if}
    </div>
  {:else if shown.length === 0}
    <p class="muted" data-testid="notes-nomatch">{t('notes.nomatch')}</p>
  {:else}
    {@const now = Math.floor(Date.now() / 1000)}
    <section class="panel zone" data-testid={`notes-block-${mode}`}>
      {#if mode === 'keywords'}
        <NoteKeywordCards groups={keywordGroups(shown)} {now} {link} about={aboutWords} />
      {:else if mode === 'subjects'}
        <NoteSubjects groups={subjectGroups(shown)} {now} {link} />
      {:else}
        <table class="data fl" data-testid="notes">
          <thead>
            <tr><th>{t('notes.col.title')}</th><th>{t('notes.col.about')}</th><th>{t('notes.col.author')}</th><th>{t('notes.col.updated')}</th></tr>
          </thead>
          <tbody>
            {#each shown as n (n.id)}
              <tr data-testid="note-row" data-id={n.id}>
                <td>
                  <a class="ti" href={link(n.id)} title={n.title} data-testid="note-link">{n.title}</a>
                  {#each n.keywords as k (k)}<span class="kw">{k}</span>{/each}
                </td>
                <td><span class="badge">{aboutWords(n)}</span></td>
                <td>{n.author}</td>
                <td title={utc(n.updated)}><span class="when"><NoteFreshness days={freshnessDays(n, now)} wide />{dateTime(n.updated)}</span></td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
      <p class="muted small count" data-testid="notes-count">
        {tn('notes.count', kw ? shown.length : list.total)}
        {#if list.items.length < list.total}
          · <button class="more" onclick={() => (limit += PAGE)} data-testid="notes-more">{t('notes.more', { n: list.items.length, total: list.total })}</button>
        {/if}
      </p>
    </section>
  {/if}
{:else if listError}
  <p class="banner warn">{t('common.error', { msg: listError })}</p>
{:else}
  <p class="muted loading">{t('common.loading')}</p>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s3);
    min-width: 0;
  }
  .viewbar :global(.choice) {
    min-width: 0;
  }
  table.fl td {
    white-space: normal;
    vertical-align: top;
    padding: var(--s1) var(--s2);
  }
  table.fl td:first-child {
    width: 56%;
  }
  .ti {
    display: block;
    max-width: 34rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }
  .kw {
    display: inline-block;
    margin: var(--s1) var(--s1) 0 0;
    padding: 0 var(--s1);
    border-radius: 999px;
    background: var(--accent-soft);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
  }
  .when {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .small {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .count {
    margin: var(--s2) 0 0;
  }
  .more {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .empty {
    display: grid;
    justify-items: center;
    padding: var(--s5) var(--s4);
    text-align: center;
  }
  .empty p {
    max-width: 34rem;
    margin: var(--s1) 0;
  }
</style>
