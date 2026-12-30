<script lang="ts">
  // The right column of the map: the broker, the machine or the rack chosen on it, what its stop would cost, and the ways out.
  import Around from '../../../components/frame/Around.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { PILLS } from '../../../lib/around';
  import { api } from '../../../lib/api';
  import type { Exposure, Scope } from '../../../lib/api/home';
  import { bytes, pct } from '../../../lib/format';
  import { count, DASH, endedAt, hour, when } from '../../../lib/groupSay';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { formatSim } from '../../../lib/reading.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import type { Read } from '../board/address';
  import { type BrokerFact, type Facts, type MachineFact } from '../board/facts';
  import { lossLines, unreadIn } from '../board/loss';
  import Loss from '../board/Loss.svelte';
  import type { BoardReading } from '../board/read.svelte';
  import { cpuNow, latest, messagesNow } from '../board/tiles';
  import type { PlaceProps } from '../screen';
  import { topicsHit } from './sim';
  import type { Writes } from '../../../lib/api/writes';
  import { writeRows } from '../../../lib/writes/said';
  import { atLeast, cpuSaid, diskSaid, floorSign, floorOf, rateOf, unreadOf } from './top';
  import { machineWhy, readWhy } from './why';

  interface Props { read: Read; facts: Facts; board: BoardReading; unit: 'bytes' | 'msgs'; axis?: string; writes?: Writes | null; keep: PlaceProps['keep']; base: string; at?: number; ready?: string | null; onready?: (machine: string) => void; extra?: import('../../../lib/ways').Way[]; onclose?: () => void }
  let { read, facts, board, unit, axis, writes = null, keep, base, at = Number(router.query.get('at')) || undefined, ready = null, onready, extra, onclose }: Props = $props();

  type Row = { label: string; value: string; tone?: 'warn' | 'bad'; whole?: boolean; title?: string };
  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const part = (v: number | null | undefined) => (v === null || v === undefined ? DASH : pct(v * 100));
  const tone = (v: 'warn' | 'bad' | '') => v || undefined;

  const broker = $derived(read.kind === 'broker' ? facts.brokers.find((b) => String(b.id) === read.name) : undefined);
  const place = $derived<MachineFact | undefined>(read.kind === 'machine' ? facts.machines.find((m) => m.name === read.name) : read.kind === 'rack' ? facts.racks.find((r) => r.name === read.name) : undefined);
  const members = $derived(broker ? [broker] : (place?.brokers ?? []));
  const lost = $derived(broker ? broker.lost : !!place?.lost);

  // What is written and read by these brokers, in the unit of the screen; a dash when none says it.
  const rates = (of: BrokerFact[]) => {
    let unread = 0;
    const said = (['in', 'out'] as const).map((way) => {
      let v: string | null, missing: number, floor: number;
      if (unit === 'msgs') {
        const all = of.flatMap((b) => latest(board.grids?.rates, `${b.id}|messages_${way}`) ?? []);
        v = all.length ? count(all.reduce((a, x) => a + x, 0)) : null;
        floor = missing = of.length - all.length;
      } else {
        const sum = rateOf(of, `bytes_${way}`);
        v = sum && bytes(sum.v);
        missing = unreadOf(of, `bytes_${way}`);
        floor = floorOf(of, `bytes_${way}`);
      }
      if (v === null) return DASH;
      unread = Math.max(unread, missing);
      return atLeast(v, floor, words.t);
    }).join(', ');
    return unread ? `${said}, ${tnk('pb.brokersUnread', unread, { n: count(unread) })}` : said;
  };
  const heldWith = (used: string, share: number | null) => (share === null ? used : `${used}, ${part(share)}`);
  const said = (key: Key | undefined) => (key ? t(key) : undefined);
  const readTitle = (of: BrokerFact[]) => {
    if (unit === 'msgs') return undefined;
    const missing = of.find((b) => !b.cells.bytes_out);
    return said(readWhy(facts.why?.bytes_out, missing ? null : 0, of.some((b) => b.cells.bytes_out?.estimated)));
  };
  const cpuOf = (b: BrokerFact) => cpuNow(b, board.grids);
  /** What follows « depuis »: a broker may be lost, or silent, for days. */
  const ago = (ms: number) => when(ms / 1000, (at ?? Date.now()) / 1000);
  const late = $derived(members.reduce((x, b) => x + b.map.out_of_isr, 0));
  const lateRow = $derived<Row[]>(late ? [{ label: t('pb.side.late'), value: count(late), tone: 'bad' }] : []);
  const leadersRow = $derived<Row>({ label: t('pb.side.leaders'), value: `${count(members.reduce((x, b) => x + b.map.leaders, 0))} / ${count(members.reduce((x, b) => x + b.map.replicas, 0))}` });

  const brokerRows = (b: BrokerFact): Row[] => {
    const where: Row[] = [{ label: t('pb.side.rack'), value: b.rack || DASH }, { label: t('pb.side.machine'), value: b.machine }];
    if (b.lost) {
      const since = b.lot?.lost_since;
      const led = b.map.led_before;
      return [...where,
        { label: t('pb.side.state'), value: since === undefined ? t(b.map.fenced ? 'pb.tile.fenced' : 'pb.tile.lost') : `${t(b.map.fenced ? 'pb.tile.fenced' : 'pb.tile.lost')} ${t('pb.tile.since', { time: ago(since) })}`, whole: true, tone: b.map.fenced ? 'warn' : 'bad' },
        { label: t('pb.side.replicas'), value: count(b.map.replicas) },
        ...(led === undefined ? [] : [{ label: t('pb.side.led'), value: t('pb.side.gone', { n: count(led) }) }]),
      ];
    }
    const dirs = (b.map.dirs ?? []).filter((d) => d.total > 0 && !d.offline);
    const worst = dirs.length > 1 ? [...dirs].sort((x, y) => y.used / y.total - x.used / x.total)[0] : undefined;
    const held = diskSaid([b], words.t);
    const disk = worst ? `${worst.dir.split('/').filter(Boolean).at(-1) ?? worst.dir}, ${part(worst.used / worst.total)}` : held ? heldWith(held.used, held.share === null ? null : (b.cells.disk?.value ?? held.share)) : DASH;
    return [...where,
      { label: t('pb.side.rates'), value: rates([b]), whole: true, tone: b.cells.bytes_in?.uneven || b.cells.bytes_out?.uneven ? 'warn' : undefined, title: readTitle([b]) },
      { label: t('pb.side.disk'), value: disk, tone: tone(b.disk) },
      leadersRow,
      { label: t('pb.side.cpu'), value: part(cpuOf(b)), title: cpuSaid(b, words.t) ?? said(machineWhy(facts.why?.cpu, cpuOf(b))) },
      ...lateRow,
    ];
  };
  const placeRows = (p: MachineFact): Row[] => {
    const head: Row[] = read.kind === 'machine'
      ? [{ label: t('pb.side.rack'), value: p.rack || DASH }]
      : [{ label: t('pb.side.machines'), value: count((p as Facts['racks'][number]).machines.length) }];
    // The box of the links names the brokers, up to a few of them.
    if (p.brokers.length > PILLS) head.push({ label: t('pb.side.brokers'), value: count(p.brokers.length) });
    if (p.lost) return [...head, { label: t('pb.side.state'), value: t('pb.tile.lost'), tone: 'bad' }, { label: t('pb.side.replicas'), value: count(p.brokers.reduce((x, b) => x + b.map.replicas, 0)) }];
    const present = p.brokers.filter((b) => !b.lost);
    const held = diskSaid(present, words.t);
    const memory = read.kind === 'machine' ? board.grids?.memory?.rows.find((r) => r.key === `${p.name}|memory_used_ratio|`)?.now : undefined;
    return [...head,
      { label: t('pb.side.rates'), value: rates(present), whole: true, title: readTitle(present) },
      { label: t('pb.side.disk'), value: held ? heldWith(held.used, held.share) : DASH, tone: tone(p.disk) },
      leadersRow,
      ...(read.kind === 'machine' ? [{ label: t('pb.side.cpu'), value: floorSign(p, 'cpu') + part(p.cells.cpu?.value), title: said(machineWhy(facts.why?.cpu, p.cells.cpu?.value)) }, { label: t('pb.side.memory'), value: part(memory), title: said(machineWhy(facts.why?.ram, memory)) }] : []),
      ...lateRow,
    ];
  };

  // What the tile marks without a word.
  const notes = $derived(!broker ? [] : [
    broker.map.fenced ? t('pb.tile.fencedWhy') : '',
    broker.map.quorum_leader ? t('pb.legend.controller') : broker.map.voter ? t('pb.side.voter') : '',
    broker.map.stale_since !== undefined ? t('pb.side.silentSince', { time: ago(broker.map.stale_since) }) : '',
    broker.stale && broker.map.values_at !== undefined ? t('pb.tile.readAt', { when: endedAt(broker.map.values_at / 1000, (at ?? Date.now()) / 1000) }) : '',
    broker.lot?.agent?.state !== 'down' ? '' : broker.lot.agent.since === undefined ? t('pb.tile.mute') : t('pb.side.muteSince', { time: ago(broker.lot.agent.since) }),
    broker.map.odd?.length ? t('pb.side.odd') : '',
  ].filter(Boolean));

  const exposure = $derived(
    at !== undefined ? undefined : broker ? board.exposure?.brokers.find((e) => e.name === read.name) : board.exposure?.[read.kind === 'rack' ? 'racks' : 'machines'].find((e) => e.name === read.name),
  );
  const scope = $derived(read.kind as Scope);
  // The topics that the stop of this object would take offline or make read only: its own exposure, not the count of the cluster.
  const cluster = $derived(decodeURIComponent(base.split('/')[2] ?? ''));
  let own = $state.raw<{ key: string; e: Exposure } | null>(null);
  const key = $derived(`${cluster}|${read.kind}|${read.name}|${at ?? ''}`);
  $effect(() => {
    const [k, c, s, name, when, gone] = [key, cluster, scope, read.name, at, lost];
    // The effect of a stop is an advice of now.
    if (gone || when !== undefined) return;
    const ctrl = new AbortController();
    const ask = () => api.exposure(c, s, name, undefined, ctrl.signal).then((e) => (own = { key: k, e }), () => void (ctrl.signal.aborted || (own = null)));
    void ask();
    const timer = setInterval(ask, 60_000);
    return () => (ctrl.abort(), clearInterval(timer));
  });
  const hit = $derived(at === undefined && !board.lost && own?.key === key ? topicsHit(own.e) : null);
  const lines = $derived([
    ...lossLines({ scope, e: exposure, exposed: 0, unread: unreadIn(facts.brokers, exposure, members.map((b) => b.id)), words }),
    ...(hit ? [{ id: 'exposed' as const, tone: 'warn' as const, text: tnk(`pb.loss.hit.${scope}`, hit.n, { n: hit.text }) }] : []),
  ]);

  const ids = $derived(members.map((b) => b.id));
  // A lost broker has its history to show, that the box does not lead to.
  const links = $derived(broker?.lost ? [{ href: keep(`${base}/b/${read.name}`, { tab: 'activity' }), testid: 'board-open-history' }] : []);
  const hosts = $derived(members.map((b) => b.machine));
  const target = $derived(broker ? { kind: 'broker' as const, ids, ...(axis === 'write' ? { write: { copies: true } } : {}) } : { kind: read.kind === 'rack' ? ('rack' as const) : ('machine' as const), name: read.name, ids, hosts });
  const actions = $derived(lost ? [] : [
    { text: t('pb.side.simulate'), testid: 'board-simulate', onclick: () => router.set({ sim: formatSim({ scope, name: read.name }) }, false) },
    // Asked of the present only.
    ...(read.kind === 'machine' && onready && at === undefined ? [{ text: t('pb.side.restart'), testid: `ready-machine-${read.name}`, pressed: ready === read.name, onclick: () => onready(read.name) }] : []),
  ]);
</script>

{#snippet box()}
  <Around {cluster} {target} {keep} {at} {extra} testids={{ selfTestid: 'board-open', replicasTestid: 'board-open-replicas', healthTestid: 'board-open-health', groupsTestid: 'board-open-groups' }} />
{/snippet}

{#if broker || place}
  <ObjectDetail
    around={box}
    icon={broker ? 'broker' : read.kind === 'rack' ? 'rack' : 'host'}
    title={broker ? t('pb.tile.name', { id: broker.id }) : read.kind === 'rack' && !read.name.startsWith('rack') ? t('pb.rack', { name: read.name }) : read.name}
    titleTestid="board-chosen"
    sub={notes.length ? notes.join(', ') : undefined}
    rows={[...(axis === 'write' && writes && !lost ? writeRows(writes, ids, words) : []), ...(broker ? brokerRows(broker) : placeRows(place!))]}
    {links}
    {actions}
    {onclose}
  >
    {#snippet below()}
      {#if !lost}<Loss {lines} />{/if}
    {/snippet}
  </ObjectDetail>
{/if}
