<script module lang="ts">
  const figures = new Map<string, string>();
</script>

<script lang="ts">
  import { untrack } from 'svelte';
  // One broker of the plan: in full when it has the room, else its number, its wave and what it receives.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { bytes, pct, written } from '../../../lib/format';
  import { TINTS } from '../../../lib/groupDraw';
  import { clusters } from '../../../lib/clusters.svelte';
  import { count, date, endedAt, hour } from '../../../lib/groupSay';
  import { reading, span } from '../../../lib/readout';
  import { t, tnk } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { BrokerFact } from './facts';
  import type { BoardAxis } from './address';
  import Dial from './Dial.svelte';
  import { BOX, isBig, zoom, type TilePlace } from './plan';
  import Squares from './Squares.svelte';
  import Tank from './Tank.svelte';
  import WriteTile from './WriteTile.svelte';
  import type { WriteDraw } from './writeDraw';
  import { littleRoom, loadTone, squares, toneOf, wavePaths, type TileData } from './tiles';

  import { cpuSaid, floorSign } from '../map/top';
  interface Props { /** The present of the view (ms). */ now: number; little: string; period: string; pair: [number | null, number | null]; pairMost: number; pairShare: number | null; mostReplicas: number; at: TilePlace; b: BrokerFact; data: TileData; most: number; grid: { from: number; step: number } | null; share: number | null; msgs: number | null; msgsRead: number | null; unit: 'bytes' | 'msgs'; axis: BoardAxis; memory: number | null; cpuPeak: number | null; growth: number | null; mostIn: number; rack: string; chosen: boolean; loud: boolean; onopen: (id: number) => void; noDisk?: boolean; /** Its bytes come from the estimate. */ estimated?: boolean; /** The axis Write: what the tile draws. */ write?: WriteDraw }
  let { little, period, pair, pairMost, pairShare, mostReplicas, at, b, data, most, grid, share, msgs, msgsRead, unit, axis, memory, cpuPeak, growth, mostIn, rack, chosen, loud, onopen, noDisk = false, estimated = false, now, write }: Props = $props();

  const big = $derived(isBig(at));
  const x = $derived(at.x), y = $derived(at.y), w = $derived(at.w), h = $derived(at.h);
  const narrow = $derived(w < 150);
  const x0 = $derived(x + (narrow ? 8 : 11)), x1 = $derived(x + w - (narrow ? 8 : 11));
  const mid = $derived(x + w / 2);
  const late = $derived(b.map.out_of_isr > 0);
  // Set aside by its controller but running: not the look of an absent broker.
  const isolated = $derived(!!b.map.fenced);
  // A silent broker is not known: a grey dashed frame, with why in the bubble. Never amber.
  const muted = $derived(b.stale && !b.lost && !isolated);
  const why = $derived(isolated ? t('pb.tile.fencedWhy') : late ? tnk('pb.tile.late', b.map.out_of_isr, { n: count(b.map.out_of_isr) }) : !muted ? '' : b.map.values_at === undefined ? t('pb.tile.staleWhyNone') : t('pb.tile.staleWhy', { when: endedAt(b.map.values_at / 1000, now / 1000) }));
  const cpuTone = $derived(data.cpu === null ? '' : loadTone(data.cpu));
  const cpuBubble = $derived(cpuSaid(b, (k, v) => t(k as never, v)));
  // The memory is read on the machine only: its bubble says whose it is.
  const loadSaid = $derived([cpuBubble, memory === null ? '' : t('pb.memory.machine', { p: pct(memory * 100) })].filter(Boolean).join('\n'));
  const tone = $derived(toneOf(b, axis, data.cpu));
  const hot = $derived(!!tone);
  const red = $derived(late || (axis === 'disk' && b.disk === 'bad'));
  const ratio = (x: number) => written(x, x < 5 ? 1 : 0);
  const part = (v: number | null) => (v === null ? '–' : pct(v * 100));
  /** A tile has room for one: the hour of the last day, or the date. */
  const goneAt = (s: number) => (now / 1000 - s < 86_400 ? hour(s) : date(s));
  const said = $derived.by((): [string, string] => {
    if (late) return [tnk('pb.tile.late', b.map.out_of_isr, { n: count(b.map.out_of_isr) }), 'bad'];
    if (axis === 'write' && write) return write.silent && b.map.values_at !== undefined ? [t('wr.line.silentSince', { time: goneAt(b.map.values_at / 1000) }), ''] : [write.line.short && textWidth(write.line.text, '600 13px sans-serif') > x1 - x0 ? write.line.short : write.line.text, write.line.warn ? 'warn' : ''];
    // What is not read now comes before any measure of it.
    if (b.stale && b.map.values_at !== undefined) return [t('pb.tile.readAt', { when: endedAt(b.map.values_at / 1000, now / 1000) }), ''];
    if (b.lot?.agent?.state === 'down') return [t('pb.tile.mute'), 'warn'];
    if ((axis === 'leaders' || axis === 'replication') && b.map.adding > 0) return [tnk('pb.tile.adding', b.map.adding, { n: count(b.map.adding) }), ''];
    if (axis === 'leaders') {
      const worst = (['replicas', 'leaders'] as const).find((k) => b.cells[k]?.uneven && b.cells[k]?.times !== undefined);
      if (worst) return [t(`pb.tile.times.${worst}`, { x: ratio(Math.floor(b.cells[worst]!.times!)) }), 'warn'];
      return [pairShare === null ? '–' : t('pb.tile.ofLeaders', { p: part(pairShare) }), ''];
    }
    if (axis === 'replication') return [pairShare === null ? '–' : t('pb.tile.ofCopies', { p: part(pairShare) }), ''];
    if (axis === 'disk') {
      if (b.disk) return [t(b.disk === 'bad' ? 'pb.tile.nearlyFull' : 'pb.tile.filling'), b.disk];
      const held = b.map.disk_total > 0 ? { v: bytes(b.map.disk_total - b.map.disk_usable), total: bytes(b.map.disk_total) } : null;
      return [held ? t('pb.tile.held', held) : '–', ''];
    }
    if (axis === 'load') {
      if (cpuTone === 'bad') return [t('pb.tile.breathless'), 'bad'];
      return [cpuPeak === null ? '–' : t('pb.tile.peak', { p: pct(cpuPeak * 100), d: period }), ''];
    }
    const m = (['bytes_in', 'bytes_out'] as const).find((k) => b.cells[k]?.uneven && b.cells[k]?.times !== undefined);
    if (m) return [t('pb.tile.times', { x: ratio(Math.floor(b.cells[m]!.times!)) }), 'warn'];
    if (share === null) return ['–', ''];
    return [t('pb.tile.share', { p: part(share) }), ''];
  });
  const amount = (v: number | null) => (v === null ? '–' : t('pb.rate', { v: bytes(v) }));
  const rows = $derived(['pb.tile.sends', 'pb.tile.receives'] as const);
  // The bubble ends with what is wrong, unless the tile writes it word for word.
  const waveRead = (i: number) => {
    const line = (key: 'up' | 'down', colour: string, name: string, v: number | null | undefined, floor: boolean) => ({ key, colour, name, value: v === null || v === undefined ? null : unit === 'msgs' ? t('pb.msgRate', { v: count(v) }) : `${floor ? '≥ ' : estimated ? '≈ ' : ''}${t('pb.rate', { v: bytes(v) })}` });
    return { when: span((grid!.from + i * grid!.step) * 1000, grid!.step * 1000), lines: [line('up', TINTS.produced, t('pb.tile.written'), data.up[i], data.upPartial.includes(i)), line('down', TINTS.read, t('pb.tile.readReq'), data.down[i], data.downPartial.includes(i))], more: (big && why === said[0] ? '' : why) || undefined };
  };
  const rate = (v: number | null) => (v === null ? '–' : bytes(v));
  const made = $derived(unit === 'msgs' ? (msgs === null ? '–' : count(msgs)) : floorSign(b, 'bytes_in') + rate(b.cells.bytes_in?.value ?? null));
  const read = $derived(unit === 'msgs' ? (msgsRead === null ? '–' : count(msgsRead)) : floorSign(b, 'bytes_out') + rate(b.cells.bytes_out?.value ?? null));

  // Two rates that do not fit side by side are written smaller, the second one against the right edge.
  const tight = $derived(narrow && textWidth(made, '600 13px sans-serif') + textWidth(read, '600 13px sans-serif') + 28 > x1 - x0);
  const readX = $derived(x1 - textWidth(read, '600 12px sans-serif') - 9);

  // The three small drawings take the room a box has above its usual height, never the curve.
  const k = $derived(Math.min(zoom(w), 1 + Math.max(0, h - BOX.top.h) / 24));
  const a = $derived(y + 50), sep = $derived(y + h - 58 - 24 * (k - 1)), z = $derived(sep - 8);
  const fy = $derived(z - 4), half = $derived(Math.max(4, (fy - 20 - a) / 2));
  // A small tile: its number, then its measure as a wave, a vessel or a few squares, and its value when there is room.
  const wide = $derived(w >= 56);
  const la = $derived(y + 22), lz = $derived(y + h - (wide ? 21 : 6));
  const lx0 = $derived(x + (wide ? 7 : 5)), lx1 = $derived(x + w - (wide ? 7 : 5));
  const up = $derived(big ? wavePaths(data.up, x0, x1, a + half, half - 2, most, 1) : wavePaths(data.up, lx0, lx1, (la + lz) / 2, (lz - la) / 2 - 1, most, 1));
  const down = $derived(big ? wavePaths(data.down, x0, x1, a + half, half - 2, most, -1) : wavePaths(data.down, lx0, lx1, (la + lz) / 2, (lz - la) / 2 - 1, most, -1));
  const base = $derived(big ? a + half : (y + 22 + y + h - (w >= 56 ? 21 : 6)) / 2);
  const others = $derived((({ flow: ['disk', 'crown', 'cpu'], disk: ['in', 'cpu', 'crown'], load: ['in', 'disk', 'crown'], leaders: ['in', 'disk', 'cpu'], replication: ['in', 'disk', 'crown'], write: ['in', 'disk', 'crown'] } as Record<string, string[]>)[axis] ?? ['in', 'disk', 'crown']).filter((n) => !noDisk || n !== 'disk'));
  const tankW = $derived(Math.min(110, w * (narrow ? 0.38 : 0.44)));
  const radius = $derived(Math.min((w - 40) / 2, z - a - 26));
  const word = $derived(t('pb.legend.disk'));
  // A small dial has no room for its figure inside the arcs: the figure then stands beside it.
  const beside = $derived(radius - Math.max(5, radius / 6) * 2.2 < textWidth(part(data.cpu), '600 15px sans-serif') / 2 + 1);
  const dialX = $derived(beside ? mid - textWidth(part(data.cpu), '600 15px sans-serif') / 2 - 4 : mid);
  const squared = $derived(squares(littleRoom(at).w, littleRoom(at).h, { replicas: b.map.replicas, leaders: b.map.leaders, late: b.map.out_of_isr }, mostReplicas).each);
  const rateTop = $derived(Math.max(1, most));
  const tanks = $derived.by(() => {
    const dirs = b.map.dirs?.filter((d) => d.total > 0 && !d.offline);
    const levels = dirs && dirs.length > 1 ? dirs.map((d) => d.used / d.total) : [data.disk];
    const tw = (Math.min(lx1 - lx0, levels.length > 1 ? 60 : 40) - 2 * (levels.length - 1)) / levels.length;
    return levels.map((v, i) => ({ v, x: mid - (tw * levels.length + 2 * (levels.length - 1)) / 2 + i * (tw + 2), w: tw }));
  });
  type Vessel = { v: number | null; kind: 'in' | 'out' | 'rep' | 'copy'; full?: number };
  const vessels = $derived.by((): Vessel[] => {
    if (axis === 'flow') return (['in', 'out'] as const).map((way): Vessel => ({ v: b.cells[`bytes_${way}`] ? b.cells[`bytes_${way}`]!.value / rateTop : null, kind: way }));
    if (axis === 'leaders') return [{ v: b.map.replicas / mostReplicas, kind: 'rep', full: b.map.leaders / mostReplicas }];
    return pair.map((v): Vessel => ({ v: v === null ? null : v / pairMost, kind: 'copy' }));
  });
  const vw = $derived(Math.min(16, (lx1 - lx0 - 4 * (vessels.length - 1)) / vessels.length));
  const vx = $derived(mid - (vw * vessels.length + 4 * (vessels.length - 1)) / 2);
  // One pulse when the figures of the broker change; the two names restart it.
  let pulse = $state(0);
  $effect(() => {
    const now = [b.lost, b.map.replicas, b.map.leaders, b.map.out_of_isr, b.cells.bytes_in?.value, b.cells.bytes_out?.value].join();
    // Kept out of the tile: a change of date draws it anew.
    const key = `${location.pathname}|${b.id}`;
    const before = figures.get(key);
    if (before !== undefined && before !== now) pulse = untrack(() => pulse) === 1 ? 2 : 1;
    figures.set(key, now);
  });
  // The page of a machine draws the disks below its tiles: two values are left, and they share the width.
  const step = $derived((x1 - x0) / others.length);
  // On a narrow tile the flow is the widest of the three values: the tank beside it gives it some room.
  const cx = (i: number) => x0 + step * (i + 0.5) + (narrow && others[0] === 'in' ? ([-1, 3, 3][i] ?? 0) : 0);
  const gy = $derived(sep + 9);
  const bar = $derived({ w: 38 * k, h: Math.min(12, 8 * k) });
  const barY = $derived(gy + 24 * k - bar.h - 2);
  const icon = $derived(Math.min(22, 14 * k));
