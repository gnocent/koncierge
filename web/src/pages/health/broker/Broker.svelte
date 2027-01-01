<script lang="ts">
  import { room as measured } from '../../../lib/room';
  import type { Way } from '../../../lib/ways';
  // The health of a broker: whether it holds its load, and if not what gives way. `view=curves`: its curves; `view=repl`: its catch-up.
  import { untrack, type Snippet } from 'svelte';
  import BrokerReplication from '../../../components/BrokerReplication.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import Named from '../../../components/frame/Named.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import { LOAD_THRESHOLDS } from '../../../lib/brokerHealth.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { bytes, pct, timeOfDay } from '../../../lib/format';
  import { hour } from '../../../lib/groupSay';
  import { keep } from '../../../lib/links';
  import { topologyHref } from '../../../lib/topology';
  import Side from './Side.svelte';
  import type { BrokerReplicas } from '../../../lib/api/home';
  import { clusterMean, detailOf, loadHot, roomFor, todoOf } from './side';
  import { api, type BrokerDetail, type BrokerLot, type Issue } from '../../../lib/api';
  import { healthApi, type DiskItem } from '../../../lib/api/health';
  import { clusters } from '../../../lib/clusters.svelte';
  import { asCompare, compareShift, unavailable } from '../../../lib/curveCompare';
  import { curveFoot } from '../../../lib/curveFoot.svelte';
  import { readPeriod } from '../../../lib/groupRead';
  import { t, tn, tnk, type Key } from '../../../lib/i18n';
  import { issueTitle } from '../../../lib/issues';
  import type { Thresholds } from '../../../lib/limits';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import { luParam, readAddress, translate, type Lu } from '../address';
  import { blind, readingFailed } from '../served';
  import Bars from './Bars.svelte';
  import Curves from './Curves.svelte';
  import { lastRead, series, type Raw } from './lanes';
  import Lanes from './Lanes.svelte';
  import { readSeries } from './read';
  import Disks, { disksHeight } from './Disks.svelte';
  import WritePath from './WritePath.svelte';
  import WriteAdvice from './WriteAdvice.svelte';
  import WriteBands from './WriteBands.svelte';
  import WriteSide from './WriteSide.svelte';
  import { BAND_METRICS } from './writeBands';
  import { adviceOf, defaultPlace, type Place } from './writeSteps';
  import type { Grid } from '../../../lib/api/flow';
  import { facts as factsOf } from './facts';
  import { shelf } from './shelf';
  import { topline } from './top';
  import { writesApi, type WriteBroker, type Writes } from '../../../lib/api/writes';
  import { brokerWriteTop } from '../../../lib/writes/broker';
  import { duration } from '../../../lib/writes/said';

  let {
    broker,
    id,
    cluster,
    at,
    win,
    diskLimits,
    hrefOf,
    onside,
    onadvice,
    onfoot,
    outer,
    onblind,
    onways,
    onretry,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    win: string | null;
    diskLimits: Thresholds;
    hrefOf: (pane: string) => string;
    /** The column on the right: the detail, « Que faire ? » and what stands at its foot. */
    onside: (s: Snippet | undefined) => void;
    onadvice: (s: Snippet | undefined) => void;
    onfoot: (s: Snippet | undefined) => void;
    /** When the broker shown by the page was read, if the page could not read it again. */
    outer: number | undefined;
    /** The words of the header over an old reading (`old`) or one never made whole. */
    onways: (w: Way[]) => void;
    onblind: (said: { words: string; old: boolean } | undefined) => void;
    onretry: () => void;
  } = $props();

  const old = translate('broker', router.query);
  if (old) router.set(old, false);
  const address = $derived(readAddress('broker', router.query));

  interface Read {
    lot: BrokerLot | null;
    disks: DiskItem[] | null;
    issues: Issue[] | null;
    /** How a write goes through the brokers, read with the rest; null where no agent measures it. */
    writes: Writes | null;
    /** The series of the bands of the axis Write: the steps of a write, the threads, the batches. */
    metrics: Grid | null;
    /** `reading`: the route `writes` and its series are still read (Resources does not wait for them); `failed`: the route failed and nothing was read before. */
    writesRead: 'reading' | 'read' | 'failed';
    raw: Raw;
    past: Raw | null;
    failed: boolean;
    unread: boolean;
    readAt: number;
  }
  const poll = new Poll();
  let last = $state.raw<{ key: string; data: Read } | null>(null);
  const cmp = $derived(asCompare(router.query.get('cmp')));
  const key = $derived(`${cluster}|${id}|${at}|${win}|${cmp}`);
  const data = $derived(last?.key === key ? last.data : null);
  // Known with the list of the clusters, which may come after this page opened on its own address: the writes are then read again at once.
  const agents = $derived(!!clusters.byId(cluster)?.agents);
  $effect(() => {
    const [c, b, d, w, k, shut] = [cluster, id, at, win, key, address.view !== null];
    const [machine, back, measured] = [broker.machine, cmp ? compareShift(cmp) * 1000 : 0, agents];
    untrack(() => {
      poll.reset();
      if (shut) return poll.stop();
      poll.start(async (signal) => {
        const { from, to, cols } = readPeriod(w, d ?? Date.now());
        const before = last?.key === k ? last.data : null;
        const asked = { cluster: c, id: b, machine, at: d };
        // The period compared: the same series, a shift earlier.
        const [raw, past] = await Promise.all([
          readSeries({ ...asked, from, to, cols }, before?.raw ?? null, signal),
          back ? readSeries({ ...asked, from: from - back, to: to - back, cols }, before?.past ?? null, signal) : null,
        ]);
        // The writes are read at the same time as the rest, but Resources does not wait for them: the rest is published first, they follow.
        const later = Promise.allSettled([
          measured ? writesApi.writes(c, d, signal) : Promise.resolve(null),
          measured ? api.grid(c, 'broker_metric', { keys: BAND_METRICS.map((k) => `${b}|${k}`) }, from, to, cols, d, signal) : Promise.resolve(null),
        ] as const);
        const [lot, disks, issues] = await Promise.allSettled([
          api.brokerLot(c, 'broker', d, signal),
          d === undefined ? healthApi.disks(c, signal).then((r) => r.items) : Promise.resolve(null),
          api.issues(c, d, signal).then((r) => r.items),
        ] as const);
        if (signal.aborted) return;
        // A reading that fails keeps the last value.
        const was = last?.key === k ? last.data : null;
        const kept = <T,>(r: PromiseSettledResult<T> | undefined, before: T): T => (r?.status === 'fulfilled' ? r.value : before);
        // The writes count only where they are drawn: Resources shows no more of them than a figure beside the other answer.
        const publish = (rest: readonly PromiseSettledResult<unknown>[], w?: [PromiseSettledResult<Writes | null>, PromiseSettledResult<Grid | null>]) => {
          const failed = !!was && (!!raw.failed || !!past?.failed || rest.some(readingFailed));
          const unread = !was && (raw.unread || rest.some(readingFailed));
          const writes = kept(w?.[0], was?.writes ?? null);
          const writesRead = !w ? 'reading' : w[0].status === 'rejected' && !writes ? 'failed' : 'read';
          last = { key: k, data: { failed, unread, readAt: failed ? was!.readAt : Date.now(), lot: kept(lot, was?.lot ?? null), disks: kept(disks, was?.disks ?? null), issues: kept(issues, was?.issues ?? null), writes, metrics: kept(w?.[1], was?.metrics ?? null), writesRead: measured ? writesRead : 'read', raw, past } };
        };
        publish([lot, disks, issues]);
        if (lot.status === 'rejected') throw lot.reason;
        const fresh = await later;
        if (signal.aborted) return;
        publish(router.query.get('by') === 'write' ? [lot, disks, issues, ...fresh] : [lot, disks, issues], fresh);
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const facts = $derived(data ? factsOf({ ...data, ratio: data.raw.ratio, isr: data.raw.isr, changes: data.raw.changes, id, broker, agents, objective: diskLimits.warn, began: clusters.byId(cluster)?.history_from, at, now: at ?? Date.now() }) : null);
  const cause = $derived.by(() => {
    const kind = broker.level?.cause;
    const own = kind ? data?.issues?.find((i) => i.kind === kind && i.focus?.brokers?.includes(id)) : undefined;
    return own ? issueTitle(own, at) : null;
  });
  let hover = $state<number | null>(null);
  // The bars follow the instant looked at in the bands; at rest they are those of the lot.
  const hovered = $derived(hover === null ? null : (data?.raw.neighbours ?? null));
  // Where the slice that has just begun holds nothing yet, the bars read the column that the bands draw.
  const column = $derived(hovered && data && at === undefined && hover === data.raw.cols - 1 ? lastRead(hovered.written, data.raw.cols) : (hover ?? 0));
  const bars = $derived(
    hovered
      ? hovered.written_by.map((b) => ({ id: b.id, rack: b.rack, v: b.values[column] ?? null }))
      : (data?.lot?.brokers ?? []).map((b) => ({ id: b.id, rack: b.rack, v: b.cells.bytes_in?.value ?? null })),
  );
  const median = $derived(hovered ? (hovered.written[column]?.cluster_median ?? null) : (data?.lot?.measures.find((m) => m.id === 'bytes_in')?.median ?? null));
  let wide = $state(0);
  const many = $derived((facts?.disks.length ?? 0) > 6);
  const diskH = $derived(facts?.disks.length ? disksHeight(facts.disks, many && wide >= 680 ? 2 : 1) : 0);
  const lanes = $derived(data ? series(data.raw, id, broker.machine, data.raw.cols, at === undefined) : null);
  const past = $derived(data?.past ? series(data.past, id, broker.machine) : null);
  // What the foot offers to compare with.
  const footId = Symbol();
  $effect(() => {
    if (address.view !== null) return;
    const { from, to } = readPeriod(win, at ?? Date.now());
    const since = clusters.byId(cluster)?.history_from;
    const off = Object.fromEntries((['1h', '1d', '1w'] as const).flatMap((c) => {
      const why = unavailable(c, 'broker_est', to - from, to, Date.now(), since);
      return why ? [[c, why]] : [];
    }));
    return untrack(() => curveFoot.inscrire(footId, { off, habituel: false }));
  });
  // The time of the oldest of what is drawn, when it could not be renewed.
  const staleAt = $derived.by(() => {
    const own = data && (data.failed || poll.status === 'failed') ? data.readAt : undefined;
    return own === undefined ? outer : Math.min(own, outer ?? own);
  });
  const stale = $derived(staleAt === undefined ? undefined : timeOfDay(staleAt, true));
  const staleWords = $derived(stale === undefined ? undefined : t('mhealth.stale.verdict', { time: stale }));
  const unreadWords = $derived(stale === undefined && data?.unread ? t('hbroker.unread') : undefined);
  $effect(() => {
    onblind(staleWords !== undefined ? { words: staleWords, old: true } : unreadWords !== undefined ? { words: unreadWords, old: false } : undefined);
    return () => onblind(undefined);
  });
  const retry = () => {
    poll.reload();
    onretry();
  };
  let width = $state(0);
  // The whole words first; the short ones where the line lacks room.
  const top = $derived.by(() => {
    if (!facts) return null;
    const said = { facts, objective: diskLimits.warn, level: broker.level, cause, words: { t, tn } };
    const full = topline(said);
    const fit = width && !lineFits(full.verdict, full.items, width) ? topline({ ...said, short: true }) : full;
    return { ...fit, verdict: blind(fit.verdict, staleWords ?? unreadWords) };
  });
  // The axis: Resources, the screen as it always was, or Write (`?by=write`), the path of a write through the broker; only where agents measure it.
  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const by = $derived<'load' | 'write'>(router.query.get('by') === 'write' && agents ? 'write' : 'load');
  const writing = $derived(by === 'write' && address.view === null);
  const mine = $derived(data?.writes?.brokers?.find((b) => b.id === id) ?? null);
  const own_ = $derived<WriteBroker>(mine ?? { id, state: 'unknown' });
  const writeTop = $derived(writing && data?.writes ? brokerWriteTop(data.writes, own_, words, facts?.now ?? Date.now()) : null);
  const writeItems = $derived.by(() => {
    if (!writeTop) return [];
    const isr = top?.items.find((it) => it.id === 'isr');
    const waiters = writeTop.target === null ? undefined : keep(`/c/${enc(cluster)}`, { by: 'write', lu: `broker:${writeTop.target}` });
    return [...writeTop.items.map((it) => (it.id === 'waiters' ? { ...it, href: waiters } : it)), ...(isr ? [{ ...isr, href: view({ by: null, lu: 'replication' }) }] : [])];
  });
  // The place of the path that the column on the right details: the step in cause until another is chosen.
  let picked = $state<{ id: number; place: Place } | null>(null);
  const place = $derived(picked?.id === id ? picked.place : defaultPlace(own_));
  let bandAt = $state<number | null>(null);
  const waitedTo = $derived(own_.state === 'slow' && own_.waits_for !== undefined && own_.waits_for !== id ? { id: own_.waits_for, href: keep(`/c/${enc(cluster)}/b/${own_.waits_for}`, { tab: 'health', by: 'write' }) } : null);
  const writeVerdict = $derived(writeTop ? blind(writeTop.verdict, staleWords ?? unreadWords) : null);
  const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);
  // What each answer says: what saturates, and how long a write takes.
  const axes = $derived([
    { value: 'load', testid: 'broker-health-by-load', text: t('wr.path.axis.load'), tag: !top ? undefined : top.verdict.niveau === 'ok' ? t('wr.path.tag.nothing') : top.verdict.niveau === 'warn' || top.verdict.niveau === 'bad' ? lower(top.verdict.nom) : undefined },
    {
      value: 'write',
      testid: 'broker-health-by-write',
      text: t('wr.axis'),
      tag: !agents ? t('wr.axis.unmeasured') : !mine ? undefined : mine.state === 'silent' || mine.state === 'unknown' || mine.state === 'empty' ? t(`wr.state.${mine.state}` as Key) : (duration(mine.mean_ms) ?? undefined),
      ...(agents ? {} : { off: true, why: t('wr.axis.noAgent') }),
    },
  ]);
  const onaxis = (v: string) => router.set({ by: v === 'write' ? 'write' : null }, false);
  const items = $derived.by(() => {
    if (!top) return [];
    const to: Record<string, string> = { 'led-lag': hrefOf('replicas'), written: view({ lu: 'kafka' }), gap: view({ lu: 'kafka' }), isr: view({ lu: 'replication' }) };
    return top.items.map((it) => ({ ...it, href: to[it.id] }));
  });
  const lu = $derived(address.lu ?? top?.lu ?? null);
  const pick = (next: Lu) => router.set({ lu: luParam(next) }, false);
  function view(next: Record<string, string | null>) {
    return href(router.path, { ...Object.fromEntries(router.query), ...next });
  }
  const detail = $derived(facts ? detailOf(facts, lu) : null);
  // Where to move partitions, from the values of now: what the pointer looks at does not change the advice.
  const near = $derived(roomFor(data?.lot?.brokers, id));
  const own = $derived(data?.lot?.brokers?.find((b) => b.id === id)?.cells);
  const points = $derived((data?.issues ?? []).filter((i) => (i.severity === 'warn' || i.severity === 'severe') && i.focus?.brokers?.includes(id)).length);
  // Only of what was chosen on the drawing (`lu`): the common advice of the broker says the rest.
  const chose = $derived(!!address.lu && facts && detail && stale === undefined && at === undefined ? todoOf(facts, detail, { hot: loadHot(own?.cpu?.value, own?.ram?.value, LOAD_THRESHOLDS.warn) }) : null);
  const todo = $derived.by(() => {
    // A reading never made whole says so at any date.
    if (!facts || !detail || stale !== undefined) return '';
    if (unreadWords !== undefined) return t('hbroker.todo.unread');
    const d = chose;
    if (!d) return '';
    if (d.key === 'behind') return t('hbroker.todo.behind', { time: hour(d.at / 1000) });
    if (d.key === 'caughtUp') return t('hbroker.todo.caughtUp', { from: hour(d.from / 1000), to: hour(d.to / 1000) });
    if (d.key === 'moveToDisk') return t('mhealth.side.moveToNeighbour', { from: d.from.name ?? d.from.dir, to: d.to.name ?? d.to.dir, p: pct(d.to.used! * 100) });
    return t(`hbroker.todo.${d.key}`, { id, host: broker.machine });
  });
  // The object the advice names, in bold.
  const names = $derived(chose?.key === 'moveToDisk' ? [chose.to.name ?? chose.to.dir] : []);
  $effect(() => {
    if (address.view !== null || !facts) return;
    onside(writing && data?.writes ? writeSide : side);
    onfoot(exporting);
    return () => [onside(undefined), onfoot(undefined)];
  });
  $effect(() => {
    if (address.view !== null) return;
    if (writing && data?.writes && adviceOf(data.writes, own_)) onadvice(writeSaid);
    else if (todo) onadvice(said);
    else return;
    return () => onadvice(undefined);
  });
  const ways = $derived({
    replicas: hrefOf('replicas'),
    dir: (dir: string) => keep(`/c/${enc(cluster)}/b/${id}`, { tab: 'replicas', dir }),
    restarts: hrefOf('restarts'),
    groups: topologyHref(keep, `/c/${enc(cluster)}`, { side: 'brokers', pick: String(id) }),
  });
  const writeWays = $derived<Way[]>([
    ...(points ? [{ href: href(`/c/${enc(cluster)}/alerts`, {}), name: tn('hbroker.side.points', points), testid: 'broker-health-points' }] : []),
    { href: ways.groups, name: t('broker.toTopology'), testid: 'broker-to-topology' },
  ]);
  const sideSeries = $derived(lanes ? { ...lanes, uneven: data?.raw.neighbours ?? null } : null);
  const exportDisks = (format: Format, when: number) =>
    snapshotJob({
      cluster, view: `broker-health-${id}`, at: at ?? when, filters: { broker: String(id) }, format: format === 'json' ? 'json' : 'csv',
      items: () => (facts?.disks ?? []).map((d) => ({ dir: d.dir, used_ratio: d.used, size_bytes: d.size, free_bytes: d.free, replicas: d.replicas, leaders: d.led, offline: d.offline, full_at: d.fullAt })),
    });
  // The height left to the bands, so that the page holds in the window.
  let room = $state(0);
  const chosen = $derived(!lu ? null : 'disk' in lu ? lu.disk : lu.band === 'disk' ? '' : null);
</script>

{#snippet chip(paint: string, edge: string)}<svg width="18" height="12" aria-hidden="true"><rect x=".5" y=".5" width="17" height="11" rx="3" fill={paint} stroke={edge} /></svg>{/snippet}
{#snippet written()}{@render chip('url(#gt-produced-chip)', 'var(--series-1)')}{/snippet}
{#snippet read()}{@render chip('url(#gt-read-chip)', 'var(--series-2)')}{/snippet}
{#snippet copies()}{@render chip('url(#gt-plain-chip)', 'var(--disk)')}{/snippet}
{#snippet load()}{@render chip('url(#gt-cpu-chip)', 'var(--rack-n)')}{/snippet}
{#snippet others()}<svg width="18" height="12" aria-hidden="true"><path d="M0 6H18" stroke="var(--text)" stroke-width="1.25" /></svg>{/snippet}
{#snippet used()}<svg width="18" height="12" aria-hidden="true"><rect x=".5" y=".5" width="17" height="11" rx="3" fill="url(#gt-kept-chip)" stroke="var(--kept)" /></svg>{/snippet}
{#snippet limits()}<svg width="18" height="14" aria-hidden="true"><path d="M5 0V14" stroke="var(--warn)" stroke-width="1.8" /><path d="M13 0V14" stroke="var(--bad)" stroke-width="1.8" /></svg>{/snippet}
{#snippet said()}{#if unreadWords !== undefined}<span class="todo" data-testid="broker-health-unread">{t('hbroker.todo.unread')}</span> <button type="button" class="act" onclick={retry}>{t('act.retry')}</button>{:else}<span class="todo"><Named text={todo} {names} /></span>{/if}{/snippet}
{#snippet side()}
  {#if facts && detail}<Side {detail} {facts} {broker} {cluster} {at} series={sideSeries} {near} now={{ cpu: facts.mute ? undefined : own?.cpu?.value, ofMachine: !!own?.cpu?.of_machine, machine: facts.mute ? undefined : own?.cpu?.machine, ram: facts.mute ? undefined : own?.ram?.value }} limits={diskLimits} {points} mean={clusterMean(data?.lot)} {ways} {onways} />{/if}
{/snippet}
{#snippet writeSide()}
  {#if data?.writes}<WriteSide broker={own_} writes={data.writes} {place} now={facts?.now ?? Date.now()} to={waitedTo} resources={view({ by: null, lu: null })} replicas={hrefOf('replicas')} ways={writeWays} {onways} />{/if}
{/snippet}
{#snippet writeSaid()}{#if data?.writes}<WriteAdvice broker={own_} writes={data.writes} to={waitedTo} />{/if}{/snippet}
{#snippet queueChip()}{@render chip('url(#wp-queue)', 'var(--series-1)')}{/snippet}
{#snippet leaderChip()}{@render chip('url(#wp-leader)', 'var(--series-1)')}{/snippet}
{#snippet copiesChip()}{@render chip('url(#wp-copies)', 'var(--series-1)')}{/snippet}
{#snippet responseChip()}{@render chip('url(#wp-response)', 'var(--series-1)')}{/snippet}
{#snippet faultChip()}{@render chip('url(#wp-warn)', 'var(--warn)')}{/snippet}
{#snippet exporting()}
  <ExportButton {cluster} view="broker-health" title={t('hbroker.export.title')} {at} filters={{ broker: String(id) }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportDisks} what={t('hbroker.export.what')} />
{/snippet}
{#snippet links()}
  <a href={view({ view: 'curves' })} data-testid="broker-health-curves">{t('mhealth.curves')} ↗</a>
  <a href={view({ view: 'repl' })} data-testid="broker-health-catchup">{t('hbroker.catchUp')} ↗</a>
{/snippet}

{#if address.view !== null}
  <p class="back"><a href={view({ view: null, as: null })} data-testid="broker-health-drawing">← {t('mhealth.drawing')}</a></p>
  {#if address.view === 'curves'}
    <Curves {cluster} {id} {at} {win} {diskLimits} />
  {:else if at !== undefined}
    <!-- The catch-up is read from the last two readings of the sizes: it has no past. It says so, it never shows another date in silence. -->
    <p class="muted past" data-testid="broker-repl-past">{t('phys.cf.past')}</p>
  {:else}
    <BrokerReplication {cluster} {id} {at} />
  {/if}
{:else}
  {#if writeVerdict}<div class="figures" bind:clientWidth={width}><Indicators testid="broker-health-top" verdict={writeVerdict} items={writeItems} /></div>
  {:else if top}<div class="figures" bind:clientWidth={width}><Indicators testid="broker-health-top" verdict={top.verdict} {items} /></div>{/if}
  {#if facts && agents}<ChoiceLine name="broker-health-by" question={t('pb.see')} {axes} axe={by} onaxe={onaxis} />{/if}
  {#if stale !== undefined}
    <p class="failed" role="alert" data-testid="broker-health-stale">{t('mhealth.stale', { time: stale })} <button type="button" class="act" onclick={retry}>{t('act.retry')}</button></p>
  {:else if poll.status === 'failed'}
    <p class="failed" role="alert">{t('common.error', { msg: poll.message })} <button type="button" class="act" onclick={retry}>{t('act.retry')}</button></p>
  {/if}
  <Card
    testid="broker-health"
    plein
    apres={links}
    legende={writing
      ? [
          { signe: queueChip, texte: t('wr.step.queue') },
          { signe: leaderChip, texte: t('wr.step.leader') },
          { signe: copiesChip, texte: t('wr.step.copies') },
          { signe: responseChip, texte: t('wr.step.response') },
          { signe: faultChip, texte: t('wr.legend.fault') },
        ]
      : facts
      ? [
          { signe: written, texte: t('mhealth.legend.written') },
          { signe: read, texte: t('mhealth.legend.read') },
          { signe: others, texte: past ? t(cmp === '1w' ? 'mhealth.legend.weekBefore' : cmp === '1h' ? 'mhealth.legend.hourBefore' : 'mhealth.legend.dayBefore') : t('hbroker.band.othersMedian') },
          { signe: copies, texte: t('hbroker.band.copies') },
          { signe: load, texte: t('mhealth.legend.load') },
          { signe: used, texte: t('mhealth.legend.used') },
          { signe: limits, texte: t('mhealth.legend.limits', { warn: Math.round(diskLimits.warn * 100), bad: `${Math.round(diskLimits.bad * 100)} %` }) },
        ]
      : undefined}
  >
    {#if !facts}
      <p class="muted">{t('common.loading')}</p>
    {:else if writing}
      {#if data?.writes}
        <DrawDefs />
        <div class="fill scroll">
          <WritePath broker={own_} writes={data.writes} mute={facts.mute} now={facts.now} chosen={place} onpick={(p) => (picked = { id, place: p })} />
          <div class="bands wbands" data-anchor="bandes" {@attach measured((w, h) => { room = h; })}>
            <WriteBands broker={own_} writes={data.writes} grid={data.metrics} from={data.raw.from} to={data.raw.to} n={data.raw.cols} now={facts.now} live={at === undefined} mute={facts.mute} h={Math.min(720, Math.max(240, room))} bind:at={bandAt} />
          </div>
        </div>
      {:else}
        {#if data?.writesRead === 'reading'}
          <p class="muted" data-testid="broker-write-loading">{t('common.loading')}</p>
        {:else if data?.writesRead === 'failed'}
          <p class="muted" data-testid="broker-write-unread">{t('wr.path.readFailed')}</p>
        {:else}
          <p class="muted" data-testid="broker-write-unread">{t('wr.verdict.unknown.text')}</p>
        {/if}
      {/if}
    {:else}
      <div class="fill">
      {#if diskH || bars.length}
        <DrawDefs />
        <div data-anchor="disks" bind:clientWidth={wide}>
          <DrawBox label={t('mhealth.side.disks')} minW={280} h={shelf(Math.max(wide, 280), diskH, bars.length > 0, many).h}>
            {#snippet children(w)}
              {@const g = shelf(w, diskH, bars.length > 0, many)}
              {#if diskH}
                <Disks disks={facts.disks} cols={many && wide >= 680 ? 2 : 1} cw={g.diskW} limits={diskLimits} {chosen} lost={!!facts.lost} onpick={(dir) => pick(dir ? { disk: dir } : { band: 'disk' })} />
              {/if}
              {#if g.bars}
                <Bars box={g.bars} brokers={bars} {median} {id} chosen={!!lu && 'band' in lu && lu.band === 'kafka'} onpick={() => pick({ band: 'kafka' })} />
              {/if}
            {/snippet}
          </DrawBox>
        </div>
      {/if}
      {#if !diskH}<p class="muted" data-testid="broker-health-nodisk">{t('mhealth.disk.notCollected')}</p>{/if}
      {#if lanes}
        <div class="bands" {@attach measured((w, h) => { room = h; })}>
          <Lanes {facts} series={lanes} {past} now={Date.now()} limits={diskLimits} chosen={lu} onpick={pick} h={Math.min(720, Math.max(360, room))} bind:at={hover} />
        </div>
      {/if}
      </div>
    {/if}
  </Card>
{/if}

<style>
  /* The bands take what the disks and the bars leave of the card. */
  .fill {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  /* Seven signs beside two links: on two lines where the card is narrow. */
  @media (max-width: 1360px) {
    :global([data-testid='broker-health'] .legende) {
      flex-wrap: wrap;
      gap: var(--s1) var(--s2);
    }
  }
  .bands {
    flex: 1 1 0;
    min-height: 360px;
    overflow: hidden;
  }
  /* A window too low for the path and the bands: the card scrolls, the path never shrinks. */
  .scroll {
    overflow-y: auto;
  }
  .wbands {
    min-height: 240px;
  }
  /* The write fills the window: the bands take what the path leaves. */
  @media (min-width: 1101px) and (min-height: 700px) {
    :global([data-testid='broker-health']:has([data-testid='broker-write-path'])) {
      flex: 1 1 0;
    }
  }
  .todo {
    font-weight: 400;
  }
  .back,
  .failed {
    margin: 0 0 var(--s2);
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .failed {
    color: var(--bad-ink);
  }
  .past {
    padding: var(--s3);
    background: var(--surface);
    border: 1px dashed var(--border);
    border-radius: var(--r2);
  }
</style>
