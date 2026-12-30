<script lang="ts">
  import Ways from '../../../components/frame/Ways.svelte';
  // The detail of what is chosen on the Health of a broker, then the ways out to its consumer groups and to what points at it.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import { untrack } from 'svelte';
  import Deck from '../../../components/group/draw/Deck.svelte';
  import { api, type BrokerDetail } from '../../../lib/api';
  import { breakable, measured } from '../../../lib/boldNames';
  import type { Neighbours } from '../../../lib/api/health';
  import { LOAD_THRESHOLDS } from '../../../lib/brokerHealth.svelte';
  import { bytes, num, pct, shortDate, sinceClock } from '../../../lib/format';
  import { clusters } from '../../../lib/clusters.svelte';
  import { about, endedAt, hour, hoursRead } from '../../../lib/groupSay';
  import { t, tn, tnk } from '../../../lib/i18n';
  import type { Thresholds } from '../../../lib/limits';
  import type { Picto } from '../../../lib/pictos';
  import { keep } from '../../../lib/links';
  import { enc, href } from '../../../lib/router.svelte';
  import type { Way } from '../../../lib/ways';
  import { session } from '../../../lib/session.svelte';
  import type { Facts } from './facts';
  import type { Cells, Series } from './lanes';
  import { groupsOf, type Detail } from './side';
  import { gapSaid } from './top';
  import { groupsWay } from '../../broker/description/floor';
  import { fullDay } from '../../../lib/fullDay';

  let { detail, facts, broker, cluster, at, series: s, near, now, limits, points, mean, ways, onways }: {
    detail: Detail;
    facts: Facts;
    broker: BrokerDetail;
    cluster: string;
    at: number | undefined;
    series: (Series & { uneven: Pick<Neighbours, 'uneven_since' | 'uneven_before'> | null }) | null;
    near: number | undefined;
    /** The processor and the memory of the broker as measured now, 0 to 1. */
    now: { cpu: number | undefined; ram: number | undefined; ofMachine?: boolean; machine?: number };
    limits: Thresholds;
    /** The open problems that name the broker. */
    points: number;
    /** The processor and the memory of the brokers of the cluster on average, 0 to 1. */
    mean: { cpu: number | null; ram: number | null };
    /** The ways out of the pane, for the box at the foot of the column. */
    onways: (w: Way[]) => void;
    ways: { replicas: string; dir: (dir: string) => string; restarts: string; groups: string };
  } = $props();

  const DAY = 86_400_000;
  const share = (v: number) => pct(v * 100);
  const unknown = () => t('mhealth.disk.unknown');
  const speed = (v: number | null | undefined) => (v === null || v === undefined ? unknown() : t('mhealth.perSecond', { v: bytes(v) }));
  const known = (c: Cells) => c.filter((v): v is number => v !== null);
  const disk = $derived(detail.kind === 'disk' ? detail.disk : null);
  const top = $derived(broker.largest_topics?.[0]);
  const most = (cells: Cells) => {
    const all = known(cells);
    if (!all.length || !s) return null;
    const v = Math.max(...all);
    return { v, at: s.from + (cells.indexOf(v) + 0.5) * s.step };
  };
  // The time measured: the period drawn, less in a cluster that has not been followed as long.
  const seen = $derived(about((s ? hoursRead({ from: s.from / 1000, cols: s.n, step: s.step / 1000 }, clusters.byId(cluster)?.history_from, at ?? Date.now()) : 24) * 3600));
  const over = $derived(t('mhealth.side.most', { d: seen }));
  const atTime = (v: number, when: number) => t('mhealth.side.atTime', { p: share(v), time: hour(when / 1000) });

  // The last 15 days of the disk, read once it is chosen: a broker has one series, that of its fullest disk.
  let days = $state.raw<{ key: string; from: number; end: number; cells: Cells } | null>(null);
  const fullestDir = $derived([...facts.disks].sort((a, b) => (b.used ?? -1) - (a.used ?? -1))[0]?.dir);
  const deckKey = $derived(disk && at === undefined && disk.fullAt !== null && disk.dir === fullestDir ? `${cluster}|${broker.id}` : null);
  $effect(() => {
    const key = deckKey;
    if (!key) return;
    const stop = new AbortController();
    untrack(async () => {
      const [c, id] = key.split('|');
      const end = Date.now();
      try {
        const g = await api.grid(c, 'broker_disk_ratio', { keys: [id] }, end - 15 * DAY, end, 60, undefined, stop.signal);
        days = { key, from: g.from * 1000, end: (g.from + g.cols * g.step) * 1000, cells: g.rows[0]?.cells ?? [] };
      } catch {
        // Without its history the disk keeps its figures.
      }
    });
    return () => stop.abort();
  });

  // The consumer groups that read on the broker, and those of them that are late.
  let groups = $state<{ total: number; late: number; partial?: boolean } | null>(null);
  const groupsKey = $derived(`${cluster}|${at}|${broker.id}`);
  $effect(() => {
    const [c, date, id] = groupsKey.split('|');
    const stop = new AbortController();
    untrack(async () => {
      groups = null;
      try {
        const board = await api.groupsBoard(c, { broker: id, at: date === 'undefined' ? undefined : Number(date) }, stop.signal);
        groups = groupsOf(board.rows, board.groups_partial);
      } catch {
        // The line is not written.
      }
    });
    return () => stop.abort();
  });

  // The partitions of its largest topic that the broker leads.
  let led = $state<{ key: string; n: number } | null>(null);
  const ledKey = $derived(detail.kind === 'kafka' && top ? `${cluster}|${at}|${broker.id}|${top.topic}` : null);
  $effect(() => {
    const key = ledKey;
    if (!key) return;
    const [c, date, id, topic] = key.split('|');
    const stop = new AbortController();
    untrack(async () => {
      try {
        const read = await api.brokerReplicas(c, Number(id), { at: date === 'undefined' ? undefined : Number(date) }, stop.signal);
        // A partition whose role is not read makes the count unknown.
        const held = read.topics?.find((x) => x.topic === topic)?.replicas;
        led = !held?.length || held.some((r) => !r.role) ? null : { key, n: held.filter((r) => r.role === 'leader').length };
      } catch {
        // The line is not written.
      }
    });
    return () => stop.abort();
  });

  $effect(() => {
    onways([
      ...(points ? [{ href: href(`/c/${enc(cluster)}/alerts`, {}), name: tn('hbroker.side.points', points), testid: 'broker-health-points' }] : []),
      { href: ways.groups, name: !groups ? t('broker.toTopology') : groups.partial ? groupsWay(groups.total, true, { t, tn, num }) : groups.total ? tnk('pb.place.groups', groups.total, { n: num(groups.total) }) : t('mhealth.side.noGroup'), under: groups?.late ? [{ text: t('pb.place.late', { n: num(groups.late) }), tone: 'bad' as const }] : undefined, testid: 'broker-to-topology' },
    ]);
    return () => onways([]);
  });
  const operator = $derived(!!session.info?.super && at === undefined);
  const alerts = (extra: Record<string, string>) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });
  const alert = (metric: string) => alerts({ new: '1', metric, scope: 'broker', object: String(broker.id) });
  const alertOf = (metric: string) => (operator ? [{ href: alert(metric) }] : []);
  const machine = $derived(keep(`/c/${enc(cluster)}/m/${enc(broker.machine)}`, { pane: 'health' }));
