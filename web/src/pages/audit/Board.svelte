<script lang="ts">
  // The Audit of every cluster, drawn: who did what, and is it usual. The frieze of lanes, its gestures open; the period is chosen on
  // the drawing, this page having no band of time at its foot. The lines are read in the table.
  import { untrack } from 'svelte';
  import ActionBar from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import NatureDot from '../../components/audit/NatureDot.svelte';
  import GesturesTall from '../../components/lanes/GesturesTall.svelte';
  import Lanes from '../../components/lanes/Lanes.svelte';
  import { needed } from '../../components/lanes/gestures';
  import { platformApi, type AuditAround, type AuditGestureDetail, type AuditGestures, type AuditSummary } from '../../lib/api/platform';
  import { auditPages, retentionOf } from '../../lib/audit';
  import { EXPORT_PAGE, listJob, type Format } from '../../lib/export';
  import { clusters } from '../../lib/clusters.svelte';
  import { session } from '../../lib/session.svelte';
  import { sessionApi } from '../../lib/api';
  import AuditFiltersBar from '../../components/audit/AuditFilters.svelte';
  import { chosen, filtersOf, noFilters, paramsOf, queryOf, type AuditFilters } from '../../lib/audit';
  import Table from './Table.svelte';
  import Side from './Side.svelte';
  import Narrowed from '../../components/audit/Narrowed.svelte';
  import { again } from '../../lib/again.svelte';
  import { splitTarget } from '../../lib/audit';
  import { journalUndo, journalZoom } from '../../lib/zoomOn';
  import type { Row } from './rows';
  import type { AuditEntry } from '../../lib/api';
  import { stackOf, stackWords, summaryQueryOf } from '../../lib/auditStack';
  import { dateTime, num, shortDate, shortTime } from '../../lib/format';
  import { about, count, hour, when } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { prefs } from '../../lib/prefs.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { readAddress, SPANS, type By, type Span } from './address';
  import { readBoard } from './read';
  import { focusOf, lanesData, openedGesture, openedOf, rowsOf } from './data';
  import { topline } from './top';
  import { aroundLanes } from './around';

  let { screenId }: { screenId: string } = $props();

  const address = $derived(readAddress(router.query, Date.now()));
  // One access (?platform=) and "Mes actions" (?mine=1) are the same screen on fewer lines.
  const platform = $derived(router.query.get('platform') || undefined);
  const mine = $derived(!platform && router.query.get('mine') === '1');
  const table = $derived(address.view === 'table');
  const operated = $derived(clusters.list.filter((c) => clusters.operates(c.id)).map((c) => ({ id: c.id })));
  const filters = $derived(
    JSON.stringify({
      cluster: router.query.getAll('cluster'),
      kind: router.query.getAll('kind'),
      show: router.query.get('show') ?? undefined,
      actor: router.query.get('actor') ?? undefined,
      object: router.query.get('object') ?? undefined,
      q: router.query.get('q') ?? undefined,
      platform: router.query.get('platform') ?? undefined,
    }),
  );

  const poll = new Poll();
  let read = $state.raw<{ answer: AuditGestures; all: AuditGestures; lines: AuditGestures; by: By; at: number } | null>(null);
  let failure = $state('');
  let retry = $state(0);
  // What was read for another period or other filters is not told of this one.
  let scope = '';

  $effect(() => {
    const [asked, period, dates, q, own, long] = [address.by, address.period, address.dates, filters, mine, address.long];
    void retry;
    untrack(() => {
      const next = JSON.stringify([period, dates, { ...JSON.parse(q), show: undefined }, own]);
      if (next !== scope) {
        // The filter that a second click has just set on the choice leaves it on the right.
        if (!zoomed || router.query.get(zoomed.by) !== zoomed.name) ((picked = undefined), (line = undefined));
        ((scope = next), (read = null), (detail = null), (around = null), (summary = null), (failure = ''));
      }
      // Over 30 days the figures are not read: the table alone holds them.
      if (long) return void (poll.stop(), (read = null));
      poll.start(async (signal) => {
        const now = Date.now();
        // Live, to the minute and with no end.
        const bounds = dates ?? { from: Math.ceil(now / 60_000) * 60_000 - SPANS[period] };
        const query = { ...JSON.parse(q), ...bounds, tz: prefs.zone === 'utc' ? 0 : -new Date().getTimezoneOffset() };
        try {
          const got = await readBoard((x) => platformApi.auditGestures(x, own, signal), query, asked);
          if (signal.aborted) return;
          read = { ...got, at: now };
          failure = '';
        } catch (e) {
          if (!signal.aborted) failure = (e as Error).message;
          throw e;
        }
        // A past period is read again only while its usual hours are being worked out.
      }, () => !dates?.to || read?.answer.habits === 'computing');
    });
    return () => poll.stop();
  });

  // The gesture the moment turns on, read once for itself: what the frame shows beside it.
  const turning = $derived(read ? openedOf(read.answer) : undefined);
  let detail = $state.raw<AuditGestureDetail | null>(null);
  $effect(() => {
    const entry = turning;
    if (entry === undefined) return;
    const stop = new AbortController();
    // Not read: the drawing stands without its frame.
    platformApi.auditGesture(entry, stop.signal, mine).then((d) => (detail = d), () => {});
    return () => stop.abort();
  });

  // The thin lanes, what is kept and who is away: read beside the gestures, which never wait for them.
  let around = $state.raw<{ lanes: AuditAround; entry?: number } | null>(null);
  let summary = $state.raw<AuditSummary | null>(null);
  $effect(() => {
    const a = read?.answer;
    if (!a) return;
    const stop = new AbortController();
    const entry = picked ?? a.moment?.then?.entry ?? turning;
    const bounds = { from: a.from, to: a.to };
    // The links are those of the gesture asked for: kept with the answer.
    if (!platform) platformApi.auditAround({ ...bounds, entry }, stop.signal).then((r) => (around = { lanes: r, entry }), () => (around = null));
    return () => stop.abort();
  });
  $effect(() => {
    const [a, q] = [read?.answer, filters];
    if (!a) return;
    platformApi.auditSummary(summaryQueryOf(q, { from: a.from, to: a.to }), mine).then((r) => (summary = r), () => (summary = null));
  });
  let tokens = $state.raw<{ name: string; last_used_ms: number }[]>([]);
  $effect(() => {
    if (mine && session.info?.assistant?.mcp) untrack(() => void sessionApi.tokens().then((r) => (tokens = r)).catch(() => (tokens = [])));
  });
  const clusterName = (id: string) => clusters.byId(id)?.name ?? id;
  const help = $derived.by(() => {
    const kept = summary && retentionOf({ ...summary, retention: { ...summary.retention, changes: [] } }); // the bubble tells the journal, not the changes asked for the drawing
    const oldest = kept?.oldest ? t('audit.sum.oldest', { date: dateTime(kept.oldest) }) : '';
    const away = [...new Set([...(summary?.missing ?? []), ...(around?.lanes.away ?? []), ...(kept?.down.map((d) => d.cluster) ?? [])])];
    const partial = !!platform && !!session.info?.super && (session.info.role !== 'operator' || clusters.list.some((c) => c.role !== 'operator'));
    const used = mine ? tokens.map((k) => (k.last_used_ms ? t('audit.token.used', { name: k.name, when: dateTime(k.last_used_ms) }) : t('audit.token.unused', { name: k.name }))).join(' · ') : '';
    return [t('aub.read'), mine ? t('audit.mine.intro') : '', partial ? t('settings.platform.audit.scope') : '', used, kept ? `${t('audit.sum.retention')} : ${t('audit.sum.keep', { days: kept.days })}${oldest}.` : '', away.length ? t('aub.away', { names: away.map(clusterName).join(', ') }) : ''].filter(Boolean).join(' ');
  });

  // The gesture that was clicked, told on the right.
  let picked = $state<number | undefined>();
  // The line chosen in the table: a change that nobody made here has no entry to read, the line says it.
  let line = $state.raw<Row | undefined>();
  let restoring = $state.raw<AuditEntry | null>(null);
  $effect(() => {
    if (!table) line = undefined;
  });
  // Refusals, gestures or readings only: what was chosen among the others is not told beside them.
  let shown = '';
  $effect(() => {
    const next = show;
    untrack(() => {
      if (next !== shown) ((shown = next), (line = undefined), (picked = undefined), (account = undefined));
    });
  });
  // The export takes the whole journal of the period and of the filters, not the marks of the drawing.
  // The table exports what it lists (the whole journal unless a period was chosen); the drawing, the period it shows.
  const exported = $derived.by(() => {
    if (!table) return read ? { ...JSON.parse(filters), from: read.answer.from, to: read.answer.to } : {};
    const f = filtersOf(router.query);
    return queryOf(f.periodChosen ? f : { ...f, period: 'all' }, Date.now(), { platform, mine, me: session.info?.user });
  });
  const exportJob = (format: Format, when: number) => {
    const query = exported;
    return listJob<{ before?: number; cbefore?: string }>({
      cluster: 'audit',
      view: 'journal',
      at: when,
      filters: query,
      format: format === 'json' ? 'json' : 'csv',
      first: {},
      read: auditPages(mine ? platformApi.auditMine : platformApi.auditList, () => query, EXPORT_PAGE, () => t('audit.export.stuck')),
    });
  };

  const words = $derived({ t, tn, tk, me: session.info?.user, hour: (ms: number) => shortTime(ms), at: (ms: number) => when(ms / 1000, Date.now() / 1000), cluster: (id: string) => clusters.byId(id)?.name ?? id });
  const top = $derived(read && topline(read.all, { t, tn, about, count, hour }));
  // Every cluster away: the three lanes were not read at all.
  const unread = $derived(!!around?.lanes.away.length && clusters.list.every((c) => around!.lanes.away.includes(c.id)));
  const opened = $derived(read && detail && detail.entry.id === turning ? openedGesture(read.answer, detail, words) : undefined);
  const past = $derived(!!address.dates?.to);
  const data = $derived(read && lanesData(read.answer, past, words, focusOf(read.answer, opened), around ? aroundLanes(around.lanes, past, words, around.entry, unread) : undefined, unread ? [] : around?.lanes.gaps));
  // Nothing but the connections of who reads, under the filters and what is shown.
  const nothing = $derived(!!read && read.answer.total <= read.answer.own_logins);
  const filtered = $derived(Object.entries(JSON.parse(filters)).some(([k, v]) => k !== 'platform' && (Array.isArray(v) ? v.length : v)));
  const gestures = $derived(read && rowsOf(read.answer, read.by, words));
  // The figures lead to the lines they count.
  const SHOW: Record<string, string | undefined> = { denied: 'denied', gestures: 'actions' };
  const toTable = (show?: string) => {
    // The figures count the whole period: they lead to lines that nothing narrows.
    const { actor: _a, object: _o, q: _q, kind: _k, ...kept } = Object.fromEntries(router.query);
    return href('/audit', { ...kept, as: 'table', show, period: address.period });
  };
  const figures = $derived((top?.items ?? []).map((i) => ({ ...i, href: toTable(SHOW[i.id]) })));

  const axes = (['actor', 'object', 'cluster'] as By[]).map((value) => ({ value, text: t(`aub.by.${value}`), testid: `audit-by-${value}` }));
  const views = [
    { forme: 'drawing' as const, id: 'drawing', testid: 'audit-view-frieze' },
    { forme: 'table' as const, id: 'table', testid: 'audit-view-table' },
  ];
  const show = $derived(router.query.get('show') ?? '');
  // The columns of the line "Gestes", by nature; where the drawing is narrowed to one nature, the columns are not.
  const stack = $derived(summary && !show ? stackOf(summary, stackWords({ t, tn, time: shortTime, date: shortDate })) : null);
  const dots = { denied: dotDenied, actions: dotActions, reads: dotReads };
  const pills = $derived.by(() => {
    const n = read?.lines.natures ?? {};
    return ([['denied', n.denied ?? 0], ['actions', n.gesture ?? 0], ['reads', n.read ?? 0]] as const)
      .filter(([id, c]) => c || show === id)
      .map(([id, c]) => ({ id, signe: dots[id], texte: t(`aub.pill.${id}`), compte: num(c), on: show === id, testid: `audit-show-${id}` }));
  });
  // A reading that failed since gives no verdict of now; a past date gives no advice.
  const stale = $derived(failure && read ? t('aub.stale', { time: shortTime(read.at) }) : '');
  const verdict = $derived(stale ? { niveau: 'mute' as const, nom: stale, texte: '' } : top?.verdict);
  const etat = $derived(top && verdict ? { niveau: verdict.niveau === 'note' ? ('mute' as const) : verdict.niveau, texte: stale || top.pill, conseils: past || stale ? [] : [{ texte: top.advice, gras: top.names, texteTestid: 'audit-advice' }] } : read && nothing ? { niveau: 'mute' as const, texte: '', rien: t('frame.todo.none') } : undefined);
  // A second click on the gesture, the line or the account chosen: what concerns its object, or it, alone.
  let account = $state<string>();
  let row: Row | undefined;
  const chosenId = () => (line ? `row:${line.key}` : picked !== undefined ? `gesture:${picked}` : account);
  const zoomed = $derived.by((): { by: 'object' | 'actor'; name: string } | undefined => {
    if (account) return { by: 'actor', name: account.slice('actor:'.length) };
    const target = line ? line.entry.target : read?.answer.rows.flatMap((r) => r.items).find((x) => x.id === picked)?.target;
    const name = splitTarget(target, (id) => !!clusters.byId(id)).object;
    return name ? { by: 'object', name } : undefined;
  });
  const press = again({
    narrow: (q) => (zoomed ? journalZoom(q, zoomed.by, zoomed.name) : null),
    widen: journalUndo,
    chosen: chosenId,
    choose: (id) => {
      account = id.startsWith('actor:') ? id : undefined;
      line = id.startsWith('row:') ? row : undefined;
      picked = line ? line.id || undefined : id.startsWith('gesture:') ? Number(id.slice('gesture:'.length)) || undefined : undefined;
    },
    close: () => ((account = undefined), (line = undefined), (picked = undefined)),
  });
  const pick = (id: string | null) => (id === null ? press.close() : press.pick(id));
  const pickLine = (r: Row) => ((row = r), press.pick(`row:${r.key}`));
  const opens = $derived(!!zoomed && !!chosenId() && press.opens(chosenId()!));
  const rowPick = (r: { key: string }) => {
    const found = read?.by === 'actor' ? read.answer.rows.find((x) => `${x.kind ?? ''}:${x.key}` === r.key && x.kind !== 'nobody' && x.kind !== 'outside') : undefined;
    if (!found) return undefined;
    const id = `actor:${found.key}`;
    return { pressed: account === id, onpick: () => press.pick(id), zoom: account === id && opens ? found.key : undefined };
  };
  const spans = Object.keys(SPANS) as Span[];
  function apply(f: AuditFilters) {
    const p = paramsOf(f);
    if (platform) p.set('platform', platform);
    if (mine) p.set('mine', '1');
    p.set('as', 'table');
    router.go(`/audit?${p}`, true);
  }
  const allHref = $derived.by(() => {
    const p = new URLSearchParams(router.query);
    p.delete('mine');
    p.delete('platform');
    return `/audit${p.size ? `?${p}` : ''}`;
  });
  const barItems = $derived([
    ...(platform ? [{ id: 'back', libelle: t('settings.platform.audit.back'), href: '/settings?section=platform', testid: 'audit-back' }] : []),
    ...(session.info?.mode !== 'none' && !platform && !mine ? [{ id: 'mine', libelle: t('aub.mine'), href: '/audit?mine=1', testid: 'audit-to-mine', picto: { name: 'gesture' as const, testid: 'audit-to-mine-picto' } }] : []),
    ...((mine || platform) && operated.length ? [{ id: 'all', libelle: t('audit.all'), href: allHref, testid: 'audit-all-clusters' }] : []),
  ]);
