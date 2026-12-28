<script lang="ts">
  import WaysBox from '../../../components/frame/Ways.svelte';
  import type { Way } from '../../../lib/ways';
  // The detail of what is chosen on the Health of a host: a disk, the processor and the memory, a band, or what a silent or missing agent leaves.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import { untrack } from 'svelte';
  import Deck from '../../../components/group/draw/Deck.svelte';
  import { api } from '../../../lib/api';
  import type { AgentState } from '../../../lib/api/home';
  import { ruleLines } from '../../../lib/clusterRules.svelte';
  import { bytes, num, pct, shortDate, sinceClock } from '../../../lib/format';
  import { clusters } from '../../../lib/clusters.svelte';
  import { about as lasting, hour, hoursRead } from '../../../lib/groupSay';
  import { t, tn, tnk } from '../../../lib/i18n';
  import { hostDisk } from '../../../lib/limits';
  import { href } from '../../../lib/router.svelte';
  import type { Picto } from '../../../lib/pictos';
  import { session } from '../../../lib/session.svelte';
  import type { Cells, Facts } from './facts';
  import type { Detail } from './side';
  import { fullDay } from '../../../lib/fullDay';

  export interface Ways {
    map: string;
    points: { n: number; href: string };
    groups: string;
    replicas: (id: number) => string;
  }

  let { detail, facts, cluster, at, from, step, agent, cores, ram, ids, ways, about = $bindable([]) }: {
    detail: Detail;
    facts: Facts;
    cluster: string;
    at: number | undefined;
    /** The scale of time of the bands. */
    from: number;
    step: number;
    agent: AgentState | undefined;
    cores: number | null;
    ram: number | null;
    ids: number[];
    ways: Ways;
    about?: Way[];
  } = $props();

  const DAY = 86_400_000;
  const share = (v: number) => pct(v * 100);
  const speed = (v: number | null | undefined) => (v === null || v === undefined ? t('mhealth.disk.unknown') : t('mhealth.perSecond', { v: bytes(v) }));
  const known = (c: Cells) => c.filter((v): v is number => v !== null);
  const disk = $derived(detail.kind === 'disk' ? detail.disk : null);
  const rule = $derived(disk ? ruleLines(cluster, { kind: 'host_metric', metric: 'fs_used_ratio', object: `${facts.host}:${disk.path}`, brokers: ids }).find((r) => !r.vs) : undefined);
  const dates = $derived.by(() => {
    if (!disk) return [];
    const all = [disk.fullByDay, disk.fullByWeek].filter((v): v is number => v !== null);
    const first = Math.min(...all);
    return [...new Map(all.map((when) => [shortDate(when), when])).values()].map((when) => ({ at: when, words: shortDate(when), level: (when === first ? 'bad' : 'warn') as 'bad' | 'warn' }));
  });

  // The last 15 days of the disk, read once it is chosen.
  let days = $state.raw<{ key: string; from: number; end: number; cells: Cells } | null>(null);
  const deckKey = $derived(disk && at === undefined && dates.length ? `${cluster}|${facts.host}|fs_used_ratio|${disk.path}` : null);
  $effect(() => {
    const key = deckKey;
    if (!key) return;
    const stop = new AbortController();
    untrack(async () => {
      const [c, ...rest] = key.split('|');
      const end = Date.now();
      try {
        const g = await api.grid(c, 'host_metric', { keys: [rest.join('|')] }, end - 15 * DAY, end, 60, undefined, stop.signal);
        days = { key, from: g.from * 1000, end: (g.from + g.cols * g.step) * 1000, cells: g.rows[0]?.cells ?? [] };
      } catch {
        // Without its history the disk keeps its figures.
      }
    });
    return () => stop.abort();
  });

  // The consumer groups that read on the brokers of the host.
  let groups = $state<number | null>(null);
  const groupsKey = $derived(`${cluster}|${at}|${[...ids].sort((a, b) => a - b).join(',')}`);
  $effect(() => {
    const [c, date, list] = groupsKey.split('|');
    const stop = new AbortController();
    untrack(async () => {
      groups = null;
      try {
        const page = await api.groups(c, { broker: list, limit: 1, offset: 0, at: date === 'undefined' ? undefined : Number(date) }, stop.signal);
        groups = page.total;
      } catch {
        // The line is not written.
      }
    });
    return () => stop.abort();
  });

  // What holds whatever the choice, for the box at the bottom of the column.
  $effect(() => {
    about = [
      ...(groups ? [{ href: ways.groups, name: tnk('pb.place.groups', groups, { n: num(groups) }), testid: 'machine-health-groups' }] : []),
      ...(ways.points.n ? [{ href: ways.points.href, name: tn('mhealth.side.points', ways.points.n), icon: 'bell' as const }] : []),
    ];
  });

  // Over the period: the highest of a series, and when.
  const most = (cells: Cells) => {
    const all = known(cells);
    if (!all.length) return null;
    const v = Math.max(...all);
    return { v, at: from + (cells.indexOf(v) + 0.5) * step };
  };
  // The time measured: the period drawn, less in a cluster that has not been followed as long.
  const over = $derived(t('mhealth.side.most', { d: lasting(hoursRead({ from: from / 1000, cols: facts.cpu.cells.length, step: step / 1000 }, clusters.byId(cluster)?.history_from, at ?? Date.now()) * 3600) }));

  const alerts = (extra: Record<string, string>) => href(`/c/${encodeURIComponent(cluster)}/alerts`, { view: 'rules', ...extra });
  const operator = $derived(!!session.info?.super && at === undefined);
