<script lang="ts">
  // The Kafka Streams applications of a cluster, deduced from its groups, the names of its
  // topics and the positions of its groups (nothing is read in the applications): one line each,
  // what goes wrong first (the state of the group, then the lag). A filter by confidence, in
  // blocks, and one by name or topic, both in the address. At a date, the same list is deduced
  // from what was stored.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { isRecovering, streamsFigures } from '../lib/streamsSummary';
  import type { Etat } from '../lib/frame.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { api, type StreamItem, type StreamList } from '../lib/api';
  import { snapshotJob, type Format } from '../lib/export';
  import { duration, num, shortTime } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { instanceCount, lagTone, lagTrend, membersKnown, passOldSince, recoveryShare, sortApps, staleSinceOf } from '../lib/streams';
  import { backRange } from '../lib/streamsBack';
  import { bytes } from '../lib/format';
  import StreamCard from '../components/StreamCard.svelte';
  import StreamOrphans from '../components/StreamOrphans.svelte';
  import { tip } from '../lib/tip';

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

  const poll = new Poll();
  let list = $state.raw<StreamList | null>(null);

  // Another cluster: the applications of the last one go.
  $effect(() => {
    void cluster;
    untrack(() => (list = null));
  });
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const l = await api.streams(c, d, signal);
        if (!signal.aborted) list = l;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // A reading older than this is said so: the cards are those of the last reading, never extrapolated (the age is the list's own date against
  // the clock of the screen; nothing is read in the cluster for it).
  const staleSince = $derived(at === undefined ? staleSinceOf(list) : undefined);

  const passOld = $derived(at === undefined ? passOldSince(list) : undefined);

  // --- the address -------------------------------------------------------------------------
  const q = $derived(router.query.get('q') ?? '');
  const conf = $derived(router.query.get('conf') === 'certain' || router.query.get('conf') === 'probable' ? router.query.get('conf')! : '');

  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(raw: string) {
    const v = raw.trim();
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  const all = $derived(list?.items ?? []);
  // The confidence is a filter of the line « Filtrer »: one value at most, no value for all. The identifiers of the v33 are written here for the guard:
  // streams-conf-certain, streams-conf-probable.
  const filterGroups = $derived([
    {
      id: 'conf',
      titre: t('streams.conf.label'),
      options: [
        { id: 'certain', titre: `${t('streams.conf.certain')}${list ? ` · ${num(all.filter((a) => a.confidence === 'certain').length)}` : ''}` },
        { id: 'probable', titre: `${t('streams.conf.probable')}${list ? ` · ${num(all.filter((a) => a.confidence === 'probable').length)}` : ''}` },
      ],
    },
  ]);
  const filterTestids: Record<string, string> = { 'conf:certain': 'streams-conf-certain', 'conf:probable': 'streams-conf-probable' };
  const activeFilters = $derived(conf ? [`conf:${conf}`] : []);
  function filterChange(next: string[]) {
    const picked = next.filter((a) => a !== `conf:${conf}`).pop() ?? next[0];
    router.set({ conf: picked ? picked.slice('conf:'.length) : null });
  }
  // The text is the one typed (the address follows after a moment): the field is not rewritten under the hand.
  let text = $state('');
  $effect(() => {
    const v = q;
    untrack(() => {
      if (v !== text.trim()) text = v;
    });
  });
  function typed(v: string) {
    text = v;
    search(v);
  }
  const needle = $derived(q.toLowerCase());
  const shown = $derived(
    sortApps(all.filter((a) => (!conf || a.confidence === conf) && (!needle || a.name.toLowerCase().includes(needle) || a.sources.some((s) => s.toLowerCase().includes(needle)) || a.written.some((s) => s.toLowerCase().includes(needle))))),
  );

  // The applications shown, as the API serves them (the topics in one cell, the anomalies as the JSON the file writes for an object); at a date, dated at it.
  const exportRows = () => shown.map((a) => ({ ...a, sources: a.sources.join(' '), written: a.written.join(' ') }));
  const exportStreams = (format: Format, when: number) => snapshotJob({ cluster, view: 'streams', at: at ?? when, filters: { q: q || undefined, conf: conf || undefined }, format: format === 'json' ? 'json' : 'csv', items: exportRows });

  const open = (a: StreamItem) => keep(`${base}/streams/${enc(a.name)}`);
  // The drawing by default; the table (five columns) is one click away, for exact values side by side.
  const as = $derived(router.query.get('as') === 'table' ? 'table' : 'draw');
  // The testids of the two views are written here for the guard of the identifiers: streams-view-draw, streams-view-table.
  const viewItems = $derived([
    { id: 'draw', titre: t('streams.view.draw'), picto: 'overview' as const, testid: 'streams-view-draw' },
    { id: 'table', titre: t('streams.view.table'), picto: 'configuration' as const, testid: 'streams-view-table' },
  ]);
  const ARROW = { up: '↑', down: '↓', flat: '→' };
  const most = $derived(Math.max(0, ...all.map((a) => a.kept_total ?? 0)));
  /** The return of an instance: a duration or a range; « — » for a stopped application, « inconnu » when no estimate is known. */
  const back = (a: StreamItem) => (a.state === 'Empty' || a.state === 'Dead' ? '—' : a.back ? backRange(a.back, t('streams.back.to')) : t('streams.back.unknown'));
  const count = (a: StreamItem) => {
    const n = instanceCount(a);
    return !a.instances ? '—' : n === null ? '?' : a.instances.before.state === 'dropped' || (a.instances.before.state === 'absent' && a.instances.before.count > 0) ? `${num(n)} / ${num(a.instances.before.count)}` : num(n);
  };

  // The state of the screen: the anomalies (a second group reads a repartition topic), then the applications that lost instances.
  const anomalous = $derived(all.filter((a) => a.anomalies.length > 0));
  const recovering = $derived(all.filter(isRecovering));
  const names = (l: StreamItem[]) => l.slice(0, 3).map((a) => a.name).join(', ') + (l.length > 3 ? ` +${l.length - 3}` : '');
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list || all.length === 0) return undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (anomalous.length) conseils.push({ texte: tn('streams.advice.anomaly', anomalous.length, { names: names(anomalous) }), texteTestid: 'streams-advice-anomaly', ...(q === anomalous[0].name ? {} : { action: { texte: t('streams.advice.anomalyAction'), run: () => router.set({ q: anomalous[0].name }) } }) });
    if (recovering.length) conseils.push({ texte: tn('streams.advice.recovering', recovering.length, { names: names(recovering) }), texteTestid: 'streams-advice-recovering' });
    if (!conseils.length) conseils.push({ texte: t('streams.advice.none'), texteTestid: 'streams-advice-none' });
    const n = anomalous.length + recovering.length;
    return { niveau: anomalous.length ? 'bad' : recovering.length ? 'warn' : 'ok', texte: n ? tn('streams.state.bad', n) : t('streams.state.ok'), conseils };
  });

  // The band: the figures of the list already read, each a link to what explains it; a figure not known is « — » and its reason is in the bubble.
  const band = $derived.by<Indicateur[] | undefined>(() => {
    if (!list || all.length === 0) return undefined;
    const f = streamsFigures(list);
    const self = keep(`${base}/streams`);
    const gap = (why: string) => ({ valeur: '—', bulle: why });
    const o = f.orphans;
    return [
      { id: 'apps', valeur: num(f.apps), libelle: t('streams.ind.apps'), href: self, testid: 'streams-band-apps' },
      { id: 'instances', libelle: t('streams.ind.instances'), href: self, testid: 'streams-band-instances', ...(f.instances ? { valeur: `${f.instances.approx ? '≥ ' : ''}${num(f.instances.n)}`, bulle: f.instances.approx ? t('streams.ind.instances.approx') : undefined } : gap(t('streams.ind.instances.none'))) },
      { id: 'lag', libelle: t('streams.ind.lag'), href: keep(`${base}/streams`, { as: 'table' }), testid: 'streams-band-lag', ...(f.lag ? { valeur: `${f.lag.approx ? '≥ ' : ''}${num(f.lag.n)}`, bulle: f.lag.approx ? t('streams.ind.lag.approx') : undefined } : gap(t('streams.ind.lag.none'))) },
      { id: 'recovering', valeur: num(f.recovering), libelle: t('streams.ind.recovering'), niveau: f.recovering ? 'warn' : undefined, href: f.recovering ? keep(`${base}/streams`, { q: recovering[0].name }) : self, testid: 'streams-band-recovering' },
      { id: 'anomalies', valeur: num(f.anomalies), libelle: t('streams.ind.anomalies'), niveau: f.anomalies ? 'bad' : undefined, href: f.anomalies ? keep(`${base}/streams`, { q: anomalous[0].name }) : self, testid: 'streams-band-anomalies' },
      { id: 'orphans', libelle: t('streams.ind.orphans'), href: `${self}#streams-orphans-zone`, testid: 'streams-band-orphans', ...('n' in o ? { valeur: num(o.n) } : gap(t(`streams.ind.orphans.${o.why}` as never))) },
    ];
  });
