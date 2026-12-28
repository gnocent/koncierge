<script lang="ts">
  // What goes through a broker on one scale of time: what it writes and gives back against its neighbours, the replication, what it
  // leads, the processor and the memory, its disk.
  import Frieze from '../../../components/group/draw/Frieze.svelte';
  import type { FriezeBand, FriezeBox, FriezeHole, FriezeMark, FriezeRow } from '../../../components/group/draw/frieze.types';
  import { LOAD_THRESHOLDS } from '../../../lib/brokerHealth.svelte';
  import { bytes, num, pct, shortDate } from '../../../lib/format';
  import { TINTS } from '../../../lib/groupDraw';
  import { hour, when } from '../../../lib/groupSay';
  import type { ReadLine } from '../../../lib/readout';
  import { t, tn } from '../../../lib/i18n';
  import { level, type Thresholds } from '../../../lib/limits';
  import type { Lu } from '../address';
  import { inUnit, mirror, passes } from '../machine/lanes';
  import type { Disk, Facts } from './facts';
  import type { Cells, Series } from './lanes';

  let { facts, series: s, past = null, now, limits, chosen, onpick, h: height = 540, at = $bindable(null) }: { facts: Facts; series: Series; past?: Series | null; now: number; limits: Thresholds; chosen: Lu | null; onpick: (lu: Lu) => void; h?: number; at?: number | null } = $props();

  const col = $derived(at ?? s.n - 1);
  const end = $derived(s.from + s.n * s.step);
  const long = $derived(end - s.from > 86_400_000);
  const worst = $derived([...facts.disks].sort((a, b) => (b.used ?? -1) - (a.used ?? -1))[0] as Disk | undefined);
  const about = $derived(s.estimated ? '≈ ' : '');

  const unknown = () => t('mhealth.disk.unknown');
  const speed = (v: number | null) => (v === null ? unknown() : t('mhealth.perSecond', { v: bytes(v) }));
  const share = (v: number) => pct(v * 100);
  const count = (v: number | null) => (v === null ? '–' : num(v));
  const loud = (l: string | null) => (l === 'warn' || l === 'bad' ? l : undefined);
  const load = (name: string, v: number | null, none: string): FriezeRow => (v === null ? { name, values: [none] } : { name, values: [share(v)], level: loud(level(v, LOAD_THRESHOLDS)) });

  // The processor of the broker is its own; at the fallback, that of its machine says so.
  const processorRow = $derived(s.cpuOfMachine ? t('hbroker.band.processorMachine') : t('hbroker.band.processorOwn'));
  const bands = $derived.by((): FriezeBand[] => {
    const out = s.isr[col];
    const used = s.disk[col];
    const free = at === null ? (worst?.free ?? null) : used !== null && worst?.size ? (1 - used) * worst.size : null;
    const rates = [s.written.own[col], s.read.own[col], s.written.mid[col], s.read.mid[col]];
    const one = inUnit(rates);
    const said = (v: number | null) => (v === null ? '–' : one.say(v));
    return [
      {
        id: 'kafka', icon: 'broker', name: t('mhealth.band.kafka'), sub: t(s.sameRack ? 'hbroker.band.rack' : 'hbroker.band.others'), part: 1.6, pickable: true,
        head: [t('mhealth.band.writtenUnit', { unit: one.unit }), t('mhealth.band.readUnit', { unit: one.unit })],
        rows: [
          { name: `broker ${facts.id}`, values: [s.written.own[col], s.read.own[col]].map((v) => (v === null ? '–' : about + one.say(v))) },
          { name: t('hbroker.median'), values: [said(s.written.mid[col]), said(s.read.mid[col])] },
          { name: t('hbroker.band.ofCluster'), values: [s.written.share[col], s.read.share[col]].map((v) => (v === null ? '–' : share(v))) },
        ],
      },
      {
        id: 'replication', icon: 'copies', name: t('hbroker.band.replication'), sub: t('hbroker.band.andIsr'), part: 1, pickable: true,
        rows: [
          { name: t('hbroker.band.receives'), values: [s.copied[col] === null ? unknown() : `≈ ${speed(s.copied[col])}`] },
          { name: t('hbroker.band.sends'), values: [s.served[col] === null ? unknown() : `≈ ${speed(s.served[col])}`] },
          { name: t('hbroker.isr'), values: [count(out)], level: out ? 'bad' : undefined },
        ],
      },
      {
        id: 'leaders', icon: 'crown', name: t('hbroker.band.leaders'), sub: t('hbroker.band.andReplicas'), part: 1, pickable: true,
        rows: [{ name: t('hbroker.band.replicasRow'), values: [count(s.replicas[col])] }, { name: t('hbroker.band.leadersRow'), values: [count(s.leaders[col])] }],
      },
      {
        id: 'cpu', icon: 'cpu', name: t('mhealth.band.processor'), sub: t('mhealth.band.andMemory'), part: 1, pickable: true,
        rows: [load(t('mhealth.band.memory'), s.mem[col], t('mhealth.band.memoryUnknown')), load(s.cpu[col] === null ? t('mhealth.band.processorRow') : processorRow, s.cpu[col], t('mhealth.band.processorUnknown'))],
      },
      {
        id: 'disk', icon: 'disk', name: worst?.name ?? t('mhealth.band.disk.one'), sub: worst?.name ? t('hbroker.band.fullest') : worst?.size ? bytes(worst.size) : undefined, part: 1, pickable: true,
        rows: [
          { name: t('mhealth.legend.used'), values: [used === null ? unknown() : share(used)], level: used === null ? undefined : loud(level(used, limits)) },
          { name: t('hbroker.band.free'), values: [free === null ? unknown() : bytes(free)] },
        ],
      },
    ];
  });

  // Under the pointer: what each curve of the band reads in that column.
  const read = (id: string) => (i: number): ReadLine[] => {
    const one = (key: string, colour: string, name: string, cells: Cells, say: (v: number) => string): ReadLine => ({ key, colour, name, value: cells[i] === null || cells[i] === undefined ? null : say(cells[i]!) });
    const flow = (v: number) => `${about}${speed(v)}`;
    const est = (v: number) => `≈ ${speed(v)}`;
    const own = `broker ${facts.id}`;
    if (id === 'kafka')
      return [
        one('written', TINTS.produced, `${own}, ${t('mhealth.legend.written')}`, s.written.own, flow),
        one('read', TINTS.read, `${own}, ${t('mhealth.legend.read')}`, s.read.own, flow),
        ...(past
          ? []
          : [one('median0', 'var(--text)', `${t('hbroker.median')}, ${t('mhealth.legend.written')}`, s.written.mid, flow), one('median1', 'var(--text)', `${t('hbroker.median')}, ${t('mhealth.legend.read')}`, s.read.mid, flow)]),
      ];
    if (id === 'replication') return [one('copied', TINTS.plain, t('hbroker.band.receives'), s.copied, est), one('served', TINTS.plain, t('hbroker.band.sends'), s.served, est), one('isr', TINTS.bad, t('hbroker.isr'), s.isr, num)];
    if (id === 'leaders') return [one('replicas', TINTS.kept, t('hbroker.band.replicasRow'), s.replicas, num), one('leaders', TINTS.kept, t('hbroker.band.leadersRow'), s.leaders, num)];
    if (id === 'cpu') return [one('mem', TINTS.plain, t('mhealth.band.memory'), s.mem, share), one('cpu', TINTS.cpu, processorRow, s.cpu, share)];
    return [one('disk', TINTS.kept, t('mhealth.legend.used'), s.disk, share)];
  };
  const spoken = $derived(bands.map((b) => ({ ...b, read: read(b.id) })));

  const lost = $derived(facts.lost?.since ?? null);
  const marks = $derived.by((): FriezeMark[] => {
    const out: FriezeMark[] = [];
    if (worst && facts.disks.length === 1) {
      const p = passes({ disks: [{ level: worst.level, cells: s.disk } as never] }, limits.warn, s.from, s.step).inside.at(-1);
      if (p) out.push({ at: p.at, words: t(long ? 'mhealth.band.passesDay' : 'mhealth.band.passes', { disk: t('mhealth.band.disk.one'), p: share(limits.warn), time: hour(p.at / 1000), day: shortDate(p.at) }) });
    }
    const back = facts.isr.back;
    // It may have begun before the period, whose left edge it then starts from.
    if (back && !long) out.push({ at: Math.max(back.from, s.from), to: back.to, tone: 'bad', words: tn('hbroker.band.behind', back.max, { from: hour(back.from / 1000), to: hour(back.to / 1000) }) });
    if (facts.mute?.since) out.push({ at: facts.mute.since, words: t('mhealth.muteSince', { time: when(facts.mute.since / 1000, facts.now / 1000) }) });
    // Lost before the period: said at the left edge, not on a line outside the drawing.
    if (lost && lost >= s.from) out.push({ at: lost, tone: 'bad', words: t('hbroker.band.lostAt', { time: hour(lost / 1000) }) });
    return out;
  });
  const before = $derived(lost && lost < s.from ? t('hbroker.band.lostAt', { time: `${shortDate(lost)} ${hour(lost / 1000)}` }) : undefined);
  const holes = $derived.by((): FriezeHole[] => {
    const out: FriezeHole[] = [];
    if (facts.none) out.push({ from: s.from, to: end, bands: ['cpu'], words: t('hbroker.band.noAgent') });
    if (facts.mute?.since) out.push({ from: facts.mute.since, to: end, bands: ['cpu'] });
    if (lost) out.push({ from: lost, to: end, bands: ['replication', 'cpu', 'disk'] });
    return out;
  });
  const most = (cells: Cells) => Math.max(0, ...cells.map((v) => v ?? 0));
  const out = $derived(s.isr.map((v) => v || null));