</script>

<g class="tile" class:pulse-a={pulse === 1} class:pulse-b={pulse === 2} role="button" tabindex="0" aria-pressed={chosen} aria-label={t('pb.tile.open', { id: b.id })} data-testid={`board-broker-${b.id}`} data-lost={b.lost && !isolated} data-fenced={!!b.map.fenced} data-stale={b.stale} data-adding={b.map.adding} data-machine={b.machine} data-anchor="broker" data-objet={String(b.id)} onclick={() => onopen(b.id)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && onopen(b.id)}>
  <!-- What is wrong is the help of the whole tile: its words let the pointer through to it (`.through`). -->
  <g use:tip={why}>
  <rect class="frame" class:hot class:red class:quiet={!loud} class:chosen class:lost={b.lost && !isolated} class:fenced={isolated} class:stale={muted} {x} {y} width={w} height={h} rx={w > 60 ? 8 : 6} />
  {#if hot && loud && (red || !muted)}<rect class="wash" class:red x={x + 1} y={y + 1} width={w - 2} height={h - 2} rx={w > 60 ? 7 : 5} />{/if}
  </g>
  {#if big}<DrawPicto name="broker" x={x0 - 1} y={y + 9} size={18} />{/if}
  <text class="b name through" x={big ? x0 + 23 : wide ? x + 7 : mid} y={big ? y + 23 : y + 16} text-anchor={big || wide ? 'start' : 'middle'} class:small={!big}>{big && w > 130 ? t('pb.tile.name', { id: b.id }) : b.id}</text>
  {#if (b.map.quorum_leader || b.map.voter) && (big || w >= 56)}<g class:voter={!b.map.quorum_leader} use:tip={t(b.map.quorum_leader ? 'pb.legend.controller' : 'pb.tile.voter')}><DrawPicto name="brain" x={x + w - (big ? 26 : 19)} y={y + (big ? 9 : 5)} size={big ? 18 : 14} /></g>{/if}
  {#if b.lost}
    {#if big || h > 60 || wide}<text class="b through {isolated ? 'warn' : 'bad'}" class:t12={!big} x={mid} y={y + h / 2 + (big ? 0 : 10)} text-anchor="middle">{w < 44 ? '✗' : t(b.map.fenced ? 'pb.tile.fenced' : 'pb.tile.lost')}</text>{/if}
    {#if big}
      {#if b.lot?.lost_since !== undefined}<text class="m through" x={mid} y={y + h / 2 + 20} text-anchor="middle">{t('pb.tile.since', { time: goneAt(b.lot.lost_since / 1000) })}</text>{/if}
      <text class="m through" x={mid} y={y + h / 2 + 38} text-anchor="middle">{tnk('pb.tile.own', b.map.replicas, { n: count(b.map.replicas) })}</text>
    {/if}
  {:else if b.empty}
    <text class="m through" class:t12={!wide} x={mid} y={y + h / 2 + 4} text-anchor="middle">{t('pb.tile.empty')}</text>
    {#if big}<text class="m through" x={mid} y={y + h / 2 + 22} text-anchor="middle">{t('pb.tile.noPartition')}</text>{/if}
  {:else}
    {#if big}
      <text class="through {said[1] ? `b ${said[1]}` : 'm'}" x={x0} y={y + 43}>{said[0]}</text>
    {/if}
    {#if axis === 'flow' && (big || wide) && grid}
      {@const x = big ? x0 : lx0}
      {@const w = (big ? x1 : lx1) - x}
      <g use:reading={{ n: Math.max(data.up.length, data.down.length), x0: x, x1: x + w, read: waveRead }}>
        <rect class="catch" {x} y={big ? a : la} width={w} height={big ? 2 * half : lz - la} />
      {#each up as p (p.line)}<path class="area" d={p.area} fill="url(#gd-produced)" /><path class="line in" data-curve="up" d={p.line} />{/each}
      {#each down as p (p.line)}<path class="area" d={p.area} fill="url(#gd-read)" /><path class="line out" data-curve="down" d={p.line} />{/each}
      {#if up.length || down.length}<line class="rule" x1={big ? x0 : lx0} x2={big ? x1 : lx1} y1={base} y2={base} />{/if}
      </g>
    {/if}
    {#if big}
      {#if axis === 'flow'}
        <rect class="sw in" x={x0} y={fy - 9} width={tight ? 7 : 9} height="9" rx="2" fill="url(#gd-produced)" />
        <text class="b" class:t12={tight} x={x0 + (tight ? 9 : narrow ? 12 : 14)} y={fy}>{made}</text>
        <rect class="sw out" x={tight ? readX : mid + 3} y={fy - 9} width={tight ? 7 : 9} height="9" rx="2" fill="url(#gd-read)" />
        <text class="b" class:t12={tight} x={tight ? readX + 9 : mid + (narrow ? 15 : 18)} y={fy}>{read}</text>
      {:else if axis === 'disk'}
        <Tank x={x0 + 3} y={a + 4} w={tankW} h={Math.max(20, z - a - 6)} v={data.disk} warn={clusters.diskTarget()} mark />
        <text class="b value {b.disk}" x={x0 + tankW + (narrow ? 11 : 16)} y={(a + z) / 2 + 2}>{part(data.disk)}</text>
        {#if growth !== null}<text class="m t12" x={x0 + tankW + (narrow ? 11 : 16)} y={(a + z) / 2 + 21}>{growth === 0 ? t('pb.tile.stable') : t('pb.tile.growth', { v: `${growth > 0 ? '+' : '−'} ${bytes(Math.abs(growth))}` })}</text>{/if}
      {:else if axis === 'load' && radius > 14}
        <g use:tip={loadSaid}>
          <Dial cx={dialX} cy={z - 20} r={radius} cpu={data.cpu} mem={memory} />
          <text class="b value" x={beside ? dialX + radius + 7 : mid} y={z - 22} text-anchor={beside ? 'start' : 'middle'}>{part(data.cpu)}</text>
          <text class="m t12" x={mid} y={z - 2} text-anchor="middle">{t('pb.memory', { p: memory === null ? '–' : pct(memory * 100) })}</text>
        </g>
      {:else if axis === 'leaders'}
        <Squares x={x0} y={a + 2} w={x1 - x0} h={z - a - 24} replicas={b.map.replicas} leaders={b.map.leaders} late={b.map.out_of_isr} most={mostReplicas} colour={rack} />
        <DrawPicto name="crown" x={x0} y={z - 14} size={15} />
        <text class="b" x={x0 + 20} y={z - 2}>{count(b.map.leaders)}</text>
        <text class="m" x={x1} y={z - 2} text-anchor="end">{tnk('pb.replicas', b.map.replicas, { n: count(b.map.replicas) })}</text>
      {:else if axis === 'write' && write}
        <WriteTile d={write} big {x} {y} {w} {h} {x0} {x1} top={a} bottom={z} />
      {:else if axis === 'replication'}
        {#each pair as v, i (i)}
          {@const top = a + 14 + (i * (z - a)) / 2}
          {@const small = textWidth(t(rows[i]), '13px sans-serif') + textWidth(amount(v), '600 13px sans-serif') + 6 > x1 - x0}
          <text class="m" class:t12={small} x={x0} y={top}>{t(rows[i])}</text>
          <text class="b" class:t12={small} x={x1} y={top} text-anchor="end">{amount(v)}</text>
          <rect class="bed" x={x0} y={top + 8} width={x1 - x0} height="14" rx="4" />
          {#if v !== null}<rect class="copy" x={x0} y={top + 8} width={Math.max(2, ((x1 - x0) * v) / pairMost)} height="14" rx="4" />{/if}
        {/each}
      {/if}
      <line class="rule" x1={x0} x2={x1} y1={sep} y2={sep} />
      <g data-anchor="jauges">
      {#each others as name, i (name)}
        {#if name === 'in'}
          <g use:tip={t('pb.legend.made')}>
            <DrawPicto name="net-in" x={cx(i) - icon / 2} y={barY - icon - 3} size={icon} />
            <rect class="bed" x={cx(i) - bar.w / 2} y={barY} width={bar.w} height={bar.h} rx="2.5" />
            {#if b.cells.bytes_in}<rect class="sw in" x={cx(i) - bar.w / 2} y={barY} width={Math.max(2, (bar.w * b.cells.bytes_in.value) / mostIn)} height={bar.h} rx="2.5" fill="url(#gd-produced)" />{/if}
            <text class="m t12" x={cx(i)} y={y + h - 8} text-anchor="middle">{b.cells.bytes_in ? floorSign(b, 'bytes_in') + bytes(b.cells.bytes_in.value) : '–'}</text>
          </g>
        {:else if name === 'disk'}
          <g use:tip={word}>
            <Tank x={cx(i) - 11 * k} y={gy} w={22 * k} h={24 * k} v={data.disk} warn={clusters.diskTarget()} />
            <text class="m t12" x={cx(i)} y={y + h - 8} text-anchor="middle">{part(data.disk)}</text>
          </g>
        {:else if name === 'crown'}
          <g use:tip={t('pb.legend.leaders')}>
            <DrawPicto name="crown" x={cx(i) - icon / 2} y={barY - icon - 3} size={icon} />
            <rect x={cx(i) - bar.w / 2} y={barY} width={bar.w} height={bar.h} rx="2.5" fill={rack} opacity="0.2" />
            <rect x={cx(i) - bar.w / 2} y={barY} width={(bar.w * b.map.leaders) / (b.map.replicas || 1)} height={bar.h} rx="2.5" fill={rack} opacity="0.75" />
            <text class="m t12" x={cx(i)} y={y + h - 8} text-anchor="middle">{b.map.leaders}/{b.map.replicas}</text>
          </g>
        {:else}
          <g use:tip={cpuBubble ?? t('pb.legend.cpu')}>
            <Dial cx={cx(i)} cy={gy + 20 * k + (k - 1) * 3} r={15 * k} cpu={data.cpu} mem={null} />
            <text class="m t12" x={cx(i)} y={y + h - 8} text-anchor="middle">{part(data.cpu)}</text>
          </g>
        {/if}
      {/each}
      </g>
    {:else}
      {#if axis === 'disk'}
        {#each tanks as k, i (i)}<Tank x={k.x} y={la} w={k.w} h={lz - la} v={k.v} warn={clusters.diskTarget()} />{/each}
      {:else if axis === 'load'}
        <Dial cx={mid} cy={lz - 2} r={Math.min((lx1 - lx0) / 2 - 3, lz - la - 4)} cpu={data.cpu} mem={memory} />
      {:else if axis === 'leaders' && squared <= 12}
        <Squares x={lx0} y={la} w={littleRoom(at).w} h={littleRoom(at).h} replicas={b.map.replicas} leaders={b.map.leaders} late={b.map.out_of_isr} most={mostReplicas} colour={rack} />
      {:else if axis === 'write' && write}
        <WriteTile d={write} big={false} {x} {y} {w} {h} x0={lx0} x1={lx1} top={la} bottom={lz} />
      {:else if axis !== 'flow' || !wide}
        {#each vessels as v, i (i)}
          {@const bx = vx + i * (vw + 4)}
          {@const bh = v.v === null ? lz - la : Math.max(1.5, (lz - la) * Math.min(1, v.v))}
          <rect class="bed" x={bx} y={la} width={vw} height={lz - la} rx="3" />
          <rect class="vessel {v.v === null ? '' : v.kind}" x={bx} y={lz - bh} width={vw} height={bh} rx={Math.min(3, bh / 2)} fill={v.v === null ? 'url(#gd-missing)' : v.kind === 'in' ? 'url(#gd-produced)' : v.kind === 'out' ? 'url(#gd-read)' : v.kind === 'rep' ? rack : undefined} />
          {#if v.full}<rect x={bx} y={lz - (lz - la) * v.full} width={vw} height={(lz - la) * v.full} rx="3" fill={rack} />{/if}
        {/each}
      {/if}
      {#if wide}<text class={hot && (red || !muted) ? `b t12 ${red ? 'bad' : 'warn'}` : 'm t12'} x={mid} y={y + h - 7} text-anchor="middle">{little}</text>{/if}
    {/if}
  {/if}
</g>

<style>
  .through {
    pointer-events: none;
  }
  .catch {
    fill: transparent;
  }
  .tile {
    cursor: pointer;
  }
  .tile:focus-visible .frame {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .frame {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .frame.hot {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .frame.stale {
    stroke: var(--muted);
    stroke-width: 2;
    stroke-dasharray: 5 4;
  }
  .frame.red {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .frame.lost {
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 5 4;
  }
  /* Only the broker of the verdict is framed loudly; the others that stand out stay discreet. */
  .frame.hot.quiet,
  .frame.red.quiet {
    stroke-width: 1;
  }
  .frame.fenced {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .frame.chosen {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
  /* An absent broker stays red when it is the one chosen. */
  .frame.lost.chosen {
    stroke: var(--bad);
  }
  .wash {
    fill: var(--warn);
    opacity: 0.08;
  }
  .wash.red {
    fill: var(--bad);
  }
  .vessel.in,
  .vessel.out {
    stroke-width: 1.2;
  }
  .vessel.rep {
    opacity: 0.24;
  }
  .vessel.copy {
    fill: color-mix(in srgb, var(--muted) 35%, var(--surface));
    stroke: var(--muted);
    stroke-width: 0.8;
  }
  text {
    font-size: var(--t2);
    fill: var(--text);
  }
  .b {
    font-weight: 600;
  }
  .m {
    fill: var(--muted);
  }
  .name {
    font-size: var(--t3);
  }
  .name.small,
  .t12 {
    font-size: var(--t1);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .bad {
    fill: var(--bad);
  }
  .line {
    fill: none;
    stroke-width: 1.4;
    stroke-linejoin: round;
  }
  .in {
    stroke: var(--series-1);
  }
  .out {
    stroke: var(--series-2);
  }
  .rule {
    stroke: var(--border);
  }
  .value {
    font-size: var(--t3);
  }
  .bed {
    fill: var(--border);
    opacity: 0.5;
  }
  .copy {
    fill: color-mix(in srgb, var(--muted) 35%, var(--surface));
    stroke: var(--muted);
    stroke-width: 0.8;
  }
  .voter {
    opacity: 0.4;
  }
  @media (prefers-reduced-motion: no-preference) {
    .pulse-a {
      animation: pulse-a 900ms var(--ease) 1;
    }
    .pulse-b {
      animation: pulse-b 900ms var(--ease) 1;
    }
  }
  @keyframes pulse-a {
    40% {
      opacity: 0.55;
    }
  }
  @keyframes pulse-b {
    40% {
      opacity: 0.55;
    }
  }
</style>
