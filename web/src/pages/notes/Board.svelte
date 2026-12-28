<script lang="ts">
  // Organisation › Notes: is what counts written down?
  import { untrack, type Snippet } from 'svelte';
  import ActionBar, { type ActionItem } from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import { notesCriteres } from '../../lib/criteres';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import NoteEditor from '../../components/NoteEditor.svelte';
  import NoteText from '../../components/NoteText.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import Detail from './Detail.svelte';
  import { ApiError, api, type Note, type NoteBody } from '../../lib/api';
  import { assistant } from '../../lib/assistant.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { clusterSilent } from '../../lib/collection';
  import { health } from '../../lib/health.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import { count } from '../../lib/groupSay';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { Poll } from '../../lib/poll.svelte';
  import { enc, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { again } from '../../lib/again.svelte';
  import { notesUndo, notesZoom } from '../../lib/zoomOn';
  import { luParam, readAddress, translate } from './address';
  import { NotesData } from './data.svelte';
  import { CROWD, goneByName, gridObjects, type GridObject } from './grid';
  import Grid from './Grid.svelte';
  import { draft as filled } from './missing';
  import Missing from './Missing.svelte';
  import Pane from './Pane.svelte';
  import Plain from './Plain.svelte';
  import Scene from './Scene.svelte';
  import Shelves from './Shelves.svelte';
  import Table from './Table.svelte';
  import { objectRows } from './table';
  import { onShelf, shelves } from './shelves';
  import { hole, advice, choose, topline, type Words } from './top';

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
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // An address of the screen this one replaces is rewritten once, on arrival.
  untrack(() => {
    const old = translate(router.query);
    if (old) router.set(old);
  });

  const address = $derived(readAddress(router.query));
  const q = $derived(router.query.get('q') ?? '');
  const reads = new NotesData();
  $effect(() => {
    const [c, d, s] = [cluster, at, q];
    return untrack(() => reads.start(c, d, s, register));
  });
  const board = $derived(reads.board);
  const words: Words = { t: (k, v) => t(k as Key, v), tn: (k, n, v) => tn(k as Parameters<typeof tn>[0], n, v) };
  // A silent cluster still answers with its last reading: the health of its collection says it too.
  const silent = $derived(at === undefined && clusterSilent(health.data?.clusters.find((c) => c.id === cluster)?.cells ?? []));
  const mute = $derived(!!board && (reads.poll.status === 'failed' || silent));
  const picked = $derived(board ? choose(address.lu, address.note, board) : { lu: null, note: null });

  // --- the note opened: that of the address, else the one of the object chosen.
  // On the shelves, it is one of the shelf chosen; with none chosen, only one of those shown, and none opens by itself.
  const noteId = $derived.by(() => {
    if (address.note !== null || !by || !board) return address.note ?? picked.note ?? undefined;
    const lu = router.query.get('lu') ?? '';
    if (!lu.startsWith(shelfLu(''))) return shelved.find((n) => n.id === picked.note)?.id;
    const own = onShelf(board.notes, by, lu.slice(shelfLu('').length));
    return (own.find((n) => n.id === picked.note) ?? own[0])?.id;
  });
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
  /** The note the editor of a new one starts from. */
  let start = $state.raw<NoteBody>();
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

  /** The address with this note and no object: the search stays. */
  const link = (id: number | null) => {
    const p = new URLSearchParams(router.search);
    p.delete('lu');
    if (id === null) p.delete('note');
    else p.set('note', String(id));
    const s = p.toString();
    return router.path + (s ? `?${s}` : '');
  };

  function saved(n: Note) {
    const made = creating;
    creating = editing = false;
    note = n;
    status = 'ok';
    reads.poll.reload();
    if (made) router.go(link(n.id));
  }

  async function remove() {
    if (!note || busy) return;
    busy = true;
    failure = '';
    try {
      await api.noteDelete(note.id);
      asking = false;
      note = null;
      reads.poll.reload();
      router.go(link(null));
    } catch (e) {
      failure = t('common.error', { msg: (e as Error).message });
    } finally {
      busy = false;
    }
  }

  // Who operates a cluster writes a note; changing and deleting are those of the note opened, closed (and said why) while none is, and
  // absent for a note of a cluster the person only reads. Nothing at all for a reader.
  const barItems = $derived.by<ActionItem[]>(() => {
    if (!canWrite) return [];
    const items: ActionItem[] = [{ id: 'new', libelle: t('notes.new'), primaire: true, testid: 'note-new', picto: { name: 'note', testid: 'note-new-icon' }, onclick: () => ((start = undefined), (creating = true)), ferme: editing ? t('notes.act.busy') : undefined }];
    if (noteId === undefined && !note) {
      items.push({ id: 'edit', libelle: t('notes.change'), testid: 'note-edit', picto: { name: 'note', testid: 'note-edit-icon' }, ferme: t('notes.act.pick') }, { id: 'delete', libelle: t('notes.delete'), danger: true, testid: 'note-delete', ferme: t('notes.act.pick') });
    } else if (note && canEdit(note)) {
      const shut = creating || editing ? t('notes.act.busy') : undefined;
      items.push({ id: 'edit', libelle: t('notes.change'), testid: 'note-edit', picto: { name: 'note', testid: 'note-edit-icon' }, onclick: () => (editing = true), ferme: shut }, { id: 'delete', libelle: t('notes.delete'), danger: true, testid: 'note-delete', presse: asking, onclick: () => (asking = !asking), ferme: shut });
    }
    return items;
  });

  // --- the figures, the pill and the advice.
  let inner = $state(1440);
  const top = $derived(board ? topline({ board, narrow: inner <= 1280, filtered: !!q, mute, words }) : null);
  const etat = $derived.by<Etat | undefined>(() => {
    if (!board || !top) return undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    const names: string[] = [];
    const first = advice({ board, writes: canWrite, past: at !== undefined, mute, opened: board.notes.find((n) => n.id === noteId), words, names });
    // The same object as the sentence names: the hole, unless the sentence speaks of the note opened.
    const h = canWrite && at === undefined && !mute && !creating && !editing && !board.notes.find((n) => n.id === noteId)?.stale ? hole(board.objects) : undefined;
    const lacking = h && objects.find((o) => o.kind === h.kind && o.name === h.name);
    const action = lacking ? { texte: t('fi.advice.write'), run: () => ((start = filled(lacking, cluster, words)), (creating = true)) } : undefined;
    if (first) conseils.push({ texte: first, gras: names, texteTestid: board.summary.notes ? 'notes-advice' : 'notes-advice-empty', action });
    if (note && !canEdit(note)) conseils.push({ texte: note.cluster ? t('notes.readonly.cluster', { cluster: note.cluster }) : t('notes.readonly'), texteTestid: 'notes-advice-readonly' });
    else if (!canWrite) conseils.push({ texte: t('notes.readonly.any'), texteTestid: 'notes-advice-readonly' });
    // The notes are Koncierge's own: a cluster that is silent does not take them away.
    if (clusters.list.some((c) => c.failed)) conseils.push({ texte: t('notes.etat.silent'), texteTestid: 'notes-advice-silent' });
    return { ...top.etat, conseils };
  });

  // --- each figure leads to what it counts.
  const here = (extra: Record<string, string>) => {
    const p = new URLSearchParams(router.search);
    for (const k of ['by', 'as', 'about', 'kw', 'level', 'told', 'lu', 'note']) p.delete(k);
    for (const [k, v] of Object.entries(extra)) p.set(k, v);
    return `${router.path}?${p}`;
  };
  const figureWays: Record<string, Record<string, string>> = {
    critical: { as: 'table', level: 'critical', told: 'none' },
    stale: { by: 'subject', as: 'table' },
    notes: { by: 'subject', as: 'table' },
    general: { by: 'subject', as: 'table', about: 'general' },
    modified: { by: 'subject', as: 'table' },
  };

  // --- the foot of the column: the photo of the screen, and the annotation of the object chosen (at the present only).
  const noted = $derived(at === undefined && picked.lu && picked.lu.kind !== 'gone' ? picked.lu : undefined);
  let noteHost = $state<HTMLElement>();
  const photo = () => {
    const r = router.route;
    const when = router.num('at') ?? reads.readAt ?? 0;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };

  // --- the drawing ----------------------------------------------------------------------------
  const objects = $derived(board ? gridObjects(board) : []);
  // Nothing written at all: no figures, no choices. A search that keeps nothing is not that.
  const plain = $derived(!!board && !board.summary.notes && !q);
  const chosen = $derived(luParam(picked.lu));
  const pick = (o: GridObject) => router.set({ lu: luParam({ kind: o.kind, name: o.name }), note: null }, false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(e: Event) {
    const v = (e.target as HTMLInputElement).value;
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null }), 220);
  }
  $effect(() => () => clearTimeout(timer));

  // --- by subject and by keyword: the shelf of the address narrows the notes.
  const by = $derived(address.axis === 'object' ? null : address.axis);
  const code = $derived(by === 'keyword' ? address.kw : address.about);
  const shelved = $derived(board && by ? onShelf(board.notes, by, code) : []);
  const spokenOf = $derived(objects.reduce((m, o) => (o.notes?.forEach((id) => m.set(id, (m.get(id) ?? 0) + 1)), m), new Map<number, number>()));
  const open = (id: number) => router.set({ note: String(id), lu: null }, false);
  const shelve = (v: string | null) => router.set(by === 'keyword' ? { kw: v } : { about: v });
  // A first click chooses a shelf, a second one shows its notes alone. The column holds one thing: a shelf chosen gives up the note
  // opened, and Escape or a click in the empty gives up either.
  const zoom = again({
    narrow: notesZoom,
    widen: notesUndo,
    chosen: () => router.query.get('lu') ?? router.query.get('note'),
    choose: (lu) => router.set({ lu, note: null }),
    close: () => router.set({ lu: null, note: null }),
  });
  const shelfLu = (v: string) => `${by === 'keyword' ? 'kw' : 'about'}:${v}`;
  const axes = $derived(
    board
      ? [
          { value: 'object', text: t('fi.draw.byObject'), tag: count(board.summary.objects) },
          { value: 'subject', text: t('fi.draw.bySubject'), tag: count(shelves(board.notes, 'subject').length) },
          { value: 'keyword', text: t('fi.draw.byKeyword'), tag: count(shelves(board.notes, 'keyword').filter((s) => s.kind === 'keyword').length) },
        ]
      : [],
  );

  // --- the note opened, beside the drawing.
  const own = $derived(picked.lu ? (objects.find((o) => o.kind === picked.lu!.kind && o.name === picked.lu!.name)?.notes ?? []) : []);
  const others = $derived(board?.notes.filter((n) => own.includes(n.id)) ?? []);
  const listed = $derived(board?.notes.find((n) => n.id === note?.id));
  // The names the note speaks of: a link to the page of each, struck when it is deleted.
  const spoken = $derived(objects.filter((o) => !!note && o.notes?.includes(note.id)));
  const names = $derived(new Map(spoken.filter((o) => o.kind !== 'gone').map((o) => [o.name, keep(`${base}/${o.kind === 'group' ? 'g' : 't'}/${enc(o.name)}`)])));
  const struck = $derived(new Set(spoken.filter((o) => o.kind === 'gone').map((o) => o.name)));
  // What the object chosen reads, or who reads it: not read is not « nothing ».
  const object = $derived(picked.lu ? objects.find((o) => o.kind === picked.lu!.kind && o.name === picked.lu!.name) : undefined);
  const objectKey = $derived(object && object.kind !== 'gone' ? `${object.kind}:${object.name}` : '');
  // What was read is of one cluster and one date.
  const nearKey = $derived(objectKey && `${cluster} ${at ?? ''} ${objectKey}`);
  let near = $state.raw<{ of: string; others: string[]; figures: { members?: number; bytes?: number; rate?: number }; linked?: { members?: number; bytes?: number; rate?: number } } | null>(null);
  $effect(() => {
    const [of, key, c, d] = [objectKey, nearKey, cluster, at];
    if (!of) return;
    const ctrl = new AbortController();
    const name = of.slice(of.indexOf(':') + 1);
    const read = of.startsWith('group:')
      ? api.group(c, name, d, ctrl.signal).then((r) => ({ of: key, others: r.summary.topics ?? [], figures: r.summary }))
      : api.topic(c, name, d, ctrl.signal).then((r) => ({ of: key, others: r.groups ?? [], figures: r.summary }));
    read
      .then(async (r) => {
        near = r;
        const [one, ...rest] = r.others;
        if (one === undefined || rest.length) return;
        const far = await (of.startsWith('group:') ? api.topic(c, one, d, ctrl.signal) : api.group(c, one, d, ctrl.signal));
        near = { ...r, linked: far.summary };
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const around = $derived(near?.of === nearKey ? near : null);
  // The drawing narrows to leave the paper its place; on a phone the paper goes under it.
  let wide = $state(0);
  const grid = $derived(wide > 1300 ? 900 : wide >= 1000 ? 664 : 566);

  const legend = $derived.by(() => {
    if (!board) return undefined;
    const s = board.summary;
    const gone = !!board.gone?.length;
    return [
      ...(s.alerts_untold ? [{ signe: alertKey, texte: t('fi.key.alert') }] : []),
      ...(s.critical_untold ? [{ signe: criticalKey, texte: t('fi.key.critical') }] : []),
      ...(s.stale ? [{ signe: staleKey, texte: t('fi.key.stale') }] : []),
      ...(s.alerts_untold || s.critical_untold ? [] : [{ signe: emptyKey, texte: t('fi.key.empty') }]),
      { signe: writtenKey, texte: t('fi.key.written') },
      ...(gone ? [{ signe: goneKey, texte: t('fi.key.gone') }] : []),
      // Beyond that many, the calm rest is squares.
      ...(board.objects.length > CROWD ? [{ signe: squareKey, texte: t('fi.key.square') }] : []),
    ];
  });

  const writing = $derived(creating || editing);
  // The object chosen, or the note, stands at the right.
  const sheetOpen = $derived(!writing && !plain && (noteId !== undefined || (!by && !!object)));
  // Without the drawing, its sheet is not there to carry the text of the note.
  const withText = $derived(address.view === 'table' || !objects.length);
  const cancel = () => (creating = editing = false);
  // The assistant is the open block of the column: what the column would show goes above the drawing, never hidden.
  const under = $derived(!!(session.info?.assistant?.panel && assistant.open));
</script>

<svelte:window bind:innerWidth={inner} onkeydown={writing ? undefined : zoom.escape} />

{#snippet key(cell: string)}<svg width="22" height="12" viewBox="0 0 22 12" aria-hidden="true"><rect class="nt-cell {cell}" x="0.6" y="0.6" width="20" height="10.8" rx="3" /></svg>{/snippet}
{#snippet freshness()}
  {@const part = board!.summary.changed_14d / board!.summary.notes}
  <!-- The share of the notes saved lately, on a half dial. -->
  <svg class="fresh" width="34" height="20" viewBox="0 0 48 28" aria-hidden="true" data-testid="notes-freshness" data-part={Math.round(part * 100)}>
    <path class="dial" d="M5 25A19 19 0 0 1 43 25" />
    {#if part}<path class="dial part" d="M5 25A19 19 0 0 1 43 25" pathLength="1" stroke-dasharray="{part} 1" />{/if}
  </svg>
{/snippet}
{#snippet squareKey()}<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><rect class="nt-cell calm none" x="0.6" y="0.6" width="10.8" height="10.8" rx="3" /></svg>{/snippet}
{#snippet alertKey()}{@render key('alert none')}{/snippet}
{#snippet criticalKey()}{@render key('critical none')}{/snippet}
{#snippet staleKey()}{@render key('calm stale')}{/snippet}
{#snippet emptyKey()}{@render key('calm none')}{/snippet}
{#snippet writtenKey()}{@render key('calm ok')}{/snippet}
{#snippet goneKey()}{@render key('gone')}{/snippet}

{#snippet sheet()}
  <Detail
    {cluster}
    {keep}
    {at}
    {object}
    {spoken}
    byNote={!!by}
    {withText}
    {note}
    status={noteId === undefined ? 'ok' : status}
    writable={note ? canEdit(note) : false}
    {asking}
    {busy}
    {failure}
    about={!note ? '' : note.cluster ? t('notes.badge.cluster', { name: note.cluster }) : note.team ? t('notes.badge.team', { name: note.team }) : t('notes.badge.general')}
    goneAt={object && goneByName(board?.gone ?? []).find((g) => g.name === object.name)?.at}
    now={reads.readAt}
    past={at !== undefined}
    {words}
    links={{
      objectTeam: object?.team ? keep(`${base}/org`, { tab: 'teams', lu: `team:${object.team}` }) : undefined,
      team: note?.team ? keep(`${base}/org`, { tab: 'teams', lu: `team:${note.team}` }) : undefined,
      cluster: note?.cluster ? keep(`/c/${enc(note.cluster)}`) : undefined,
      journal: keep('/audit'),
    }}
    {names}
    dead={struck}
    onask={() => (asking = !asking)}
    onremove={remove}
    ongive={() => object && router.go(keep(`${base}/org`, { tab: 'teams', give: `${object.kind}:${object.name}` }))}
  />
{/snippet}

{#snippet preview()}
  <div class="side">
    <p class="muted small">{t('notes.preview')}</p>
    <div class="panel preview"><NoteText text={draft.body} testid="note-preview" /></div>
    <p class="banner small">{t('notes.data')}</p>
    <div class="row">
      <button type="submit" form="note-form" class="act" disabled={!draft.ready} data-testid="note-save">{draft.busy ? t('notes.saving') : t('common.save')}</button>
      <button type="button" class="act" onclick={cancel} data-testid="note-cancel">{t('notes.cancel')}</button>
    </div>
    <p class="muted small">{t('notes.audit')}</p>
  </div>
{/snippet}

{#snippet band()}
  <Scene object={object!} {objects} others={around?.others} figures={around?.figures} linked={around?.linked} goneAt={goneByName(board?.gone ?? []).find((g) => g.name === object!.name)?.at} {words} />
{/snippet}

{#snippet absent()}
  <Missing
    object={object!}
    links={object!.kind === 'group' ? { reads: around?.others } : { readers: around?.others?.length }}
    now={reads.readAt}
    {words}
    writes={canWrite}
    past={at !== undefined}
    onwrite={() => ((start = filled(object!, cluster, words)), (creating = true))}
  />
{/snippet}

{#snippet token()}
  <button type="button" class="token" onclick={() => shelve(null)} data-testid="notes-shelf-off">{code === 'general' ? t('fi.shelf.general') : code === '-' ? t('fi.shelf.noKeyword') : code.replace(/^(team|cluster):/, '')} ×</button>
{/snippet}

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="notes-photo" />{/if}
  {#if noted}{#key `${noted.kind}:${noted.name}`}<ObjectActs {cluster} object={{ kind: noted.kind, name: noted.name }} host={noteHost} />{/key}{/if}
{/snippet}

{#snippet acts()}
  <ActionBar items={barItems} />
{/snippet}

<Screen id={screenId} criteres={notesCriteres(address.about)} {fil} {etat} aide={t('pagehelp.notes')} tient conseilsEnTete pied={foot} voies={sheetOpen ? undefined : [{ href: keep(`${base}/flow`, { view: 'physical' }) }]} actions={barItems.length ? acts : undefined} droite={writing ? preview : sheetOpen ? sheet : undefined}>
  {@render banners?.()}
  <div class="note-host" bind:this={noteHost}></div>
  {#if top && !plain}
    <Indicators items={top.items.map((i) => ({ ...i, href: here(figureWays[i.id]!), ...(i.id === 'modified' && board?.summary.notes ? { suite: freshness } : {}) }))} verdict={address.about ? { ...top.verdict, texte: t('again.cluster'), bulle: top.verdict.texte || undefined } : top.verdict} testid="notes-band" />
    <ChoiceLine
      name="notes-axis"
      question={t('fi.draw.question')}
      {axes}
      axe={address.axis}
      onaxe={(v) => router.set({ by: v === 'object' ? null : v, about: null, kw: null, level: null, told: null, lu: null, note: null })}
      vues={[
        { forme: 'drawing', id: 'draw', testid: 'notes-view-drawing' },
        { forme: 'table', id: 'table', testid: 'notes-view-table' },
      ]}
      vue={address.view}
      onvue={(v) => router.set({ as: v === 'table' ? 'table' : null, level: null, told: null })}
    />
  {/if}
  {#if under && (sheetOpen || writing)}<section class="panel inline">{#if writing}{@render preview()}{:else}{@render sheet()}{/if}</section>{/if}
  {#if writing}
    <NoteEditor note={editing ? note : null} start={editing ? undefined : start} {cluster} {teams} bind:draft onsaved={saved} oncancel={cancel} />
  {:else}
    <Card testid="notes" plein={board ? plain || address.view === 'draw' : reads.poll.status === 'nodata'} legende={!plain && address.view === 'draw' && !by ? legend : undefined}>
      {#if !board}
        {#if reads.poll.status === 'nodata'}
          <Empty testid="no-data" phrase={t('fi.etat.before')} />
        {:else if reads.poll.status === 'failed'}
          <p>{t('common.error', { msg: reads.poll.message })}</p>
        {:else}
          <p class="muted loading">{t(reads.poll.status === 'waiting' ? 'panel.firstReading' : 'common.loading')}</p>
        {/if}
      {:else if plain}
        <Plain
          {objects}
          {words}
          writes={canWrite}
          past={at !== undefined}
          onwrite={() => ((start = undefined), (creating = true))}
          link={(o) => keep(`${base}/${o.kind === 'group' ? 'g' : 't'}/${enc(o.name)}`)}
        />
      {:else if address.view === 'table'}
        <div class="tools">
          {#if by && code}{@render token()}{/if}
          {#if !by && (address.level || address.told)}
            <button type="button" onclick={() => router.set({ level: null, told: null })} data-testid="notes-cell-off">{[address.level && t(`fi.row.${address.level}`), address.told && t(`fi.col.${address.told}`)].filter(Boolean).join(', ')} ×</button>
          {/if}
          <input type="search" value={q} oninput={search} placeholder={t('fi.draw.search')} aria-label={t('fi.draw.search')} data-testid="notes-search" />
        </div>
        {#if by ? !shelved.length : !objectRows(objects, address.level, address.told).length}
          <Empty testid="notes-nomatch" phrase={by && !q && !code ? t('fi.etat.empty') : t('fi.draw.noMatch')} action={q || code || address.level || address.told ? { texte: t('fi.draw.clear'), testid: 'notes-nomatch-clear', onclick: () => router.set({ q: null, about: null, kw: null, level: null, told: null }) } : undefined} />
        {:else}
          <Table notes={by ? shelved : undefined} objects={by ? [] : objectRows(objects, address.level, address.told)} all={objects} {words} opened={note?.id ?? null} {chosen} onnote={open} onobject={pick} />
        {/if}
      {:else}
        <DrawDefs />
        <div class="room" bind:clientWidth={wide} class:stacked={wide < 900} style:--grid="{grid + 28}px">
          <input class="find" type="search" value={q} oninput={search} placeholder={t('fi.draw.search')} aria-label={t('fi.draw.search')} data-testid="notes-search" />
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="left" onclick={zoom.outside}>
          {#if by && code}{@render token()}{/if}
          {#if by && !shelved.length && (q || code)}
            <Empty testid="notes-nomatch" phrase={t('fi.draw.noMatch')} action={{ texte: t('fi.draw.clear'), testid: 'notes-nomatch-clear', onclick: () => router.set({ q: null, about: null, kw: null }) }} />
          {:else if by && board.notes.length}
            <Shelves notes={shelved} {by} spoken={spokenOf} opened={note?.id ?? null} onpick={open} chosen={router.query.get('lu')} {shelfLu} opens={zoom.opens} onshelf={zoom.pick} />
          {:else if by}
            <Empty testid="notes-empty" phrase={t('fi.etat.empty')} />
          {:else if !objects.length && q}
            <Empty testid="notes-nomatch" phrase={t('fi.draw.noMatch')} action={{ texte: t('fi.draw.clear'), testid: 'notes-nomatch-clear', onclick: () => router.set({ q: null }) }} />
          {:else if !objects.length}
            <Empty testid="notes-empty" phrase={t('fi.draw.empty')} />
          {:else}
            <Grid {objects} now={reads.readAt} {chosen} {words} onpick={pick} onmore={(level, told) => router.set({ as: 'table', level, told })} />
          {/if}
          </div>
          {#if objects.length}
            <Pane
              note={noteId === undefined ? null : note}
              {status}
              {listed}
              {others}
              object={picked.lu?.name}
              links={names}
              dead={struck}
              readAt={mute ? reads.readAt : undefined}
              onpick={(id) => router.set({ note: String(id), lu: chosen }, false)}
              scene={object ? band : undefined}
              missing={object && noteId === undefined ? absent : undefined}
            />
          {/if}
        </div>
      {/if}
    </Card>
  {/if}
</Screen>

<style>
  .fresh {
    margin-left: var(--s2);
    vertical-align: middle;
  }
  .dial {
    fill: none;
    stroke: var(--border);
    stroke-width: 6;
    stroke-linecap: round;
  }
  .dial.part {
    stroke: var(--accent);
  }
  .room {
    position: relative;
    display: grid;
    grid-template-columns: var(--grid) minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr);
    column-gap: var(--s2);
    padding-right: var(--s3);
    flex: 1 1 0;
    height: 100%;
    min-height: 440px;
  }
  .left {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .room.stacked {
    display: flex;
    flex-direction: column;
    padding-right: 0;
  }
  .stacked .left {
    min-height: 440px;
  }
  /* On a phone the search has its own line: it would cover the last column. */
  .stacked .find {
    position: static;
    align-self: flex-end;
    flex: none;
    margin: var(--s2) var(--s3) 0;
  }
  .room :global(.pane) {
    padding: var(--s2) 0;
  }
  .stacked :global(.pane) {
    min-height: 420px;
    padding: var(--s2) var(--s3);
  }
  .tools {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .token {
    align-self: flex-start;
    margin: var(--s2) var(--s3) 0;
    font-size: var(--t1);
  }
  .find {
    position: absolute;
    z-index: 1;
    top: 7px;
    right: 13px;
    width: 134px;
    height: 26px;
  }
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