</script>

{#snippet title(picto: Picto, words: string)}
  <h3><CurveIcon name={picto} size={18} />{words}</h3>
{/snippet}

{#snippet rows(list: [string, string, ('warn' | 'bad')?][])}
  {#if list.length}
    <dl>
      {#each list as [label, value, tone] (label)}<dt>{label}</dt><dd class={tone}>{value}</dd>{/each}
    </dl>
  {/if}
{/snippet}

<div class="side" data-testid="machine-health-side">
  {#if disk}
    {@render title('disk', disk.name ?? t('mhealth.disk.system'))}
    {#if days && days.key === deckKey}
      <svg viewBox="0 0 251 116" width="100%" aria-hidden="true">
        <Deck cells={days.cells} from={days.from} end={days.end} now={days.end} {dates} warn={hostDisk.warn} bad={hostDisk.bad} />
      </svg>
    {/if}
    {@render rows([
      ...(disk.free !== null && disk.size !== null ? [[t('mhealth.side.free'), t('mhealth.disk.freeOf', { free: bytes(disk.free), size: bytes(disk.size) })] as [string, string]] : []),
      ...(disk.takenDay !== null && disk.takenDay > 0.004 && disk.size !== null ? [[t('mhealth.side.taken'), `+${bytes(disk.takenDay * disk.size)}`] as [string, string]] : []),
      ...(disk.fullByDay !== null ? [[t('mhealth.side.full24'), fullDay(disk.fullByDay)!, dates[0]?.at === disk.fullByDay && dates[0].level === 'bad' ? 'bad' : 'warn'] as [string, string, 'warn' | 'bad']] : []),
      ...(disk.fullByWeek !== null ? [[t('mhealth.side.full7'), fullDay(disk.fullByWeek)!, disk.fullByDay === null || disk.fullByWeek <= disk.fullByDay ? 'bad' : 'warn'] as [string, string, 'warn' | 'bad']] : []),
      ...(rule ? [[t('mhealth.side.yourRule'), t('mhealth.side.ruleFor', { op: rule.op, p: share(rule.value), n: Math.round(rule.for / 60_000) })] as [string, string]] : []),
    ])}
    <WaysBox ways={[...(disk.level && disk.level !== 'ok' && disk.brokers.length ? [{ href: ways.replicas(disk.brokers[0]), name: t('mhealth.side.biggestTopics') }] : []), ...(rule ? [{ href: alerts({}), name: t('mhealth.side.editRule') }] : operator ? [{ href: alerts({ new: '1', metric: 'host.fs_used_ratio', scope: 'host', object: `${facts.host}:${disk.path}` }) }] : [])]} />
  {:else if detail.kind === 'cpu'}
    {@const cpu = most(facts.cpu.cells)}
    {@const mem = most(facts.mem.cells)}
    {@render title('cpu', t('mhealth.side.cpuTitle'))}
    {@render rows([
      [t('mhealth.side.processor'), facts.cpu.now === null ? t('mhealth.disk.unknown') : share(facts.cpu.now)],
      ...(cpu ? [[over, t('mhealth.side.atTime', { p: share(cpu.v), time: hour(cpu.at / 1000) }), facts.hot ? 'bad' : undefined] as [string, string, 'bad'?]] : []),
      ...(cores === null ? [] : [[t('mhealth.side.cores'), num(cores)] as [string, string]]),
    ])}
    {@render rows([
      [t('mhealth.side.memory'), facts.mem.now === null ? t('mhealth.disk.unknown') : ram === null ? share(facts.mem.now) : t('mhealth.side.memoryOf', { p: share(facts.mem.now), size: bytes(ram) })],
      ...(mem ? [[over, share(mem.v)] as [string, string]] : []),
    ])}
    <WaysBox ways={operator ? [{ href: alerts({ new: '1', metric: 'host.cpu_busy', scope: 'host', object: facts.host }) }] : []} />
  {:else if detail.kind === 'band'}
    {#if detail.band === 'kafka'}
      {@render title('broker', t('mhealth.band.kafka'))}
      {@render rows(facts.brokers.map((b) => [`broker ${b.id}`, `${speed(b.nowIn)} · ${speed(b.nowOut)}`]))}
    {:else if detail.band === 'io'}
      {@render title('disk-write', tn('mhealth.band.disk', facts.devices.length))}
      {@render rows([[t('mhealth.band.written'), speed(facts.written.at(-1))], [t('mhealth.band.read'), speed(facts.read.at(-1))]])}
    {:else}
      {@render title('net-in', t('mhealth.band.network'))}
      {@render rows([[t('mhealth.band.received'), speed(facts.received.at(-1))], [t('mhealth.band.sent'), speed(facts.sent.at(-1))]])}
    {/if}
  {:else if detail.kind === 'mute'}
    {@render title('stopwatch', t('mhealth.side.agentTitle'))}
    {@render rows([
      ...(facts.mute?.since ? [[t('mhealth.side.lastReading'), sinceClock(facts.mute.since, facts.now), 'warn'] as [string, string, 'warn']] : []),
      ...(agent?.error ? [[t('mhealth.side.reason'), agent.error, 'warn'] as [string, string, 'warn']] : []),
      ...(agent?.address ? [[t('mhealth.side.address'), agent.address.replace(/^https?:\/\//, '')] as [string, string]] : []),
      [t('mhealth.side.disks'), t('mhealth.side.byBrokers')],
    ])}
    <WaysBox ways={[{ href: alerts({}), name: t('mhealth.side.alertSilent') }]} />
  {:else}
    {@render title('machine', t('mhealth.side.known'))}
    {@render rows([
      [t('mhealth.side.disks'), t('mhealth.side.byBrokers')],
      [t('mhealth.side.kafkaRate'), t('mhealth.side.byBroker')],
      [t('mhealth.side.processor'), t('mhealth.side.notCollected')],
      [t('mhealth.side.memory'), t('mhealth.side.notCollected')],
      [t('mhealth.side.network'), t('mhealth.side.notCollected')],
    ])}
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
    grid-template-columns: auto 1fr;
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
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
