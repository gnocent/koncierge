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
  import { untrack, type Snippet } from 'svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Icon from '../components/Icon.svelte';
  import Info from '../components/Info.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import SubjectBlocks from '../components/schemas/SubjectBlocks.svelte';
  import SubjectCard from '../components/schemas/SubjectCard.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import SchemaDelete from '../components/SchemaDelete.svelte';
  import SchemaLevel from '../components/SchemaLevel.svelte';
  import SchemaRegister from '../components/SchemaRegister.svelte';
  import SchemaTest from '../components/SchemaTest.svelte';
  import SchemaHistoryView from '../components/schemas/SchemaHistory.svelte';
  import SchemaUsageView from '../components/schemas/SchemaUsage.svelte';
  import UsageFlow from '../components/schemas/UsageFlow.svelte';
  import SchemaViews from '../components/schemas/SchemaViews.svelte';
  import { closed } from '../lib/actions';
  import { api, ApiError, type SchemaHistory, type SchemaPage, type SchemaSubject, type SchemaType, type SchemaUsage, type SchemaVersion } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { dateTime, num, timeOfDay } from '../lib/format';
  import { tip } from '../lib/tip';
  import { t, tn, type Key } from '../lib/i18n';
  import type { Etat } from '../lib/frame.svelte';
  import { Poll, reloadAll } from '../lib/poll.svelte';
  import { href, router } from '../lib/router.svelte';
  import { SCHEMA_BLOCKS_MAX, type SchemaSort } from '../lib/schemas/blocks';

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
  // The sub-view of the subject: the one asked for, else the one the address implies (a version, a comparison), else the history.
  type View = 'history' | 'version' | 'diff' | 'usage';
  const VIEWS: View[] = ['history', 'version', 'diff', 'usage'];
  const asked = $derived(router.query.get('view'));
  const view = $derived<View>(VIEWS.includes(asked as View) ? (asked as View) : other !== undefined ? 'diff' : version !== undefined ? 'version' : 'history');

  // The cluster declares a registry, as the list of the clusters says; until it is there, nothing is asked.
  const ready = $derived(clusters.loaded);
  const declared = $derived(!!clusters.byId(cluster)?.schema_registry);
  const on = $derived(ready && declared);
  // The period of the « changed »: 24 h (the server's own), or the window of the address.
  const win = $derived(router.query.get('win'));
  // The subjects are read as blocks (`as` absent, one request of 500 subjects) or as a table (`as=table`, pages of 50).
  const asTable = $derived(router.query.get('as') === 'table');
  // The sort is in the address (`sort`, absent for the name) and goes to the server: the blocks and the table follow it.
  const sort = $derived<SchemaSort>(['versions', 'changed'].includes(router.query.get('sort') ?? '') ? (router.query.get('sort') as SchemaSort) : 'name');
  const sortChoices = $derived<Choice<SchemaSort>[]>((['name', 'versions', 'changed'] as const).map((v) => ({ value: v, text: t(`sujets.sort.${v}`), testid: `schemas-sort-${v}` })));
  // The filters of the line « Filtrer » are in the address (`type`, `level`, `only`: values joined by commas) and go to the server: a subject
  // passes when it has one of the values of each of `type` and `level`, and every « only » holds.
  const TYPES: SchemaType[] = ['AVRO', 'PROTOBUF', 'JSON'];
  const LEVELS = ['BACKWARD', 'FORWARD', 'FULL', 'NONE'];
  const ONLY = ['own', 'no_topic', 'deleted', 'changed'];
  const listOf = (name: string, have: string[]) => (router.query.get(name) ?? '').split(',').filter((x) => have.includes(x));
  const fType = $derived(listOf('type', TYPES) as SchemaType[]);
  const fLevel = $derived(listOf('level', LEVELS));
  const fOnly = $derived(listOf('only', ONLY));
  const filtered = $derived(!!q || fType.length + fLevel.length + fOnly.length > 0);
  const filterGroups = $derived([
    { id: 'type', titre: t('sujets.filter.type'), options: TYPES.map((v) => ({ id: v, titre: t(`schemas.type.${v}` as Key) })) },
    { id: 'level', titre: t('sujets.filter.level'), options: LEVELS.map((v) => ({ id: v, titre: v })) },
    { id: 'only', titre: t('sujets.filter.only'), options: ONLY.map((v) => ({ id: v, titre: t(`sujets.only.${v}` as Key) })) },
  ]);
  const filterTestids: Record<string, string> = Object.fromEntries([
    ...TYPES.map((v) => [`type:${v}`, `schemas-type-${v}`]),
    ...LEVELS.map((v) => [`level:${v}`, `schemas-level-${v}`]),
    ...ONLY.map((v) => [`only:${v}`, `schemas-only-${v}`]),
  ]);
  const activeFilters = $derived([...fType.map((v) => `type:${v}`), ...fLevel.map((v) => `level:${v}`), ...fOnly.map((v) => `only:${v}`)]);
  function filterChange(next: string[]) {
    const of = (g: string) => next.filter((a) => a.startsWith(`${g}:`)).map((a) => a.slice(g.length + 1)).join(',') || null;
    router.set({ type: of('type'), level: of('level'), only: of('only'), offset: null });
  }
  // What the server is asked besides the text, the page and the order: the filters and the period of the « changed ».
  const filterParams = (now: number) => ({
    type: fType.length ? fType : undefined,
    level: fLevel.length ? fLevel : undefined,
    only: fOnly.length ? fOnly : undefined,
    changed_since: win ? now - windowMs(win) : undefined,
  });
  const views = $derived([
    { id: 'blocks', titre: t('sujets.view.blocks'), picto: 'overview' as const, testid: 'schemas-as-blocks' },
    { id: 'table', titre: t('sujets.view.table'), picto: 'configuration' as const, testid: 'schemas-as-table' },
  ]);

  // --- the subjects ------------------------------------------------------------------------
  const poll = new Poll();
  let list = $state.raw<SchemaPage | null>(null);
  let readAt = $state(0);
  const items = $derived(list?.items ?? []);
  // The start of the period of the « changed » marks of the blocks: the window of the address, else 24 h, from the reading.
  const changedSince = $derived((list?.read_at ?? readAt) - (win ? windowMs(win) : 86_400_000));
  // The detail of some subjects is not read yet (after a start, or for a registry that is new): their rows say so.
  const partial = $derived(!!list && !list.reading && (list.detail_known ?? 0) < (list.listed ?? 0));

  // Another cluster: the subjects of the last one go.
  $effect(() => {
    void cluster;
    untrack(() => (list = null));
  });
  $effect(() => {
    const where = { cluster, q, type: fType, level: fLevel, only: fOnly, offset: asTable ? offset : 0, on, win, sort, limit: asTable ? LIMIT : SCHEMA_BLOCKS_MAX };
    if (!where.on) return;
    let again: ReturnType<typeof setTimeout> | undefined;
    untrack(() =>
      poll.start(async (signal) => {
        const p = await api.schemas(where.cluster, { q: where.q, limit: where.limit, offset: where.offset, sort: where.sort === 'name' ? undefined : where.sort, ...filterParams(Date.now()) }, signal);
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
    const [c, s, v] = [cluster, subject, view];
    untrack(() => (history = null));
    if (!on || !s || v !== 'history') return;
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
  // The version shown: the one asked for, the last one when it is not asked for or is not there.
  const current = $derived(detail ? (version !== undefined && held.includes(version) ? version : detail.version) : undefined);
  const comparing = $derived(detail && current !== undefined && other !== undefined && other !== current && held.includes(other) ? other : undefined);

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
      ...(write ? [{ id: 'register', libelle: t('schemas.register.open'), court: t('sujets.act.registerShort'), testid: 'schema-register-open', icone: 'pencil', primaire: true, ...own('register') }] : []),
      { id: 'test', libelle: t('schemas.test.open'), testid: 'schema-test-open', icone: 'check', presse: acting === 'test', onclick: () => toggle('test'), ferme: noSubject ?? (halt === 'unread' ? t('sujets.act.unread') : halt === 'mute' ? t('sujets.act.mute') : undefined) },
      ...(write ? [{ id: 'level', libelle: t('compat.action'), court: t('sujets.act.levelShort'), testid: 'schema-level-action', icone: 'pencil', ...own('level') }] : []),
      ...(write ? [{ id: 'create', libelle: t('schemas.new'), testid: 'schemas-new', icone: 'pencil', presse: acting === 'create', onclick: () => toggle('create'), ferme: why }] : []),
      ...(write && (list?.global_level || halt === 'unread') ? [{ id: 'global', libelle: t('compat.actionGlobal'), court: t('sujets.act.globalShort'), testid: 'schemas-global-action', icone: 'pencil', presse: acting === 'global', onclick: () => toggle('global'), ferme: why }] : []),
      // Reading again is not a write: offered under a read-only registry and a silent one (it is the way to read it), closed only while it waits.
      ...(declared ? [{ id: 'refresh', libelle: refreshing ? t('sreg.refresh.running') : waitS > 0 ? t('sreg.refresh.wait', { s: waitS }) : list?.stale_since ? t('sreg.refresh') : t('sujets.act.reread'), testid: 'schemas-refresh', onclick: refresh, ferme: refreshing ? t('action.running') : waitS > 0 ? t('sreg.refresh.wait', { s: waitS }) : undefined }] : []),
      ...(write ? [{ id: 'delete', libelle: t('schemas.delete.open'), testid: 'schema-delete-open', icone: 'trash', danger: true, ...own('delete') }] : []),
    ];
  });

  // --- choices -----------------------------------------------------------------------------
  const versionChoices = $derived<Choice<number>[]>(
    held.map((n) => ({ value: n, text: `v${n}`, gone: softly.has(n), tag: softly.has(n) ? t('schemas.deleted.version') : n === detail?.version ? t('schemas.latest') : undefined })),
  );
  const compareChoices = $derived<Choice<number>[]>([
    { value: 0, key: 'none', text: t('schemas.compare.none') },
    ...held.filter((n) => n !== current).map((n) => ({ value: n, text: `v${n}`, gone: softly.has(n) })),
  ]);
  const heldState = $derived(held.map((n) => ({ version: n, deleted: softly.has(n) })));
  // A schema registered goes to the subject it went into, at its last version.
  const registered = (name: string) => router.set({ subject: name, v: null, with: null }, false);
  const gone = () => router.set({ subject: null, v: null, with: null }, false);
  // The version and the comparison stay in the sub-view that was open: the address says it first, then the version, then the comparison.
  const pickVersion = (n: number) => router.set({ view, v: n === detail?.version ? null : n, with: other === n ? null : other }, false);
  const pickCompare = (n: number) => router.set({ view, with: n === 0 ? null : n }, false);
  const pickView = (v: View) => router.set({ view: v }, false);
  // The block "Utilisé par" says how many topics and groups, once the collection tells it.
  const usageCount = $derived.by(() => {
    if (!usage || usage.no_topic === 'cluster_not_read') return '';
    if (!usage.topics.length) return ` (${t('sreg.usage.noTopic').toLowerCase()})`;
    const groups = new Set(usage.topics.flatMap((x) => x.readers.map((r) => r.group))).size;
    return ' ' + t('sreg.usage.label', { topics: tn('sreg.usage.topics', usage.topics.length), groups: tn('sreg.usage.groupsN', groups) });
  });
  const viewChoices = $derived<Choice<View>[]>(VIEWS.map((v) => ({ value: v, text: t(`sreg.view.${v}` as Key) + (v === 'usage' ? usageCount : '') })));

  // --- the list ----------------------------------------------------------------------------
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(e: Event) {
    const v = (e.target as HTMLInputElement).value.trim();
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
      filters: { q: name || undefined, ...asked, sort: sort === 'name' ? undefined : sort },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => api.schemas(cluster, { q: name, limit: EXPORT_PAGE, offset: from, ...asked, sort: sort === 'name' ? undefined : sort }, signal)),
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
    if (mute) conseils.push({ texte: t('sujets.advice.mute'), texteTestid: 'schemas-advice-mute' });
    if (first) conseils.push({ texte: t('sujets.advice.first'), texteTestid: 'schemas-advice-first' });
    if (readonly) conseils.push({ texte: t('sujets.advice.readonly', { mode: list.mode ?? '' }), texteTestid: 'schemas-advice-readonly' });
    if (none) conseils.push({ texte: tn('sujets.advice.noControl', none, { n: num(none) }), texteTestid: 'schemas-advice-nocontrol' });
    if (!conseils.length) conseils.push({ texte: t('sujets.advice.none'), texteTestid: 'schemas-advice-none' });
    if (mute) return { niveau: 'mute', texte: t('sujets.state.mute', { since: timeOfDay(list.stale_since ?? 0) }), conseils };
    if (first) return { niveau: 'mute', texte: t('sujets.state.first'), conseils };
    if (readonly) return { niveau: 'warn', texte: t('sujets.state.readonly'), conseils };
    if (none) return { niveau: 'warn', texte: tn('sujets.state.noControl', none, { n: num(none) }), conseils };
    return { niveau: 'ok', texte: t('sujets.state.ok'), conseils };
  });
  // The band of six indicators, from the summary of the collection alone (the whole registry, whatever the filters); the series of the
  // subjects and of the versions are not kept by the collection: an arrow and a count over the period say it instead.
  const band = $derived.by<Indicateur[]>(() => {
    if (!list) return [];
    const sm = list.summary;
    const hook = win ? { win } : {};
    const listed = list.listed ?? list.total;
    const unknown = t('sujets.ind.unknown');
    return [
      { id: 'subjects', valeur: num(listed), libelle: t('sujets.ind.subjects'), bulle: t('sujets.ind.subjects.tip'), tendance: sm?.new ? 'up' : 'flat', detail: tn('sujets.ind.new', sm?.new ?? 0, { n: num(sm?.new ?? 0) }), href: href(`${base}/schemas`, hook), testid: 'schemas-ind-subjects' },
      { id: 'versions', valeur: num(sm?.versions ?? 0), libelle: t('sujets.ind.versions'), bulle: t('sujets.ind.versions.tip'), tendance: sm?.registered ? 'up' : 'flat', detail: tn('sujets.ind.registered', sm?.registered ?? 0, { n: num(sm?.registered ?? 0) }), href: href(`${base}/schemas`, { ...hook, sort: 'versions' }), testid: 'schemas-ind-versions' },
      { id: 'global', valeur: list.global_level ?? unknown, libelle: '', bulle: t('sujets.ind.global.tip'), detail: `${t('sujets.ind.global.short')} · ${tn('sujets.ind.inherited', sm?.inherited ?? 0, { n: num(sm?.inherited ?? 0) })}`, suite: gauge, href: href(`${base}/schemas`, hook), testid: 'schemas-global' },
      { id: 'mode', valeur: list.mode ?? unknown, libelle: '', bulle: t('sujets.ind.mode.tip'), detail: t('sujets.ind.mode'), niveau: readonly ? 'warn' : undefined, href: href(`${base}/events`, { kind: 'schema' }), testid: 'schemas-mode' },
      { id: 'changed', valeur: num(sm?.changed ?? 0), libelle: t('sujets.ind.changed'), bulle: t('sujets.ind.changed.tip'), detail: tn('sujets.ind.unsigned', sm?.unsigned ?? 0, { n: num(sm?.unsigned ?? 0) }), href: href(`${base}/schemas`, { ...hook, only: 'changed' }), testid: 'schemas-ind-changed' },
      { id: 'read', valeur: list.read_at ? timeOfDay(list.read_at) : unknown, libelle: t('sujets.ind.read'), bulle: t('sujets.ind.read.tip'), href: href(`${base}/schemas`, hook), testid: 'schemas-ind-read' },
    ];
  });
  /** A subject cut after each - and each ., where it may wrap. */
  const breakable = (name: string) => name.split(/(?<=[-.])/);
  // Another subject opens in the sub-view that was open, when that one does not hold on a version of its own.
  const subjectHref = (name: string, v?: number) => href(`${base}/schemas`, { q, type: fType.join(',') || undefined, level: fLevel.join(',') || undefined, only: fOnly.join(',') || undefined, offset: asTable ? offset || undefined : undefined, as: asTable ? 'table' : undefined, subject: name, v, view: asked === 'history' || asked === 'usage' ? asked : undefined });
  // The address of a version, or of a comparison, in its sub-view (from the history).
  const viewHref = (v: number, w?: number) => href(`${base}/schemas`, { subject, view: w === undefined ? 'version' : 'diff', v: v === detail?.version && w === undefined ? undefined : v, with: w });
  const referenceHref = (name: string, v: number) => href(`${base}/schemas`, { subject: name, v });
  const typeWord = (type?: string) => (type ? t(`schemas.type.${type}` as Key) : '');
