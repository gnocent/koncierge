<script lang="ts">
  // The Schema Registry of a cluster, as the collection last read it: the registry is not asked when the page is drawn,
  // it is read once a minute (a hundred subjects in detail at a time) and again at once for a subject that a gesture
  // changed. The page says when, and what it shows when the registry stops answering. The subjects (filter by name,
  // pages), and for the one chosen its versions, its schema laid out in fixed-width, the schemas it refers to, its
  // compatibility level and the difference between two of its versions. The filter, the page, the
  // subject and the versions are in the address. Two things are done from here: a
  // schema is tested against the subject (a read, for every role), and the
  // compatibility level of a subject or of the registry is changed (an operator, on
  // a cluster open to actions, with the usual preview). The others are writes of the
  // same kind: a version registered (of a subject, or the first of a new one), a
  // version or a subject deleted softly, then for good. What was deleted softly
  // stays in view, drawn apart, until it is deleted for good.
  import { absentState } from '../lib/absent';
  import { untrack, type Snippet } from 'svelte';
  import Empty from '../components/frame/Empty.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Card from '../components/frame/Card.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import ObjectDetail from '../components/group/draw/ObjectDetail.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import SchemaDelete from '../components/SchemaDelete.svelte';
  import SchemaLevel from '../components/SchemaLevel.svelte';
  import SchemaRegister from '../components/SchemaRegister.svelte';
  import SchemaTest from '../components/SchemaTest.svelte';
  import SchemaHistoryView from '../components/schemas/SchemaHistory.svelte';
  import { closed } from '../lib/actions';
  import { api, ApiError, type SchemaCompat, type SchemaHistory, type SchemaPage, type SchemaSubject, type SchemaType, type SchemaUsage, type SchemaVersion } from '../lib/api';
  import type { SchemaDiffOut } from '../lib/api/schemas';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { dateTime, num, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import type { Etat } from '../lib/frame.svelte';
  import { Poll, reloadAll } from '../lib/poll.svelte';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { schemaPhoto } from '../lib/photoObjects';
  import type { SchemaSort } from '../lib/schemas/blocks';
  import { changedSince as changed, firstBroken, type Board } from './schemas/board';
  import List from './schemas/List.svelte';
  import Box from './schemas/Box.svelte';
  import ListDetail from './schemas/ListDetail.svelte';
  import { SubjectReads } from './schemas/reads.svelte';
  import Table from './schemas/Table.svelte';
  import { split } from './schemas/Tiles.svelte';
  import Subject, { type View } from './schemas/Subject.svelte';
  import Diff from './schemas/Diff.svelte';
  import FieldDetail from './schemas/FieldDetail.svelte';
  import Readers from './schemas/Readers.svelte';
  import Text from './schemas/Text.svelte';
  import Whole from './schemas/Whole.svelte';
  import { chosenRow, compared } from './schemas/fields';
  import { besideShut, listTodo, subjectTodo, type Part } from './schemas/todo';
  import Tools from './schemas/Tools.svelte';
  import { listTop, TYPE_WORDS, type Dated } from './schemas/top';

  let {
    cluster,
    base,
    at,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at?: number;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const LIMIT = 50;
  const FOLLOW_MS = 30_000;

  // --- the address -------------------------------------------------------------------------
  const q = $derived(router.query.get('q') ?? '');
  const offset = $derived(Math.max(0, router.num('offset') ?? 0));
  const subject = $derived(router.query.get('subject') ?? '');
  const version = $derived(router.num('v'));
  const other = $derived(router.num('with'));
  // The view of the subject: the one asked for, else the text of a version asked alone, else the difference.
  const VIEWS: View[] = ['diff', 'full', 'text', 'history'];
  const OLD_VIEWS: Record<string, View> = { version: 'text', usage: 'full' };
  const asked = $derived(router.query.get('view'));
  const view = $derived<View>(VIEWS.includes(asked as View) ? (asked as View) : (OLD_VIEWS[asked ?? ''] ?? (version !== undefined && other === undefined ? 'text' : 'diff')));
  // An old address is rewritten on arrival, the rest of it kept.
  $effect(() => {
    const to = OLD_VIEWS[asked ?? ''];
    if (to) untrack(() => router.set({ view: to }));
  });

  // The cluster declares a registry, as the list of the clusters says; until it is there, nothing is asked.
  const ready = $derived(clusters.loaded);
  const declared = $derived(!!clusters.byId(cluster)?.schema_registry);
  const on = $derived(ready && declared);
  // The period of the « changed »: 7 days (the server's own), or the window of the address.
  const win = $derived(router.query.get('win'));
  // The subjects are read as blocks (`as` absent, one request of 500 subjects) or as a table (`as=table`, pages of 50).
  const asTable = $derived(router.query.get('as') === 'table');
  // The sort is in the address (`sort`, absent for the last change) and goes to the server: the drawing and the table follow it.
  const sort = $derived<SchemaSort>(['versions', 'name'].includes(router.query.get('sort') ?? '') ? (router.query.get('sort') as SchemaSort) : 'changed');
  // The filters of the line « Filtrer » are in the address (`type`, `level`, `only`: values joined by commas) and go to the server: a subject
  // passes when it has one of the values of each of `type` and `level`, and every « only » holds.
  const TYPES: SchemaType[] = ['AVRO', 'PROTOBUF', 'JSON'];
  const LEVELS = ['BACKWARD', 'FORWARD', 'FULL', 'NONE'];
  const ONLY = ['own', 'no_topic', 'topic_absent', 'deleted', 'changed', 'broken'];
  const listOf = (name: string, have: string[]) => (router.query.get(name) ?? '').split(',').filter((x) => have.includes(x));
  const fType = $derived(listOf('type', TYPES) as SchemaType[]);
  const fLevel = $derived(listOf('level', LEVELS));
  const fOnly = $derived(listOf('only', ONLY));
  const filtered = $derived(!!q || fType.length + fLevel.length + fOnly.length > 0);
  // The levels are chips of their own: the line of the filters has the two other groups.
  const filterGroups = $derived([
    { id: 'type', titre: t('sujets.filter.type'), options: TYPES.map((v) => ({ id: v, titre: t(`schemas.type.${v}` as Key) })) },
    { id: 'only', titre: t('sujets.filter.only'), options: ONLY.map((v) => ({ id: v, titre: t(`sujets.only.${v}` as Key) })) },
  ]);
  const filterTestids: Record<string, string> = Object.fromEntries([
    ...TYPES.map((v) => [`type:${v}`, `schemas-type-${v}`]),
    ...ONLY.map((v) => [`only:${v}`, `schemas-only-${v}`]),
  ]);
  const activeFilters = $derived([...fType.map((v) => `type:${v}`), ...fOnly.map((v) => `only:${v}`)]);
  function filterChange(next: string[]) {
    const of = (g: string) => next.filter((a) => a.startsWith(`${g}:`)).map((a) => a.slice(g.length + 1)).join(',') || null;
    router.set({ type: of('type'), only: of('only'), offset: null });
  }
  const toggleLevel = (level: string) => router.set({ level: (fLevel.includes(level) ? fLevel.filter((l) => l !== level) : [...fLevel, level]).join(',') || null, offset: null });
  const sortBy = (v: SchemaSort) => router.set({ sort: v === 'changed' ? null : v, offset: null });
  const chooseSubject = (name: string) => router.set({ lu: `subject:${name}` }, false);
  // What the server is asked besides the text, the page and the order: the filters and the period of the « changed ».
  const filterParams = (now: number) => ({
    type: fType.length ? fType : undefined,
    level: fLevel.length ? fLevel : undefined,
    only: fOnly.length ? fOnly : undefined,
    changed_since: win ? now - windowMs(win) : undefined,
  });
  // --- the subjects ------------------------------------------------------------------------
  const poll = new Poll();
  let list = $state.raw<SchemaPage | null>(null);
  let readAt = $state(0);
  const items = $derived(list?.items ?? []);
  // The start of the period of the « changed » marks of the blocks: the window of the address, else 24 h, from the reading.
  const changedSince = $derived(list?.changed_since ?? (list?.read_at ?? readAt) - (win ? windowMs(win) : 7 * 86_400_000));
  // The detail of some subjects is not read yet (after a start, or for a registry that is new): their rows say so.
  const partial = $derived(!!list && !list.reading && (list.detail_known ?? 0) < (list.listed ?? 0));

  // Another cluster: the subjects of the last one go.
  $effect(() => {
    void cluster;
    untrack(() => (list = null));
  });
  $effect(() => {
    const where = { cluster, q, type: fType, level: fLevel, only: fOnly, offset: asTable ? offset : 0, on, win, sort, limit: asTable ? LIMIT : 1000, log: subject || asTable ? undefined : 60 };
    if (!where.on) return;
    let again: ReturnType<typeof setTimeout> | undefined;
    untrack(() =>
      poll.start(async (signal) => {
        const p = await api.schemas(where.cluster, { q: where.q, limit: where.limit, offset: where.offset, log: where.log, sort: where.sort, ...filterParams(Date.now()) }, signal);
        if (signal.aborted) return;
        list = p;
        readAt = Date.now();
        // The first reading of the registry is under way: look again soon, not in half a minute.
        if (p.reading) again = setTimeout(() => poll.reload(), 3_000);
      }, true, FOLLOW_MS),
    );
    return () => {
      clearTimeout(again);
      poll.stop();
    };
  });

  // --- the registry stopped answering: what was read stays, "try again" makes a pass now (one per ten seconds) ---
  let refreshing = $state(false);
  let waitS = $state(0);
  let refreshFailed = $state(false);
  let waitTimer: ReturnType<typeof setInterval> | undefined;
  async function refresh() {
    refreshing = true;
    refreshFailed = false;
    try {
      const r = await api.schemasRefresh(cluster);
      refreshFailed = !!r.stale_since;
      await reloadAll();
    } catch (e) {
      if (e instanceof ApiError && e.code === 'throttled') {
        waitS = Math.ceil(Number(e.body?.retry_after_ms ?? 10_000) / 1000);
        clearInterval(waitTimer);
        waitTimer = setInterval(() => {
          waitS -= 1;
          if (waitS <= 0) clearInterval(waitTimer);
        }, 1000);
      } else refreshFailed = true;
    } finally {
      refreshing = false;
    }
  }
  $effect(() => () => clearInterval(waitTimer));
  const staleWhy = $derived(list?.stale_reason ? t(`sreg.stale.${list.stale_reason}` as Key) : '');

  // --- the subject chosen ------------------------------------------------------------------
  const detailPoll = new Poll();
  let detail = $state.raw<SchemaSubject | null>(null);

  $effect(() => {
    const [c, s] = [cluster, subject];
    untrack(() => (detail = null));
    if (!on || !s) return;
    untrack(() =>
      detailPoll.start(async (signal) => {
        const d = await api.schemaSubject(c, s, signal);
        if (!signal.aborted) detail = d;
      }, true, FOLLOW_MS),
    );
    return () => detailPoll.stop();
  });

  // What happened to it (the sub-view Historique) and who uses it (the sub-view Utilisé par, and the counts on its block).
  const historyPoll = new Poll();
  let history = $state.raw<SchemaHistory | null>(null);
  $effect(() => {
    const [c, s] = [cluster, subject];
    untrack(() => (history = null));
    if (!on || !s) return;
    untrack(() =>
      historyPoll.start(async (signal) => {
        const h = await api.schemaHistory(c, s, signal);
        if (!signal.aborted) history = h;
      }, true, FOLLOW_MS),
    );
    return () => historyPoll.stop();
  });
  const usagePoll = new Poll();
  let usage = $state.raw<SchemaUsage | null>(null);
  $effect(() => {
    const [c, s] = [cluster, subject];
    untrack(() => (usage = null));
    if (!on || !s) return;
    untrack(() =>
      usagePoll.start(async (signal) => {
        const u = await api.schemaUsage(c, s, signal);
        if (!signal.aborted) usage = u;
      }, true, FOLLOW_MS),
    );
    return () => usagePoll.stop();
  });

  // Every version the registry holds, the ones deleted softly among them.
  const held = $derived(detail ? [...detail.versions, ...(detail.deleted_versions ?? [])].sort((a, b) => a - b) : []);
  const softly = $derived(new Set(detail?.deleted_versions ?? []));
  // The version shown (the one asked for, else the last) and the older one it is compared with.
  const pair = $derived(compared(held, detail?.version, version, other, softly));
  const current = $derived(pair.to);
  const comparing = $derived(pair.from);
  // Their difference; kept by its versions, so that a reading of the page does not ask again.
  const diffKey = $derived(subject && comparing !== undefined && current !== undefined && detail?.subject === subject ? JSON.stringify([cluster, subject, comparing, current]) : '');
  let diffRead = $state.raw<{ key: string; res: SchemaDiffOut | null } | null>(null);
  // The field chosen in the drawing is in the address.
  const field = $derived(router.query.get('lu')?.match(/^field:(.*)$/)?.[1]);
  $effect(() => {
    const key = diffKey;
    // A reading that failed is asked again when the subject is read again.
    void detail;
    if (!key || untrack(() => diffRead?.key === key && !!diffRead.res)) return;
    const [c, s, f, v] = JSON.parse(key) as [string, string, number, number];
    const ctrl = new AbortController();
    api.schemaDiff(c, s, f, v, ctrl.signal).then(
      (res) => (diffRead = { key, res }),
      () => !ctrl.signal.aborted && (diffRead = { key, res: null }),
    );
    return () => ctrl.abort();
  });
  const diff = $derived(diffRead && diffRead.key === diffKey ? diffRead.res : undefined);
  // When each version was registered, as far as the history knows.
  const dates = $derived(new Map<number, Dated>((history?.subject === subject ? history.changes : []).flatMap((c) =>
    c.kind === 'registered' && c.version !== undefined && c.at_ms && c.precision !== 'unknown' ? [[c.version, { at: c.at_ms, lo: c.lo_ms, bounded: c.precision === 'bounded' }] as const] : [])));
  const shapes = $derived(held.map((n) => ({ ...detail?.log?.find((x) => x.version === n), version: n, deleted: softly.has(n) })));
  // The arrows of one side: the older one that no longer stands under the newer one goes.
  const stepSide = (side: 'old' | 'new', n: number) =>
    router.set(side === 'old' ? { view, v: current, with: n } : { view, v: n, with: comparing !== undefined && comparing < n ? comparing : null }, false);
  // A click takes a version as the newer one, with Shift as the older one; the older one that no longer stands under it goes.
  function pickRail(n: number, older: boolean) {
    if (!n) return;
    const to = older ? current : n;
    const w = older ? n : other;
    router.set({ view: view === 'history' ? 'diff' : view, v: to, with: w !== undefined && to !== undefined && w < to ? w : null }, false);
  }

  let shown = $state.raw<SchemaVersion | null>(null);
  let shownWith = $state.raw<SchemaVersion | null>(null);
  let versionError = $state('');

  $effect(() => {
    const [c, s, v, w] = [cluster, subject, current, comparing];
    if (!s || v === undefined) return;
    const ctrl = new AbortController();
    Promise.all([api.schemaVersion(c, s, v, ctrl.signal), w === undefined ? null : api.schemaVersion(c, s, w, ctrl.signal)])
      .then(([a, b]) => {
        if (ctrl.signal.aborted) return;
        shown = a;
        shownWith = b;
        versionError = '';
      })
      .catch((e: Error) => {
        if (!ctrl.signal.aborted) versionError = e.message;
      });
    return () => ctrl.abort();
  });
  // What is on screen is the version asked for, never the one before it.
  const here = $derived(shown && shown.subject === subject && shown.version === current ? shown : null);
  const there = $derived(shownWith && shownWith.subject === subject && shownWith.version === comparing ? shownWith : null);
  // A schema tried against the subject: the drawing lays it beside the version it was tested against, as version 0.
  let draft = $state.raw<SchemaCompat | null>(null);
  const tried = $derived(draft?.diff?.fields ? draft : undefined);
  const drawn = $derived(tried?.diff ?? diff ?? undefined);
  const older = $derived(tried ? tried.diff!.from : comparing);
  const newer = $derived(tried ? 0 : current);

  // The field the column speaks of: the one the drawing shows chosen.
  const fieldRow = $derived(
    detail ? chosenRow(!tried && held.length < 2 ? (here?.fields ?? []).map((f) => ({ state: 'same' as const, new: f })) : ((tried?.diff ?? diff)?.fields ?? []), detail.level.effective, field) : undefined,
  );

  // --- what is done from here ----------------------------------------------------------------
  // The test is open to every role; the level is changed by the operators of a cluster open to actions.
  const shut = $derived(closed(cluster, at));
  type Acting = 'test' | 'level' | 'global' | 'register' | 'delete' | 'create';
  let acting = $state<Acting | null>(null);
  const toggle = (a: Acting) => (acting = acting === a ? null : a);
  // Another cluster or another subject: what was open for the last one goes.
  $effect(() => {
    void [cluster, subject];
    untrack(() => (acting = null));
  });

  // The bar: the test is open to every role; the writes are offered to the operators of a cluster open to actions, and stay in place, closed, at a past date.
  // Those of a subject are closed while no subject is on screen.
  const bar = $derived.by<ActionItem[]>(() => {
    const noSubject = vanished ? t('sujets.act.gone') : !!subject && detail?.subject === subject && !detail.unread ? undefined : t('sujets.act.noSubject');
    // The reasons, in this order: no subject, a past date, an unread registry, a silent registry, a read-only registry.
    const past = shut === 'past' ? t('action.past') : undefined;
    const why = past ?? (halt === 'unread' ? t('sujets.act.unread') : halt === 'mute' ? t('sujets.act.mute') : halt === 'readonly' ? t('sujets.act.readonly') : undefined);
    const write = shut === null || shut === 'past';
    const own = (a: Acting) => ({ presse: acting === a, onclick: () => toggle(a), ferme: noSubject ?? why });
    return [
      ...(write && subject ? [{ id: 'register', libelle: t('schemas.register.open'), court: t('sujets.act.registerShort'), testid: 'schema-register-open', icone: 'pencil', primaire: true, ...own('register') }] : []),
      ...(subject ? [{ id: 'test', libelle: t('schemas.test.open'), testid: 'schema-test-open', icone: 'check', presse: acting === 'test', onclick: () => toggle('test'), ferme: noSubject ?? (halt === 'unread' ? t('sujets.act.unread') : halt === 'mute' ? t('sujets.act.mute') : undefined) }] : []),
      ...(write && subject ? [{ id: 'level', libelle: t('compat.action'), court: t('sujets.act.levelShort'), testid: 'schema-level-action', icone: 'pencil', ...own('level') }] : []),
      ...(write && !subject ? [{ id: 'create', libelle: t('schemas.new'), testid: 'schemas-new', icone: 'pencil', presse: acting === 'create', onclick: () => toggle('create'), ferme: why }] : []),
      ...(write && !subject && (list?.global_level || halt === 'unread') ? [{ id: 'global', libelle: t('compat.actionGlobal'), court: t('sujets.act.globalShort'), testid: 'schemas-global-action', icone: 'pencil', presse: acting === 'global', onclick: () => toggle('global'), ferme: why }] : []),
      // Reading again is not a write: offered under a read-only registry and a silent one (it is the way to read it), closed only while it waits.
      ...(declared && !subject ? [{ id: 'refresh', libelle: refreshing ? t('sreg.refresh.running') : waitS > 0 ? t('sreg.refresh.wait', { s: waitS }) : list?.stale_since ? t('sreg.refresh') : t('sujets.act.reread'), testid: 'schemas-refresh', onclick: refresh, ferme: refreshing ? t('action.running') : waitS > 0 ? t('sreg.refresh.wait', { s: waitS }) : undefined }] : []),
      ...(write && subject ? [{ id: 'delete', libelle: t('schemas.delete.open'), testid: 'schema-delete-open', icone: 'trash', danger: true, ...own('delete') }] : []),
    ];
  });

  // What to do about the subject on screen.
  const subjectAdvice = $derived(
    subject && detail?.subject === subject ? subjectTodo({ subject: detail, diff: diff ?? undefined, usage: usage?.subject === subject ? usage : undefined, draft: tried, words: { t, tn } }) : undefined,
  );

  // The answer and the figures over the drawing of the list.
  const top = $derived(list && listTop({ page: list, now: at ?? (list.read_at ?? readAt), words: { t, tn } }));
  const figures = $derived.by<Indicateur[]>(() => {
    const hook = win ? { win } : {};
    const to: Record<string, string> = {
      subjects: href(`${base}/schemas`, hook),
      global: href(`${base}/schemas`, hook),
      'topic-absent': href(`${base}/schemas`, { ...hook, only: 'topic_absent', as: 'table' }),
      mode: href(`${base}/events`, { kind: 'schema' }),
    };
    return (top?.items ?? []).map((i) => ({ ...i, href: to[i.id] }));
  });

  // --- the column of the list: what to do, and the subject chosen ----------------------------
  const listed = $derived(!subject && !!list && !list.reading && list.items.length > 0);
  const reads = new SubjectReads();
  let drawing = $state<Board['kind']>('tiles');
  const red = $derived(listed ? firstBroken(items, changedSince) : undefined);
  $effect(() => {
    if (red) reads.readDiff(cluster, red);
  });
  // The one chosen, else the first in red, else the first drawn; a crowd with none of the first two shows none.
  const picked = $derived.by(() => {
    const lu = router.query.get('lu')?.replace(/^subject:/, '');
    return items.find((x) => x.subject === lu) ?? red ?? (drawing === 'crowd' && !asTable ? undefined : (items.find((x) => changed(x, changedSince)) ?? items[0]));
  });
  const todo = $derived.by<Part[]>(() => {
    if (subject) return besideShut(subjectAdvice ?? [], readonly, { t, tn });
    if (!list || !listed) return [];
    return listTodo({ page: list, brokenHref: href(`${base}/schemas`, { win, only: 'broken', as: 'table' }), red: red && { subject: split(red).name, level: red.level ?? list.global_level ?? '', diff: reads.diffOf(cluster, red) ?? undefined }, words: { t, tn } });
  });
  // In the column of the list, the one thing to do takes the place of the advice.
  const listState = $derived.by<Etat | undefined>(() => {
    if (!etat || (subject ? !subjectAdvice : !listed)) return etat;
    const id = list?.stale_since ? 'mute' : subject ? (detail?.level?.effective === 'NONE' ? 'nocontrol' : 'none') : red ? 'broken' : list?.summary?.no_control ? 'nocontrol' : 'none';
    return { ...etat, conseils: [{ texte: '', texteTestid: `schemas-advice-${id}`, suite: advice }] };
  });

  // --- the foot of the column ----------------------------------------------------------------
  let noteHost = $state<HTMLElement>();
  const footed = $derived(!!list && !list.reading);
  // The topic of the subject on screen: the one the physical view and an annotation can name (the registry has no scope of its own).
  const ofTopic = $derived(subject && usage?.subject === subject && !usage.no_topic ? usage.topics[0]?.name : undefined);
  const physical = $derived(href(`${base}/flow`, { view: 'physical', win, at }));
  function takePhoto() {
    const when = list?.read_at ?? readAt;
    if (subject && detail?.subject === subject) {
      const level = detail.level.effective;
      const lines = [
        t('sch.detail.versionId', { v: detail.version, id: detail.id }),
        ...(detail.type ? [TYPE_WORDS[detail.type]] : []),
        t(detail.level.subject ? 'sch.detail.levelOwn' : 'sch.detail.levelInherited', { level }),
      ];
      return schemaPhoto(cluster, when, subject, lines, subject);
    }
    const lines = top ? [`${top.verdict.nom}. ${top.verdict.texte}`, ...top.items.filter((i) => !i.indisponible).map((i) => `${i.valeur} ${i.libelle}`)] : [];
    return schemaPhoto(cluster, when, t('tab.schemas'), lines);
  }

  // --- choices -----------------------------------------------------------------------------
  const heldState = $derived(held.map((n) => ({ version: n, deleted: softly.has(n) })));
  // A schema registered goes to the subject it went into, at its last version.
  const registered = (name: string) => router.set({ subject: name, v: null, with: null }, false);
  const gone = () => router.set({ subject: null, v: null, with: null }, false);

  // --- the list ----------------------------------------------------------------------------
  const clusterName = $derived(clusters.byId(cluster)?.name ?? cluster);
  const clearFilters = () => router.set({ q: null, type: null, level: null, only: null, offset: null });
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(value: string) {
    const v = value.trim();
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null, offset: null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  const total = $derived(list?.total ?? 0);

  // Every subject of the registry, at the filter of the screen: the rows of the list, as the API serves them.
  function exportJob(format: Format, when: number) {
    const name = q;
    const asked = filterParams(when);
    return listJob({
      cluster,
      view: 'schemas',
      at: when,
      filters: { q: name || undefined, ...asked, sort },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => api.schemas(cluster, { q: name, limit: EXPORT_PAGE, offset: from, ...asked, sort }, signal)),
    });
  }
  // The registry as a whole refuses every write; a subject may have a mode of its own, which the preview says.
  const readonly = $derived(!!list?.mode?.startsWith('READONLY'));
  // What shuts the page whatever the role: a silent registry shuts every gesture, a read-only one the writes. The buttons and the forms mounted both read this.
  // 'unread' comes first: without the list (not read yet, or its reading failed with none in hand) the state of the registry is unknown, so nothing is written or tested.
  const halt = $derived<'unread' | 'mute' | 'readonly' | null>(!list || list.reading ? 'unread' : list.stale_since ? 'mute' : readonly ? 'readonly' : null);
  // The test is closed only while the registry is silent or unknown.
  const testable = $derived(halt !== 'mute' && halt !== 'unread');
  // The subject on screen was deleted (by someone else): what is done to a subject goes with it.
  const vanished = $derived(detailPoll.status === 'notfound');
  $effect(() => {
    if (vanished) untrack(() => { if (acting && acting !== 'create' && acting !== 'global') acting = null; });
  });
  const writable = $derived(shut === null && halt === null);
  // The state of the screen (the pill) and what to do about it (« Que faire ? »), from the summary and the collection alone: a registry silent,
  // read for the first time, read-only, or with subjects without control (NONE). The banners of the v33 stay.
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list) return undefined;
    const none = list.summary?.no_control ?? 0;
    const mute = !!list.stale_since;
    const first = !!list.reading;
    const conseils: NonNullable<Etat['conseils']> = [];
    // Never read: there is no list to keep on screen, only where to look.
    if (mute) conseils.push({ texte: list.read_at ? t('sujets.advice.mute') : listTodo({ page: list, brokenHref: '', words: { t, tn } }).map((p) => p.text).join(''), texteTestid: 'schemas-advice-mute' });
    if (first) conseils.push({ texte: t('sujets.advice.first'), texteTestid: 'schemas-advice-first' });
    if (readonly) conseils.push({ texte: t('sujets.advice.readonly', { mode: list.mode ?? '' }), texteTestid: 'schemas-advice-readonly' });
    if (none) conseils.push({ texte: tn('sujets.advice.noControl', none, { n: num(none) }), texteTestid: 'schemas-advice-nocontrol' });
    if (!conseils.length) conseils.push({ texte: t('sujets.advice.none'), texteTestid: 'schemas-advice-none' });
    if (mute) return { niveau: 'bad', texte: t('sch.top.down'), conseils };
    if (first) return { niveau: 'mute', texte: t('sujets.state.first'), conseils };
    if (readonly) return { niveau: 'warn', texte: t('sujets.state.readonly'), conseils };
    // When the registry was read, in the bubble of the pill. A version that no longer reads is red below: the pill is not green over it.
    const bulle = t('schemas.now', { date: dateTime(list.read_at ?? readAt, true) });
    const broken = subject ? items.filter((i) => i.subject === subject && i.broken).length : (list.summary?.broken ?? 0);
    if (broken) return { niveau: 'bad', texte: tn('sch.top.broken', broken, { n: num(broken) }), bulle, conseils };
    return { niveau: 'ok', texte: t('sujets.state.ok'), bulle, conseils };
  });
  // Another subject opens in the sub-view that was open, when that one does not hold on a version of its own.
  const subjectHref = (name: string, v?: number) => href(`${base}/schemas`, { q, type: fType.join(',') || undefined, level: fLevel.join(',') || undefined, only: fOnly.join(',') || undefined, offset: asTable ? offset || undefined : undefined, as: asTable ? 'table' : undefined, subject: name, v, view: view === 'history' || view === 'full' ? view : undefined });
  // The address of a version, or of a comparison, in its sub-view (from the history).
  const viewHref = (v: number, w?: number) => href(`${base}/schemas`, { subject, view: w === undefined ? 'text' : 'diff', v: v === detail?.version && w === undefined ? undefined : v, with: w });
  const referenceHref = (name: string, v: number) => href(`${base}/schemas`, { subject: name, v });
