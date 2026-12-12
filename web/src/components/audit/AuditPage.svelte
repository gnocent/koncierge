<script lang="ts">
  // The journal of audit, one page: the gestures of Koncierge and, beside them, what the collection saw change. It is the journal of a
  // cluster (/c/<cluster>/journal, the cluster a chip that one lifts), the one of all the clusters the caller operates (/audit), of one platform
  // access (?platform=) and "Mes actions" (?mine=1). Every filter is in the address and applied by the server; the lines come by pages.
  import { tick, untrack, type Snippet } from 'svelte';
  import Icon from '../Icon.svelte';
  import ExportButton from '../ExportButton.svelte';
  import ActionBar, { type ActionItem } from '../frame/ActionBar.svelte';
  import Screen from '../frame/Screen.svelte';
  import ToolsSlot from '../frame/ToolsSlot.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import AuditFiltersBar from './AuditFilters.svelte';
  import AuditSummaryView from './AuditSummary.svelte';
  import Indicators, { type Indicateur } from '../frame/Indicators.svelte';
  import { auditFigures } from '../../lib/auditFigures';
  import AuditChangeRow from './AuditChangeRow.svelte';
  import AuditFoldRow from './AuditFoldRow.svelte';
  import AuditGesteRow from './AuditGesteRow.svelte';
  import type { FriezeAxis } from '../../lib/auditFrieze';
  import AuditFrieze from '../exploitation/AuditFrieze.svelte';
  import AuditSheet from '../exploitation/AuditSheet.svelte';
  import ViewSwitch from '../frame/ViewSwitch.svelte';
  import { closed, leadersAway } from '../../lib/actions';
  import { clusters } from '../../lib/clusters.svelte';
  import { ApiError, platformApi, sessionApi, type AuditEntry, type AuditQuery, type AuditSummary } from '../../lib/api';
  import { awaitsChange, cursorsOf, splitTarget, filtersOf, bounds, noFilters, paramsOf, queryOf, stopOf, fold, linesOf, missingOf, SCAN_MISSING, chosen, retentionOf, type AuditFilters, type Context, type Show } from '../../lib/audit';
  import { EXPORT_PAGE, listJob, type Format } from '../../lib/export';
  import { dateTime, shortDate } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { preparedPlan } from '../../lib/plan.svelte';
  import { router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';

  /** The cluster of the journal of a cluster; absent for the page of all the clusters. The line of the table of the tree, the levels above and the banners of the cluster come from the page: the screen is this one's. */
  let {
    cluster,
    screenId,
    fil,
    banners,
  }: {
    cluster?: string;
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const PAGE = 50;
  const prefix = $derived(cluster ? 'journal' : 'audit');

  const filters = $derived<AuditFilters>({ ...noFilters, ...filtersOf(router.query, cluster) });
  const platform = $derived(cluster ? undefined : router.query.get('platform') || undefined);
  const mine = $derived(!cluster && !platform && router.query.get('mine') === '1');
  const wanted = $derived(Number(router.query.get('entry')) || 0);
  // The views of the journal: the frieze, the one opened (`as` absent or unknown), and the table (`as=table`, the whole screen of v33). An entry or
  // a plan in the address (`entry=`, `plan=`) names a line of the table, where its gesture is: a plan forces the table; an entry alone shows the
  // table (its line marked), and the frieze (and its sheet) only with `as=frieze`.
  const asParam = $derived(router.query.get('as'));
  const view = $derived(router.query.get('plan') || asParam === 'table' || (asParam !== 'frieze' && wanted) ? 'table' : 'frieze');
  const views = $derived([
    { id: 'frieze', titre: t('audit.view.frieze'), picto: 'events' as const, testid: 'audit-view-frieze' },
    { id: 'table', titre: t('audit.view.table'), picto: 'configuration' as const, testid: 'audit-view-table' },
  ]);
  const context = $derived<Context>({ platform, mine, entry: !!wanted, me: session.info?.user });

  const poll = new Poll();
  let items = $state.raw<AuditEntry[] | null>(null);
  let busy = $state(false);
  let denied = $state(false);
  let failure = $state('');
  let olderFailure = $state('');
  let more = $state(false);
  let restoring = $state<number | null>(null);
  // A restoration that the assistant prepared (?plan=): the line of its entry is brought into view and its panel opens, with the preview.
  // Only the journal of a cluster takes it: the plan names its cluster.
  let planned = $state<number | null>(null);
  let reading = 0;
  // A panel of restoring belongs to the table as it was drawn: a change of view (by the switch or by the address) closes it, and the
  // line is offered again, nothing armed. The view that the plan of the assistant lands on is not a change (the callback below says so).
  let lastView = untrack(() => view);
  $effect(() => {
    const v = view;
    if (v === lastView) return;
    lastView = v;
    untrack(() => (restoring = planned = null));
  });
  // The instant of the last reading of the first page: the frieze's `now` and the end of its axis (one clock for the page).
  let readAt = $state(0);

  const read = (q: AuditQuery, signal?: AbortSignal) => (mine ? platformApi.auditMine(q, signal) : platformApi.auditList(q, signal));
  const query = (extra: AuditQuery = {}): AuditQuery => ({ ...queryOf(filters, Date.now(), context), limit: PAGE, ...extra });

  // A change of filter, of page or of access reads the first page again; what is on screen stays until the new one arrives.
  // A reader of the cluster (or of all) is told so without a request: the journal is for operators, "Mes actions" is theirs.
  const waiting = $derived(!clusters.loaded && !mine);
  const blocked = $derived(!waiting && !mine && !platform && (cluster ? !clusters.operates(cluster) : !clusters.list.some((c) => clusters.operates(c.id))));
  const key = $derived(JSON.stringify([cluster, filters, platform, mine, wanted, waiting, blocked]));
  $effect(() => {
    void key;
    if (waiting) return;
    if (blocked) {
      untrack(() => {
        poll.stop();
        denied = true;
        items = null;
      });
      return;
    }
    untrack(() =>
      poll.start(async (signal) => {
        const mineReading = ++reading;
        const at = Date.now();
        denied = false;
        olderFailure = '';
        try {
          const r = await read(query(), signal);
          if (signal.aborted || mineReading !== reading) return;
          failure = '';
          items = r;
          readAt = at;
          more = linesOf(r).length >= PAGE;
          if (wanted) await seek();
        } catch (e) {
          if (e instanceof ApiError && e.status === 403) denied = true;
          else throw e;
        }
      }, false),
    );
    return () => poll.stop();
  });

  // The counts under the same filters (the strip of time, the bars, the retention): read beside the list, which never waits for them. One
  // that fails leaves the list as it is and says so. An entry looked for (?entry=) counts nothing: its period is lifted.
  let summary = $state.raw<AuditSummary | null>(null);
  let summaryFailed = $state(false);
  let summarizing = 0;
  $effect(() => {
    void key;
    if (waiting || blocked || wanted) {
      untrack(() => (summarizing++, (summary = null), (summaryFailed = false)));
      return;
    }
    untrack(() => {
      const mine_ = ++summarizing;
      summary = null;
      summaryFailed = false;
      platformApi
        .auditSummary(query(), mine)
        .then((r) => mine_ === summarizing && ((summary = r), (summaryFailed = false)))
        .catch(() => mine_ === summarizing && ((summary = null), (summaryFailed = true)));
    });
  });
  // The band: what each nature counts under the other filters (a dash where the server did not count), each one a link that chooses the
  // nature (the other filters and the view stay), and the retention. The identifiers are the ones of the blocks of the v33, written whole.
  const SHOW_IDS = {
    audit: { all: 'audit-show-all', actions: 'audit-show-actions', reads: 'audit-show-reads', changes: 'audit-show-changes', denied: 'audit-show-denied' },
    journal: { all: 'journal-show-all', actions: 'journal-show-actions', reads: 'journal-show-reads', changes: 'journal-show-changes', denied: 'journal-show-denied' },
  } as const;
  const figures = $derived(auditFigures({ summary, show: filters.show, changesAsked: !!query().changes, lines: linesOf(items ?? []) }));
  const toShow = (show: Show) => {
    const p = paramsOf({ ...filters, show }, cluster);
    if (platform) p.set('platform', platform);
    if (mine) p.set('mine', '1');
    if (view === 'table' || asParam === 'frieze') p.set('as', view);
    return router.path + (p.size ? `?${p}` : '');
  };
  const band = $derived.by<Indicateur[]>(() => {
    const f = figures;
    const val = (n: number | null) => (n === null ? '—' : String(n));
    const make = (show: Show, n: number | null, o: Partial<Indicateur> = {}): Indicateur => ({
      id: show,
      valeur: val(n),
      libelle: t(`audit.show.${show}` as 'audit.show.all'),
      href: toShow(show),
      testid: SHOW_IDS[prefix][show],
      ...o,
    });
    return [
      make('all', f.total),
      make('actions', f.actions),
      make('reads', f.reads),
      ...(mine || platform ? [] : [make('changes', f.changes, { detail: f.unexplained ? t('audit.ind.unexplained', { n: f.unexplained }) : undefined })]),
      make('denied', f.denied, { niveau: f.deniedBad ? 'bad' : undefined, serie: f.deniedCells.length > 1 ? { cells: f.deniedCells, from: f.deniedFrom, step: f.deniedStep } : undefined }),
      ...(f.retention
        ? [{ id: 'retention', valeur: t('audit.ind.days', { days: f.retention.days }), libelle: t('audit.sum.retention'), href: router.path + (router.query.size ? `?${router.query}` : ''), testid: 'audit-ind-retention', bulle: f.retention.oldest ? t('audit.sum.oldest', { date: shortDate(f.retention.oldest) + '/' + new Date(f.retention.oldest).getFullYear() }).trim() : undefined } satisfies Indicateur]
        : []),
    ];
  });
  const retention = $derived(summary ? retentionOf(summary) : null);
  const nameOf = (id: string) => clusters.list.find((c) => c.id === id)?.name || id;
  // One cluster: a topic of that name on two clusters is two objects, and their readers are not added up.
  const readersOf = $derived(filters.show === 'reads' && !!filters.object && filters.clusters.length === 1 && !mine && !platform);

  preparedPlan(
    () => cluster ?? '',
    (kind, body) => {
      if (!cluster || kind !== 'offsets.restore' || !body.audit_id || closed(cluster, undefined) !== null) return false;
      lastView = 'table';
      planned = restoring = body.audit_id;
      router.set({ entry: body.audit_id, as: 'table' });
      return true;
    },
    () => items !== null,
  );

  const rows = $derived(fold(items ?? []));
  // The series of changes of replicas unfolded, by the id of their first change.
  let unfolded = $state<Record<string, boolean>>({});
  const stop = $derived(stopOf(items ?? []));

  async function next(extra?: AuditQuery) {
    if (!items || busy) return;
    busy = true;
    olderFailure = '';
    const mineReading = reading;
    try {
      const r = await read(query({ ...cursorsOf(items), ...extra }));
      if (mineReading !== reading) return;
      const unread = items.find((e) => e.action === SCAN_MISSING);
      items = [...linesOf(items), ...r];
      if (unread && !missingOf(r).length) items.push(unread);
      more = linesOf(r).length >= PAGE;
    } catch (e) {
      olderFailure = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  // An entry named in the address (?entry=, a line of the events or of an approval that points at its entry): read on down the pages until it
  // is there, marked and brought into view; gone when it is older than the pages left. A search that stopped on its budget goes on from the
  // cursors of its stop: the entry exists, the journal is only long.
  let missing = $state(false);
  let sought = 0;
  async function seek() {
    missing = false;
    const found = () => (items ?? []).some((e) => e.id === wanted && !e.change_id);
    let pages = 0;
    for (let steps = 0; !found() && steps < 400; steps++) {
      const stopped = stopOf(items ?? []);
      const gestures = linesOf(items ?? []).filter((e) => !e.change_id);
      const oldest = gestures.length ? gestures[gestures.length - 1].id : 0;
      if (stopped) {
        if (stopped.before > 0 && stopped.before <= wanted) break; // the search went past the entry: it is not there
        await next({ before: stopped.before || undefined, cbefore: stopped.cbefore });
      } else if (more && (oldest === 0 || oldest > wanted) && pages++ < 40) {
        await next();
      } else break;
      if (olderFailure) break;
    }
    missing = !olderFailure && !found();
    await tick();
    // In the frieze the entry found opens its sheet (once: a sheet closed stays closed at the next reading).
    if (view === 'frieze' && !missing && sought !== wanted) {
      sought = wanted;
      opened = `g${wanted}`;
    }
    document.querySelector(`[data-testid="${prefix}-entry"][data-id="${wanted}"]`)?.scrollIntoView({ block: 'center' });
  }

  // The whole journal under the filters, page by page by the two cursors. A period that was not chosen leaves the file whole. A page that
  // stopped on its budget is not the last: the export goes on from the cursors of its stop until the journal really ends.
  function exportJob(format: Format, when: number) {
    const f: AuditFilters = filters.periodChosen ? filters : { ...filters, period: 'all' };
    type Cursor = { before?: number; cbefore?: string };
    return listJob<Cursor>({
      cluster: cluster ?? 'audit',
      view: 'journal',
      at: when,
      filters: said,
      format: format === 'json' ? 'json' : 'csv',
      first: {},
      read: async (cursor, signal) => {
        const page = await read({ ...queryOf(f, when, context), limit: EXPORT_PAGE, ...cursor }, signal);
        const r = linesOf(page);
        const flat = r.map((e) => ({ id: e.change_id ?? e.id, ts: e.ts, actor: e.actor, action: e.action, target: e.target, details: e.details }));
        const stopped = stopOf(page);
        let next: Cursor | undefined;
        if (stopped) next = { before: stopped.before || undefined, cbefore: stopped.cbefore };
        else if (r.length >= EXPORT_PAGE) {
          // Each stream goes on from the last line it gave; a page without one of them keeps the cursor it had.
          const got = cursorsOf(r);
          next = { before: got.before ?? cursor.before, cbefore: got.cbefore ?? cursor.cbefore };
        }
        if (next && next.before === cursor.before && next.cbefore === cursor.cbefore) throw new Error(t('audit.export.stuck'));
        return { items: flat, next };
      },
    });
  }

  // What the file says of its filters: the ones chosen (the cluster of a journal of a cluster is not one).
  const said = $derived(chosen({ ...filters, clusters: cluster ? [] : filters.clusters }));
  const known = $derived(items !== null);

  // Nothing on the period: the last entry that these filters keep, to say how far one has to look.
  let last = $state.raw<AuditEntry | null>(null);
  $effect(() => {
    const empty = items !== null && !rows.length && !stop && filters.period !== 'all' && !wanted;
    last = null;
    if (!empty) return;
    const q = { ...queryOf({ ...filters, period: 'all' }, Date.now(), context), limit: 1 };
    untrack(() => void read(q).then((r) => (last = linesOf(r)[0] ?? null)).catch(() => {}));
  });
  const lastWhat = $derived.by(() => {
    if (!last) return '';
    const kind = last.action.replace(/^action\.(failed\.)?/, '');
    if (leadersAway(kind, last.details as { away?: unknown })) return t('journal.action.placement.leadersAway');
    return tk(`audit.entry.${last.action}`, {}, tk(`journal.action.${kind}`, {}, last.action));
  });
  const more7d = () => apply({ ...filters, period: '7d', periodChosen: true });
  const keepObject = (object: string) => apply({ ...filters, object });
  const liftAll = () => apply({ ...noFilters, clusters: cluster ? [] : [] });

  // The tokens of the person, for what each one did last (under the way "Assistant" of "Mes actions").
  let tokens = $state.raw<{ name: string; last_used_ms: number }[]>([]);
  $effect(() => {
    if (mine && session.info?.assistant?.mcp) untrack(() => void sessionApi.tokens().then((r) => (tokens = r)).catch(() => (tokens = [])));
  });
  // A cluster that did not start has no change seen: said, the gestures and the readings being up to date.
  const unreachable = $derived(clusters.list.filter((c) => c.failed && (cluster ? c.id === cluster : filters.clusters.length ? filters.clusters.includes(c.id) : true) && !platform && !mine));
  // A cluster whose history cannot be read (or that did not start) has no change seen: said, the gestures and the readings being up to date.
  const unreadable = $derived(
    missingOf(items ?? [])
      .filter((id) => !unreachable.some((c) => c.id === id))
      .map((id) => clusters.list.find((c) => c.id === id)?.name || id),
  );
  const isCluster = (id: string) => clusters.list.some((c) => c.id === id);
  const rowCluster = (e: AuditEntry) => cluster ?? splitTarget(e.target, isCluster).cluster;
  // The axis of the frieze: the period read (`period=all` has no start: the oldest entry read), ending at the instant of the reading.
  const axisBounds = $derived.by(() => {
    // The bounds of the summary when it is read: the strip of time above the lines is drawn on the same abscissa.
    if (summary?.counts && summary.to > summary.from) return { from: summary.from, to: summary.to };
    const b = bounds(filters, readAt);
    const end = b.to || readAt;
    let start = b.from || rows.reduce((m, r) => Math.min(m, r.e.ts), end);
    if (start >= end) start = end - 1;
    return { from: start, to: end };
  });
  // The axis of the frieze and the mark opened are states of the page, not of the address.
  let friezeAxis = $state<FriezeAxis>('actor');
  let opened = $state<string | null>(null);
  // The row of the mark opened: its sheet is in the column on the right, in the frieze only.
  const isPending = (r: (typeof rows)[number]) => withChanges && !r.seen && r.e.nature === 'gesture' && awaitsChange(r.e) && Date.now() - r.e.ts < 600_000;
  const openedIn = $derived(opened ? rows.find((r) => (r.e.change_id || `g${r.e.id}`) === opened) : undefined);
  const openedRow = $derived(view === 'frieze' ? openedIn : undefined);
  // A sheet whose entry left the reading (a filter, a period) is closed for good: it does not come back with the entry.
  $effect(() => {
    if (opened && items !== null && !openedIn) untrack(() => (opened = null));
  });
  // The sheet closed (by its button or by Escape): the focus goes back to the mark that opened it.
  async function closeSheet() {
    const key = opened;
    opened = null;
    await tick();
    [...document.querySelectorAll<HTMLElement>('[data-testid="audit-mark"]')].find((m) => m.dataset.key === key)?.focus();
  }
  // The switch of views. To the frieze, the entry of the address opens its sheet; to the table, the entry of the sheet is the line marked.
  function switchTo(v: string) {
    if (v === 'frieze') {
      if (wanted) opened = `g${wanted}`;
      router.set({ as: 'frieze' });
    } else {
      router.set({ as: 'table', entry: opened?.startsWith('g') ? opened.slice(1) : null });
    }
  }
  // The strip of time sits in the panel of the view, under the switch (in the frieze as its head, in the table above its lines), so that the
  // panel starts at the same y in both views; with no line to show (no panel), it stays above.
  // The row of the axis of the frieze: the table draws it too, invisible and inert, so both views start at the same y.
  const axisChoices: Choice<FriezeAxis>[] = $derived(
    (['actor', 'object', ...(cluster ? [] : ['cluster'])] as FriezeAxis[]).map((a) => ({ value: a, text: t(`audit.fr.axis.${a}` as Key) })),
  );
  const inPanel = $derived(!denied && !!items && rows.length > 0 && !!summary);
  const noFindings = $derived([...unreachable.map((c) => c.id), ...missingOf(items ?? [])]);
  const withChanges = $derived(!!query().changes);

  // A filter chosen is an address: the page reads it again, and the address can be kept and shared.
  function apply(f: AuditFilters) {
    const p = paramsOf(f, cluster);
    if (platform) p.set('platform', platform);
    if (mine) p.set('mine', '1');
    if (view === 'table' || asParam === 'frieze') p.set('as', view);
    router.go(router.path + (p.size ? `?${p}` : ''), true);
  }
  const operated = $derived(clusters.list.filter((c) => clusters.operates(c.id)).map((c) => ({ id: c.id })));
  // The chip of the cluster is lifted by going to the page of all the clusters, with the other filters; the one of an access by dropping it,
  // for whoever operates a cluster (a super administrator who operates none has nothing else to read).
  function liftCluster() {
    const p = paramsOf({ ...filters, clusters: [] });
    if (view === 'table' || asParam === 'frieze') p.set('as', view);
    router.go(`/audit${p.size ? `?${p}` : ''}`);
  }
  function liftPlatform() {
    router.set({ platform: null });
  }
  const canLift = $derived(operated.length > 0);
  // A super administrator who is not an operator everywhere reads the door of the access whole, and what was done for a person on her clusters only.
  const partial = $derived(!!session.info?.super && clusters.loaded && (session.info.role !== 'operator' || clusters.list.some((c) => c.role !== 'operator')));
  const filtered = $derived(paramsOf(filters, cluster).size > 0);
  // The bar: back to the access (the journal of an access), « Mes actions » (the way for whoever is refused, kept for the others, absent from itself)
  // and « Tous mes clusters » (the chip of a cluster, of an access or of « Mes actions » lifted, for whoever operates a cluster). None of them writes.
  const allHref = $derived.by(() => {
    if (mine) return '/audit';
    const p = paramsOf({ ...filters, clusters: [] });
    if (view === 'table' || asParam === 'frieze') p.set('as', view);
    return `/audit${p.size ? `?${p}` : ''}`;
  });
  const barItems = $derived<ActionItem[]>([
    ...(platform ? [{ id: 'back', libelle: t('settings.platform.audit.back'), href: '/settings?section=platform', testid: 'audit-back' }] : []),
    ...(session.info?.mode !== 'none' && !platform && !mine ? [{ id: 'mine', libelle: t('audit.mine.title'), href: '/audit?mine=1', testid: 'audit-to-mine' }] : []),
    ...(canLift && (cluster || platform || mine) ? [{ id: 'all', libelle: t('audit.all'), href: allHref, testid: 'audit-all-clusters' }] : []),
  ]);

  // The state of the screen and « Que faire ? »: what the journal says at a glance. A refusal of the page, a reading that failed, then what the lines
  // and the counts show (refusals, changes with no author among the lines read, a cluster whose changes were not seen); nothing while it is read.
  const etatBase = $derived.by<Etat | undefined>(() => {
    if (denied) return { niveau: 'warn', texte: t('audit.state.denied') };
    if (poll.status === 'failed' && !items) return { niveau: 'bad', texte: t('audit.state.failed') };
    if (!items) return undefined;
    const refused = figures.denied ?? 0;
    const noAuthor = mine || platform ? 0 : figures.unexplained;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (refused > 0) conseils.push({ texte: t('audit.advice.refused', { n: refused }), texteTestid: 'audit-advice-denied', href: toShow('denied'), lien: t('audit.advice.refused.link'), testid: 'audit-advice-denied-link' });
    if (noAuthor > 0) {
      const p = paramsOf({ ...filters, show: 'changes', actor: 'unknown' }, cluster);
      if (view === 'table' || asParam === 'frieze') p.set('as', view);
      conseils.push({ texte: t('audit.advice.noAuthor', { n: noAuthor }), texteTestid: 'audit-advice-noauthor', href: router.path + `?${p}`, lien: t('audit.advice.noAuthor.link'), testid: 'audit-advice-noauthor-link' });
    }
    if (refused > 0) return { niveau: 'bad', texte: t('audit.state.refused', { n: refused }), conseils };
    if (noAuthor > 0) return { niveau: 'warn', texte: t('audit.state.noAuthor', { n: noAuthor }), conseils };
    if (noFindings.length) return { niveau: 'warn', texte: t('audit.state.noFindings') };
    return { niveau: 'ok', texte: t('audit.state.ok') };
  });

  const BANDEAU = { scope: { testid: 'audit-scope' }, mine: { testid: 'audit-mine-intro' }, unreachable: { testid: 'audit-unreachable' }, unreadable: { testid: 'audit-history-unreadable' }, tokens: { testid: 'audit-tokens' } };
  // The banners of the page that are sentences about what the screen shows (scope, clusters not read, history unreadable, tokens) go to « Que faire ? ».
  const etat = $derived.by<Etat | undefined>(() => {
    if (!etatBase) return undefined;
    const infos: NonNullable<Etat['conseils']> = [];
    if (platform && partial) infos.push({ texte: t('settings.platform.audit.scope'), texteTestid: BANDEAU.scope.testid });
    if (mine) infos.push({ texte: t('audit.mine.intro'), texteTestid: BANDEAU.mine.testid });
    for (const c of unreachable) infos.push({ texte: t('audit.unreachable', { name: c.name || c.id }), texteTestid: BANDEAU.unreachable.testid });
    for (const name of unreadable) infos.push({ texte: t('audit.history.unreadable', { name }), texteTestid: BANDEAU.unreadable.testid });
    if (mine && tokens.length && (filters.via === '' || filters.via === 'assistant')) {
      infos.push({ texte: tokens.map((k) => (k.last_used_ms ? t('audit.token.used', { name: k.name, when: dateTime(k.last_used_ms) }) : t('audit.token.unused', { name: k.name }))).join(' · '), texteTestid: BANDEAU.tokens.testid });
    }
    return infos.length ? { ...etatBase, conseils: [...(etatBase.conseils ?? []), ...infos] } : etatBase;
  });
</script>

{#snippet title()}
  <h1>
    <Icon name="events" size={20} /> {t('audit.title')}
    {#if cluster}
      <span class="chip" data-testid="audit-filter-cluster">{t('audit.chip.cluster', { name: cluster })}<button class="lift" aria-label={t('audit.chip.lift')} onclick={liftCluster} data-testid="audit-filter-clear">✕</button></span>
    {/if}
    {#if platform}
      <span class="chip" data-testid="audit-filter-platform">{t('settings.platform.audit.of', { name: platform })}{#if canLift}<button class="lift" aria-label={t('audit.chip.lift')} onclick={liftPlatform} data-testid="audit-filter-clear">✕</button>{/if}</span>
    {/if}
    {#if mine}<span class="chip" data-testid="audit-mine-chip">{t('audit.mine.title')}</span>{/if}
  </h1>
{/snippet}

{#snippet bar()}
  <ActionBar items={barItems}>
    {#if known && !denied}
      <ExportButton cluster={cluster ?? 'audit'} view="journal" title={t('export.title.journal')} at={undefined} filters={said} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.journal')} />
    {/if}
  </ActionBar>
{/snippet}

{#snippet sheet()}
  {#if openedRow}{#key opened}<AuditSheet e={openedRow.e} entries={openedRow.series ? openedRow.series.changes : [openedRow.e]} series={openedRow.series} cluster={rowCluster(openedRow.e)} seen={openedRow.seen} pending={isPending(openedRow)} canRestore={closed(rowCluster(openedRow.e), undefined) === null} testid={prefix} onobject={keepObject} onclose={closeSheet} />{/key}{/if}
{/snippet}

{#snippet side()}
  {#if summary}<AuditSummaryView part="bars" {summary} {filters} onchange={apply} fixedCluster={!!cluster} me={session.info?.user ?? ''} {nameOf} readers={readersOf} />{/if}
  <p class="muted scope" data-testid="audit-retention">
    {#if retention}
      <b>{t('audit.sum.retention')}</b> : {t('audit.sum.keep', { days: retention.days })}{retention.oldest ? t('audit.sum.oldest', { date: shortDate(retention.oldest) + '/' + new Date(retention.oldest).getFullYear() }) : ''}.
      {#if retention.parts.length}{t('audit.sum.changes', { parts: retention.parts.map((p) => t('audit.sum.part', { days: p.days, names: p.clusters.map(nameOf).join(', ') })).join(', ') })}{/if}
      {#each retention.down as d (d.cluster)}{t('audit.sum.down', { names: nameOf(d.cluster), last: d.last ? t('audit.sum.last', { date: dateTime(d.last) }) : '' })}{/each}
    {:else}
      {t('audit.retention')}
    {/if}
  </p>
{/snippet}

{#snippet strip()}
  {#if summary}<AuditSummaryView part="time" flush {summary} {filters} onchange={apply} fixedCluster={!!cluster} me={session.info?.user ?? ''} {nameOf} readers={readersOf} />{/if}
{/snippet}

<Screen id={screenId} {fil} {etat} titre={title} actions={platform || known || barItems.length ? bar : undefined} droite={denied ? undefined : openedRow ? sheet : side}>
{@render banners?.()}

{#if !denied}
  <Indicators items={band} testid="audit-indicators" />
  <AuditFiltersBar {filters} onchange={apply} {prefix} clusters={operated} fixedCluster={!!cluster} {mine} platform={!!platform} />
  {#if summary && !inPanel}
    <AuditSummaryView part="time" {summary} {filters} onchange={apply} fixedCluster={!!cluster} me={session.info?.user ?? ''} {nameOf} readers={readersOf} />
  {:else if summaryFailed}
    <p class="muted scope" data-testid="audit-summary-failed">{t('audit.sum.failed')}</p>
  {/if}
{/if}

{#if known && !denied}
  <div class="viewbar"><ViewSwitch items={views} valeur={view} onchange={switchTo} /></div>
{/if}

{#if denied}
  <div class="banner warn" data-testid={`${prefix}-denied`}>{t('journal.denied')}</div>
{:else if poll.status === 'failed' && !items}
  <div class="banner warn" role="alert" data-testid="audit-failed">
    {t('audit.failed', { msg: poll.message })}
    <button type="button" onclick={() => poll.reload()} data-testid="audit-retry">{t('audit.retry')}</button>
  </div>
{:else if !items}
  <p class="muted loading">{t('common.loading')}</p>
{:else if !rows.length}
  <section class="panel zone">
    {#if filtered}
      <p class="muted none" data-testid={`${prefix}-none-shown`}>{t('audit.none')}</p>
    {:else}
      <p class="muted none" data-testid={`${prefix}-empty`}>{t('journal.empty')}</p>
    {/if}
    {#if last}<p class="muted none" data-testid="audit-last">{t('audit.empty.last', { date: dateTime(last.ts, true), what: lastWhat })}</p>{/if}
    <p class="actions">
      {#if filters.period === '24h'}<button type="button" onclick={more7d} data-testid="audit-seven">{t('audit.empty.seven')}</button>{/if}
      {#if filtered}<button type="button" onclick={liftAll} data-testid="audit-lift-all">{t('audit.empty.lift')}</button>{/if}
    </p>
  </section>
{:else}
  <section class="panel zone">
    {#if missing}<p class="banner warn" data-testid="journal-entry-missing">{t('journal.entryNotFound', { id: wanted })}</p>{/if}
{#if view === 'table'}
    <div class="axisroom"><ToolsSlot off><Blocks name="audit-axis" label={t('audit.fr.axis.label')} choices={axisChoices} value={friezeAxis} onchange={() => {}} /></ToolsSlot></div>
    {#if summary}{@render strip()}{/if}
    <table class="data" data-testid={cluster ? 'journal' : 'audit'}>
      <thead>
        <tr>
          <th>{t('journal.when')}</th>
          <th>{t('audit.f.show')}</th>
          <th>{t('journal.who')}</th>
          <th>{t('journal.what')}</th>
          <th>{t('journal.target')}</th>
          <th>{t('journal.change')}</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {#each rows as r (r.e.change_id ?? r.e.id)}
          {#if r.series}
            <AuditFoldRow e={r.e} series={r.series} open={!!unfolded[r.e.change_id ?? '']} ontoggle={() => (unfolded[r.e.change_id ?? ''] = !unfolded[r.e.change_id ?? ''])} showCluster={!cluster} />
            {#if unfolded[r.e.change_id ?? '']}
              {#each r.series.changes as c (c.change_id)}
                <AuditChangeRow e={c} showCluster={!cluster} onobject={keepObject} inSeries />
              {/each}
            {/if}
          {:else if r.e.change_id}
            <AuditChangeRow e={r.e} showCluster={!cluster} onobject={keepObject} />
          {:else}
            <AuditGesteRow
              e={r.e}
              cluster={rowCluster(r.e)}
              testid={prefix}
              showCluster={!cluster}
              onobject={keepObject}
              seen={r.seen}
              pending={isPending(r)}
              wanted={r.e.id === wanted}
              restoring={restoring === r.e.id}
              previewFirst={planned === r.e.id}
              canRestore={closed(rowCluster(r.e), undefined) === null}
              onrestore={() => (restoring = restoring === r.e.id ? null : r.e.id)}
            />
          {/if}
        {/each}
      </tbody>
    </table>
{:else}
    <AuditFrieze {rows} from={axisBounds.from} to={axisBounds.to} now={readAt} {more} {noFindings} split={(x) => splitTarget(x, isCluster)} awaits={awaitsChange} inCluster={!!cluster} axis={cluster && friezeAxis === 'cluster' ? 'actor' : friezeAxis} onaxis={(a) => (friezeAxis = a)} {opened} onopen={(k) => (opened = k)} head={summary ? strip : undefined} />
{/if}
    {#if failure}<p class="banner warn">{t('common.error', { msg: failure })}</p>{/if}
    {#if more}<button class="older" disabled={busy} onclick={() => next()} data-testid={`${prefix}-more`}>{t('journal.more')}</button>{/if}
    {#if olderFailure}<p class="fail" role="alert" data-testid="audit-more-error">{t('common.error', { msg: olderFailure })}</p>{/if}
  </section>
{/if}

{#if stop && !denied}
  <p class="banner warn" data-testid="audit-stopped">{t('audit.stopped', { date: dateTime(stop.scannedTo, true) })}
    <button type="button" disabled={busy} onclick={() => next({ before: stop.before || undefined, cbefore: stop.cbefore })} data-testid="audit-continue">{t('audit.continue')}</button></p>
{/if}

</Screen>

<style>
  .axisroom {
    display: flow-root;
    margin-bottom: var(--s2);
  }
  .viewbar {
    display: flex;
    justify-content: flex-end;
    margin-bottom: var(--s2);
  }
  .scope {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .lift {
    all: unset;
    cursor: pointer;
    margin-left: var(--s1);
    font-size: var(--t1);
  }
  .chip {
    display: inline-block;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
    overflow-wrap: anywhere;
  }
  .zone {
    padding: var(--s1) var(--s2) var(--s2);
    overflow-x: auto;
  }
  th {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: top;
  }
  .older {
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .fail {
    margin: var(--s1) 0 0;
    color: var(--bad-ink);
  }
  .none {
    margin: 0;
  }
  .actions {
    margin: var(--s2) 0 0;
    display: flex;
    gap: var(--s2);
  }
</style>