</script>

{#snippet band(id: string, { y, h, F }: FriezeBox)}
  {#if id === 'kafka'}
    {@const m = mirror(y + 18, h - 18, [s.written.own, s.written.hi, past?.written.own ?? []], [s.read.own, s.read.hi, past?.read.own ?? []])}
    {@const up = m.up ? m.upH / m.up : 0}
    {@const down = m.down ? m.downH / m.down : 0}
    {@render F.curve(s.written.own, m.base, m.upH, m.up, { paint: 'produced', key: 'written' })}
    {@render F.curve(s.read.own, m.base, -m.downH, m.down, { paint: 'read', key: 'read' })}
    {#if past}
      {@render F.curve([], m.base, m.upH, m.up, { past: past.written.own })}
      {@render F.curve([], m.base, -m.downH, m.down, { past: past.read.own })}
    {:else}
      <!-- The others over the broker: their range, and their median. -->
      {#each [[s.written, -up], [s.read, down]] as const as [w, k], i (i)}
        {@const known = [...w.mid.keys()].filter((c) => w.mid[c] !== null)}
        {@const line = (cells: Cells, list: number[]) => list.map((c) => `${F.mid(c)} ${m.base + cells[c]! * k}`).join('L')}
        {#if known.length > 1}
          <path class="others" d="M{line(w.hi, known)}L{line(w.lo, [...known].reverse())}Z" />
          <path class="median" data-curve="median{i}" d="M{line(w.mid, known)}" />
        {/if}
      {/each}
    {/if}
    {@render F.base(m.base)}
    {#if m.up}{@render F.level(m.base - m.upH, speed(m.up))}{/if}
    {#if at === null && F.a > 100 && most(s.written.own) && Math.abs(s.written.own.indexOf(most(s.written.own)) / s.n - 0.5) < 0.4}
      {@render F.peak(s.written.own, m.base, m.upH, m.up, (v, i) => `${speed(v)} · ${long ? shortDate(s.from + (i + 0.5) * s.step) : hour((s.from + (i + 0.5) * s.step) / 1000)}`, 'produced')}
    {/if}
    {@render F.dot(m.base - (s.written.own[F.col] ?? 0) * up, 'produced')}
    {@render F.dot(m.base + (s.read.own[F.col] ?? 0) * down, 'read')}
  {:else if id === 'replication'}
    {@const m = mirror(y, h, [s.copied, past?.copied ?? []], [s.served, past?.served ?? []])}
    {@render F.curve(s.copied, m.base, m.upH, m.up, { paint: 'plain', past: past?.copied, key: 'copied' })}
    {@render F.curve(s.served, m.base, -m.downH, m.down, { paint: 'plain', past: past?.served, key: 'served' })}
    {@render F.base(m.base)}
    {#if m.up}{@render F.level(m.base - m.upH, speed(m.up))}{/if}
    {#if most(s.isr)}{@render F.curve(out, y + h, h - 3, most(s.isr), { paint: 'bad', key: 'isr' })}{/if}
  {:else if id === 'leaders'}
    {@const max = Math.max(most(s.replicas), most(past?.replicas ?? []))}
    {@const base = y + h}
    {@render F.curve(s.replicas, base, h - 7, max, { paint: 'kept', past: past?.replicas, key: 'replicas' })}
    {@render F.curve(s.leaders, base, h - 7, max, { paint: 'kept', past: past?.leaders, key: 'leaders' })}
    {@render F.base(base)}
    {#if max}{@render F.level(base - (h - 7), num(max))}{/if}
  {:else if id === 'cpu'}
    {@const base = y + h}
    {@render F.level(y + 6, share(1))}
    {@render F.curve(s.mem, base, h - 6, 1, { paint: 'plain', past: past?.mem, key: 'mem' })}
    {@render F.curve(s.cpu, base, h - 6, 1, { paint: 'cpu', past: past?.cpu, key: 'cpu' })}
    {@render F.base(base)}
  {:else}
    {@const base = y + h}
    {@render F.level(y + 6, share(1))}
    {@render F.curve(s.disk, base, h - 6, 1, { paint: 'kept', past: past?.disk, key: 'disk' })}
    <path class="warn" d="M{F.a} {base - limits.warn * (h - 6)}H{F.b}" />
    <path class="bad" d="M{F.a} {base - limits.bad * (h - 6)}H{F.b}" />
    {@render F.base(base)}
  {/if}
{/snippet}

<Frieze
  label={t('hbroker.band.label')}
  from={s.from}
  {end}
  {now}
  n={s.n}
  bind:at
  bands={spoken}
  {band}
  h={height}
  chosenBand={!chosen ? '' : 'disk' in chosen ? 'disk' : chosen.band}
  onpick={(id) => onpick({ band: id as 'kafka' })}
  {marks}
  {before}
  {holes}
/>

<style>
  .others {
    fill: color-mix(in srgb, var(--muted) 24%, transparent);
  }
  .median {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.25;
  }
  .warn,
  .bad {
    stroke: var(--warn);
    stroke-width: 1.25;
  }
  .bad {
    stroke: var(--bad);
  }
</style>
