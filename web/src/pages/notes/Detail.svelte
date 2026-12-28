<script lang="ts">
  // The right column of the drawing: the object chosen, or the note opened, with its gestures and ways out. The text of the note is here
  // only when the drawing does not carry its sheet.
  import Around from '../../components/frame/Around.svelte';
  import ObjectMenu, { type Entree } from '../../components/frame/ObjectMenu.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import NoteText from '../../components/NoteText.svelte';
  import type { Note } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { session } from '../../lib/session.svelte';
  import { noteFigures, objectFigures } from './detail';
  import type { GridObject } from './grid';
  import type { Words } from './top';

  let {
    cluster,
    keep,
    at,
    object,
    spoken,
    byNote,
    withText,
    note,
    status,
    writable,
    asking,
    busy,
    failure,
    about,
    goneAt,
    now,
    past,
    words,
    links,
    names,
    dead,
    onask,
    onremove,
    ongive,
  }: {
    cluster: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    object?: GridObject;
    /** The objects the note speaks of. */
    spoken: GridObject[];
    /** The note is what was chosen, not an object. */
    byNote: boolean;
    withText: boolean;
    note: Note | null;
    status: 'loading' | 'ok' | 'gone' | 'failed';
    /** The person operates the cluster of the note (or, for a note about none, some cluster). */
    writable: boolean;
    asking: boolean;
    busy: boolean;
    failure: string;
    /** What the note is about, in words. */
    about: string;
    goneAt?: number;
    now: number;
    past: boolean;
    words: Words;
    links: { objectTeam?: string; team?: string; cluster?: string; journal: string };
    names: ReadonlyMap<string, string>;
    dead: ReadonlySet<string>;
    onask: () => void;
    onremove: () => void;
    ongive: () => void;
  } = $props();

  const ofNote = $derived(!!note && (byNote || !object));
  const rows = $derived(ofNote ? noteFigures(note!, about, words.t) : object ? objectFigures(object, { note, goneAt, now, t: words.t }) : []);
  const out = $derived(!ofNote && object && links.objectTeam ? [{ href: links.objectTeam }] : []);
  // The topic or the consumer group the sheet is about: the one chosen, else the only one the note opened speaks of.
  const about1 = $derived.by(() => {
    const o = !ofNote ? object : spoken.length === 1 ? spoken[0] : undefined;
    return o && o.kind !== 'gone' ? { kind: o.kind, name: o.name } : undefined;
  });
  const actions = $derived(
    !ofNote && object && object.kind !== 'gone' && !object.team
      ? [{ text: t('eq.d.give'), testid: 'notes-give', shut: past ? t('eq.d.pastShut') : session.info?.super ? undefined : t('eq.d.adminOnly'), onclick: ongive }]
      : [],
  );
  // The ways out of the note leave the screen of the notes: all go under « Open ».
  const ouvrir = $derived<Entree[]>([
    ...(links.team ? [{ key: 'team', picto: 'people' as const, label: t('notes.go.team', { name: note?.team ?? '' }), href: links.team, testid: 'note-team-link' }] : []),
    ...(links.cluster ? [{ key: 'cluster', picto: 'cluster' as const, label: note?.cluster ?? '', href: links.cluster, testid: 'note-cluster-link' }] : []),
    { key: 'journal', picto: 'bell', label: t('notes.go.journal'), href: links.journal, testid: 'note-journal-link' },
  ]);
  const icon = $derived(ofNote ? ('sheet' as const) : object?.kind === 'group' ? ('people' as const) : ('queue' as const));
  const stateOf = (o: GridObject) => (o.kind === 'gone' ? t('fi.table.gone') : o.level === 'alert' ? t('fi.det.inAlert') : o.critical || o.level === 'critical' ? t('fi.key.critical') : o.level === 'unread' ? t('fi.row.unread') : '');
</script>

<div data-testid="note-sheet">
  {#if status === 'gone'}
    <p class="banner warn" data-testid="note-gone">{t('notes.gone')}</p>
  {:else if status === 'failed'}
    <p class="banner warn">{t('common.error', { msg: t('notes.unreadable') })}</p>
  {/if}
  {#if ofNote || object}
    <ObjectDetail {icon} title={ofNote ? note!.title : object!.name} titleTestid={ofNote && withText ? 'note-heading' : undefined} {rows} links={out} {actions}>
      {#snippet below()}
        {#if asking && note}
          <div class="banner warn ask" data-testid="note-ask">
            <span>{t('notes.delete.ask', { title: note.title })}</span>
            <button class="act danger" disabled={busy} onclick={onremove} data-testid="note-delete-confirm">{t('notes.delete.confirm')}</button>
            <button onclick={onask}>{t('notes.delete.keep')}</button>
          </div>
        {/if}
        {#if failure}<p class="banner warn" data-testid="note-failure">{failure}</p>{/if}
        {#if ofNote && spoken.length}
          <p><b>{t('fi.det.speaks')}</b></p>
          <dl>
            {#each spoken as o (`${o.kind}:${o.name}`)}
              <dt title={o.name}>{o.name}</dt>
              <dd class:bad={o.kind === 'gone' || o.level === 'alert'}>{stateOf(o)}</dd>
            {/each}
          </dl>
        {/if}
      {/snippet}
      {#snippet after()}
        {#if note}
          <section data-testid="note">
          {#if withText}
            {#if !ofNote}<h5 data-testid="note-heading">{note.title}</h5>{/if}
            <div class="text"><NoteText text={note.body} testid="note-text" links={names} {dead} /></div>
          {/if}
          {#if !writable}
            <p class="muted small" data-testid="note-readonly">{note.cluster ? t('notes.readonly.cluster', { cluster: note.cluster }) : t('notes.readonly')}</p>
          {/if}
          <ObjectMenu {ouvrir} titre={`${note.title} · ${t('notes.menu.type')}`} testid="note-menu" />
          </section>
        {:else if status === 'loading'}
          <p class="muted loading">{t('common.loading')}</p>
        {/if}
        {#if about1}
          {#key about1.name}<Around {cluster} target={about1} {keep} {at} />{/key}
        {/if}
      {/snippet}
    </ObjectDetail>
  {:else if status === 'loading'}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</div>

<style>
  .ask {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
  }
  p {
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
  .small {
    font-size: var(--t1);
  }
  h5 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .text {
    margin-bottom: var(--s3);
    overflow-wrap: anywhere;
  }
  dl {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0;
  }
  dt {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
  }
  dd.bad {
    color: var(--bad-ink);
  }
</style>