</script>

{#snippet dotDenied()}<NatureDot nature="denied" />{/snippet}
{#snippet dotActions()}<NatureDot nature="gesture" />{/snippet}
{#snippet dotReads()}<NatureDot nature="read" />{/snippet}

{#snippet bar()}
  <ActionBar items={barItems} />
{/snippet}

{#snippet tools(search: boolean = false)}
  <div class="spans" role="group" aria-label={t('aub.period')}>
    {#each spans as s (s)}
      <button type="button" aria-pressed={!address.dates && address.period === s} onclick={() => router.set({ period: s === '24h' ? null : s, from: null, to: null })} data-testid="audit-period-{s}">{t(`aub.period.${s}`)}</button>
    {/each}
  </div>
  {#if search}<input type="search" class="search" placeholder={t('aub.search')} aria-label={t('aub.search')} value={router.query.get('q') ?? ''} onchange={(e) => router.set({ q: e.currentTarget.value || null })} data-testid="audit-search" />{/if}
{/snippet}

{#snippet listed()}
  {@render tools()}
  <AuditFiltersBar filters={{ ...noFilters, ...filtersOf(router.query) }} onchange={apply} prefix="audit" clusters={operated} {mine} platform={!!platform} bare />
{/snippet}

{#snippet drawn()}
  <Narrowed />
  {@render tools(true)}
{/snippet}

{#snippet title()}<h1><svg class="picto" width="20" height="20" aria-hidden="true"><DrawPicto name="gesture" x={0} y={0} size={20} /></svg> {t(mine ? 'aub.mine.title' : 'aub.title')}
  {#if mine}<span class="chip" data-testid="audit-mine-chip">{t('audit.mine.title')}</span>{/if}
  {#if platform}<span class="chip" data-testid="audit-filter-platform">{t('settings.platform.audit.of', { name: platform })}{#if operated.length}<button class="lift" aria-label={t('audit.chip.lift')} onclick={() => router.set({ platform: null })} data-testid="audit-filter-clear">✕</button>{/if}</span>{/if}
</h1>{/snippet}

{#snippet side()}
  <Side {line} {picked} {mine} period={address.period} onrestore={(e) => (restoring = e)} />
{/snippet}

{#snippet foot()}
  <ExportButton cluster="audit" view="journal" title={t('export.title.journal')} at={undefined} filters={table ? chosen(filtersOf(router.query)) : exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.journal')} />
{/snippet}

<svelte:window onkeydown={press.escape} />

<Screen id={screenId} {etat} actions={bar} titre={title} aide={help} droite={line || picked !== undefined ? side : undefined} droiteSansTitre conseilsEnTete pied={foot} tient>
  {#if top}<Indicators items={figures} verdict={['actor', 'object', 'q', 'kind'].some((k) => router.query.get(k)) ? { ...verdict!, texte: t('aub.whole'), bulle: verdict!.texte } : verdict!} testid="audit-indicators" />{/if}
  <ChoiceLine name="audit-view" question={t('aub.question')} {axes} axe={read?.by} onaxe={(by) => router.set({ by })} vues={views} vue={address.view} onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })} />
  {#if failure}<p class="muted" data-testid="audit-failed">{t('aub.failed', { error: failure })} <button type="button" onclick={() => retry++}>{t('aub.retry')}</button></p>{/if}
  {#if table}
    {#if address.long}<p class="muted" data-testid="audit-long">{t('aub.long')}</p>{/if}
    <Card testid="audit-card" outils={listed}>
      <Table chosen={line?.key} zoom={opens && line && zoomed ? { key: line.key, name: zoomed.name } : undefined} onpick={pickLine} bind:restoring />
    </Card>
  {:else if read && nothing && filtered}
    <Card testid="audit-card" filtres={pills} onfiltre={(id) => router.set({ show: show === id ? null : id })} outils={drawn}>
      <p data-testid="audit-empty">{t('aub.nomatch', { span: about((read.answer.to - read.answer.from) / 1000) })}</p>
    </Card>
  {:else if read && nothing}
    <Card testid="audit-card" outils={tools}>
      <p data-testid="audit-empty">
        {t(read.answer.own_logins ? 'aub.empty' : 'aub.empty.none', { span: about((read.answer.to - read.answer.from) / 1000) })}
        {#if address.period === '24h'}<button type="button" onclick={() => router.set({ period: '7d' })}>{t('aub.empty.more')}</button>{/if}
      </p>
    </Card>
  {:else if data && gestures}
    <div class="fitted">
    <Card testid="audit-card" plein filtres={pills} onfiltre={(id) => router.set({ show: show === id ? null : id })} outils={drawn}>
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div style="display: contents" onclick={press.outside}>
        <Lanes {data} open="gestures" need={needed({ rows: gestures.rows, rest: gestures.rest, opened })} chosen={picked === undefined ? undefined : `gesture:${picked}`} onpick={pick} zoom={opens && picked !== undefined && zoomed ? { id: `gesture:${picked}`, name: zoomed.name } : undefined}>
          {#snippet tall(ctx)}
            <GesturesTall {ctx} rows={gestures.rows} rest={gestures.rest} {opened} {rowPick} {stack} />
          {/snippet}
        </Lanes>
      </div>
      {#if read?.answer.partial || around?.lanes.partial}<p class="muted" data-testid="audit-partial">{t('aub.partial')}</p>{/if}
      {#if !unread && around?.lanes.away.length}<p class="muted" data-testid="audit-away">{t('aub.around.away', { names: around.lanes.away.map(clusterName).join(', ') })}</p>{/if}
    </Card>
    </div>
  {/if}
</Screen>

<style>
  /* The card is as high as the rows of its drawing, and never higher than what the screen leaves it. */
  .fitted {
    display: flex;
    flex-direction: column;
  }
  /* On a phone the filters of the list take their own line under the periods. */
  @media (max-width: 700px) {
    :global([data-testid='audit-card'] > .tete) {
      flex-wrap: wrap;
    }
    :global([data-testid='audit-card'] > .tete > .filters) {
      flex: 1 1 100%;
    }
  }
  .search {
    flex: 0 1 14rem;
    min-width: 0;
    margin-left: auto;
  }
  .spans {
    display: flex;
    flex: none;
    gap: var(--s1);
    white-space: nowrap;
  }
  .spans button[aria-pressed='true'] {
    background: var(--accent-soft);
    border-color: var(--accent);
  }
</style>