</script>

{#snippet acts()}
  <ActionBar items={[]}>
    <ExportButton {cluster} view="streams" title={t('export.title.list')} {at} filters={{ q: q || undefined, conf: conf || undefined }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportStreams} what={t('export.what.streams')} />
  </ActionBar>
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('streams.help')} actions={list && all.length > 0 && poll.status !== 'notfound' && poll.status !== 'nodata' ? acts : undefined}>
{@render banners?.()}
{#if poll.status === 'notfound' || poll.status === 'nodata'}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if poll.status === 'failed' && !list}
  <div class="state panel" data-testid="streams-error"><strong>{t('common.error', { msg: poll.message })}</strong></div>
{:else if !list}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else if all.length === 0}
  <div class="panel empty" data-testid="streams-empty">
    <p><b>{t('streams.empty')}</b></p>
    <p class="muted small">{t('streams.empty.rule')}</p>
  </div>
  <StreamOrphans orphans={list.orphans} {base} {keep} />
{:else}
  {#if poll.status === 'failed'}<div class="banner warn" data-testid="streams-stale">{t('common.error', { msg: poll.message })}</div>{/if}
  {#if staleSince !== undefined}<p class="banner warn" data-testid="streams-state-stale">{t('streams.state.stale', { at: shortTime(staleSince), d: duration((list?.now_ms ?? staleSince) - staleSince) })}</p>{/if}
  {#if passOld !== undefined}<p class="banner warn" data-testid="streams-pass-old">{t('streams.pass.old', { at: shortTime(passOld) })}</p>{/if}
  {#if band}<Indicators items={band} testid="streams-band" />{/if}
  <div class="tools">
    <ViewSwitch items={viewItems} valeur={as} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} />
    {#if list.computing}<span class="badge" data-testid="streams-computing">{t('streams.computing')}</span>{/if}
    <span class="muted range" data-testid="streams-count">{tn('streams.count', shown.length)}</span>
  </div>
  <div class="show">
    <FilterLine groupes={filterGroups} actifs={activeFilters} onchange={filterChange} testids={filterTestids} libre={{ titre: t('streams.search'), valeur: text, onchange: typed, testid: 'streams-filter' }} />
  </div>
  {#if as === 'draw'}
    <div class="cards" class:stale={staleSince !== undefined} data-testid="streams-cards">
      {#each shown as a (a.name)}<StreamCard {a} href={open(a)} {most} old={passOld !== undefined} />{:else}<p class="muted none" data-testid="streams-nomatch">{t('streams.nomatch')}</p>{/each}
    </div>
  {:else}
  <div class="panel scroll" class:stale={staleSince !== undefined}>
    <table class="data dense" data-testid="streams-table">
      <thead>
        <tr>
          <th>{t('streams.col.app')}</th>
          <th class="num">{t('streams.card.inst')}</th>
          <th class="num">{t('streams.card.kept')}</th>
          <th class="num">{t('streams.col.back')}</th>
          <th class="num">{t('streams.col.lag')}</th>
        </tr>
      </thead>
      <tbody>
        {#each shown as a (a.name)}
          <tr data-testid="stream-table-row" data-app={a.name} data-confidence={a.confidence} data-state={a.state}>
            <td>
              <a class="mono name" href={open(a)} title={a.name} data-testid="stream-table-open">{a.name}</a>
              <span class="badge" class:ok={a.confidence === 'certain'}>{t(`streams.conf.${a.confidence}`).toLowerCase()}</span>
              {#if a.anomalies.length}<span class="badge bad">{t('streams.anomaly')}</span>{/if}
            </td>
            <td class="num" data-testid="stream-table-inst">{count(a)}</td>
            <td class="num">{#if a.kept_total != null}{bytes(a.kept_total)}{:else}<span class="muted">—</span>{/if}</td>
            <td class="num" data-testid="stream-table-back" use:tip={a.state === 'Empty' || a.state === 'Dead' ? t('streams.back.stopped') : undefined}>{back(a)}{#if a.state !== 'Empty' && a.state !== 'Dead'}{@const share = recoveryShare(a)}{#if share !== undefined}<span class="progress" role="img" aria-label={t('streams.recovery.share', { p: Math.round(share * 100) })} use:tip={t('streams.recovery.share', { p: Math.round(share * 100) })} data-testid="stream-table-recovery" data-share={share.toFixed(2)}><i style="width:{Math.round(share * 100)}%"></i></span>{/if}{/if}</td>
            <td class="num lag {lagTone(a.lag, membersKnown(a), a.lag_known)}">{#if a.lag_known}{@const trend = lagTrend(a.lag_hour)}{#if trend}<span class="trend" role="img" aria-label={t(`frame.trend.${trend}`)} data-testid="stream-table-lag-trend" data-trend={trend}>{ARROW[trend]}</span> {/if}{num(a.lag)}{:else}<span class="muted" use:tip={t('streams.lag.unknown.help')}>—</span>{/if}</td>
          </tr>
        {:else}
          <tr><td colspan="5" class="muted none" data-testid="streams-nomatch">{t('streams.nomatch')}</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
  {/if}
  <div id="streams-orphans-zone"><StreamOrphans orphans={list.orphans} {base} {keep} /></div>
{/if}
</Screen>

<style>
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .empty {
    text-align: center;
    padding: var(--s5) var(--s3);
  }
  .empty p {
    max-width: 38rem;
    margin: var(--s1) auto;
  }
  .small {
    font-size: var(--t1);
  }
  .tools {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: var(--s2) var(--s4);
    margin-bottom: var(--s2);
  }
  .show {
    margin-bottom: var(--s2);
  }
  .range {
    font-size: var(--t1);
    margin-left: auto;
    font-variant-numeric: tabular-nums;
  }
  .scroll {
    overflow-x: auto;
    padding: var(--s1) var(--s2);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  /* A name of a hundred characters keeps its line: cut, the whole of it in the tooltip. */
  .name {
    display: inline-block;
    max-width: 26rem;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: bottom;
  }
  .topics {
    display: inline-block;
    max-width: 16rem;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: bottom;
  }
  .unseen {
    font-style: italic;
  }
  .lag.warn {
    color: var(--warn-ink);
  }
  .lag.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .badge.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .badge.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
    margin-left: var(--s1);
  }
  .trend {
    color: var(--muted);
  }
  .progress {
    display: inline-block;
    width: 3rem;
    height: 0.45rem;
    margin-left: var(--s1);
    vertical-align: middle;
    border: 1px solid var(--border-strong);
    border-radius: 0;
    overflow: hidden;
  }
  .progress i {
    display: block;
    height: 100%;
    background: var(--warn);
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(21rem, 1fr));
    gap: var(--s4);
  }
  /* The last reading, no more: greyed, still readable and still open. */
  .stale {
    opacity: 0.6;
    filter: grayscale(0.85);
  }
  .none {
    text-align: center;
    padding: var(--s3);
  }
</style>
