<script lang="ts">
  // The room: the racks, their machines and their brokers, each rack saying what its stop would cost, and the legend.
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import type { DiskItem } from '../../../lib/api/health';
  import type { Exposures } from '../../../lib/api/home';
  import { canStop, staleIn, type CanStop } from './loss';
  import { bytes, pct } from '../../../lib/format';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { count } from '../../../lib/groupSay';
  import { rackTint, TINTS } from '../../../lib/groupDraw';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { nextSaid } from '../../../lib/again.svelte';
  import { tip } from '../../../lib/tip';
  import { airMachine, machineRoom, type MachineRoom, wholeMachine } from '../machine/disks';
  import type { Snippet } from 'svelte';
  import { diskSpace, total, type Facts } from './facts';
  import { floorOf, floorSign, rateOf, shareIn } from '../map/top';
  import type { BoardAxis, Read } from './address';
  import { filterRacks, isBig, plan, type Box } from './plan';
  import type { BoardGrids } from './read.svelte';
  import Tank from './Tank.svelte';
  import Tile from './Tile.svelte';
  import WriteDefs from './WriteDefs.svelte';
  import WriteWaits from './WriteWaits.svelte';
  import { scaleOfWrites, weightedMean, wires, writeDraw } from './writeDraw';
  import type { Writes } from '../../../lib/api/writes';
  import { duration } from '../../../lib/writes/said';
  import { cpuPeak, diskGrowth, latest, littleRoom, pairOf, squareRoom, squares, tileData, toneOf } from './tiles';

  interface Props { facts: Facts; /** The present of the view (ms). */ now: number; grids: BoardGrids | null; exposure: Exposures | null; unit: 'bytes' | 'msgs'; axis: BoardAxis; disks: DiskItem[] | null; win: string; q: string; width: number; height: number; chosen: Read | null; /** The chosen rack or machine that a second click shows alone. */ open?: Read | null; lit?: Set<number> | null; stopped?: Set<number> | null; verdict?: number; /** The answer of the route writes, for the axis Write. */ writes?: Writes | null; onchoose: (read: Read) => void; only?: string; machine?: string; agent?: string; inside?: Snippet<[MachineRoom]>; under?: Snippet<[(Box & { id: number })[]]> }
  let { facts, now: present, grids, exposure, unit, axis, disks, win, q, width, height, chosen, open = null, lit = null, stopped = null, verdict, writes = null, onchoose, only, machine, agent, inside, under }: Props = $props();

  const LEGEND = 30;
  const shape = $derived(facts.racks.map((r) => ({ name: r.name, machines: r.machines.map((m) => ({ name: m.name, brokers: m.brokers.map((b) => b.id) })) })));
  // The page of a rack draws it alone; its share and its colour stay those it has in the room.
  const shown = $derived(only === undefined ? filterRacks(shape, q) : shape.filter((r) => r.name === only).map((r) => (machine === undefined ? r : { ...r, machines: r.machines.filter((m) => m.name === machine) })));
  const crowd = $derived(only === undefined && facts.brokers.length > 14);
  const frame = $derived({ width, top: crowd ? 42 : 14, bottom: height - LEGEND });
  // The page of a rack keeps the foot of each tile for its topics, where the tiles stay large enough.
  const BELOW = 122;
  const footed = $derived(under === undefined ? null : plan(shown, { ...frame, under: BELOW }));
  const listed = $derived(footed !== null && footed.every((r) => r.machines.every((m) => m.tiles.every((x) => x.w >= 150 && x.h - BELOW >= 210))));
  // The page of a machine gives part of it to the disks and to « the machine ».
  const near = $derived(machine !== undefined && shown[0]?.machines[0] ? airMachine(shown[0].name, shown[0].machines[0], frame) : null);
  const filled = $derived(near || machine === undefined || !shown[0]?.machines[0] ? null : wholeMachine(shown[0].name, shown[0].machines[0], frame));
  const planned = $derived(near ? [near.rack] : filled ? [filled] : listed ? footed! : plan(shown, frame));
  const room = $derived(near ? near.room : machine !== undefined && planned[0]?.machines[0] ? machineRoom(planned[0].machines[0]) : null);
  const places = $derived(
    room ? [{ ...planned[0], machines: [{ ...planned[0].machines[0], tiles: room.tiles }] }]
    : listed ? planned.map((r) => ({ ...r, machines: r.machines.map((m) => ({ ...m, tiles: m.tiles.map((x) => ({ ...x, h: x.h - BELOW })) })) }))
    : planned,
  );
  // The head of a machine on the page of its rack: what it uses, what is measured only.
  const uses = (name: string) => {
    const m = facts.machines.find((x) => x.name === name)!;
    const space = diskSpace(m.brokers);
    const cpu = m.cells.cpu?.value, memory = memoryOf(name);
    return [cpu === undefined ? '' : t('pb.machine.cpu', { p: floorSign(m, 'cpu') + pct(cpu * 100) }), memory === null ? '' : t('pb.memory', { p: pct(memory * 100) }), space && !space.missing ? t('pb.machine.disk', { p: pct((space.used / space.total) * 100) }) : ''].filter(Boolean).join(', ');
  };
  const rackOf = $derived(new Map(facts.racks.map((r) => [r.name, r])));
  const brokerOf = $derived(new Map(facts.brokers.map((b) => [b.id, b])));
  const shownCount = $derived(shown.reduce((x, r) => x + r.machines.reduce((y, m) => y + m.brokers.length, 0), 0));
  const hidden = $derived(facts.racks.length - shown.length);
  const machineCount = $derived(facts.machines.length);
  const severalMachines = $derived(facts.racks.some((r) => r.machines.length > 1));
  const names = $derived(facts.racks.map((r) => r.name));
  const live = $derived(facts.brokers.filter((b) => !b.lost));
  const all = $derived(total(live, 'bytes_in'));
  const cellsOf = (key: string) => grids?.rates?.rows.find((r) => r.key === key)?.cells ?? [];
  // In messages, the waves are those of the messages; the rest of a tile does not change.
  const data = $derived(new Map(facts.brokers.map((b) => [b.id, { ...tileData(b, grids), ...(unit === 'msgs' ? { up: cellsOf(`${b.id}|messages_in`), down: cellsOf(`${b.id}|messages_out`) } : {}) }])));
  const mostIn = $derived(Math.max(1, ...live.map((b) => b.cells.bytes_in?.value ?? 0)));
  const memoryOf = (machine: string) => grids?.memory?.rows.find((x) => x.key === `${machine}|memory_used_ratio|`)?.now ?? null;
  const growthOf = (id: number, total: number) => diskGrowth(disks?.find((d) => d.scope === 'broker' && d.name === String(id))?.taken_day, total);
  const most = $derived(Math.max(1, ...[...data.values()].flatMap((d) => [...d.up, ...d.down].filter((v): v is number => v !== null))));
  const period = $derived(t(`pb.win.${win}` as Key));
  const paired = $derived(axis === 'replication' ? axis : null);
  const pairs = $derived(new Map(facts.brokers.map((b) => [b.id, paired ? pairOf(b.id, b.cells.copied_in?.value, grids) : ([null, null] as [number | null, number | null])])));
  const pairMost = $derived(Math.max(1, ...live.flatMap((b) => pairs.get(b.id)!.map((v) => v ?? 0))));
  // What a broker is of the whole: its leaders, the copies it sends, the requests it takes.
  const weigh = (b: (typeof facts.brokers)[number]) => (axis === 'leaders' ? b.map.leaders : axis === 'replication' ? pairs.get(b.id)![0] : null);
  const sumOf = (vs: (number | null)[]) => (vs.every((v) => v === null) ? null : vs.reduce<number>((x, v) => x + (v ?? 0), 0));
  const whole = $derived(sumOf(live.map(weigh)));
  const mostReplicas = $derived(Math.max(1, ...live.map((b) => b.map.replicas)));
  // How many replicas a square stands for; 0 when the small tiles show a vessel instead.
  const each = $derived.by(() => {
    const all = places.flatMap((r) => r.machines.flatMap((m) => m.tiles.map((x) => {
      const room = isBig(x) ? squareRoom(x) : littleRoom(x);
      const n = squares(room.w, room.h, { replicas: 0, leaders: 0, late: 0 }, mostReplicas).each;
      return !isBig(x) && n > 12 ? 0 : n;
    })));
    return all.includes(0) ? 0 : Math.max(1, ...all);
  });
  // The axis Write: the answer of the route by broker, the scale of every column, and the mean of a rack or of a machine.
  const writeOf = $derived(new Map((writes?.brokers ?? []).map((b) => [b.id, b])));
  const writeScale = $derived(scaleOfWrites(writes?.brokers));
  const drawOf = (id: number) => (axis === 'write' ? writeDraw(writeOf.get(id), writes, writeScale, { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) }) : undefined);
  const meanSaid = (ids: number[]) => { const m = duration(weightedMean(ids.map((id) => writeOf.get(id)))); return m ? t('wr.rack.mean' as Key, { ms: m }) : undefined; };
  const spots = $derived(axis === 'write' ? places.flatMap((r) => r.machines.flatMap((m) => m.tiles)) : []);
  const part = (v: number | null) => (v === null ? '–' : pct(v * 100));
  // The value of the axis, as a small tile and the head of its machine say it.
  const littleOf = (b: (typeof facts.brokers)[number]) => {
    if (axis === 'disk') return part(data.get(b.id)!.disk);
    if (axis === 'load') return part(data.get(b.id)!.cpu);
    if (axis === 'leaders') return count(b.map.leaders);
    if (axis === 'replication') { const v = pairs.get(b.id)![0]; return v === null ? '–' : bytes(v); }
    if (axis === 'write') return duration(writeOf.get(b.id)?.mean_ms) ?? '–';
    if (unit === 'msgs') { const v = msgsOf(b.id, 'in'); return v === null ? '–' : count(v); }
    return b.cells.bytes_in ? `${floorSign(b, 'bytes_in')}${bytes(b.cells.bytes_in.value)}` : '–';
  };
  const msgsOf = (id: number, way: 'in' | 'out') => latest(grids?.rates, `${id}|messages_${way}`);
  const big = $derived(places.some((r) => r.machines.some((m) => m.tiles.some(isBig))));
  const now = $derived(places.some((r) => r.machines.some((m) => m.tiles.some((x) => x.w < 56))));

  const picked = (kind: Read['kind'], name: string) => chosen?.kind === kind && chosen.name === name;
  const opens = (kind: Read['kind'], name: string) => open?.kind === kind && open.name === name;
  const hinted = (kind: Read['kind'], name: string, words: string) => (opens(kind, name) ? `${words}\n${t('again.again', { name })}` : words);
  const press = (read: Read) => (e: KeyboardEvent) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onchoose(read));
  // A cluster without racks is one column, with no name and no rack to pick.
  const title = (name: string) => (!name || name.startsWith('rack') ? name : t('pb.rack', { name }));
  // A rate of a head says its gesture: what it sums is what is produced into these brokers.
  const said = (v: string) => t('pb.producedSaid', { v });
  const right = (name: string) => {
    const brokers = rackOf.get(name)!.brokers.filter((b) => !b.lost);
    // A sum short of a broker is « at least », and has no part of the cluster.
    const atLeast = (v: string, missing: number) => `${v}, ${tnk('pb.brokersUnread', missing, { n: count(missing) })}`;
    const least = (v: string) => t('pb.atLeast', { v });
    if (axis === 'disk') {
      const space = diskSpace(brokers);
      const missing = space?.missing ?? 0;
      const held = space ? t('pb.tile.held', { v: bytes(space.used), total: bytes(space.total) }) : undefined;
      return held && missing ? atLeast(least(held), missing) : held;
    }
    if (axis === 'load') return tnk('pb.brokers', brokers.length, { n: count(brokers.length) });
    if (axis === 'leaders') {
      const n = brokers.reduce((x, b) => x + b.map.leaders, 0);
      return tnk('pb.leaders', n, { n: count(n) });
    }
    if (axis === 'write') return meanSaid(brokers.map((b) => b.id));
    if (paired) {
      const got = sumOf(brokers.flatMap((b) => pairs.get(b.id)![1]));
      return got === null ? undefined : t('pb.receives', { v: bytes(got) });
    }
    if (unit === 'msgs') {
      const sum = (ids: number[]) => ids.flatMap((id) => msgsOf(id, 'in') ?? []);
      const mine = sum(brokers.map((b) => b.id)), whole = sum(live.map((b) => b.id)).reduce((x, v) => x + v, 0);
      const v = mine.reduce((x, n) => x + n, 0);
      if (mine.length && mine.length < brokers.length) return atLeast(said(least(t('pb.msgRate', { v: count(v) }))), brokers.length - mine.length);
      if (mine.length && live.some((b) => msgsOf(b.id, 'in') === null)) return said(t('pb.msgRate', { v: count(v) }));
      return mine.length ? `${said(t('pb.msgRate', { v: count(v) }))}, ${pct((v / (whole || 1)) * 100)}` : undefined;
    }
    const sum = rateOf(brokers, 'bytes_in');
    if (!sum) return undefined;
    const rate = t('pb.rate', { v: bytes(sum.v) });
    if (sum.floor) return sum.unread ? atLeast(said(least(rate)), sum.unread) : said(least(rate));
    // No part of a cluster whose sum is a floor.
    return floorOf(live, 'bytes_in') ? said(rate) : `${said(rate)}, ${pct((sum.v / (all || 1)) * 100)}`;
  };
  // What the stop of a rack or of a machine would add to what is lost already.
  const loss = (scope: 'racks' | 'machines', name: string): [CanStop, string] | null => {
    const e = exposure?.[scope].find((r) => r.name === name);
    if (!e) return null;
    if (e.offline_added) return ['no', tnk('pb.stop.offline', e.offline_added, { n: count(e.offline_added) })];
    if (e.under_min_isr_added) return ['no', tnk('pb.stop.readOnly', e.under_min_isr_added, { n: count(e.under_min_isr_added) })];
    const stop = canStop(e, staleIn(facts.brokers, e.brokers));
    if (stop !== 'yes') return [stop, t(stop === 'no' ? 'pb.stop.quorum' : 'pb.stop.unknown')];
    return [stop, e.offline_before ? tnk('pb.stop.noMore', e.offline_before, { n: count(e.offline_before) }) : t('pb.stop.safe')];
  };
  const fits = (s: string, w: number) => fitMiddle(s, w, '600 13px sans-serif');

  // Drawn once; each rack and each machine draws those that cross its frame.
  const wired = $derived(axis === 'write' ? wires(spots, writes?.brokers ?? []) : []);
  const warnPct = $derived(Math.round(facts.objective * 100));
  const legend = $derived.by(() => {
    type Kind = 'high' | 'full' | 'held' | 'lead' | 'follow' | 'late' | 'copy' | 'step-queue' | 'step-leader' | 'step-copies' | 'step-reply' | 'full-step' | 'wire' | 'in' | 'out' | 'hot' | 'lost' | 'disk' | 'limit' | 'net-in' | 'crown' | 'cpu' | 'mem' | 'brain';
    const items: { kind: Kind; text: string }[] = [];
    if (axis === 'flow') items.push({ kind: 'in', text: now ? t('pb.legend.inNow') : t('pb.legend.in', { d: period }) }, { kind: 'out', text: now ? t('pb.legend.outNow') : t('pb.legend.out', { d: period }) }, { kind: 'hot', text: t('pb.legend.hot') });
    if (axis === 'disk' && machine === undefined) items.push({ kind: 'held', text: t('pb.legend.held') }, ...(big ? [{ kind: 'limit' as const, text: t('pb.legend.limits', { warn: warnPct }) }] : [{ kind: 'high' as const, text: t('pb.legend.high', { warn: warnPct }) }, { kind: 'full' as const, text: t('pb.legend.full') }]));
    if (axis === 'load') items.push({ kind: 'cpu', text: t('pb.legend.cpu') }, { kind: 'mem', text: t('pb.legend.memory') });
    if (axis === 'leaders') {
      items.push({ kind: 'lead', text: t('pb.legend.lead') }, { kind: 'follow', text: each === 0 ? t('pb.legend.followAll') : each > 1 ? tnk('pb.legend.followEach', each, { n: count(each) }) : t('pb.legend.follow') });
      if (facts.brokers.some((b) => b.map.out_of_isr > 0)) items.push({ kind: 'late', text: t('pb.legend.late') });
      items.push({ kind: 'hot', text: t('pb.legend.hot') });
    }
    if (axis === 'replication') items.push({ kind: 'copy', text: t('pb.legend.copies') });
    if (axis === 'write') {
      items.push({ kind: 'step-queue', text: t('wr.step.queue') }, { kind: 'step-leader', text: t('wr.step.leader') }, { kind: 'step-copies', text: t('wr.step.copies') }, { kind: 'step-reply', text: t('wr.step.response') }, { kind: 'full-step', text: t('wr.legend.full' as Key, { ms: duration(writeScale) ?? '' }) });
      if (wired.length) items.push({ kind: 'wire', text: t('wr.legend.waits' as Key) });
    }
    
    if (facts.brokers.some((b) => b.lost)) items.push({ kind: 'lost', text: t('pb.tile.lost') });
    if (big) {
      if (axis !== 'flow') items.push({ kind: 'net-in', text: t('pb.legend.made') });
      if (machine !== undefined) items.push({ kind: 'held', text: t('pb.legend.held') }, { kind: 'limit', text: t('pb.legend.limits', { warn: warnPct }) });
      else if (axis !== 'disk') items.push({ kind: 'disk', text: t('pb.legend.disk') });
      if (axis !== 'leaders') items.push({ kind: 'crown', text: t('pb.legend.leaders') });
      if (axis !== 'load' && axis !== 'write') items.push({ kind: 'cpu', text: t('pb.legend.cpu') });
    }
    items.push({ kind: 'brain', text: t('pb.legend.controller') });
    // Closer together before an item is left out. The measure of a text is an estimate: a margin stays on the right.
    const spread = (gap: number) => {
      let x = 14;
      return items.map((it) => {
        const at = x;
        const end = at + 22 + textWidth(it.text, '13px sans-serif');
        x = end + gap;
        return { ...it, x: at, end };
      });
    };
    const wide = spread(14);
    return (wide.at(-1)!.end <= width - 8 ? wide : spread(8)).filter((it) => it.end <= width - 8);
  });
