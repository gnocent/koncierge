<script lang="ts">
  // What was done on a cluster: the verdict, then the frieze of lanes with the gestures open, a row an account or an object. What is
  // chosen, gesture, alert or operation, is told in the column.
  import { untrack, type Snippet } from 'svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import { windowMs } from '../../components/TimeBand.svelte';
  import ActionBar from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import NatureDot from '../../components/audit/NatureDot.svelte';
  import GesturesTall from '../../components/lanes/GesturesTall.svelte';
  import Lanes from '../../components/lanes/Lanes.svelte';
  import { closed } from '../../lib/actions';
  import { listJob, type Format } from '../../lib/export';
  import { platformApi, type AuditEntry } from '../../lib/api';
  import AuditFiltersBar from '../../components/audit/AuditFilters.svelte';
  import { session } from '../../lib/session.svelte';
  import Side from '../audit/Side.svelte';
  import Table from '../audit/Table.svelte';
  import type { Row } from '../audit/rows';
  import type { AuditSummary } from '../../lib/api/platform';
  import { clusters } from '../../lib/clusters.svelte';
  import { stackOf, stackWords, summaryQueryOf } from '../../lib/auditStack';
  import { dateTime, num, shortDate, shortTime, tz } from '../../lib/format';
  import { eventLabel } from '../../lib/events';
  import { preparedPlan } from '../../lib/plan.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { chosen, cursorsOf, filtersOf, linesOf, noFilters, paramsOf, queryOf, retentionOf, stopOf, type AuditFilters } from '../../lib/audit';
  import { readLanes, type GestureOpened, type LanesRead } from '../../lib/api/chronicle';
  import { enc, get } from '../../lib/api/http';
  import type { Etat } from '../../lib/frame.svelte';
  import { about, when } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { href, router } from '../../lib/router.svelte';
  import { lanesData } from '../events/data';
  import { causeObject } from '../events/rows';
  import { detailOf } from '../events/detail';
  import Detail from '../events/Detail.svelte';
  import { axisOf, choose, offersWeek, readAddress, translate } from './address';
  import { effectsOf, history, journalData, onlyFailed, type RowsRead } from './data';
  import Sheet from './Sheet.svelte';
  import Around from '../../components/frame/Around.svelte';
  import Narrowed from '../../components/audit/Narrowed.svelte';
  import { again } from '../../lib/again.svelte';
  import { targetOf, targetOfGesture, targetName, type Target } from '../../lib/around';
  import { journalUndo, journalZoom } from '../../lib/zoomOn';
  import { topline } from './top';

  let { cluster, base, at, keep, register, screenId, fil, banners }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const PAGE = 500;
  const poll = new Poll();
  const former = translate(router.query, Date.now());
  if (former) router.set(former);
  const address = $derived(readAddress(router.query));
  const search = $derived(router.query.get('q') ?? '');
  // The filters of the journal, as its address writes them: the rows obey them, the thin lanes only situate.
  const FILTERS = ['actor', 'object', 'show', 'kind', 'via', 'q'];
  const filters = $derived(JSON.stringify(Object.fromEntries(FILTERS.flatMap((k) => (router.query.get(k) ? [[k, router.query.getAll(k)]] : [])))));
  const by = $derived(router.query.get('by') ?? '');

  // `rows` obey the filters; `whole`, by account and without them, heads the screen.
  let read = $state.raw<{ of: string; lanes: LanesRead; rows: RowsRead; whole: RowsRead; now: number; byObject: boolean } | null>(null);
  $effect(() => {
    const [c, d, w, f, asked] = [cluster, at, windowMs(router.query.get('win')), filters, by];
    const failuresOnly = router.query.get('show') === 'failed';
    // The entry chosen: the server lists it in its row even where it cuts the row.
    const keep = Number(router.query.get('entry')) || undefined;
    untrack(() => {
      register(poll);
      // What was read of another cluster or date is not shown for this one.
      const of = `${c} ${d ?? ''}`;
      if (read && read.of !== of) {
        read = null;
        opened = null;
        poll.reset();
      }
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const bounds = d === undefined ? { from: Math.ceil(to / 60_000) * 60_000 - w } : { from: to - w, to };
        const ask = (q: Record<string, unknown>) => get<RowsRead>(`/clusters/${enc(c)}/chronicle/gestures`, { ...q, ...bounds, keep }, signal);
        const rowsOf = (axis: string) => ask({ ...JSON.parse(f), ...(failuresOnly ? { show: undefined } : {}), by: axis });
        let [lanes, rows] = await Promise.all([readLanes(c, bounds, signal), rowsOf(asked === 'object' ? 'object' : 'actor')]);
        // One account alone: by object unless the address says otherwise.
        const axis = axisOf(asked === 'actor' || asked === 'object' ? asked : undefined, rows.people);
        if (axis === 'object' && asked !== 'object') rows = await rowsOf('object');
        const whole = axis === 'actor' && (f === '{}' || (failuresOnly && f === '{"show":["failed"]}')) ? rows : await ask({ by: 'actor' });
        if (!signal.aborted) read = { of, lanes, rows, whole, now: to, byObject: axis === 'object' };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const words = { t, tn, tk };
  const show = $derived(router.query.get('show') ?? '');
  const shown = $derived(read && (show === 'failed' ? onlyFailed(read.rows) : read.rows));
  const overTime = $derived(
    shown
      ? history(shown, !!tz().timeZone).map((c) => {
          const said = tn('jrb.hist', c.n, { when: c.daily ? shortDate(c.from) : when(c.from / 1000, shown.to / 1000) });
          return { ...c, counted: c.daily, title: [said, c.bad && t('jrb.hist.bad', { n: num(c.bad) }), c.unsure && t('jrb.hist.unsure', { n: num(c.unsure) })].filter(Boolean).join(', ') };
        })
      : [],
  );
  // The last reading failed: the one on screen is dated, and nothing is advised from it.
  const stale = $derived(read && poll.status !== 'ok' && poll.status !== 'idle' ? read.now : undefined);
  const partial = $derived(!!read && [read.lanes, read.rows, read.whole].some((x) => x.partial));
  const drawn = $derived.by(() => {
    if (!read) return undefined;
    const now = read.now;
    return journalData(lanesData(read.lanes, now, at !== undefined, words), shown!, read.byObject, (ms) => when(ms / 1000, now / 1000), words, session.info?.user);
  });
  const top = $derived(read && topline({ data: read.whole, gaps: read.lanes.gaps, narrow: false, past: at !== undefined, stale, words }));
  // Each figure leads to the lines it counts; the failures stay on the drawing, which alone can isolate them.
  const SHOW: Record<string, string> = { denied: 'denied', outside: 'changes', reads: 'reads', gestures: 'actions', failed: 'failed', unsure: 'failed', since: 'actions' };
  const period = $derived(router.query.get('win') === '7d' ? '7d' : undefined);
  const figures = $derived((top?.items ?? []).map((i) => ({ ...i, href: keep(`${base}/journal`, { as: i.id === 'failed' || i.id === 'unsure' ? undefined : 'table', show: SHOW[i.id], period: i.id === 'failed' || i.id === 'unsure' ? undefined : period }) })));
  const dots = { denied: dotDenied, actions: dotActions, reads: dotReads, changes: dotChanges };
  const pills = $derived.by(() => {
    const n = read?.whole.natures ?? {};
    const said = (c: number) => (read?.whole.partial ? `≥ ${num(c)}` : num(c));
    const failed = show === 'failed' ? [{ id: 'failed', texte: t(!n.unsure ? 'jrb.pill.failed' : n.failed ? 'jrb.pill.failedUnsure' : 'jrb.pill.unsure'), compte: said((n.failed ?? 0) + (n.unsure ?? 0)), on: true, testid: 'journal-show-failed' }] : [];
    return failed.concat(([['denied', n.denied ?? 0], ['actions', n.gesture ?? 0], ['reads', n.read ?? 0], ['changes', n.change ?? 0]] as const)
      .filter(([id, c]) => c || show === id)
      .map(([id, c]) => ({ id, signe: dots[id], texte: t(`jrb.pill.${id}`), compte: said(c), on: show === id, testid: `journal-show-${id}` })));
  });

  // How long the journal of this cluster is kept, in the bubble of the title.
  let summary = $state.raw<AuditSummary | null>(null);
  $effect(() => {
    const [c, from, to, f] = [cluster, read?.rows.from, read?.rows.to, filters];
    if (from === undefined || to === undefined) {
      summary = null;
      return;
    }
    untrack(() => platformApi.auditSummary(summaryQueryOf(f, { from, to }, c), false).then((r) => (summary = r), () => (summary = null)));
  });
  // The columns of the line "Gestes", by nature, under the filters the summary can count; else the columns of the rows shown.
  const stack = $derived(summary && !show && !router.query.get('via') ? stackOf(summary, stackWords({ t, tn, time: shortTime, date: shortDate })) : null);
  const help = $derived.by(() => {
    if (!summary) return undefined;
    const kept = retentionOf({ ...summary, retention: { ...summary.retention, changes: [] } }); // the bubble tells the journal, not the changes asked for the drawing
    const oldest = kept.oldest ? t('audit.sum.oldest', { date: dateTime(kept.oldest) }) : '';
    const changes = kept.parts[0] ? ` ${tn('jrb.kept.changes', kept.parts[0].days)}` : '';
    return `${t('audit.sum.retention')} : ${t('audit.sum.keep', { days: kept.days })}${oldest}.${changes}`;
  });
  const filtered = $derived(filters !== '{}');

  const etat = $derived.by<Etat | undefined>(() => {
    // No gesture at all: the column says so, and not what the frame says of a cluster.
    if (!top) return read && !read.whole.total ? { niveau: 'mute', texte: t('jrb.todo.fine'), conseils: at === undefined && stale === undefined ? [{ texte: t('jrb.todo.fine') }] : [] } : undefined;
    const { link, texte } = top.advice;
    const to = link === 'health' ? { href: href('/koncierge/health', { cluster }) } : {};
    return { niveau: top.verdict.niveau === 'note' ? 'ok' : top.verdict.niveau, texte: top.verdict.nom, conseils: texte ? [{ texte, gras: top.advice.names, ...to }] : [] };
  });

  const entry = $derived(address.chosen?.startsWith('gesture:') ? address.chosen.slice('gesture:'.length) : undefined);
  const gesture = $derived(entry === undefined ? undefined : read?.rows.rows.flatMap((r) => r.items).find((x) => String(x.id || x.change_id) === entry));
  // What followed the gesture opened, read again with the rows: the capture that shows it may not have come yet.
  let opened = $state.raw<GestureOpened | null>(null);
  $effect(() => {
    const [c, id] = [cluster, Number(entry)];
    void read?.now;
    if (!id) return;
    const stop = new AbortController();
    get<GestureOpened>(`/clusters/${enc(c)}/chronicle/gestures/${id}`, {}, stop.signal).then((d) => (opened = d), () => {});
    return () => stop.abort();
  });
  const followed = $derived(opened && String(opened.entry.id) === entry ? effectsOf(opened, eventLabel, words) : undefined);

  // A restoration that the assistant prepared (?plan=): its gesture is opened, with the preview.
  let planned = $state<number | null>(null);
  let noteHost = $state<HTMLElement>();
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (kind !== 'offsets.restore' || !body.audit_id || closed(cluster, undefined) !== null) return false;
      planned = body.audit_id;
      // On the table the line is looked for there, and its restoration opens with it.
      router.set({ entry: body.audit_id, sel: undefined });
      return true;
    },
    () => read !== null,
  );

  // A second click on the gesture, the line or the account chosen: what concerns its object, or it, alone.
  const account = $derived(router.query.get('lu')?.startsWith('actor:') ? router.query.get('lu')! : undefined);
  const chosenId = () => (table ? (line ? `row:${line.key}` : undefined) : (address.chosen ?? account));
  const named = (target: string | undefined) => (target?.startsWith(`${cluster}/`) ? target.slice(cluster.length + 1) : target);
  const zoomed = $derived.by((): { by: 'object' | 'actor'; name: string } | undefined => {
    if (table) {
      const name = named(line?.entry.target);
      return name ? { by: 'object', name } : undefined;
    }
    if (gesture?.target) return { by: 'object', name: named(gesture.target)! };
    if (address.chosen) {
      const name = aboutSaid && 'name' in aboutSaid ? aboutSaid.name : undefined;
      return name ? { by: 'object', name } : undefined;
    }
    return account ? { by: 'actor', name: account.slice('actor:'.length) } : undefined;
  });
  const press = again({
    narrow: (q) => (zoomed ? journalZoom(q, zoomed.by, zoomed.name) : null),
    widen: journalUndo,
    chosen: chosenId,
    choose: (id) => {
      if (id.startsWith('row:')) takeLine(row!);
      else if (id.startsWith('actor:')) router.set({ lu: id, entry: null, sel: null });
      else router.set({ ...choose(id), lu: undefined });
    },
    close: () => {
      line = undefined;
      router.set({ entry: null, sel: null, lu: null });
    },
  });
  const pick = (id: string | null) => (id === null ? press.close() : press.pick(id));
  const opens = $derived(!!zoomed && !!chosenId() && press.opens(chosenId()!));
  const rowPick = (r: { key: string }) => {
    if (read?.byObject || !read?.rows.rows.some((x) => x.key === r.key && x.kind !== 'outside' && x.kind !== 'nobody')) return undefined;
    const id = `actor:${r.key}`;
    return { pressed: account === id, onpick: () => press.pick(id), zoom: account === id && opens ? r.key : undefined };
  };

  // The table of the same journal, under its own filters.
  const table = $derived(address.view === 'table');
  let line = $state.raw<Row | undefined>();
  let restoring = $state.raw<AuditEntry | null>(null);
  $effect(() => {
    void [cluster, table];
    line = undefined;
    restoring = null;
  });
  let row: Row | undefined;
  const pickLine = (r: Row) => {
    row = r;
    press.pick(`row:${r.key}`);
  };
  const takeLine = (r: Row) => {
    line = r;
    if (planned !== null && planned === r.entry.id && !r.entry.change_id && closed(cluster, undefined) === null) restoring = r.entry;
  };
  // The period that the table takes from the window of the drawing. The date does not bound it: the table reads every action.
  const tablePeriod = () => {
    const w = windowMs(router.query.get('win'));
    return w > 7 * 86_400_000 ? '30d' : w > 86_400_000 ? '7d' : undefined;
  };
  function apply(f: AuditFilters) {
    const p = paramsOf(f, cluster);
    p.set('as', 'table');
    for (const k of ['win', 'at', 'by']) if (router.query.has(k)) p.set(k, router.query.get(k)!);
    router.go(`${router.path}?${p}`, true);
  }
  const view = (v: string) => {
    if (v === 'table') router.set({ as: 'table', sel: undefined, show: show === 'failed' ? undefined : show || undefined, period: tablePeriod() });
    else router.set({ as: undefined, period: undefined, from: undefined, to: undefined });
  };
  const allHref = $derived.by(() => {
    if (!table) return href('/audit');
    const p = paramsOf({ ...filtersOf(router.query, cluster), clusters: [] });
    p.set('as', 'table');
    return href(`/audit?${p}`);
  });

  const clusterName = $derived(clusters.byId(cluster)?.name ?? cluster);
  // The photo is dated by the reading, never by the moment of the click.
  const photo = () => {
    const r = router.route;
    return read ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName, at: at ?? read.now }) : null;
  };
  const said = $derived(read && address.chosen && !address.chosen.startsWith('gesture:') ? detailOf(read.lanes, address.chosen, read.now, words) : null);
  const aboutSaid = $derived.by((): Target | undefined => {
    if (!said || said === 'gone' || !read) return undefined;
    const id = address.chosen!.slice(address.chosen!.indexOf(':') + 1);
    if (said.of === 'alert') {
      const x = read.lanes.alerts.find((a) => String(a.id) === id);
      return x && (x.objects?.length ?? 0) <= 1 ? targetOf(x.object.kind, x.object.name) : undefined;
    }
    if (said.of === 'cause') {
      const one = causeObject(read.lanes.moment?.episodes, read.lanes.alerts);
      return said.broker !== undefined ? targetOf('broker', String(said.broker)) : one && targetOf(one.kind, one.name);
    }
    const o = said.of === 'operation' ? read.lanes.operations.find((y) => y.id === id) : undefined;
    return o?.brokers.length === 1 ? targetOf('broker', String(o.brokers[0])) : undefined;
  });
  // Whether the column carries a box: the foot of the screen then says nothing of it.
  const boxed = $derived.by(() => {
    if (table) return !!line && !!targetOfGesture(line.entry.action, line.entry.target, cluster, line.entry.details);
    return !!aboutSaid || (!!gesture && !!targetOfGesture(gesture.action ?? '', gesture.target, cluster));
  });
  const links = $derived.by(() => {
    if (!said || said === 'gone') return [];
    if (said.of === 'alert') return aboutSaid ? [] : [{ href: keep(`${base}/alerts`), testid: 'events-detail-alert' }];
    return [{ href: keep(`${base}/operations`), testid: 'events-detail-operation' }];
  });

  // The whole journal under the filters, page by page by its two cursors.
  function exportJob(format: Format, to: number) {
    // The table exports what it lists (the whole journal unless a period was chosen); the drawing, the window it shows.
    const f = filtersOf(router.query, cluster);
    const me = { me: session.info?.user };
    const q = table ? queryOf(f.periodChosen ? f : { ...f, period: 'all' }, to, me) : { ...queryOf(f, to, me), from: to - windowMs(router.query.get('win')), to };
    type Cursor = { before?: number; cbefore?: string };
    return listJob<Cursor>({
      cluster,
      view: 'journal',
      at: to,
      // The table writes the filters it lists under, as the Audit does: not the cluster of its own path.
      filters: table ? chosen({ ...f, clusters: [] }) : { ...q },
      format: format === 'json' ? 'json' : 'csv',
      first: {},
      read: async (cursor, signal) => {
        const page = await platformApi.auditList({ ...q, limit: PAGE, ...cursor }, signal);
        const lines = linesOf(page);
        const items = lines.map((e) => ({ id: e.change_id ?? e.id, ts: e.ts, actor: e.actor, action: e.action, target: e.target, details: e.details }));
        const stopped = stopOf(page);
        let next: Cursor | undefined;
        if (stopped) next = { before: stopped.before || undefined, cbefore: stopped.cbefore };
        else if (lines.length >= PAGE) {
          const got = cursorsOf(lines);
          next = { before: got.before ?? cursor.before, cbefore: got.cbefore ?? cursor.cbefore };
        }
        if (next && next.before === cursor.before && next.cbefore === cursor.cbefore) throw new Error(t('audit.export.stuck'));
        return { items, next };
      },
    });
  }