</script>

{#snippet card()}
  {#if acting === 'create' && writable && list && !list.reading}
    <SchemaRegister {cluster} onclose={() => (acting = null)} ondone={registered} />
  {/if}
  {#if subject && on && !vanished}
    {#if detail && !detail.unread}
      {#if acting === 'test' && testable}
        {#key detail.subject}
          <SchemaTest {cluster} subject={detail.subject} type={detail.type} level={detail.level.effective} onclose={() => (acting = null)} />
        {/key}
      {:else if acting === 'register' && writable}
        {#key detail.subject}
          <SchemaRegister {cluster} subject={detail.subject} type={detail.type} onclose={() => (acting = null)} ondone={registered} />
        {/key}
      {/if}
    {/if}
    <SubjectCard {subject} item={items.find((x) => x.subject === subject)} {detail} topics={usage && usage.subject === subject ? usage.topics.map((x) => x.name) : undefined} mode={list?.mode} {base} />
  {/if}
{/snippet}

{#snippet gauge()}
  {@const sm = list?.summary}
  {@const n = Math.max(1, list?.listed ?? list?.total ?? 1)}
  <span class="gauge" aria-hidden="true" data-testid="schemas-global-gauge"><i style:width={`${Math.round(((sm?.inherited ?? 0) / n) * 100)}%`}></i></span>
{/snippet}

{#snippet acts()}
  <ActionBar items={bar}>
    <ExportButton {cluster} view="schemas" title={t('export.title.list')} at={undefined} filters={{ q: q || undefined, ...filterParams(readAt), sort: sort === 'name' ? undefined : sort }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.schemas')} compact />
  </ActionBar>
{/snippet}

{#snippet topicsBar(n: number | undefined)}
  {#if n !== undefined}<span class="tb" data-testid="schema-row-topics" data-n={n}><i style:width={`${Math.min(n, 6) * 14}px`} class:zero={n === 0}></i>{n}</span>{/if}
{/snippet}

<Screen id={screenId} {fil} {etat} droite={(subject && on && !vanished) || (acting === 'create' && writable && list && !list.reading) ? card : undefined} actions={acts}>
{@render banners?.()}
<p class="muted small now" data-testid="schemas-now">{list && !list.reading ? t('schemas.now', { date: dateTime(list.read_at ?? readAt, true) }) : ''}</p>

{#if ready && !declared}
  <div class="state panel" data-testid="schemas-none"><p class="muted">{t('schemas.none')}</p></div>
{:else if poll.status === 'failed' && !list}
  <div class="state panel" data-testid="schemas-error">
    <strong>{t('common.error', { msg: poll.message })}</strong>
  </div>
{:else if !list}
  <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
{:else if list.reading}
  <div class="state panel" data-testid="schemas-first">
    <p><strong>{t('sreg.first.title')}</strong></p>
    <p class="muted small">{t('sreg.first.more')}</p>
  </div>
{:else}
  {#if poll.status === 'failed'}<div class="banner warn" data-testid="schemas-stale">{t('common.error', { msg: poll.message })}</div>{/if}
  {#if list.stale_since}
    <div class="banner bad down" role="status" data-testid="schemas-down">
      <span>{t('sreg.stale', { since: timeOfDay(list.stale_since), why: staleWhy, read: timeOfDay(list.read_at ?? 0) })}</span>
      <span class="spacer"></span>
      {#if refreshFailed}<span class="muted small" data-testid="schemas-refresh-failed">{t('sreg.refresh.failed')}</span>{/if}
    </div>
  {/if}
  <Indicators items={band} testid="schemas-indicators" />
  <div class="registry" data-testid="schemas-registry">
    {#if shut === 'past'}
      <span class="muted" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  </div>
  {#if readonly}
    <div class="banner bad" role="status" data-testid="schemas-readonly"><b>{t('schemas.readonly', { cluster: clusters.byId(cluster)?.name ?? cluster, mode: list.mode ?? '' })}</b> {t('schemas.readonly.more')}</div>
  {/if}
  {#if acting === 'global' && list.global_level && writable}
    <SchemaLevel {cluster} global={list.global_level} onclose={() => (acting = null)} />
  {/if}

  <div class="layout">
    <section class="subjects" aria-label={t('schemas.col.subject')}>
      <div class="tools">
        {#key cluster}
          <input type="search" placeholder={t('schemas.search')} aria-label={t('schemas.search')} value={q} oninput={search} data-testid="schemas-filter" />
        {/key}
        <Blocks label={t('sujets.sort.label')} choices={sortChoices} value={sort} onchange={(v) => router.set({ sort: v === 'name' ? null : v, offset: null })} name="schemas-sort" bare />
        <ViewSwitch items={views} valeur={asTable ? 'table' : 'blocks'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} />
        {#if asTable}<span class="muted range" data-testid="schemas-range">{total ? t('org.range', { from: num(offset + 1), to: num(Math.min(offset + LIMIT, total)), total: num(total) }) : t('org.none')}</span>{/if}
        <span class="spacer"></span>
        {#if asTable}<button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - LIMIT) || null })} aria-label={t('org.prev')} data-testid="schemas-prev">‹</button>
        <button disabled={offset + LIMIT >= total} onclick={() => router.set({ offset: offset + LIMIT })} aria-label={t('org.next')} data-testid="schemas-next">›</button>{/if}
      </div>
      <div class="fl"><FilterLine groupes={filterGroups} actifs={activeFilters} onchange={filterChange} testids={filterTestids} /></div>
      {#if partial}
        <p class="muted small progress" data-testid="schemas-progress">
          {t('sreg.progress', { at: timeOfDay(list.read_at ?? readAt), known: num(list.detail_known ?? 0), listed: num(list.listed ?? 0) })}
        </p>
        <div class="bar" aria-hidden="true"><i style:width={`${Math.round(((list.detail_known ?? 0) / Math.max(1, list.listed ?? 1)) * 100)}%`}></i></div>
      {/if}
      {#if !asTable}
        {#if items.length}
          <SubjectBlocks {items} {total} levels={list.levels} selected={subject} hrefOf={(name) => subjectHref(name)} {changedSince} by={sort} />
        {:else}
          <p class="muted none" data-testid="schemas-empty" data-state={filtered ? 'filtered' : 'registry'}>{filtered ? t('schemas.empty') : t('schemas.emptyRegistry')}</p>
        {/if}
      {:else}
      <table class="data dense" data-testid="schemas-table">
        <thead>
          <tr>
            <th>{t('schemas.col.subject')}</th><th>{t('schemas.col.type')}</th><th class="num">{t('schemas.col.version')}</th><th>{t('schemas.col.level')}</th><th>{t('sujets.col.changedHead')}</th>
            <th>{t('sreg.col.topics')}<Info text={t('sreg.col.topics.help')} /></th>
            {#if partial}<th>{t('sreg.col.read')}</th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each items as it (it.subject)}
            <tr data-testid="schema-row" data-subject={it.subject} data-deleted={it.deleted ? 'true' : undefined} class:chosen={it.subject === subject} class:deleted={it.deleted}>
              <td class="name"><a class="mono" href={subjectHref(it.subject)} aria-current={it.subject === subject ? 'true' : undefined} data-testid="schema-open">{#each breakable(it.subject) as part}{part}<wbr />{/each}</a></td>
              {#if it.err}
                <td colspan={partial ? 6 : 5} class="muted">{t('schemas.gone')}</td>
              {:else if it.unread}
                <td class="muted">—</td><td class="num muted">—</td><td class="muted">—</td><td class="muted">—</td>
                <td>{@render topicsBar(it.topics)}</td>
                {#if partial}<td class="small muted" data-testid="schema-row-unread">{t('sreg.unread')}</td>{/if}
              {:else}
                <td>
                  <span class="badge" data-testid="schema-row-type" data-type={it.type}>{typeWord(it.type)}</span>
                  {#if it.deleted}<span class="badge off" data-testid="schema-row-deleted">{t('schemas.deleted')}</span>{/if}
                </td>
                <td class="num mono"><span class="tb" data-testid="schema-row-versions" data-n={it.versions ?? 0} use:tip={tn('sujets.col.versions', it.versions ?? 0)}><i style:width={`${Math.min(it.versions ?? 0, 12) * 6}px`}></i>v{it.version}</span></td>
                <td><span class="badge level" class:inh={!it.own} data-testid="schema-row-level-pill" data-own={it.own ? 'true' : 'false'} use:tip={`${it.level} (${t(it.own ? 'sujets.col.own' : 'sujets.col.inherited')})`}><span class="mono" data-testid="schema-row-level">{it.level}</span></span></td>
                <td class="small" data-testid="schema-row-changed" data-known={it.changed_at ? 'true' : 'false'}>{it.changed_at ? dateTime(it.changed_at) : t('sujets.col.beforeTracking')}{#if it.unsigned}<span class="muted"> · {t('sujets.col.unsigned')}</span>{/if}</td>
                <td>{@render topicsBar(it.topics)}</td>
                {#if partial}<td class="small muted" data-testid="schema-row-read">{it.read_at ? timeOfDay(it.read_at) : ''}</td>{/if}
              {/if}
            </tr>
          {:else}
            <tr><td colspan={partial ? 7 : 6} class="muted none" data-testid="schemas-empty" data-state={filtered ? 'filtered' : 'registry'}>{filtered ? t('schemas.empty') : t('schemas.emptyRegistry')}</td></tr>
          {/each}
        </tbody>
      </table>
      {/if}
    </section>

    <section class="panel detail" aria-label={subject || t('schemas.pick')} data-testid="schema-detail">
      {#if !subject}
        <p class="muted" data-testid="schema-pick">{t('schemas.pick')}</p>
      {:else if detailPoll.status === 'notfound'}
        <h2 class="mono">{subject}</h2>
        <p class="muted" data-testid="schema-gone">{t('schemas.gone')}</p>
      {:else if detailPoll.status === 'failed' && !detail}
        <p data-testid="schema-error"><strong>{t('common.error', { msg: detailPoll.message })}</strong></p>
      {:else if !detail}
        <p class="muted loading">{t('common.loading')}</p>
      {:else if detail.unread}
        <h2 class="mono" data-testid="schema-subject">{detail.subject}</h2>
        <p class="muted" data-testid="schema-unread">{t('sreg.unread.detail')}</p>
      {:else}
        <h2 class="mono" class:deleted={detail.deleted} data-testid="schema-subject">{detail.subject}</h2>
        <div class="facts">
          <span class="badge" data-testid="schema-type" data-type={detail.type}>{typeWord(detail.type)}</span>
          {#if detail.deleted}<span class="badge off" data-testid="schema-deleted">{t('schemas.deleted')}</span>{/if}
          <span class="badge level" class:inh={!detail.level.subject} data-testid="schema-level" data-inherited={detail.level.subject ? 'false' : 'true'} data-effective={detail.level.effective} data-own={detail.level.subject ?? ''}>
            {t('schemas.col.level')} :
            <b class="mono">{detail.level.subject ? t('schemas.level.own', { level: detail.level.subject }) : t('schemas.level.inherited', { level: detail.level.global })}</b>
          </span>
          <span class="spacer"></span>
        </div>
        {#if detail.deleted}<p class="muted small" data-testid="schema-deleted-note">{t('schemas.deleted.note')}</p>{/if}

        {#if acting === 'delete' && writable && current !== undefined}
          {#key detail.subject}
            <SchemaDelete {cluster} subject={detail.subject} versions={heldState} {current} onclose={() => (acting = null)} ongone={gone} />
          {/key}
        {:else if acting === 'level' && writable}
          {#key detail.subject}
            <SchemaLevel {cluster} subject={detail.subject} own={detail.level.subject ?? ''} global={detail.level.global} onclose={() => (acting = null)} />
          {/key}
        {/if}

        <div class="subviews">
          <Blocks label={t('sreg.view')} choices={viewChoices} value={view} onchange={pickView} name="schema-view" bare />
        </div>
        {#if view === 'history'}
          {#if history && history.subject === subject}
            <SchemaHistoryView {history} {base} {subject} topics={usage?.topics.map((x) => x.name) ?? []} onopen={viewHref} />
          {:else if historyPoll.status === 'failed'}
            <p data-testid="schema-error"><strong>{t('common.error', { msg: historyPoll.message })}</strong></p>
          {:else}
            <p class="muted loading">{t('common.loading')}</p>
          {/if}
        {:else if view === 'usage'}
          {#if usage && usage.subject === subject}
            <UsageFlow {usage} {base} />
            <SchemaUsageView {usage} {base} />
          {:else if usagePoll.status === 'failed'}
            <p data-testid="schema-error"><strong>{t('common.error', { msg: usagePoll.message })}</strong></p>
          {:else}
            <p class="muted loading">{t('common.loading')}</p>
          {/if}
        {:else if view === 'version' || view === 'diff'}
          <SchemaViews
            {cluster}
            {detail}
            {view}
            choices={versionChoices}
            compares={compareChoices}
            {current}
            {comparing}
            {here}
            {there}
            {softly}
            error={versionError}
            {referenceHref}
            onpick={pickVersion}
            oncompare={pickCompare}
            ontest={() => (acting = 'test')}
          />
        {/if}
      {/if}
    </section>
  </div>
{/if}
</Screen>

<style>
  .now {
    margin: 0 0 var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
  .down {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
  }
  .progress {
    margin: 0 0 var(--s1);
  }
  .bar {
    height: 5px;
    margin-bottom: var(--s1);
    border-radius: 999px;
    background: var(--layer);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--series-1);
  }
  .tb {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-variant-numeric: tabular-nums;
  }
  .tb i {
    display: inline-block;
    height: 8px;
    border-radius: 999px;
    background: var(--series-1);
    opacity: 0.75;
  }
  .tb i.zero {
    width: 0 !important;
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .gauge {
    display: inline-block;
    flex: 0 1000 auto;
    min-width: 0;
    align-self: center;
    width: 40px;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .gauge i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .registry {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s4);
    margin-bottom: var(--s2);
    font-size: var(--t1);
  }
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    align-items: start;
  }
  .subjects {
    min-width: 0;
  }
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  .tools input {
    min-width: 12rem;
    flex: 1;
  }
  .tools button {
    padding: 0 var(--s2);
  }
  .range {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  /* A name wraps after a - or a ., never in the middle of a word (unless one word is wider than the column). */
  .dense :global(td.name) {
    overflow-wrap: break-word;
  }
  tr.deleted td {
    color: var(--muted);
  }
  tr.deleted a {
    color: var(--muted);
    text-decoration: line-through;
  }
  .deleted {
    color: var(--muted);
  }
  .subviews {
    margin-bottom: var(--s2);
  }
  .badge.level.inh {
    border-style: dashed;
    color: var(--muted);
  }
  .badge.off {
    margin-left: var(--s1);
    border-style: dashed;
    color: var(--muted);
  }
  tr.chosen {
    background: var(--tint);
  }
  tr.chosen a {
    font-weight: 600;
  }
  .none {
    padding: var(--s2);
  }
  .detail {
    padding: var(--s2) var(--s3);
    min-width: 0;
  }
  .detail h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s4);
    margin-bottom: var(--s2);
    font-size: var(--t1);
  }
</style>
