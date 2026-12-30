<script lang="ts">
  import type { Way } from '../../../lib/ways';
  // The health of a machine: which of its disks, its processor or its network gives way first. `view=curves`: what its agent measures.
  import { untrack, type Snippet } from 'svelte';
  import AgentMetrics from '../../../components/AgentMetrics.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import Icon from '../../../components/Icon.svelte';
  import ObjectActs from '../../../components/ObjectActs.svelte';
  import PhotoButton from '../../../components/compose/PhotoButton.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import type { MapBroker, ObjectLevel } from '../../../lib/api';
  import { clusters } from '../../../lib/clusters.svelte';
  import { curveFoot } from '../../../lib/curveFoot.svelte';
  import { asCompare, unavailable } from '../../../lib/curveCompare';
  import { ruleLines } from '../../../lib/clusterRules.svelte';
  import { readPeriod } from '../../../lib/groupRead';
  import { hour } from '../../../lib/groupSay';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { screenPhoto } from '../../../lib/photoObjects';
  import { pct, timeOfDay } from '../../../lib/format';
  import { session } from '../../../lib/session.svelte';
  import { t, tn } from '../../../lib/i18n';
  import { hostDisk } from '../../../lib/limits';
  import { Poll } from '../../../lib/poll.svelte';
  import { href, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import { luParam, readAddress, translate, type Lu } from '../address';
  import { blind } from '../served';
  import { facts as factsOf } from './facts';
  import Lanes from './Lanes.svelte';
  import { read, type Read } from './read';
  import Side, { type Ways } from './Side.svelte';
  import { detailOf, todoOf } from './side';
  import Shelf from './Shelf.svelte';
  import { shelfHeight } from './shelf';
  import { topline } from './top';

  let {
    name,
    brokers,
    agent,
    cluster,
    at,
    win,
    level,
    cause,
    hrefOf,
    ways,
    column = $bindable(),
  }: {
    name: string;
    brokers: MapBroker[];
    /** The machine is on the map and the cluster has agents. */
    agent: boolean;
    cluster: string;
    at: number | undefined;
    win: string | null;
    level: ObjectLevel | undefined;
    cause: string | null;
    hrefOf: (id: number) => string;
    ways: Ways;
    /** The column on the right of the screen, drawn by the page that holds the frame. */
    column?: { todo: string; names?: string[]; droite: Snippet; voies: Way[]; pied: Snippet; stale?: string } | null;
  } = $props();

  const old = translate('machine', router.query);
  if (old) router.set(old, false);
  const address = $derived(readAddress('machine', router.query));
  const curves = $derived(address.view === 'curves');
  const cmp = $derived(asCompare(router.query.get('cmp')));

  const poll = new Poll();
  let last = $state.raw<{ key: string; data: Read } | null>(null);
  const ids = $derived(brokers.map((b) => b.id).join(','));
  const key = $derived(`${cluster}|${name}|${at}|${win}|${ids}|${agent}|${cmp}`);
  const data = $derived(last?.key === key ? last.data : null);
  $effect(() => {
    const asked = { cluster, host: name, ids: ids ? ids.split(',').map(Number) : [], agent, at, win, cmp };
    const [k, shut] = [key, curves];
    untrack(() => {
      poll.reset();
      if (shut || !asked.ids.length) return poll.stop();
      poll.start(async (signal) => {
        const next = await read(asked, last?.key === k ? last.data : null, signal);
        if (!signal.aborted) last = { key: k, data: next };
      }, asked.at === undefined);
    });
    return () => poll.stop();
  });

  const facts = $derived(data ? factsOf({ ...data, began: clusters.byId(cluster)?.history_from, objective: clusters.diskTarget(cluster), at, now: at ?? Date.now() }) : null);
  // The same series a period earlier, on the columns of now.
  const past = $derived(data?.past && facts ? factsOf({ ...data, hostGrid: data.past.hostGrid, flows: data.past.flows, objective: clusters.diskTarget(cluster), at, now: at ?? Date.now() }) : null);
  // The time of what is drawn, when the reading could not be renewed.
  const stale = $derived(data && (data.failed || poll.status === 'failed') ? timeOfDay(data.readAt, true) : undefined);
  const staleWords = $derived(stale === undefined ? undefined : t('mhealth.stale.verdict', { time: stale }));
  let width = $state(0);
  // The whole words first; the short ones where the line lacks room.
  const top = $derived.by(() => {
    if (!facts || !data) return null;
    const said = { facts, lot: data.lot, level, cause, words: { t, tn } };
    const full = topline(said);
    const fit = width && !lineFits(full.verdict, full.items, width) ? topline({ ...said, short: true }) : full;
    return { ...fit, verdict: blind(fit.verdict, staleWords) };
  });
  // What the foot offers to compare with.
  const footId = Symbol();
  $effect(() => {
    if (curves) return;
    const { from, to } = readPeriod(win, at ?? Date.now());
    const since = clusters.byId(cluster)?.history_from;
    const off = Object.fromEntries((['1h', '1d', '1w'] as const).flatMap((c) => {
      const why = unavailable(c, 'host_metric', to - from, to, Date.now(), since);
      return why ? [[c, why]] : [];
    }));
    return untrack(() => curveFoot.inscrire(footId, { off, habituel: false }));
  });
  // The scale of time of the bands: that of the series read.
  const axis = $derived(data?.hostGrid ?? data?.flows ?? null);
  const lu = $derived(address.lu ?? top?.lu ?? null);
  const pick = (next: Lu) => router.set({ lu: luParam(next) }, false);
  const items = $derived.by(() => {
    if (!top || !facts) return [];
    const worst = [...facts.disks].filter((d) => d.used !== null).sort((a, b) => b.used! - a.used!)[0];
    const about: Record<string, Lu | null> = { disks: top.lu && 'disk' in top.lu ? top.lu : worst ? { disk: worst.item } : null, load: { band: 'cpu' }, written: { band: 'kafka' }, isr: { band: 'kafka' } };
    const first = facts.brokers[0];
    const short = !lineFits(top.verdict, top.items, width);
    return top.items.map((it) => {
      const to = about[it.id];
      // Where the line lacks room, the broker goes under its share.
      if (it.id === 'share' && first?.nowIn && facts.nowIn && short) return { ...it, valeur: `${first.estimated ? '≈ ' : ''}${pct((first.nowIn / facts.nowIn) * 100)}`, libelle: t('mhealth.ofWritesBy', { id: first.id }), href: hrefOf(first.id) };
      if (it.id === 'share') return first ? { ...it, href: hrefOf(first.id) } : it;
      return to ? { ...it, onclick: () => pick(to) } : it;
    });
  });
  const detail = $derived(facts ? detailOf(facts, lu) : null);
  const metric = (id: string) => data?.metrics?.items.find((x) => x.metric === id)?.value ?? null;
  let about = $state.raw<Way[]>([]);
  // The sentence of the advice, and the objects it names.
  const todo = $derived.by((): { texte: string; names: string[] } => {
    const none = { texte: '', names: [] };
    // Neither a past date nor an old reading gets advice.
    if (!facts || !detail || at !== undefined || stale !== undefined || !address.lu) return none;
    const d = todoOf(facts, detail);
    if (d.key === 'unsaid') return none;
    const said = (x: { name: string | null }) => x.name ?? t('mhealth.disk.system');
    if (d.key === 'muteTodo') return { texte: t('mhealth.side.muteTodo', { host: name }), names: [name] };
    if (d.key === 'cpuHot') return { texte: t('mhealth.side.cpuHot', { time: hour(d.at / 1000) }), names: [] };
    if (d.key === 'moveToNeighbour') return { texte: t('mhealth.side.moveToNeighbour', { from: said(d.from), to: said(d.to), p: pct(d.to.used! * 100) }), names: [said(d.from), said(d.to)] };
    if (d.key === 'cutRetention') {
      const big = data?.brokers.find((b) => b.id === d.disk.brokers[0])?.largest_topics?.[0];
      return big ? { texte: t('mhealth.side.cutRetention', { topic: big.topic, p: pct(big.share) }), names: [big.topic] } : none;
    }
    return { texte: t(`mhealth.side.${d.key}`), names: [] };
  });
  $effect(() => {
    column = curves || !brokers.length || !facts ? null : { todo: todo.texte, names: todo.names, droite: side, voies: [...about, { href: ways.map, testid: 'machine-health-map' }], pied: foot, stale: staleWords };
    return () => (column = null);
  });
  // The rule of the operator on the disk looked at, for the legend and the gauges.
  const rule = $derived.by(() => {
    const item = (facts?.disks.find((d) => lu && 'disk' in lu && d.item === lu.disk) ?? facts?.disks[0])?.path;
    return item === undefined ? undefined : ruleLines(cluster, { kind: 'host_metric', metric: 'fs_used_ratio', object: `${name}:${item}`, brokers: brokers.map((b) => b.id) }).find((r) => !r.vs)?.value;
  });
  // The foot of the column: the photo of the screen, an annotation, the disks in a file.
  let noteHost = $state<HTMLElement>();
  const photo = () => {
    const when = at ?? Date.now();
    const link = `/c/${encodeURIComponent(cluster)}/m/${encodeURIComponent(name)}?pane=health&at=${when}`;
    return { ...screenPhoto(cluster, '', name, when, top!.verdict, top!.items), link };
  };
  const exportDisks = (format: Format, when: number) =>
    snapshotJob({
      cluster, view: `machine-health-${name}`, at: at ?? when, filters: { machine: name }, format: format === 'json' ? 'json' : 'csv',
      items: () => (facts?.disks ?? []).map((d) => ({ disk: d.path, brokers: d.brokers.join(' '), used_ratio: d.used, size_bytes: d.size, free_bytes: d.free, full_at: d.fullAt })),
    });
  const view = (v: string | null) => href(router.path, { ...Object.fromEntries(router.query), view: v });
</script>

{#snippet paint(tone: string, colour: string)}<svg width="18" height="12" aria-hidden="true"><rect x=".5" y=".5" width="17" height="11" rx="3" fill="url(#gt-{tone}-chip)" stroke={colour} /></svg>{/snippet}
{#snippet written()}{@render paint('produced', 'var(--series-1)')}{/snippet}
{#snippet readSign()}{@render paint('read', 'var(--series-2)')}{/snippet}
{#snippet replication()}{@render paint('plain', 'var(--disk)')}{/snippet}
{#snippet processor()}{@render paint('cpu', 'var(--rack-n)')}{/snippet}
{#snippet used()}<svg width="18" height="12" aria-hidden="true"><rect x=".5" y=".5" width="17" height="11" rx="3" fill="url(#gt-kept-chip)" stroke="var(--kept)" /></svg>{/snippet}
{#snippet more()}<svg width="18" height="12" aria-hidden="true"><rect x=".5" y=".5" width="17" height="11" rx="3" fill="url(#gt-kept-bed)" stroke="var(--kept)" /></svg>{/snippet}
{#snippet soon()}<svg width="18" height="12" aria-hidden="true"><path d="M1 1H17V11H1" fill="none" stroke="var(--kept)" stroke-width="1.5" stroke-dasharray="3 2.5" /></svg>{/snippet}
{#snippet limits()}<svg width="18" height="14" aria-hidden="true"><path d="M5 0V14" stroke="var(--warn)" stroke-width="1.8" /><path d="M13 0V14" stroke="var(--bad)" stroke-width="1.8" /></svg>{/snippet}

{#snippet side()}
  {#if facts && detail}
    <Side {detail} {facts} {cluster} {at} from={axis ? axis.from * 1000 : 0} step={axis ? axis.step * 1000 : 0} agent={data?.metrics?.state} cores={metric('cpu_cores')} ram={metric('memory_total_bytes')} ids={brokers.map((b) => b.id)} {ways} bind:about />
  {/if}
{/snippet}
{#snippet foot()}
  {#if at === undefined}
    <ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} {photo} fixed={false} host={noteHost} />
  {:else if top}
    <PhotoButton {photo} title={name} object={{ cluster, name }} testid="machine-health-photo" />
  {/if}
  <ExportButton {cluster} view="machine-health" title={t('mhealth.export.title')} {at} filters={{ machine: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportDisks} what={t('mhealth.export.what')} />
{/snippet}
{#snippet ruleSign()}<svg width="18" height="14" aria-hidden="true"><path d="M9 0V14" stroke="var(--text)" stroke-width="1.8" /></svg>{/snippet}
{#snippet pastSign()}<svg width="18" height="12" aria-hidden="true"><path d="M0 6H18" stroke="var(--muted)" stroke-width="1.25" /></svg>{/snippet}

{#snippet toCurves()}<a href={view('curves')} data-testid="machine-health-curves">{t('mhealth.curves')} ↗</a>{/snippet}

{#if curves}
  <p class="back"><a href={view(null)} data-testid="machine-health-drawing">← {t('mhealth.drawing')}</a></p>
  {#if agent}
    {#key name}<AgentMetrics {cluster} host={name} {at} {win} />{/key}
  {:else}
    <p class="muted none" data-testid="machine-health-none">{t('phys.zoom.noAgent')}</p>
  {/if}
{:else if brokers.length}
  {#if top}<div class="figures" bind:clientWidth={width}><Indicators testid="machine-health-top" verdict={top.verdict} {items} /></div>{/if}
  {#if stale !== undefined}
    <p class="failed" role="alert" data-testid="machine-health-stale">{t('mhealth.stale', { time: stale })} <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button></p>
  {:else if poll.status === 'failed'}
    <p class="failed" role="alert">{t('common.error', { msg: poll.message })} <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button></p>
  {/if}
  <div bind:this={noteHost} data-testid="note-host"></div>
  <Card
    testid="machine-health"
    plein
    apres={toCurves}
    legende={facts
      ? [
          { signe: written, texte: t('mhealth.legend.written') },
          { signe: readSign, texte: t('mhealth.legend.read') },
          ...(facts.none ? [] : [{ signe: replication, texte: t('mhealth.legend.replication') }, { signe: processor, texte: t('mhealth.legend.load') }]),
          { signe: used, texte: t('mhealth.legend.used') },
          ...(facts.disks.some((d) => (d.takenDay ?? 0) > 0.004) ? [{ signe: more, texte: t('mhealth.legend.taken') }, { signe: soon, texte: t('mhealth.legend.tomorrow') }] : []),
          { signe: limits, texte: t('mhealth.legend.limits', { warn: Math.round(hostDisk.warn * 100), bad: `${Math.round(hostDisk.bad * 100)} %` }) },
          ...(rule === undefined ? [] : [{ signe: ruleSign, texte: t('mhealth.legend.rule', { p: pct(rule * 100) }) }]),
          ...(past ? [{ signe: pastSign, texte: t(cmp === '1w' ? 'mhealth.legend.weekBefore' : cmp === '1h' ? 'mhealth.legend.hourBefore' : 'mhealth.legend.dayBefore') }] : []),
        ]
      : undefined}
  >
    {#if !facts}
      <Empty testid="machine-health-reading" phrase={t('common.loading')} />
    {:else}
      <div class="fill">
      <DrawDefs />
      <DrawBox label={t('mhealth.side.disks')} minW={280} h={shelfHeight(facts.disks, width) + 24}>
        {#snippet children(w)}
          <Shelf disks={facts.disks} {w} chosen={lu && 'disk' in lu ? lu.disk : null} muteSince={facts.mute?.since ?? null} {rule} onpick={(item) => pick({ disk: item })} />
        {/snippet}
      </DrawBox>
      {#if axis}
        <Lanes {facts} {past} from={axis.from * 1000} step={axis.step * 1000} n={axis.cols} now={Date.now()} chosen={lu} declare={session.info?.super ? href('/settings', { section: 'clusters' }) : undefined} onpick={pick} />
      {/if}
      </div>
    {/if}
  </Card>
{:else}
  <p class="muted none" data-testid="machine-health-none">{t('phys.zoom.noAgent')}</p>
{/if}

<style>
  [data-testid='note-host']:empty {
    display: none;
  }
  /* Ten signs: closer together where the card is narrow, on two lines when that is not enough. */
  @media (max-width: 1360px) {
    :global([data-testid='machine-health'] .legende) {
      flex-wrap: wrap;
      gap: var(--s1) var(--s2);
    }
  }
  .none,
  .back,
  .failed {
    margin: 0;
  }
  /* The bands take what the disks leave of the card. */
  .fill {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .failed {
    color: var(--bad-ink);
  }
</style>