</script>

{#snippet advice()}
  {#if readonly && list}<span data-testid="schemas-readonly"><b>{t('schemas.readonly', { cluster: clusterName, mode: list.mode ?? '' })}</b> {t('schemas.readonly.more')} </span>{/if}
  <span data-testid="schemas-todo">{#each todo as p, i (i)}{#if p.href}<a data-go href={p.href}>{p.text}</a>{:else if p.strong}<b>{p.text}</b>{:else}{p.text}{/if}{/each}</span>
{/snippet}

{#snippet side()}
  {#if list}<ListDetail {cluster} {base} {at} page={list} item={picked} reread={{ run: refresh, shut: refreshing ? t('action.running') : waitS > 0 ? t('sreg.refresh.wait', { s: waitS }) : undefined, failed: refreshFailed }} />{/if}
{/snippet}

{#snippet subjectForm()}
  {#if detail}
    {#key detail.subject}
      {#if acting === 'register'}
        <SchemaRegister {cluster} subject={detail.subject} type={detail.type} onclose={() => (acting = null)} ondone={registered} />
      {:else if acting === 'delete' && current !== undefined}
        <SchemaDelete {cluster} subject={detail.subject} versions={heldState} {current} onclose={() => (acting = null)} ongone={gone} />
      {:else}
        <SchemaLevel {cluster} subject={detail.subject} own={detail.level.subject ?? ''} global={detail.level.global} onclose={() => (acting = null)} />
      {/if}
    {/key}
  {/if}
{/snippet}

{#snippet subjectBody()}
  {#if view === 'diff' && detail && tried}
    <Diff pair={{ from: older, to: 0, newer: {}, older: {} }} diff={drawn} level={detail.level.effective} {shapes} {dates} readAt={list?.read_at} {field}
      onfield={(path) => router.set({ lu: `field:${path}` })} onside={stepSide}
      textHref={href(`${base}/schemas`, { ...Object.fromEntries(router.query), view: 'text' })} {verdict} />
  {:else if view === 'diff' && detail}
    {#key JSON.stringify([detail.subject, comparing, current])}
      <Diff pair={pair} diff={diffRead?.key === diffKey ? diffRead?.res : undefined} single={held.length < 2 ? (here?.fields ?? []) : undefined} level={detail.level.effective} {shapes} {dates} readAt={list?.read_at} {field}
        onfield={(path) => router.set({ lu: `field:${path}` })} onside={stepSide}
        textHref={href(`${base}/schemas`, { ...Object.fromEntries(router.query), view: 'text' })} verdict={comparing !== undefined ? verdict : undefined} />
    {/key}
  {:else if view === 'history'}
    <div class="old">
      {#if history && history.subject === subject}
        <SchemaHistoryView {history} {base} {subject} topics={usage?.topics.map((x) => x.name) ?? []} onopen={viewHref} />
      {:else if historyPoll.status === 'failed'}
        <p data-testid="schema-error"><strong>{t('common.error', { msg: historyPoll.message })}</strong></p>
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    </div>
  {:else if view === 'full'}
    <Whole version={here} deleted={softly.has(current ?? 0)} error={versionError} usage={usage?.subject === subject ? usage : undefined} usageError={usagePoll.status === 'failed' ? usagePoll.message : undefined} {base} {referenceHref} />
  {:else}
    <!-- A version asked alone is read; else the two are compared. -->
    <Text version={here} older={there} lines={comparing !== undefined && (other !== undefined || version === undefined)} deleted={softly.has(current ?? 0)} error={versionError} {pair} onside={stepSide} />
  {/if}
{/snippet}

{#snippet verdict()}
  {#if detail && drawn}
    <Readers subject={detail.subject} diff={drawn} level={detail.level.effective} own={!!detail.level.subject} usage={usage?.subject === subject ? usage : undefined} ontest={() => (acting = 'test')} />
  {/if}
{/snippet}

{#snippet card()}
  {#if subject && on && !vanished}
    {#if detail && !detail.unread}
      {#if acting === 'test' && testable}
        {#key detail.subject}
          <SchemaTest {cluster} subject={detail.subject} type={detail.type} level={detail.level.effective} onclose={() => (acting = null)} onresult={(r) => (draft = r)} />
        {/key}
      {/if}
    {/if}
    {#if list?.stale_since}
      <ObjectDetail
        icon="schema"
        title={t('sch.cut.registry')}
        rows={[
          { label: t('sch.cut.lastRead'), value: list.read_at ? timeOfDay(list.read_at) : '—' },
          { label: t('sch.cut.tries'), value: list.failed_tries ?? '—' },
          { label: t('sch.cut.next'), value: list.next_try_at ? timeOfDay(list.next_try_at) : '—' },
          { label: t('sch.cut.address'), value: list.addresses?.[0] ?? '—' },
        ]}
        actions={[{ text: t('sch.cut.reread'), onclick: refresh, shut: refreshing ? t('action.running') : waitS > 0 ? t('sreg.refresh.wait', { s: waitS }) : undefined, testid: 'schemas-reread-side' }]}
        links={[{ href: href('/settings', { section: 'clusters' }) }]}
      />
      {#if refreshFailed}<p class="muted small" data-testid="schemas-refresh-failed">{t('sreg.refresh.failed')}</p>{/if}
    {/if}
    <FieldDetail {subject} {base} row={fieldRow} from={!tried && held.length < 2 ? undefined : older} to={newer} judged={!!drawn?.judged && drawn.verdict?.backward !== undefined} usage={usage?.subject === subject ? usage : undefined}
      history={history?.subject === subject ? history : undefined} version={tried ? undefined : current} mode={list?.mode} />
    <Box {cluster} {at} {subject} usage={usage ?? undefined} open />
  {/if}
{/snippet}

{#snippet tools()}
  {#if list}
    {#key cluster}
      <Tools page={list} {readAt} {q} onsearch={search} levels={fLevel} onlevel={toggleLevel} groups={filterGroups} actives={activeFilters} onfilter={filterChange} testids={filterTestids}
        axis={sort} onaxis={sortBy} {asTable} ontable={(v) => router.set({ as: v ? 'table' : null })} {offset} limit={LIMIT} onoffset={(v) => router.set({ offset: v || null })} />
    {/key}
  {/if}
{/snippet}

{#snippet table()}
  <Table {items} {partial} axis={sort} onaxis={sortBy} chosen={picked?.subject || ''} onpick={chooseSubject} {filtered} empty={filtered ? t('schemas.empty') : t('schemas.emptyRegistry')} />
{/snippet}

{#snippet exports()}
  <ExportButton {cluster} view="schemas" title={t('export.title.list')} at={undefined} filters={{ q: q || undefined, ...filterParams(readAt), sort }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.schemas')} compact={!footed} />
{/snippet}

{#snippet foot()}
  <!-- The registry is read at present: at a past date there is nothing of that moment to take or annotate. -->
  {#if at === undefined}
    <PhotoButton photo={takePhoto} title={subject || t('tab.schemas')} object={{ cluster, name: subject || 'schemas' }} testid="schemas-photo" />
    <ObjectActs {cluster} object={ofTopic ? { kind: 'topic', name: ofTopic } : { kind: 'cluster', name: '' }} host={noteHost} />
  {/if}
  {@render exports()}
{/snippet}

{#snippet acts()}
  <ActionBar items={bar}>
    <!-- With a foot to the column, the export is there. -->
    {#if !footed}{@render exports()}{/if}
  </ActionBar>
{/snippet}

<Screen id={screenId} {fil} etat={vanished ? absentState(href(`${base}/schemas`)) : listState} tient conseilsEnTete={listed || !!subjectAdvice} pied={footed ? foot : undefined} voies={footed && !(subject || picked) ? [{ href: physical, testid: 'schemas-flow-physical', title: t('flow.viewHelp') }] : undefined} droite={subject && on && !vanished ? card : listed ? side : undefined} actions={acts}>
{@render banners?.()}
<div bind:this={noteHost} data-testid="note-host"></div>

{#if ready && !declared}
  <Empty
    testid="schemas-none"
    phrase={t('schemas.none')}
    action={session.info?.role === 'operator' ? { texte: t('sch.empty.declare'), href: href('/settings', { section: 'clusters' }), testid: 'schemas-declare' } : undefined}
  />
{:else if poll.status === 'failed' && !list}
  <div class="state panel" data-testid="schemas-error">
    <strong>{t('common.error', { msg: poll.message })}</strong>
  </div>
{:else if !list}
  <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
{:else if list.reading}
  <Empty testid="schemas-first" phrase="{t('sreg.first.title')} {t('sreg.first.more')}" />
{:else if list.stale_since && !list.read_at}
  <Empty testid="schemas-down" phrase={t('sch.cut.never', { since: timeOfDay(list.stale_since), why: staleWhy })} />
{:else}
  {#if poll.status === 'failed'}<div class="banner warn" data-testid="schemas-stale">{t('common.error', { msg: poll.message })}</div>{/if}
  {#if !subject && top}
    <Indicators verdict={top.verdict} items={figures} testid="schemas-indicators" />
  {/if}
  {#if shut === 'past'}<span class="muted small" data-testid="actions-past">{t('action.past')}</span>{/if}
  {#if readonly && !listed && !subject}
    <div class="banner bad" role="status" data-testid="schemas-readonly"><b>{t('schemas.readonly', { cluster: clusters.byId(cluster)?.name ?? cluster, mode: list.mode ?? '' })}</b> {t('schemas.readonly.more')}</div>
  {/if}
  {#if acting === 'global' && list.global_level && writable}
    <SchemaLevel {cluster} global={list.global_level} onclose={() => (acting = null)} />
  {:else if acting === 'create' && writable}
    <SchemaRegister {cluster} onclose={() => (acting = null)} ondone={registered} />
  {/if}

  {#if !subject && !asTable}
    <List page={list} axis={sort} since={changedSince} {filtered} {cluster} {base} {reads} onkind={(k) => (drawing = k)} {tools} {clusterName} picked={picked?.subject} onclear={clearFilters} oncreate={writable ? () => (acting = 'create') : undefined} />
  {:else if !subject}
    <Card testid="schemas-card" outils={tools}>
      {@render table()}
    </Card>
  {:else}
    <Subject {subject} {base} {view} {detail} gone={detailPoll.status === 'notfound'} error={detailPoll.status === 'failed' ? detailPoll.message : undefined}
      diff={diff ?? undefined} usage={usage?.subject === subject ? usage : undefined} now={at ?? (list.read_at ?? readAt)} {shapes} from={older} to={newer} draft={tried} {dates} onversion={pickRail}
      form={detail && writable && (acting === 'register' || acting === 'level' || (acting === 'delete' && current !== undefined)) ? subjectForm : undefined}
      body={subjectBody} />
  {/if}
{/if}
</Screen>

<style>
  .small {
    font-size: var(--t1);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .old {
    padding: var(--s2) var(--s3);
  }
</style>