</script>

<DrawDefs />

<svg {width} {height} viewBox="0 0 {width} {height}" data-testid="board-plan">
  <defs>
    <linearGradient id="pb-glass" x1="0" x2="1"><stop offset="0" class="g-shade" /><stop offset="0.4" class="g-paper" /><stop offset="1" class="g-shade" /></linearGradient>
    {#each [['', 'kept', 78, 42], ['-warn', 'warn', 55, 16], ['-bad', 'bad', 48, 13]] as const as [suffix, tone, edge, middle] (tone)}
      <linearGradient id="pb-tank{suffix}" x1="0" x2="1">
        <stop offset="0" style:stop-color="color-mix(in srgb, var(--{tone}) {edge}%, var(--surface))" />
        <stop offset="0.45" style:stop-color="color-mix(in srgb, var(--{tone}) {middle}%, var(--surface))" />
        <stop offset="1" style:stop-color="color-mix(in srgb, var(--{tone}) {edge}%, var(--surface))" />
      </linearGradient>
    {/each}
  </defs>
  {#if axis === 'write'}<WriteDefs />{/if}
  {#if crowd}
    <text x="14" y="27">{#if q.trim()}<tspan class="b">{tnk('pb.brokers', shownCount, { n: count(shownCount) })}</tspan> {t('pb.crowd.of', { n: count(facts.brokers.length) })}{#if hidden > 0 && shown.length}, {tnk('pb.crowd.hidden', hidden, { n: count(hidden) })}{/if}{:else}<tspan class="b">{tnk('pb.brokers', facts.brokers.length, { n: count(facts.brokers.length) })}</tspan>, {tnk('pb.machines', machineCount, { n: count(machineCount) })}, {tnk('pb.racks', facts.racks.length, { n: count(facts.racks.length) })}{/if}</text>
  {/if}
  {#if !shown.length}<text class="m" x={width / 2} y={height / 2} text-anchor="middle">{t('pb.crowd.none')}</text>{/if}
  {#each places as r (r.name)}
    {@const colour = TINTS[rackTint(r.name, names)]}
    <!-- The stop of the only rack is that of the cluster: it is said to be the only one. -->
    {@const sole = r.name !== '' && facts.racks.length === 1}
    {@const say = sole ? null : loss('racks', r.name)}
    {@const pad = Math.min(...r.machines.map((m) => m.x - r.x))}
    {@const siblings = rackOf.get(r.name)!.machines.length}
    {@const full = r.w <= 220 ? undefined : machine !== undefined ? tnk('pb.machine.of', siblings, { n: count(siblings) }) : right(r.name)}
    <!-- The name of the rack first: what is not read is said by the box of its broker too. -->
    {@const rightText = full && textWidth(full, '13px sans-serif') + textWidth(title(r.name), '600 13px sans-serif') + 84 > r.w ? full.split(', ')[0] : full}
    {@const rightRoom = rightText ? textWidth(rightText, '13px sans-serif') + 12 : 0}
    {@const name = fits(title(r.name), r.w - 48 - rightRoom - (!r.strip && say ? 24 : 0))}
    <g data-testid={`board-rack-${r.name}`} data-anchor="rack" data-objet={r.name}>
      <Zone x={r.x} y={r.y} w={r.w} h={r.h} tint={rackTint(r.name, names)} icon={r.name ? 'rack' : undefined} title={name} right={rightText} edge="top" />
      {#if axis === 'write'}<WriteWaits wires={wired} clip={{ x: r.x - 6, y: r.y, w: r.w + 12, h: r.h }} />{/if}
      <g fill={colour} opacity="0.32">
        {#each Array.from({ length: Math.max(0, Math.floor((r.h - 50) / 14)) }) as _, k (k)}
          <rect x={r.x + 3.5} y={r.y + 40 + k * 14} width="4" height="5" rx="1.5" /><rect x={r.x + r.w - 7.5} y={r.y + 40 + k * 14} width="4" height="5" rx="1.5" />
        {/each}
      </g>
      {#if !r.strip && say}
        {@const tx = r.x + 34 + textWidth(name, '600 13px sans-serif') + 8}
        <g use:tip={say[1]}>
          <circle class="tick" class:ko={say[0] === 'no'} class:unk={say[0] === 'unknown'} cx={tx + 7} cy={r.y + 16.5} r="7" />
          <path class="mark" class:ko={say[0] === 'no'} class:unk={say[0] === 'unknown'} d={say[0] === 'unknown' ? `M${tx + 4} ${r.y + 16.5}h6` : say[0] === 'yes' ? `M${tx + 4} ${r.y + 16.5}l2.3 2.4 4-4.6` : `M${tx + 4.6} ${r.y + 14.1}l4.8 4.8m0-4.8l-4.8 4.8`} />
        </g>
      {/if}
      {#if r.name}
        <rect class="pick" class:zoom={opens('rack', r.name)} x={r.x + 2} y={r.y + 2} width={r.w - 4} height="30" rx="7" role="button" tabindex="0" aria-label={t('pb.rack.pick', { name: r.name })} data-testid={`board-rack-pick-${r.name}`} onclick={() => onchoose({ kind: 'rack', name: r.name })} onkeydown={press({ kind: 'rack', name: r.name })}><title>{hinted('rack', r.name, title(r.name))}</title></rect>
      {/if}
      {#each r.machines as m (m.name)}
        {@const slim = m.head < 26}
        {@const own = m.tiles.map((x) => brokerOf.get(x.id)!)}
        {@const lost = own.some((b) => b.lost)}
        {@const tiny = (m.tiles[0]?.w ?? 99) < 56}
        {@const loud = tiny ? own.map((b) => ({ b, tone: toneOf(b, axis, data.get(b.id)!.cpu) })).filter((x) => x.tone).sort((x, y) => (x.tone === y.tone ? 0 : x.tone === 'bad' ? -1 : 1))[0] : undefined}
        {@const aside = loud ? littleOf(loud.b) : tiny && lost ? t('pb.tile.lost') : ''}
        {@const memory = memoryOf(m.name)}
        {@const headText = machine !== undefined ? (agent ?? '') : axis === 'write' && m.w > 250 ? (meanSaid(own.map((b) => b.id)) ?? '') : only !== undefined && axis !== 'load' && m.w > 250 ? uses(m.name) : m.w > 250 ? (memory !== null && axis !== 'load' ? t('pb.memory', { p: pct(memory * 100) }) : axis === 'flow' && severalMachines && total(own, 'bytes_in') !== null ? said(`${floorOf(own, 'bytes_in') ? '≥ ' : ''}${t('pb.rate', { v: bytes(total(own, 'bytes_in')!) })}`) : '') : ''}
        {@const stop = loss('machines', m.name)}
        {@const headRoom = m.w - (slim ? 30 : 36)}
        {@const nameWidth = textWidth(m.name, '600 13px sans-serif')}
        <!-- The name, then the cross of a machine that cannot stop, then the value. -->
        {@const cross = stop?.[0] === 'no' && nameWidth + 18 <= headRoom}
        {@const nameRoom = cross ? headRoom - 18 : headRoom}
        {@const value = aside || headText}
        {@const taken = value ? textWidth(value, '600 13px sans-serif') + 14 : 0}
        {@const fitting = nameWidth + taken <= nameRoom}
        <rect class="machine" class:lost class:on={picked('machine', m.name)} x={m.x} y={m.y} width={m.w} height={m.h} rx="9" />
        {#if axis === 'write'}<WriteWaits wires={wired} clip={{ x: m.x, y: m.y, w: m.w, h: m.h }} />{/if}
        <DrawPicto name="host" x={m.x + 8} y={m.y + (slim ? 4 : 6)} size={slim ? 13 : 16} />
        <text class="b" class:slim x={m.x + (slim ? 25 : 30)} y={m.y + (slim ? 15 : 19)}>{fits(m.name, fitting ? nameRoom - taken : nameRoom)}</text>
        {#if !fitting}<!-- The name before the value: the tiles say it too. -->
        {:else if aside}<text class="b slim {loud ? loud.tone : 'bad'}" x={m.x + m.w - 9} y={m.y + 15} text-anchor="end">{aside}</text>
        {:else if headText}<text class="m" class:slim x={m.x + m.w - 10} y={m.y + (slim ? 15 : 19)} text-anchor="end">{headText}</text>{/if}
        <rect class="pick" class:zoom={opens('machine', m.name)} x={m.x} y={m.y} width={m.w} height={m.head} rx="7" role="button" tabindex="0" aria-label={t('pb.machine.pick', { name: m.name })} data-testid={`board-machine-${m.name}`} onclick={() => onchoose({ kind: 'machine', name: m.name })} onkeydown={press({ kind: 'machine', name: m.name })}><title>{hinted('machine', m.name, m.name)}</title></rect>
        {#if cross}
          {@const cx = m.x + (slim ? 25 : 30) + nameWidth + 11}
          {@const cy = m.y + (slim ? 10.5 : 14.5)}
          <!-- Above the head, so that its bubble is reached: a press on it picks the machine all the same. -->
          <g class="stop" use:tip={stop![1]} role="button" tabindex="-1" aria-label={stop![1]} data-testid={`board-machine-stop-${m.name}`} onclick={() => onchoose({ kind: 'machine', name: m.name })} onkeydown={press({ kind: 'machine', name: m.name })}>
            <circle class="tick ko" {cx} {cy} r="7" />
            <path class="mark ko" d={`M${cx - 2.4} ${cy - 2.4}l4.8 4.8m0-4.8l-4.8 4.8`} />
          </g>
        {/if}
        {#each m.tiles as tile (tile.id)}
          {@const b = brokerOf.get(tile.id)!}
          <g class:unlit={lit && !lit.has(b.id)} class:stopped={stopped?.has(b.id)}>
            <Tile write={drawOf(tile.id)} now={present} little={littleOf(b)} {period} pair={pairs.get(tile.id)!} {pairMost} pairShare={whole && weigh(b) !== null ? weigh(b)! / whole : null} {mostReplicas} at={tile} {b} data={data.get(tile.id)!} {most} grid={grids?.rates ?? null} share={shareIn(facts.brokers, b)} msgs={msgsOf(tile.id, 'in')} msgsRead={msgsOf(tile.id, 'out')} {unit} {axis} memory={memory} cpuPeak={cpuPeak(b, grids)} growth={growthOf(tile.id, b.map.disk_total)} {mostIn} rack={colour} chosen={picked('broker', String(tile.id))} loud={verdict === tile.id || (only !== undefined && machine === undefined)} noDisk={machine !== undefined} estimated={grids?.estimated.includes(tile.id)} onopen={(id) => onchoose({ kind: 'broker', name: String(id) })} />
          </g>
        {/each}
      {/each}
      {#if room && inside}{@render inside(room)}{/if}
      {#if listed && under}{@render under(r.machines.flatMap((m) => m.tiles.map((x) => ({ ...x, y: x.y + x.h + 4, h: BELOW - 4 }))))}{/if}
      {#if picked('rack', r.name)}<rect class="chosen" x={r.x} y={r.y} width={r.w} height={r.h} rx="10" />{/if}
      {#if opens('rack', r.name)}<Loupe x={r.x + r.w - 2} y={r.y + 2} onclick={() => onchoose({ kind: 'rack', name: r.name })} />{/if}
      {#each r.machines.filter((m) => opens('machine', m.name)) as m (m.name)}<Loupe x={m.x + m.w} y={m.y} onclick={() => onchoose({ kind: 'machine', name: m.name })} />{/each}
      <!-- The corner of the tile, clear of the controller's picture; `Loupe` keeps it in the drawing. -->
      {#each r.machines.flatMap((m) => m.tiles).filter((x) => opens('broker', String(x.id))) as tile (tile.id)}
        <g use:tip={nextSaid({ name: t('pb.tile.name', { id: tile.id }), open: true })}><Loupe x={tile.x + tile.w + 2} y={tile.y - 2} onclick={() => onchoose({ kind: 'broker', name: String(tile.id) })} /></g>
      {/each}
      {#if r.strip && sole}
        <text class="m" x={r.x + pad} y={r.y + r.h - 12.5}>{t('pb.stop.only')}</text>
      {:else if r.strip && say}
        <circle class="tick" class:ko={say[0] === 'no'} class:unk={say[0] === 'unknown'} cx={r.x + pad + 8} cy={r.y + r.h - 17} r="7" />
        <path class="mark" class:ko={say[0] === 'no'} class:unk={say[0] === 'unknown'} d={say[0] === 'unknown' ? `M${r.x + pad + 5} ${r.y + r.h - 17}h6` : say[0] === 'yes' ? `M${r.x + pad + 5} ${r.y + r.h - 17}l2.3 2.4 4-4.6` : `M${r.x + pad + 5.6} ${r.y + r.h - 19.4}l4.8 4.8m0-4.8l-4.8 4.8`} />
        <text class={say[0] === 'no' ? 'bad' : 'm'} x={r.x + pad + 22} y={r.y + r.h - 12.5}>{fitMiddle(say[1], r.w - pad - 22 - 14, '13px sans-serif')}</text>
      {/if}
    </g>
  {/each}
  {#each legend as it (it.kind)}
    <g transform="translate({it.x} {height - 13})">
      {#if it.kind === 'in' || it.kind === 'out'}<rect class="sw {it.kind}" x="0" y="-10" width="18" height="11" rx="3" fill="url(#gd-{it.kind === 'in' ? 'produced' : 'read'})" />
      {:else if it.kind === 'hot' || it.kind === 'lost'}<rect class="box {it.kind}" x="1" y="-10" width="18" height="10" rx="3" />
      {:else if it.kind === 'disk'}<Tank x={2} y={-11} w={12} h={14} v={0.5} />
      {:else if it.kind === 'high' || it.kind === 'full'}<rect x="0" y="-10" width="18" height="11" rx="3" fill="url(#pb-tank-{it.kind === 'high' ? 'warn' : 'bad'})" />
      {:else if it.kind === 'held'}<rect x="0" y="-10" width="18" height="11" rx="3" fill="url(#pb-tank)" />
      {:else if it.kind === 'lead' || it.kind === 'follow' || it.kind === 'late'}<rect class="sq {it.kind}" x="0" y="-9" width="10" height="10" rx="2" />
      {:else if it.kind === 'copy'}<rect class="copy" x="0" y="-10" width="18" height="11" rx="3" />
      {:else if it.kind.startsWith('step-')}<DrawPicto name={it.kind === 'step-reply' ? 'reply' : it.kind === 'step-leader' ? 'disk' : it.kind === 'step-queue' ? 'queue' : 'copies'} x={1} y={-11} size={14} />
      {:else if it.kind === 'full-step'}<rect x="3" y="-11" width="11" height="13" rx="2.5" fill="var(--border)" opacity="0.5" stroke="var(--border-strong)" stroke-width="0.8" />
      {:else if it.kind === 'wire'}<path d="M0 -4.5H19" stroke="var(--warn)" stroke-width="6" opacity="0.5" />
      {:else if it.kind === 'cpu' || it.kind === 'mem'}<path class="dial" class:pale={it.kind === 'mem'} d="M2 0A8 8 0 0 1 18 0" />
      {:else if it.kind === 'limit'}<path class="warnline" d="M2 -1h14" /><path class="badline" d="M2 -7h14" />
      {:else}<DrawPicto name={it.kind as never} x={1} y={-11} size={14} />{/if}
      <text class="m" x="24" y="0">{it.text}</text>
    </g>
  {/each}
</svg>

<style>
  svg {
    display: block;
  }
  svg :global(text) {
    font-size: var(--t2);
    fill: var(--text);
  }
  .b {
    font-weight: 600;
  }
  .slim {
    font-size: var(--t1);
  }
  .m {
    fill: var(--muted);
  }
  .bad {
    fill: var(--bad);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .unlit {
    opacity: 0.35;
  }
  .stopped :global(.tile > :not(.frame)) {
    filter: opacity(0.45);
  }
  .stopped :global(.frame) {
    stroke: var(--bad);
    stroke-dasharray: 5 4;
  }
  .machine {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .machine.lost {
    stroke: var(--bad);
  }
  .pick {
    fill: transparent;
    cursor: pointer;
  }
  .stop {
    cursor: pointer;
    outline: none;
  }
  .pick.zoom {
    cursor: zoom-in;
  }
  .chosen {
    fill: none;
    pointer-events: none;
  }
  .chosen,
  .machine.on,
  .pick:focus-visible {
    stroke: var(--accent);
    stroke-width: 2;
    outline: none;
  }
  .tick {
    fill: color-mix(in srgb, var(--ok) 14%, var(--surface));
    stroke: var(--ok);
  }
  .tick.ko {
    fill: color-mix(in srgb, var(--bad) 12%, var(--surface));
    stroke: var(--bad);
  }
  .tick.unk {
    fill: var(--surface);
    stroke: var(--muted);
  }
  .mark.unk {
    stroke: var(--muted);
  }
  .mark {
    fill: none;
    stroke: var(--ok);
    stroke-width: 1.7;
    stroke-linecap: round;
  }
  .mark.ko {
    stroke: var(--bad);
  }
  .sw.in {
    stroke: var(--series-1);
  }
  .sw.out {
    stroke: var(--series-2);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.hot {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .box.lost {
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 4 3;
  }
  .sq {
    fill: var(--muted);
  }
  .sq.follow {
    opacity: 0.35;
  }
  .sq.late {
    fill: var(--bad);
  }
  .copy {
    fill: color-mix(in srgb, var(--muted) 35%, var(--surface));
    stroke: var(--muted);
  }
  .g-shade {
    stop-color: color-mix(in srgb, var(--disk) 22%, var(--surface));
  }
  .g-paper {
    stop-color: var(--surface);
  }
  .dial.pale {
    opacity: 0.45;
  }
  .warnline {
    stroke: var(--warn);
    stroke-width: 1.8;
  }
  .badline {
    stroke: var(--bad);
    stroke-width: 1.8;
  }
  .dial {
    fill: none;
    stroke: var(--muted);
    stroke-width: 4;
  }
</style>