</script>

{#snippet title(picto: Picto, words: string)}
  <h3><CurveIcon name={picto} size={18} />{words}</h3>
{/snippet}

{#snippet rows(list: [string, string, ('warn' | 'bad')?][])}
  {#if list.length}
    <dl>
      {#each list as [label, value, tone] (label)}<dt>{label}</dt><dd class={tone}>{#each breakable(measured(value)) as part, i (i)}{#if i}<wbr />{/if}{part}{/each}</dd>{/each}
    </dl>
  {/if}
{/snippet}

<div class="side" data-testid="broker-health-side">
  {#if detail.kind === 'kafka'}
    {@const times = facts.written?.times}
    {@const high = !!facts.written?.uneven}
    {@render title('broker', t('hbroker.side.kafka'))}
    {@render rows([
      [t('hbroker.side.against'), times === undefined ? t('hbroker.tooFew') : high ? t('hbroker.side.times', { n: Math.floor(times) }) : gapSaid(times), high ? 'warn' : undefined],
      ...(high && s?.uneven?.uneven_since ? [[t('hbroker.side.since'), s.uneven.uneven_before ? t('hbroker.side.moreThan', { d: seen }) : hour(s.uneven.uneven_since / 1000)] as [string, string]] : []),
      ...(facts.share === null ? [] : [[t('hbroker.side.ofCluster'), share(facts.share)] as [string, string]]),
      ...(s && known(s.written.own).length ? [[over, speed(Math.max(...known(s.written.own)))] as [string, string]] : []),
    ])}
    {@render rows(top ? [[t('hbroker.side.topic'), top.topic], [t('hbroker.side.ofDisk'), pct(top.share)], ...(led && led.key === ledKey ? [[t('hbroker.side.leadsThere'), tn('hbroker.side.ledThere', led.n)] as [string, string]] : [])] : [])}
    <Ways ways={[{ href: ways.replicas }, ...alertOf('broker.bytes_in')]} />
  {:else if disk}
    {@render title('disk', disk.name ?? t('mhealth.band.disk.one'))}
    {#if days && days.key === deckKey && disk.fullAt !== null}
      <svg viewBox="0 0 251 116" width="100%" aria-hidden="true">
        <Deck cells={days.cells} from={days.from} end={days.end} now={days.end} dates={[{ at: disk.fullAt, words: shortDate(disk.fullAt), level: 'bad' }]} warn={limits.warn} bad={limits.bad} />
      </svg>
    {/if}
    {#if disk.offline}<p class="bad" data-testid="broker-health-offline">{t('disks.offline')} · {t('disks.offlineBody')}</p>{/if}
    {@render rows([
      [t('mhealth.side.free'), disk.free === null || disk.size === null ? unknown() : t('mhealth.disk.freeOf', { free: bytes(disk.free), size: bytes(disk.size) })],
      ...(disk.takenDay !== null && disk.takenDay > 0.004 && disk.size !== null ? [[t('mhealth.side.taken'), `+${bytes(disk.takenDay * disk.size)}`] as [string, string]] : []),
      ...(disk.fullAt === null ? [] : [[t('hbroker.side.full'), fullDay(disk.fullAt)!, 'bad'] as [string, string, 'bad']]),
      ...(disk.replicas === null ? [] : [[t('hbroker.band.replicasRow'), num(disk.replicas)] as [string, string]]),
      ...(disk.led === null ? [] : [[t('hbroker.band.leadersRow'), num(disk.led)] as [string, string]]),
    ])}
    {#if disk.dir}<p class="path mono">{disk.dir}</p>{/if}
    {@const shared = (broker.log_dirs ?? []).filter((d) => d.same_disk)}
    {#if at === undefined && shared.length > 1 && shared.some((d) => d.dir === disk.dir)}
      <p class="muted" data-testid="disks-same">{t('disks.same', { names: shared.map((d) => d.dir.split('/').filter(Boolean).at(-1)).join(', ') })} {t('disks.sameWhy', { total: bytes(shared[0].total), free: bytes(shared[0].usable) })}</p>
    {/if}
    <Ways ways={[{ href: disk.dir && at === undefined && facts.disks.length > 1 ? ways.dir(disk.dir) : ways.replicas, testid: 'broker-health-replicas' }, ...alertOf('broker.disk_ratio')]} />
  {:else if detail.kind === 'replication'}
    {@const drawn = s ? most(s.isr) : null}
    {@const { peak } = facts.isr}
    {@const max = peak && peak.max >= (drawn?.v ?? 0) ? { v: peak.max, at: peak.at } : drawn}
    {@render title('copies', t('hbroker.band.replication'))}
    {@render rows([
      [t('hbroker.isr'), num(facts.isr.now), facts.isr.now ? 'bad' : undefined],
      ...(max && max.v > 0 ? [[over, t('hbroker.side.countAt', { n: num(max.v), when: endedAt(max.at / 1000, facts.now / 1000) }), 'bad'] as [string, string, 'bad']] : []),
      ...(facts.isr.back ? [[t('hbroker.side.during'), t('hbroker.side.minutes', { n: Math.max(1, Math.floor((facts.isr.back.to - facts.isr.back.from) / 60_000)) })] as [string, string]] : []),
      [t('hbroker.band.receives'), s && s.copiedNow !== null ? `≈ ${speed(s.copiedNow)}` : unknown()],
      [t('hbroker.band.sends'), s && s.servedNow !== null ? `≈ ${speed(s.servedNow)}` : unknown()],
    ])}
    <Ways ways={[{ href: machine, name: broker.machine }, ...alertOf('broker.out_of_isr')]} />
  {:else if detail.kind === 'leaders'}
    {@render title('crown', t('hbroker.band.leaders'))}
    {@render rows([
      [t('hbroker.band.leadersRow'), num(broker.leaders)],
      [t('hbroker.band.replicasRow'), num(broker.leaders + broker.followers)],
    ])}
    <Ways ways={[{ href: ways.replicas }]} />
  {:else if detail.kind === 'cpu'}
    {@const cpu = s ? most(s.cpu) : null}
    {@const cpuLabel = (ofMachine: boolean) => t(ofMachine ? 'hbroker.side.cpuOfMachine' : 'hbroker.side.cpuBroker')}
    {@const mem = s ? most(s.mem) : null}
    {@render title('cpu', t('mhealth.side.cpuTitle'))}
    {@render rows([
      [cpuLabel(now.cpu === undefined ? !!s?.cpuOfMachine : !!now.ofMachine), now.cpu === undefined ? unknown() : now.machine === undefined || now.ofMachine ? share(now.cpu) : `${share(now.cpu)} · ${t('hbroker.side.cpuMachine', { p: `${share(now.machine)}` })}`],
      ...(cpu ? [[`${cpuLabel(!!s?.cpuOfMachine)} · ${over}`, atTime(cpu.v, cpu.at), cpu.v >= LOAD_THRESHOLDS.bad ? 'bad' : undefined] as [string, string, 'bad'?]] : []),
      [t('hbroker.side.memory'), now.ram === undefined ? unknown() : share(now.ram)],
      ...(mem ? [[`${t('mhealth.side.memory')} · ${over}`, atTime(mem.v, mem.at)] as [string, string]] : []),
      ...(mean.cpu === null ? [] : [[t('hbroker.side.meanCpu'), share(mean.cpu)] as [string, string]]),
      ...(mean.ram === null ? [] : [[t('hbroker.side.meanMemory'), share(mean.ram)] as [string, string]]),
      [t('hbroker.side.limits'), t('hbroker.side.limitsValue', { warn: Math.round(LOAD_THRESHOLDS.warn * 100), bad: share(LOAD_THRESHOLDS.bad) })],
    ])}
    <Ways ways={[{ href: machine, name: broker.machine }, ...alertOf('broker.process_cpu')]} />
  {:else if detail.kind === 'lost'}
    {@render title('crown', t('hbroker.side.itsLeaders'))}
    {@render rows([
      ...(facts.lost?.since ? [[t('hbroker.side.goneAt'), sinceClock(facts.lost.since, facts.now), 'bad'] as [string, string, 'bad']] : []),
      [t('hbroker.isr'), num(facts.isr.now), facts.isr.now ? 'bad' : undefined],
    ])}
    <Ways ways={[{ href: ways.replicas }, { href: machine, name: broker.machine }]} />
  {:else if detail.kind === 'mute'}
    {@render title('stopwatch', t('hbroker.side.agent'))}
    {@render rows([
      [t('mhealth.side.lastReading'), facts.mute?.since ? sinceClock(facts.mute.since, facts.now) : unknown(), 'warn'],
      [t('hbroker.side.traffic'), t('hbroker.side.estimated')],
      [t('hbroker.side.leadersDisk'), t('hbroker.side.byKafka')],
    ])}
    <Ways ways={[{ href: alerts({}), name: t('mhealth.side.alertSilent') }]} />
  {:else}
    {@render title('broker', t('mhealth.side.known'))}
    {@render rows([
      [t('hbroker.side.traffic'), t('hbroker.side.estimated')],
      [t('hbroker.side.leadersDisk'), t('hbroker.side.byKafka')],
      [t('mhealth.side.processor'), t('mhealth.side.notCollected')],
      [t('mhealth.side.memory'), t('mhealth.side.notCollected')],
    ])}
    {#if session.info?.super}<Ways ways={[{ href: href('/settings', { section: 'clusters' }), name: t('hbroker.side.declare') }]} />{/if}
  {/if}
</div>

<style>
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t3);
  }
  dl {
    display: grid;
    /* The values keep room for a figure and its time, whatever the length of the label. */
    grid-template-columns: minmax(0, auto) minmax(7.5em, 1fr);
    gap: var(--s1) var(--s2);
    margin: 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
  p {
    margin: 0;
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
  .path {
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