</script>

{#snippet dotDenied()}<NatureDot nature="denied" />{/snippet}
{#snippet dotActions()}<NatureDot nature="gesture" />{/snippet}
{#snippet dotReads()}<NatureDot nature="read" />{/snippet}
{#snippet dotChanges()}<NatureDot nature="change" />{/snippet}

{#snippet head()}
  <ActionBar items={[{ id: 'mine', libelle: t('jrb.mine'), href: href('/audit', { mine: '1' }), testid: 'journal-mine', picto: { name: 'gesture', testid: 'journal-mine-picto' } }, { id: 'all', libelle: t('jrb.all'), court: t('jrb.all.short'), href: allHref, testid: 'journal-all', picto: { name: 'clusters', testid: 'journal-all-picto' } }]} />
{/snippet}

{#snippet foot()}
  <ActionBar items={[]}>
    {#if photo()}<PhotoButton photo={() => photo()!} title={clusterName} object={{ cluster, name: cluster }} testid="journal-photo" />{/if}
    <span data-testid="journal-annotate"><ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} fixed={false} host={noteHost} onposted={() => poll.reload()} /></span>
    <ExportButton {cluster} view="journal" title={t('export.title.journal')} at={table ? undefined : at} filters={table ? chosen({ ...filtersOf(router.query, cluster), clusters: [] }) : JSON.parse(filters)} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.journal')} />
  </ActionBar>
{/snippet}

{#snippet side()}
  {#if table}
    <Side {cluster} {line} picked={line?.id || undefined} period={router.query.get('period') ?? undefined} onrestore={(e) => (restoring = e)} />
  {:else if entry !== undefined}
    {#key entry}<Sheet {cluster} {base} {entry} {gesture} followed={followed?.said} seenAt={followed && opened?.effects?.length ? Math.min(...opened.effects.map((e) => e.ts)) : undefined} planned={planned === Number(entry)} {keep} />{/key}
  {/if}
  {#if !table && said}<Detail {cluster} {said} {links} onchanged={() => poll.reload()} />{/if}
  {#if !table && aboutSaid}<Around {cluster} target={aboutSaid} {keep} {at} testids={{ alertsTestid: said && said !== 'gone' && said.of === 'alert' ? 'events-detail-alert' : undefined }} />{/if}
{/snippet}

{#snippet listed()}
  <AuditFiltersBar filters={{ ...noFilters, ...filtersOf(router.query, cluster) }} onchange={apply} prefix="journal" fixedCluster bare />
{/snippet}

{#snippet tools()}
  <Narrowed />
  <input type="search" class="search" placeholder={t('jrb.search')} value={search} onchange={(e) => router.set({ q: e.currentTarget.value })} data-testid="journal-search" />
{/snippet}

<svelte:window onkeydown={press.escape} />

<Screen id={screenId} {fil} {etat} aide={help} actions={head} pied={foot} droite={table || entry !== undefined || said ? side : undefined} voies={boxed ? undefined : [{ href: keep(base), testid: 'journal-map' }]} conseilsEnTete tient>
{@render banners?.()}
<div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
{#if top}<Indicators items={figures} verdict={['actor', 'object', 'q', 'kind', 'via'].some((k) => router.query.get(k)) ? { ...top.verdict, texte: t('again.cluster'), bulle: top.verdict.texte } : top.verdict} testid="journal-indicators" />{/if}
<ChoiceLine
  name="journal-choice"
  question={t('jrb.question')}
  axes={[{ value: 'actor', text: t('jrb.axis.actor') }, { value: 'object', text: t('jrb.axis.object') }]}
  axe={read?.byObject ? 'object' : 'actor'}
  onaxe={(v: string) => router.set({ by: v })}
  vues={[{ forme: 'drawing', id: 'drawing', testid: 'audit-view-frieze' }, { forme: 'table', id: 'table', testid: 'audit-view-table' }]}
  vue={address.view}
  onvue={view}
/>
{#if stale !== undefined}
  <div class="banner warn" data-testid="journal-stale">{t('jrb.stale', { time: when(stale / 1000, Date.now() / 1000) })} <button type="button" onclick={() => poll.reload()}>{t('jrb.retry')}</button></div>
{/if}
{#if table}
  <Card testid="journal-card" outils={listed}>
    <Table {cluster} chosen={line?.key} zoom={opens && line && zoomed ? { key: line.key, name: zoomed.name } : undefined} onpick={pickLine} bind:restoring planned={planned ?? undefined} />
  </Card>
{:else if poll.status === 'failed' && !read}
  <div class="banner warn">{t('common.error', { msg: poll.message })} <button type="button" onclick={() => poll.reload()}>{t('jrb.retry')}</button></div>
{:else if !read || !drawn}
  <p class="muted">{t('common.loading')}</p>
{:else if !shown?.total}
  <section class="panel">
    {#if filtered && read.whole.total}
      {@render tools()}
      <Empty testid="journal-empty" picto="gesture" phrase={t('jrb.empty.filtered')} action={{ texte: t('jrb.empty.clear'), testid: 'journal-empty-clear', onclick: () => router.set(Object.fromEntries(FILTERS.map((k) => [k, null]))) }} />
    {:else}
      <Empty testid="journal-empty" picto="gesture" phrase={t('jrb.empty', { span: about((read.rows.to - read.rows.from) / 1000) })} action={offersWeek(windowMs(router.query.get('win'))) ? { texte: t('jrb.empty.week'), testid: 'journal-empty-week', onclick: () => router.set({ win: '7d' }) } : undefined} />
    {/if}
  </section>
{:else}
  <Card testid="journal-card" plein filtres={pills} onfiltre={(id) => router.set({ show: show === id ? null : id })} outils={tools}>
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div style="display: contents" onclick={press.outside}>
      <Lanes data={{ ...drawn.data, effects: followed?.marks }} open="gestures" chosen={address.chosen} onpick={pick} zoom={opens && address.chosen && zoomed ? { id: address.chosen, name: zoomed.name } : undefined}>
        {#snippet tall(ctx)}
          <GesturesTall {ctx} rows={drawn.rows} rest={drawn.rest} history={overTime} {rowPick} {stack} />
        {/snippet}
      </Lanes>
    </div>
  </Card>
{/if}
{#if partial && !table}<p class="muted small" data-testid="journal-partial">{t('jrb.partial')}</p>{/if}
</Screen>

<style>
  .search {
    max-width: 14rem;
  }
</style>
