<script lang="ts">
  // The lines of the Audit, latest first, under the filters of the address; they come by pages. With `cluster`, they are those of its journal.
  import { tick, untrack } from 'svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import ActionPanel from '../../components/ActionPanel.svelte';
  import { closed, journalLine } from '../../lib/actions';
  import { gestureWords } from '../../lib/gestureWords';
  import { platformApi, type AuditEntry, type AuditQuery, type AuditSummary } from '../../lib/api';
  import AuditSummaryView from '../../components/audit/AuditSummary.svelte';
  import { jobTitle } from '../../lib/actions';
  import { sayAsked, sayDetails, sayWay } from '../../lib/auditSay';
  import { awaitsChange, cursorsOf, filtersOf, fold, foldCount, retentionOf, linesOf, missingOf, noFilters, paramsOf, queryOf, SCAN_MISSING, splitTarget, stopOf, wayOf, type AuditFilters, type Context } from '../../lib/audit';
  import { clusters } from '../../lib/clusters.svelte';
  import { dateTime, num, shortTime } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { prefs } from '../../lib/prefs.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { eventLabel, eventText } from '../../lib/events';
  import { inline, refusalPhrase } from '../../lib/refusals';
  import { asksReaders, foldLines, isPending, retentionLine, rowsOfEntries, underGesture, type Row, type Words } from './rows';

  let {
    cluster,
    chosen,
    onpick,
    zoom,
    restoring = $bindable(null),
    planned,
  }: {
    /** The journal of one cluster: no column for it. */
    cluster?: string;
    /** The key of the line told on the right. */
    chosen?: string;
    onpick: (line: Row) => void;
    zoom?: { key: string; name: string };
    /** The entry whose positions are being restored: the panel is under the lines. */
    restoring?: AuditEntry | null;
    /** The entry whose restoration the assistant prepared: its preview opens at once. */
    planned?: number;
  } = $props();

  const prefix = $derived(cluster ? 'journal' : 'audit');

  const PAGE = 50;
  const platform = $derived(router.query.get('platform') || undefined);
  const mine = $derived(!platform && router.query.get('mine') === '1');
  const wanted = $derived(Number(router.query.get('entry')) || 0);
  const context = $derived<Context>({ platform, mine, entry: !!wanted, me: session.info?.user });
  const filters = $derived(filtersOf(router.query, cluster));
  // The hours usual to each account are judged from the start of the period: the server needs it.
  const query = (extra: AuditQuery = {}): AuditQuery => ({ ...queryOf(filters, Date.now(), context), habits: 1, tz: prefs.zone === 'utc' ? 0 : -new Date().getTimezoneOffset(), limit: PAGE, ...extra });
  const read = (q: AuditQuery, signal?: AbortSignal) => (mine ? platformApi.auditMine(q, signal) : platformApi.auditList(q, signal));

  const poll = new Poll();
  let items = $state.raw<AuditEntry[] | null>(null);
  let more = $state(false);
  let busy = $state(false);
  let olderFailure = $state('');
  let missing = $state(false);
  let reading = 0;
  const key = $derived(JSON.stringify([filters, platform, mine, wanted]));
  $effect(() => {
    void key;
    untrack(() =>
      poll.start(async (signal) => {
        const turn = ++reading;
        const r = await read(query(), signal);
        if (signal.aborted || turn !== reading) return;
        items = r;
        more = linesOf(r).length >= PAGE;
        olderFailure = '';
        if (wanted) await seek();
      }, false),
    );
    return () => poll.stop();
  });

  async function next(extra?: AuditQuery) {
    if (!items || busy) return;
    busy = true;
    olderFailure = '';
    const turn = reading;
    try {
      const r = await read(query({ ...cursorsOf(items), ...extra }));
      if (turn !== reading) return;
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

  // The entry of the address (?entry=): read on down the pages until it is there; gone when it is older than the pages left.
  async function seek() {
    missing = false;
    const found = () => (items ?? []).some((e) => e.id === wanted && !e.change_id);
    let pages = 0;
    for (let steps = 0; !found() && steps < 400; steps++) {
      const stopped = stopOf(items ?? []);
      const gestures = linesOf(items ?? []).filter((e) => !e.change_id);
      const oldest = gestures.at(-1)?.id ?? 0;
      if (stopped) {
        if (stopped.before > 0 && stopped.before <= wanted) break;
        await next({ before: stopped.before || undefined, cbefore: stopped.cbefore });
      } else if (more && (oldest === 0 || oldest > wanted) && pages++ < 40) await next();
      else break;
      if (olderFailure) break;
    }
    missing = !olderFailure && !found();
    const line = rows.find((r) => r.id === wanted);
    // Already chosen: picked once more, it would be taken for a second click.
    if (line && line.key !== chosen) onpick(line);
    await tick();
    document.querySelector(`[data-testid="${prefix}-entry"][data-id="${wanted}"]`)?.scrollIntoView({ block: 'center' });
  }

  const today = new Date().toDateString();
  const words = $derived<Words>({
    me: session.info?.user,
    t,
    tn,
    tk,
    when: (ms) => (new Date(ms).toDateString() === today ? shortTime(ms) : dateTime(ms)),
    cluster: (id) => clusters.byId(id)?.name ?? id,
    said: (action, details) => gestureWords(action, tk, details),
    detail: sayDetails,
    refusal: (code) => inline(refusalPhrase(code)),
    change: (e) => {
      const type = e.action.replace(/^change\./, '');
      const target = e.target ?? '';
      const details = (e.details ?? {}) as Record<string, unknown>;
      // A correlation with Koncierge or a proof by Kafka; else nobody can say who.
      const by = e.gesture || e.job ? 'byKoncierge' : details.by === 'kafka' ? 'byKafka' : type === 'replicas_changed' ? 'outside' : 'unknown';
      return { by: t(`audit.change.${by}`), what: [eventLabel(type), eventText({ id: 0, ts_lo: e.ts, ts_hi: e.ts, type, severity: 'info', subject: target.slice(target.indexOf('/') + 1), details })].filter(Boolean).join(' · ') };
    },
  });
  let unfolded = $state<Record<string, boolean>>({});
  const listed = $derived(rowsOfEntries(linesOf(items ?? []), (id) => !!clusters.byId(id), words, cluster));
  const rows = $derived.by(() => {
    const all = linesOf(items ?? []);
    const more = { changes: !!query().changes, explained: new Set(all.flatMap((e) => (e.change_id && e.gesture ? [e.gesture] : []))), awaits: awaitsChange, now: Date.now() };
    const series = fold(all).flatMap((r) => (r.series ? [r.series] : []));
    return foldLines(underGesture(listed), series, unfolded, (s) => {
      const first = s.changes[0];
      const count = foldCount(s, tn) + (s.replicas ? ` (${tn('unit.partitions', s.partitions)})` : '');
      const what = s.job ? `${t('journal.job', { id: s.job })} : ${jobTitle(first.job_kind ?? '', first.job_target ?? '', { away: first.job_away })}, ${t('audit.fold.by', { who: first.job_actor ?? '' })}` : t('audit.fold.outside');
      return `${what} · ${count}`;
    }).map((r) => (!r.fold && isPending(r.entry, more) ? { ...r, pending: true } : r));
  });

  // Read beside the lines, which never wait for it: how long the journal is kept, and who read the one object asked.
  let summary = $state.raw<AuditSummary | null>(null);
  let summaryFailed = $state(false);
  $effect(() => {
    void key;
    summary = null;
    summaryFailed = false;
    if (wanted) return;
    const stop = new AbortController();
    untrack(() => void platformApi.auditSummary(query(), mine).then((r) => !stop.signal.aborted && (summary = r), () => !stop.signal.aborted && (summaryFailed = true)));
    return () => stop.abort();
  });
  const nameOf = (id: string) => clusters.byId(id)?.name ?? id;
  const readers = $derived(asksReaders(filters, mine || !!platform));
  const retention = $derived(summary ? retentionLine(retentionOf(summary), { t, date: (ms) => dateTime(ms), cluster: nameOf }) : t('audit.retention'));
  const stop = $derived(stopOf(items ?? []));
  const gathered = $derived(listed.some((r) => r.times > 1));

  // A cluster that did not start, or whose history cannot be read, has no change seen: said, the gestures being up to date.
  const concerned = (id: string) => !platform && !mine && (!cluster || id === cluster) && (!filters.clusters.length || filters.clusters.includes(id));
  const unreachable = $derived(clusters.list.filter((c) => c.failed && concerned(c.id)));
  const unreadable = $derived(missingOf(items ?? []).filter((id) => !unreachable.some((c) => c.id === id)).map((id) => clusters.byId(id)?.name ?? id));

  // Nothing on the period: the last entry that these filters keep, to say how far one has to look.
  let last = $state.raw<AuditEntry | null>(null);
  $effect(() => {
    const empty = items !== null && !rows.length && !stop && filters.period !== 'all' && !wanted;
    last = null;
    if (!empty) return;
    untrack(() => void read({ ...queryOf({ ...filters, period: 'all' }, Date.now(), context), limit: 1 }).then((r) => (last = linesOf(r)[0] ?? null), () => {}));
  });
  // Free dates count: without that, nothing would lift a past period that holds no line.
  const filtered = $derived(filters.period === 'other' || paramsOf({ ...filters, period: '24h', periodChosen: false }, cluster).size > 0);
  function apply(f: AuditFilters) {
    const p = paramsOf(f, cluster);
    if (platform) p.set('platform', platform);
    if (mine) p.set('mine', '1');
    p.set('as', 'table');
    // The window, the date and the axis of the drawing are kept for the way back.
    for (const k of ['win', 'at', 'by']) if (router.query.has(k)) p.set(k, router.query.get(k)!);
    router.go(`${router.path}?${p}`, true);
  }

  const clusterOf = (e: AuditEntry) => cluster ?? splitTarget(e.target, (id) => !!clusters.byId(id)).cluster;
  const restorable = (e: AuditEntry) => !e.change_id && journalLine(clusterOf(e), e).restorable && closed(clusterOf(e), undefined) === null;
  // An entry begun and never completed is restored only once the person has read that nobody knows whether it happened.
  let understood = $state(false);
  const restored = $derived(restoring ? journalLine(clusterOf(restoring), restoring) : undefined);
  $effect(() => {
    void restoring;
    understood = false;
  });

  const BAD = ['denied', 'failed'];
  const column = (id: string, label: string, text: (r: Row) => string | number, more: Partial<Column<Row>> = {}): Column<Row> => ({ id, label, text, hint: (r) => String(text(r)) || undefined, ...more });
  const dash = (v: string) => v || '–';
  const columns = $derived<Column<Row>[]>([
    column('when', t('aub.col.when'), (r) => r.when, { hint: (r) => dateTime(r.entry.ts, true) }),
    column('nature', t('aub.col.nature'), (r) => t(`aub.nature.${r.nature}`), { cell: natureCell, fold: true }),
    column('actor', t('aub.sheet.who'), (r) => r.actor, { fold: true }),
    column('what', t('aub.col.what'), (r) => r.what, { cell: whatCell }),
    column('times', t('aub.col.times'), (r) => num(r.times), { num: true, fold: 'panel' }),
    ...(cluster ? [] : [column('cluster', t('aub.sheet.cluster'), (r) => dash(r.cluster), { fold: 'panel' })]),
    column('object', t('aub.col.object'), (r) => dash(r.object), { cell: objectCell, fold: 'panel' }),
    column('before', t('aub.col.before'), (r) => dash(r.before), { cell: beforeCell, fold: 'wide' }),
    column('after', t('aub.col.after'), (r) => dash(r.after), { cell: afterCell, fold: 'wide' }),
    ...(rows.some((r) => restorable(r.entry)) ? [column('restore', t('journal.restore'), () => '', { cell: restoreCell, hint: undefined })] : []),
  ]);
</script>

{#snippet name(r: Row)}{r.when}{/snippet}
{#snippet natureCell(r: Row)}{#if r.unsure}<span class="nature unsure" data-testid="audit-unsure">{t('aub.unsure')}</span>{:else}<span class="nature {r.nature}">{t(`aub.nature.${r.nature}`)}</span>{/if}{/snippet}
{#snippet whatCell(r: Row)}
  {#if r.fold}
    <span class="series">
      <button type="button" class="fold" aria-expanded={r.fold.open} title={t('audit.fold.expand', { n: r.fold.n })} onclick={(ev) => { ev.stopPropagation(); unfolded[r.key] = !r.fold!.open; }} data-testid="audit-fold-toggle">{r.fold.open ? '▾' : '▸'}</button>
      {r.what}
      {#if r.fold.job}<a href={href(`/c/${enc(clusterOf(r.entry))}/moves`, { job: r.fold.job })} onclick={(ev) => ev.stopPropagation()} data-testid="audit-fold-link">{t('journal.job', { id: r.fold.job })} ↗</a>{/if}
    </span>
  {:else}
    <span class="cut what" class:child={r.child} class:bad={BAD.includes(r.nature) && !r.unsure} class:unsure={r.unsure}>{r.what}</span>
    <!-- What it did is not known: the line never reads as a gesture that succeeded. -->
    {#if r.entry.action.startsWith('action.started.')}<span class="unsure" title={t('journal.started.say')} data-testid="journal-started">{t('journal.started')}</span>
    {:else if r.pending}<span class="muted" data-testid="audit-pending">{t('audit.change.notYet')}</span>{/if}
    <!-- An agent that acts for someone, an approval given by another: who did it is not only the name of the line. -->
    {#if wayOf(r.entry).via === 'platform'}<span class="way" data-testid="audit-delegation">{sayWay(r.entry)}</span>
    {:else if sayWay(r.entry)}<span class="way" data-testid="audit-way">{sayWay(r.entry)}</span>{/if}
    {#if sayAsked(r.entry)}<span class="way" data-testid="audit-asked">{sayAsked(r.entry)}</span>{/if}
  {/if}
{/snippet}
{#snippet objectCell(r: Row)}<span class="cut object">{dash(r.object)}</span>{/snippet}
{#snippet beforeCell(r: Row)}<span class="cut">{dash(r.before)}</span>{/snippet}
{#snippet afterCell(r: Row)}<span class="cut" class:bad={BAD.includes(r.nature) && !r.unsure} class:unsure={r.unsure}>{dash(r.after)}</span>{/snippet}

{#snippet restoreCell(r: Row)}{#if restorable(r.entry)}<button type="button" onclick={(ev) => { ev.stopPropagation(); restoring = r.entry; }} data-testid={`journal-restore-${r.entry.id}`}>{t('journal.restore')}</button>{/if}{/snippet}

<div class="audit-table">
  {#each unreachable as c (c.id)}
    <p class="banner warn" data-testid="audit-unreachable">{t('audit.unreachable', { name: c.name || c.id })}</p>
  {/each}
  {#each unreadable as n (n)}
    <p class="banner warn" data-testid="audit-history-unreadable">{t('audit.history.unreadable', { name: n })}</p>
  {/each}
  {#if poll.status === 'failed' && !items}
    <p class="banner warn" role="alert" data-testid="audit-failed">{t('audit.failed', { msg: poll.message })} <button type="button" onclick={() => poll.reload()} data-testid="audit-retry">{t('audit.retry')}</button></p>
  {:else if !items}
    <p class="muted">{t('common.loading')}</p>
  {:else}
    {#if missing}<p class="banner warn" data-testid="journal-entry-missing">{t('journal.entryNotFound', { id: wanted })}</p>{/if}
    {#if rows.length}
      <DataTable
        {columns}
        {rows}
        cle={(r) => r.key}
        {name}
        sort="when"
        down
        onsort={() => {}}
        testid="audit-table"
        choisi={chosen}
        {zoom}
        onchoisi={(k) => {
          const r = rows.find((x) => x.key === k);
          if (r) onpick(r);
        }}
        rowAttrs={(r) => ({ 'data-testid': r.fold ? 'audit-fold' : `${prefix}-entry`, ...(r.fold ? { 'data-count': String(r.fold.n) } : {}), 'data-id': String(r.entry.id), 'data-action': r.entry.action, 'data-target': cluster && r.entry.target?.startsWith(`${cluster}/`) ? r.entry.target.slice(cluster.length + 1) : (r.entry.target ?? ''), 'data-nature': r.entry.nature ?? '', ...(/^action\.(started|failed)\./.test(r.entry.action) ? { 'data-state': r.entry.action.split('.')[1] } : {}) })}
      />
    {:else}
      <p class="muted" data-testid={`${prefix}-${filtered ? 'none-shown' : 'empty'}`}>{t('audit.none')}</p>
      {#if last}<p class="muted" data-testid="audit-last">{t('audit.empty.last', { date: dateTime(last.ts, true), what: last.action.startsWith('change.') ? words.change(last).what : gestureWords(last.action, tk, last.details) })}</p>{/if}
      <p class="ways">
        {#if filters.period === '24h'}<button type="button" onclick={() => apply({ ...filters, period: '7d', periodChosen: true })} data-testid="audit-seven">{t('audit.empty.seven')}</button>{/if}
        {#if filtered}<button type="button" onclick={() => apply(noFilters)} data-testid="audit-lift-all">{t('audit.empty.lift')}</button>{/if}
      </p>
    {/if}
    <p class="muted kept" data-testid="audit-retention">{retention}</p>
    {#if summaryFailed}<p class="muted" data-testid="audit-summary-failed">{t('audit.sum.failed')}</p>{/if}
    {#if readers && summary}<AuditSummaryView part="time" {summary} {filters} onchange={apply} fixedCluster={!!cluster} me={session.info?.user ?? ''} {nameOf} readers />{/if}
    {#if stop}
      <p class="banner warn" data-testid="audit-stopped">{t('audit.stopped', { date: dateTime(stop.scannedTo, true) })}
        <button type="button" disabled={busy} onclick={() => next({ before: stop.before || undefined, cbefore: stop.cbefore })} data-testid="audit-continue">{t('audit.continue')}</button></p>
    {:else if more}
      <p class="older"><button type="button" disabled={busy} onclick={() => next()} data-testid={`${prefix}-more`}>{t('journal.more')}</button></p>
    {/if}
    {#if olderFailure}<p class="bad" role="alert" data-testid="audit-more-error">{t('common.error', { msg: olderFailure })}</p>{/if}
    {#if gathered}<p class="muted">{t('aub.gathered')}</p>{/if}
    {#if restoring && restored}
      {#key restoring.id}
        {#if restored.started && !understood}
          <div class="banner warn" data-testid="journal-started-confirm">
            <p>{t(restored.kind === 'group.delete' ? 'journal.started.ack.delete' : 'journal.started.ack.write')}</p>
            <button type="button" onclick={() => (understood = true)} data-testid="journal-started-ack">{t('journal.started.ack')}</button>
          </div>
        {:else}
          <ActionPanel
            cluster={clusterOf(restoring)}
            title={t('action.title.restore', { what: restored.what, when: dateTime(restoring.ts, true) })}
            request={{ kind: 'offsets.restore', audit_id: restoring.id }}
            label={t(restored.kind === 'group.delete' ? 'action.confirm.restore.group' : 'action.confirm.restore')}
            help={restored.kind === 'group.delete' ? t('action.restore.group.help') : undefined}
            previewFirst={planned === restoring.id}
            onclose={() => (restoring = null)}
          />
        {/if}
      {/key}
    {/if}
  {/if}
</div>

<style>
  /* The hour is not the name of a row: it takes its own width. */
  .audit-table :global(table.data td:first-child) {
    width: 0;
    min-width: 0;
    white-space: nowrap;
  }
  .cut {
    display: inline-block;
    max-width: 14rem;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: bottom;
  }
  /* What was done is the column that is read: wider than the others. */
  .unsure {
    color: var(--warn-ink);
  }
  /* A name breaks after a hyphen rather than being cut in the middle. */
  .cut.object {
    white-space: normal;
  }
  /* All of what was done: it takes the room left, and wraps where there is none. */
  .cut.what {
    max-width: none;
    white-space: normal;
  }
  .series {
    white-space: normal;
  }
  .way {
    display: block;
    color: var(--muted);
    font-size: var(--t1);
    white-space: normal;
  }
  .fold {
    padding: 0 var(--s1);
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .child {
    padding-left: var(--s3);
  }
  .kept {
    font-size: var(--t1);
  }
  /* Narrow: what was done wraps rather than being cut. */
  @media (max-width: 600px) {
    .cut,
    .cut.what {
      max-width: none;
      white-space: normal;
    }
  }
  .bad {
    color: var(--bad);
  }
  .nature::before {
    content: '';
    display: inline-block;
    width: 0.6em;
    height: 0.6em;
    margin-right: var(--s1);
    border-radius: 50%;
    border: 1px solid var(--accent);
  }
  .nature.gesture::before {
    background: var(--accent-soft);
  }
  .nature.off::before {
    border-color: var(--warn);
    background: var(--warn-soft);
  }
  .nature.unsure {
    color: var(--warn);
  }
  .nature.unsure::before {
    border-color: var(--warn);
  }
  .nature.denied,
  .nature.failed {
    color: var(--bad);
  }
  .nature.denied::before,
  .nature.failed::before {
    border-color: var(--bad);
  }
  .ways {
    display: flex;
    gap: var(--s2);
  }
  .older {
    text-align: center;
  }
</style>
