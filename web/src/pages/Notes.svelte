<script lang="ts">
  // The notes of the organization: what the people who operate the clusters wrote down. The teams have their own page.
  import type { Snippet } from 'svelte';
  import type { Etat } from '../lib/frame.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import OrgNotes from '../components/OrgNotes.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import NoteText from '../components/NoteText.svelte';
  import NoteSheet from '../components/organisation/NoteSheet.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { notesFigures, NOTES_PERIOD_DAYS } from '../lib/notesFigures';
  import { num } from '../lib/format';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import { ApiError, api, type Note, type NoteItem } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { enc } from '../lib/router.svelte';
  import type { Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import { t } from '../lib/i18n';
  import { assistant } from '../lib/assistant.svelte';
  import { session } from '../lib/session.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  type NotesView = 'keywords' | 'subjects' | 'list';
  /** The view with no `as` in the address; the other two are set by it. `note`, `about`, `q` and `kw` stay when the view changes. */
  const OFFICE: NotesView = 'keywords';
  const as = $derived(router.query.get('as'));
  const mode = $derived<NotesView>(as === 'keywords' || as === 'subjects' || as === 'list' ? as : OFFICE);
  const viewItems = $derived([
    { id: 'keywords', titre: t('notes.view.keywords'), picto: 'annotation' as const, testid: 'notes-view-keywords' },
    { id: 'subjects', titre: t('notes.view.subjects'), picto: 'team' as const, testid: 'notes-view-subjects' },
    { id: 'list', titre: t('notes.view.list'), picto: 'configuration' as const, testid: 'notes-view-list' },
  ]);
  const showView = (id: string) => router.set({ as: id === OFFICE ? null : id }, false);

  // --- the note the address keeps (`note=`): read here, shown in the column of the right; the list and the editor are in the content.
  const noteId = $derived(router.num('note'));
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);
  // Writing needs a cluster to operate (the server says the same); a note about a cluster, that one.
  const canWrite = $derived(clusters.list.some((c) => c.role === 'operator'));
  const canEdit = (n: Note) => (n.cluster ? clusters.operates(n.cluster) : canWrite);

  let creating = $state(false);
  let editing = $state(false);
  let asking = $state(false);
  let busy = $state(false);
  let failure = $state('');
  /** The text and the state of the editor: the preview, the save button and the cancel one are drawn at the right. */
  let draft = $state({ body: '', ready: false, busy: false });
  /** Counts the changes made here (written, changed, deleted), so that the list reads again. */
  let refresh = $state(0);

  /** The address of a note, keeping the view, the search and the filter, so that the way back finds them. */
  const link = (id: number | null) => {
    const p = new URLSearchParams(router.search);
    if (id === null) p.delete('note');
    else p.set('note', String(id));
    const s = p.toString();
    return router.path + (s ? `?${s}` : '');
  };
  const aboutWords = (n: { cluster?: string; team?: string }) => (n.cluster ? t('notes.badge.cluster', { name: n.cluster }) : n.team ? t('notes.badge.team', { name: n.team }) : t('notes.badge.general'));

  let note = $state.raw<Note | null>(null);
  let status = $state<'loading' | 'ok' | 'gone' | 'failed'>('loading');

  $effect(() => {
    const id = noteId;
    editing = asking = false;
    failure = '';
    if (id === undefined) {
      note = null;
      return;
    }
    status = 'loading';
    const ctrl = new AbortController();
    api
      .note(id, ctrl.signal)
      .then((n) => ((note = n), (status = 'ok')))
      .catch((e: Error) => {
        if (ctrl.signal.aborted) return;
        note = null;
        status = e instanceof ApiError && e.status === 404 ? 'gone' : 'failed';
      });
    return () => ctrl.abort();
  });

  function saved(n: Note) {
    refresh++;
    if (creating) {
      creating = false;
      router.go(link(n.id));
      return;
    }
    note = n;
    editing = false;
  }

  async function remove() {
    if (!note || busy) return;
    busy = true;
    failure = '';
    try {
      await api.noteDelete(note.id);
      asking = false;
      refresh++;
      router.go(link(null));
    } catch (e) {
      failure = t('common.error', { msg: (e as Error).message });
    } finally {
      busy = false;
    }
  }

  // The bar: who operates a cluster writes a note; changing and deleting are those of the note opened, closed (and said why) while none is, and
  // absent for a note of a cluster the person only reads. Nothing at all for a reader.
  const barItems = $derived.by<ActionItem[]>(() => {
    if (!canWrite) return [];
    const items: ActionItem[] = [{ id: 'new', libelle: t('notes.new'), primaire: true, testid: 'note-new', picto: { name: 'note', testid: 'note-new-icon' }, onclick: () => (creating = true), ferme: editing ? t('notes.act.busy') : undefined }];
    if (noteId === undefined && !note) {
      items.push({ id: 'edit', libelle: t('notes.change'), testid: 'note-edit', picto: { name: 'note', testid: 'note-edit-icon' }, ferme: t('notes.act.pick') }, { id: 'delete', libelle: t('notes.delete'), danger: true, testid: 'note-delete', ferme: t('notes.act.pick') });
    } else if (note && canEdit(note)) {
      const shut = creating || editing ? t('notes.act.busy') : undefined;
      items.push({ id: 'edit', libelle: t('notes.change'), testid: 'note-edit', picto: { name: 'note', testid: 'note-edit-icon' }, onclick: () => (editing = true), ferme: shut }, { id: 'delete', libelle: t('notes.delete'), danger: true, testid: 'note-delete', presse: asking, onclick: () => (asking = !asking), ferme: shut });
    }
    return items;
  });

  // The assistant is the open block of the column when its answer opens a note: the sheet is a title under it, so the note is
  // read above the list, never hidden. A note clicked in the list folds the assistant, and the sheet is back in the column.
  const under = $derived(!!(session.info?.assistant?.panel && assistant.open));
  // --- the filters: what a note is about (one at a time, the identifiers of v33) and a keyword; the search is in the drawer too.
  const q = $derived(router.query.get('q') ?? '');
  const about = $derived(router.query.get('about') ?? '');
  const kw = $derived(router.query.get('kw') ?? '');
  const aboutChoices = $derived<Choice<string>[]>([
    { value: '', key: 'all', text: t('notes.filter.all') },
    { value: 'general', text: t('notes.filter.general') },
    ...teams.map((name): Choice<string> => ({ value: `team:${name}`, key: `team-${name}`, text: name, tag: t('notes.tag.team') })),
    ...clusters.list.map((c): Choice<string> => ({ value: `cluster:${c.id}`, key: `cluster-${c.id}`, text: c.id, tag: t('notes.tag.cluster') })),
  ]);
  // The notes the person may read, whatever the filters (the first 200): their keywords are the choices of the filter.
  let every = $state.raw<NoteItem[]>([]);
  /** The instant of that reading, the one of the figures (they do not move with the clock). */
  let readAt = $state(0);
  let loaded = $state(false);
  $effect(() => {
    void refresh;
    const ctrl = new AbortController();
    api
      .notes({ limit: 200 }, ctrl.signal)
      .then((r) => {
        every = r.items ?? [];
        readAt = Math.floor(Date.now() / 1000);
        loaded = true;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const KEYWORDS = 24;
  const keywordChoices = $derived.by<Choice<string>[]>(() => {
    const count = new Map<string, number>();
    for (const n of every) for (const k of n.keywords) count.set(k, (count.get(k) ?? 0) + 1);
    const top = [...count].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, KEYWORDS).map(([k]) => k);
    // A keyword the address keeps stays a choice, so that it can be taken off.
    if (kw && !top.includes(kw)) top.push(kw);
    return [{ value: '', key: 'all', text: t('notes.filter.all') }, ...top.map((k): Choice<string> => ({ value: k, key: k, text: k }))];
  });
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(e: Event) {
    const v = (e.target as HTMLInputElement).value;
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null }), 220);
  }
  $effect(() => () => clearTimeout(timer));

  // --- the band: six figures, each opens its view or sets its filter.
  const figures = $derived(loaded ? notesFigures(every, readAt) : null);
  const here = (extra: Record<string, string | undefined>) => keep(`${base}/org`, { tab: 'notes', ...extra });
  const band = $derived.by<Indicateur[]>(() => {
    const f = figures;
    if (!f) return [];
    return [
      { id: 'notes', valeur: num(f.count), libelle: t('notes.ind.notes'), tendance: f.trend, bulle: t('notes.ind.tip.notes'), href: here({ as: 'list' }), testid: 'notes-ind-notes' },
      { id: 'keywords', valeur: num(f.keywords), libelle: t('notes.ind.keywords'), bulle: t('notes.ind.tip.keywords'), href: here({}), testid: 'notes-ind-keywords' },
      { id: 'general', valeur: num(f.general), libelle: t('notes.ind.general'), bulle: t('notes.ind.tip.general'), href: here({ as: 'list', about: 'general' }), testid: 'notes-ind-general' },
      { id: 'team', valeur: num(f.team), libelle: t('notes.ind.team'), bulle: t('notes.ind.tip.team'), href: here({ as: 'subjects' }), testid: 'notes-ind-team' },
      { id: 'cluster', valeur: num(f.cluster), libelle: t('notes.ind.cluster'), bulle: t('notes.ind.tip.cluster'), href: here({ as: 'subjects' }), testid: 'notes-ind-cluster' },
      {
        id: 'modified',
        valeur: num(f.modified.count),
        libelle: t('notes.ind.modified', { days: NOTES_PERIOD_DAYS }),
        serie: { cells: f.modified.bars, from: f.modified.from, step: 86_400 },
        bulle: t('notes.ind.tip.modified', { days: NOTES_PERIOD_DAYS }),
        href: here({ as: 'list' }),
        testid: 'notes-ind-modified',
      },
    ];
  });

  // The state and what to do: no note yet, notes with no keyword (they stand together in the last card), the note read that this person
  // may not change. The notes are Koncierge's own: a cluster that is silent does not take them away, and the advice says so.
  const etat = $derived.by<Etat | undefined>(() => {
    const f = figures;
    if (!f) return undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (f.count === 0) {
      conseils.push({ texte: t(canWrite ? 'notes.etat.emptyWrite' : 'notes.etat.emptyRead'), texteTestid: 'notes-advice-empty' });
    } else {
      if (f.withoutKeyword) conseils.push({ texte: t('notes.etat.noKeywordAdvice', { n: num(f.withoutKeyword) }), texteTestid: 'notes-advice-no-keyword', href: here({}), lien: t('notes.etat.noKeywordLink'), testid: 'notes-advice-no-keyword-link' });
      if (note && !canEdit(note)) conseils.push({ texte: note.cluster ? t('notes.readonly.cluster', { cluster: note.cluster }) : t('notes.readonly'), texteTestid: 'notes-advice-readonly' });
      else if (!canWrite) conseils.push({ texte: t('notes.readonly.any'), texteTestid: 'notes-advice-readonly' });
    }
    // Said only when a cluster could not start (the list of the clusters, already read): the notes stay readable then.
    if (clusters.list.some((c) => c.failed)) conseils.push({ texte: t('notes.etat.silent'), texteTestid: 'notes-advice-silent' });
    if (f.count === 0) return { niveau: 'mute', texte: t('notes.etat.empty'), conseils };
    if (f.withoutKeyword) return { niveau: 'warn', texte: t('notes.etat.noKeyword', { n: num(f.withoutKeyword) }), conseils };
    return { niveau: 'ok', texte: t('notes.etat.ok'), conseils };
  });

  const writing = $derived(creating || editing);
  const sheetOpen = $derived(noteId !== undefined && !writing);
  const cancel = () => (creating = editing = false);
