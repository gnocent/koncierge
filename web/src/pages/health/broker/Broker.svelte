<script lang="ts">
  import { room as measured } from '../../../lib/room';
  import type { Way } from '../../../lib/ways';
  // The health of a broker: whether it holds its load, and if not what gives way. `view=curves`: its curves; `view=repl`: its catch-up.
  import { untrack, type Snippet } from 'svelte';
  import BrokerReplication from '../../../components/BrokerReplication.svelte';
  import Card from '../../../components/frame/Card.svelte';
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
  import { t, tn } from '../../../lib/i18n';
  import { issueTitle } from '../../../lib/issues';
  import type { Thresholds } from '../../../lib/limits';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import { luParam, readAddress, translate, type Lu } from '../address';
  import { blind, readingFailed } from '../served';
  import Bars from './Bars.svelte';
  import Curves from './Curves.svelte';
  import { series, type Raw } from './lanes';
  import Lanes from './Lanes.svelte';
  import { readSeries } from './read';
  import Disks, { disksHeight } from './Disks.svelte';
  import { facts as factsOf } from './facts';
  import { shelf } from './shelf';
  import { topline } from './top';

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
  $effect(() => {
    const [c, b, d, w, k, shut] = [cluster, id, at, win, key, address.view !== null];
    const [machine, back] = [broker.machine, cmp ? compareShift(cmp) * 1000 : 0];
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
        const [lot, disks, issues] = await Promise.allSettled([
          api.brokerLot(c, 'broker', d, signal),
          d === undefined ? healthApi.disks(c, signal).then((r) => r.items) : Promise.resolve(null),
          api.issues(c, d, signal).then((r) => r.items),
        ] as const);
        if (signal.aborted) return;
        // A reading that fails keeps the last value.
        const was = last?.key === k ? last.data : null;
        const kept = <T,>(r: PromiseSettledResult<T>, before: T): T => (r.status === 'fulfilled' ? r.value : before);
        const failed = !!was && (!!raw.failed || !!past?.failed || [lot, disks, issues].some(readingFailed));
        const unread = !was && (raw.unread || [lot, disks, issues].some(readingFailed));
        last = { key: k, data: { failed, unread, readAt: failed ? was!.readAt : Date.now(), lot: kept(lot, was?.lot ?? null), disks: kept(disks, was?.disks ?? null), issues: kept(issues, was?.issues ?? null), raw, past } };
        if (lot.status === 'rejected') throw lot.reason;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const agents = $derived(!!clusters.byId(cluster)?.agents);
  const facts = $derived(data ? factsOf({ ...data, ratio: data.raw.ratio, isr: data.raw.isr, changes: data.raw.changes, id, broker, agents, objective: diskLimits.warn, began: clusters.byId(cluster)?.history_from, at, now: at ?? Date.now() }) : null);
  const cause = $derived.by(() => {
    const kind = broker.level?.cause;
    const own = kind ? data?.issues?.find((i) => i.kind === kind && i.focus?.brokers?.includes(id)) : undefined;
    return own ? issueTitle(own, at) : null;
  });
  let hover = $state<number | null>(null);
  // The bars follow the instant looked at in the bands; at rest they are those of the lot.
  const hovered = $derived(hover === null ? null : (data?.raw.neighbours ?? null));
  const bars = $derived(
    hovered
      ? hovered.written_by.map((b) => ({ id: b.id, rack: b.rack, v: b.values[hover!] ?? null }))
      : (data?.lot?.brokers ?? []).map((b) => ({ id: b.id, rack: b.rack, v: b.cells.bytes_in?.value ?? null })),
  );
  const median = $derived(hovered ? (hovered.written[hover!]?.cluster_median ?? null) : (data?.lot?.measures.find((m) => m.id === 'bytes_in')?.median ?? null));
  let wide = $state(0);
  const many = $derived((facts?.disks.length ?? 0) > 6);
  const diskH = $derived(facts?.disks.length ? disksHeight(facts.disks, many && wide >= 680 ? 2 : 1) : 0);
  const lanes = $derived(data ? series(data.raw, id, broker.machine) : null);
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
    onside(side);
    onfoot(exporting);
    return () => [onside(undefined), onfoot(undefined)];
  });
  $effect(() => {
    if (address.view !== null || !todo) return;
    onadvice(said);
    return () => onadvice(undefined);
  });
  const ways = $derived({
    replicas: hrefOf('replicas'),
    dir: (dir: string) => keep(`/c/${enc(cluster)}/b/${id}`, { tab: 'replicas', dir }),
    restarts: hrefOf('restarts'),
    groups: topologyHref(keep, `/c/${enc(cluster)}`, { side: 'brokers', pick: String(id) }),
  });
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
  {#if top}<div class="figures" bind:clientWidth={width}><Indicators testid="broker-health-top" verdict={top.verdict} {items} /></div>{/if}
  {#if stale !== undefined}
    <p class="failed" role="alert" data-testid="broker-health-stale">{t('mhealth.stale', { time: stale })} <button type="button" class="act" onclick={retry}>{t('act.retry')}</button></p>
  {:else if poll.status === 'failed'}
    <p class="failed" role="alert">{t('common.error', { msg: poll.message })} <button type="button" class="act" onclick={retry}>{t('act.retry')}</button></p>
  {/if}
  <Card
    testid="broker-health"
    plein
    apres={links}
    legende={facts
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