</script>

{#snippet sheet()}
  <NoteSheet
    {note}
    {status}
    writable={note ? canEdit(note) : false}
    {asking}
    {busy}
    {failure}
    about={note ? aboutWords(note) : ''}
    links={{
      close: link(null),
      team: note?.team ? keep(`${base}/org`, { tab: 'teams', open: `team:${note.team}` }) : undefined,
      cluster: note?.cluster ? keep(`/c/${enc(note.cluster)}`) : undefined,
      journal: keep('/audit'),
    }}
    onask={() => (asking = !asking)}
    onremove={remove}
  />
{/snippet}

{#snippet preview()}
  <div class="side">
    <p class="muted small">{t('notes.preview')}</p>
    <div class="panel preview"><NoteText text={draft.body} testid="note-preview" /></div>
    <p class="banner small">{t('notes.data')}</p>
    <div class="row">
      <button type="submit" form="note-form" class="go" disabled={!draft.ready} data-testid="note-save">{draft.busy ? t('notes.saving') : t('common.save')}</button>
      <button type="button" onclick={cancel} data-testid="note-cancel">{t('notes.cancel')}</button>
    </div>
    <p class="muted small">{t('notes.audit')}</p>
  </div>
{/snippet}

{#snippet filter()}
  <FilterLine groupes={[]} actifs={[]} onchange={() => {}}>
    <input type="search" placeholder={t('notes.search')} aria-label={t('notes.search')} value={q} oninput={search} data-testid="notes-search" />
    <Blocks label={t('notes.about')} choices={aboutChoices} value={about} onchange={(v) => router.set({ about: v || null })} name="notes-about" />
    {#if keywordChoices.length > 1}
      <Blocks label={t('notes.filter.keyword')} choices={keywordChoices} value={kw} onchange={(v) => router.set({ kw: v || null })} name="notes-kw" />
    {/if}
  </FilterLine>
{/snippet}

{#snippet acts()}
  <ActionBar items={barItems} />
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('pagehelp.notes')} actions={barItems.length ? acts : undefined} droite={writing ? preview : sheetOpen ? sheet : undefined}>
{@render banners?.()}
{#if figures}<Indicators items={band} testid="notes-band" />{/if}
{#if under && (sheetOpen || writing)}<section class="panel inline">{#if writing}{@render preview()}{:else}{@render sheet()}{/if}</section>{/if}
<OrgNotes {cluster} views={viewItems} {mode} onview={showView} {filter} {note} {teams} {canWrite} {link} {aboutWords} {refresh} bind:creating bind:editing bind:draft onsaved={saved} />
</Screen>

<style>
  .inline {
    margin-bottom: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .side {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .small {
    margin: 0;
    font-size: var(--t1);
  }
  .preview {
    min-height: 12rem;
    max-height: 30rem;
    overflow: auto;
    padding: var(--s2) var(--s3);
  }
  .banner {
    margin: 0;
  }
  .go {
    font-weight: 500;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
</style>
