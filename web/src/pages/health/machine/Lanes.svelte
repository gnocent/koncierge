<script lang="ts">
  import { room as measured } from '../../../lib/room';
  // What goes through a host on one scale of time: what Kafka writes and gives back, the processor and the memory, the disks, the network.
  import Frieze from '../../../components/group/draw/Frieze.svelte';
  import type { FriezeBand, FriezeBox, FriezeMark, FriezeRow } from '../../../components/group/draw/frieze.types';
  import { bytes, pct, shortDate } from '../../../lib/format';
  import { TINTS } from '../../../lib/groupDraw';
  import { hour, when } from '../../../lib/groupSay';
  import { fewest, type ReadLine } from '../../../lib/readout';
  import { t, tn } from '../../../lib/i18n';
  import { LOAD_THRESHOLDS } from '../../../lib/brokerHealth.svelte';
  import { hostDisk, level } from '../../../lib/limits';
  import type { Lu } from '../address';
  import type { Cells, Facts } from './facts';
  import { hotKey, layers, inUnit, mirror, passes, within } from './lanes';

  let { facts, past = null, from, step, n, now, chosen, declare, onpick }: { facts: Facts; past?: Facts | null; from: number; step: number; n: number; now: number; chosen: Lu | null; /** Where the agents are declared, for who may. */ declare?: string; onpick: (lu: Lu) => void } = $props();

  let at = $state<number | null>(null);
  const col = $derived(at ?? n - 1);
  const end = $derived(from + n * step);
  const brokers = $derived(facts.brokers.slice(0, 5));
  const ins = $derived(layers(brokers, 'in', n));
  const outs = $derived(layers(brokers, 'out', n));
  const oldIn = $derived(past ? layers(past.brokers, 'in', n).at(-1) : undefined);
  const oldOut = $derived(past ? layers(past.brokers, 'out', n).at(-1) : undefined);
  const kin = $derived(layers(facts.brokers, 'in', n).at(-1) ?? []);
  const kout = $derived(layers(facts.brokers, 'out', n).at(-1) ?? []);

  const speed = (v: number | null | undefined) => (v === null || v === undefined ? t('mhealth.disk.unknown') : t('mhealth.perSecond', { v: bytes(v) }));
  const share = (v: number) => pct(v * 100);
  const load = (name: string, v: number | null | undefined, unknown: string): FriezeRow => {
    if (v === null || v === undefined) return { name, values: [unknown] };
    const l = level(v, LOAD_THRESHOLDS);
    return { name, values: [share(v)], level: l === 'ok' ? undefined : l };
  };

  const bands = $derived.by((): FriezeBand[] => {
    const one = inUnit(brokers.flatMap((b) => [b.in[col], b.out[col]]));
    const kafka: FriezeBand = {
      id: 'kafka', icon: 'broker', name: t('mhealth.band.kafka'), sub: t('mhealth.band.byBroker'), part: 1.6, pickable: true,
      head: [t('mhealth.band.writtenUnit', { unit: one.unit }), t('mhealth.band.readUnit', { unit: one.unit })],
      rows: brokers.map((b) => ({ name: `broker ${b.id}`, values: [b.in[col], b.out[col]].map((v) => (v === null || v === undefined ? '–' : one.say(v))) })),
    };
    if (facts.none) return [kafka, { id: 'none', icon: 'machine', name: t('mhealth.band.machine'), sub: t('mhealth.band.noAgent'), part: 1, rows: [] }];
    const named = (names: string[]) => (names.length > 1 ? undefined : names[0]);
    return [
      kafka,
      {
        id: 'cpu', icon: 'cpu', name: t('mhealth.band.processor'), sub: t('mhealth.band.andMemory'), part: 1, pickable: true,
        rows: [load(t('mhealth.band.memory'), facts.mem.cells[col], t('mhealth.band.memoryUnknown')), load(t('mhealth.band.processorRow'), facts.cpu.cells[col], t('mhealth.band.processorUnknown'))],
      },
      {
        id: 'io', icon: 'disk-write', name: tn('mhealth.band.disk', facts.devices.length || 1), sub: facts.devices.length ? (named(facts.devices) ?? tn('mhealth.band.disks', facts.devices.length)) : undefined, part: 1, pickable: true,
        rows: [{ name: t('mhealth.band.written'), values: [speed(facts.written[col])] }, { name: t('mhealth.band.read'), values: [speed(facts.read[col])] }],
      },
      {
        id: 'net', icon: 'net-in', name: t('mhealth.band.network'), sub: facts.nics.length ? (named(facts.nics) ?? tn('mhealth.band.interfaces', facts.nics.length)) : undefined, part: 1, pickable: true,
        rows: [{ name: t('mhealth.band.received'), values: [speed(facts.received[col])] }, { name: t('mhealth.band.sent'), values: [speed(facts.sent[col])] }],
      },
    ];
  });

  // Under the pointer: each broker apart (the layers add up), else the two curves of the band.
  const read = (id: string) => (i: number, aimed?: string): ReadLine[] | { lines: ReadLine[]; more?: string } => {
    const one = (key: string, colour: string, name: string, v: number | null | undefined, say: (v: number) => string): ReadLine => ({ key, colour, name, value: v === null || v === undefined ? null : say(v), ...(v === null || v === undefined ? {} : { rank: v }) });
    if (id === 'kafka')
      return fewest(brokers.flatMap((b, j) => {
        const flow = (floor: boolean) => (v: number) => `${floor ? '≥ ' : b.estimated ? '≈ ' : ''}${speed(v)}`;
        return [one(`in${j}`, TINTS.produced, `broker ${b.id}, ${t('mhealth.legend.written')}`, b.in[i], flow(b.partialIn.includes(i))), one(`out${j}`, TINTS.read, `broker ${b.id}, ${t('mhealth.legend.read')}`, b.out[i], flow(b.partialOut.includes(i)))];
      }).map((l) => ({ ...l, on: l.key === aimed })));
    if (id === 'cpu') return [one('mem', TINTS.plain, t('mhealth.band.memory'), facts.mem.cells[i], share), one('cpu', TINTS.cpu, t('mhealth.band.processorRow'), facts.cpu.cells[i], share)];
    if (id === 'io') return [one('up', TINTS.produced, t('mhealth.band.written'), facts.written[i], speed), one('down', TINTS.read, t('mhealth.band.read'), facts.read[i], speed)];
    if (id === 'net') return [one('up', TINTS.plain, t('mhealth.band.received'), facts.received[i], speed), one('down', TINTS.plain, t('mhealth.band.sent'), facts.sent[i], speed)];
    return [];
  };
  const spoken = $derived(bands.map((b) => ({ ...b, read: read(b.id) })));

  // Since when: the last disk that went over its limit (the first one past a day), and those that were over already.
  const crossing = $derived(facts.mute ? { inside: [], before: [] } : passes(facts, hostDisk.warn, from, step));
  const long = $derived(end - from > 86_400_000);
  const names = (disks: Facts['disks']) => disks.map((d) => d.name ?? t('mhealth.disk.system')).join(', ');
  const marks = $derived.by((): FriezeMark[] => {
    const out: FriezeMark[] = [];
    const p = long ? crossing.inside[0] : crossing.inside.at(-1);
    if (p) out.push({ at: p.at, words: t(long ? 'mhealth.band.passesDay' : 'mhealth.band.passes', { disk: names([p.disk]), p: share(hostDisk.warn), time: hour(p.at / 1000), day: shortDate(p.at) }) });
    if (facts.hot?.to) out.push({ at: facts.hot.from, to: facts.hot.to, tone: 'bad', words: t(hotKey(facts.hot.what), { from: hour(facts.hot.from / 1000), to: hour(facts.hot.to / 1000) }) });
    return out;
  });
  const before = $derived(crossing.before.length ? (crossing.before.length > 3 ? tn('mhealth.band.before', crossing.before.length) : `${names(crossing.before)} ≥ ${share(hostDisk.warn)}`) : undefined);
  const holes = $derived(
    facts.mute?.since ? [{ from: facts.mute.since, to: end, bands: ['cpu', 'io', 'net'], words: `${t('mhealth.band.muteHole')} ${t('mhealth.band.muteSinceHole', { time: when(facts.mute.since / 1000, facts.now / 1000) })}` }] : [],
  );
  // The height left to the bands, so that the page holds in the window.
  let room = $state(0);
  const top = (cells: Cells[]) => Math.max(0, ...cells.flatMap((c) => c.map((v) => v ?? 0)));
</script>

{#snippet band(id: string, { y, h, F }: FriezeBox)}
  {#if id === 'kafka'}
    {@const m = mirror(y + 18, h - 22, [kin, oldIn ?? []], [kout, oldOut ?? []])}
    {@render F.base(m.base)}
    {#each [...ins.keys()].reverse() as j (j)}
      <g class:edge={j < ins.length - 1}>
        {@render F.curve(ins[j], m.base, m.upH, m.up, { paint: 'produced', key: `in${j}` })}
        {@render F.curve(outs[j], m.base, -m.downH, m.down, { paint: 'read', key: `out${j}` })}
      </g>
    {/each}
    {#if oldIn}{@render F.curve([], m.base, m.upH, m.up, { past: oldIn })}{/if}
    {#if oldOut}{@render F.curve([], m.base, -m.downH, m.down, { past: oldOut })}{/if}
    {#if m.up}{@render F.level(m.base - m.upH, speed(m.up))}{/if}
    <!-- At the edges of the period its words would leave the drawing. -->
    {#if at === null && F.a > 100 && m.up && Math.abs(kin.indexOf(m.up) / n - 0.5) < 0.4}{@render F.peak(kin, m.base, m.upH, m.up, (v, i) => `${speed(v)} · ${hour((from + (i + 0.5) * step) / 1000)}`, 'produced')}{/if}
    {@render F.dot(m.base - (kin[F.col] ?? 0) * (m.up ? m.upH / m.up : 0), 'produced')}
  {:else if id === 'none'}
    {@const mid = (F.a + F.b) / 2}
    {@const wide = Math.min(F.b - F.a, 420)}
    {@const act = t('mhealth.band.declare')}
    <g data-testid="machine-health-none">
      {@render F.hole(from, end, y, h)}
      <rect class="plate" x={mid - wide / 2} y={y + h / 2 - 34} width={wide} height={declare ? 68 : 34} rx="8" />
      <text class="b" x={mid} y={y + h / 2 - 12} text-anchor="middle">{t('mhealth.band.notCollected')}</text>
      {#if declare}
        <a href={declare} data-testid="machine-health-declare">
          <rect class="pick" x={mid - act.length * 4 - 20} y={y + h / 2 + 1} width={act.length * 8 + 40} height="24" rx="7" />
          <text class="b on" x={mid} y={y + h / 2 + 18} text-anchor="middle">{act} ↗</text>
        </a>
      {/if}
    </g>
  {:else if id === 'cpu'}
    {@const base = y + h}
    {@render F.level(y + 6, share(1))}
    {@render F.level(base - (h - 6) / 2, share(0.5))}
    {@render F.curve(facts.mem.cells, base, h - 6, 1, { paint: 'plain', past: past?.mem.cells, key: 'mem' })}
    {@render F.curve(facts.cpu.cells, base, h - 6, 1, { paint: 'cpu', past: past?.cpu.cells, key: 'cpu' })}
    {@render F.base(base)}
    {#if facts.hot}{@render F.peak(facts.cpu.cells, base, h - 6, 1, share, 'bad')}{/if}
  {:else}
    {@const [up, down] = id === 'io' ? [facts.written, facts.read] : [facts.received, facts.sent]}
    {@const [was, wasDown] = id === 'io' ? [past?.written, past?.read] : [past?.received, past?.sent]}
    {@const m = mirror(y, h, [up, was ?? []], [down, wasDown ?? []])}
    {@render F.base(m.base)}
    {#if was}{@render F.curve([], m.base, m.upH, m.up, { past: was })}{/if}
    {#if wasDown}{@render F.curve([], m.base, -m.downH, m.down, { past: wasDown })}{/if}
    {#if id === 'io'}
      {@render F.curve(up, m.base, m.upH, m.up, { paint: 'produced', key: 'up' })}
      {@render F.curve(down, m.base, -m.downH, m.down, { paint: 'read', key: 'down' })}
    {:else}
      <!-- What the clients send and read; the rest is mostly the replication. -->
      {@render F.curve(up, m.base, m.upH, m.up, { paint: 'plain', key: 'up' })}
      {@render F.curve(within(up, kin), m.base, m.upH, m.up, { paint: 'produced' })}
      {@render F.curve(down, m.base, -m.downH, m.down, { paint: 'plain', key: 'down' })}
      {@render F.curve(within(down, kout), m.base, -m.downH, m.down, { paint: 'read' })}
    {/if}
    {#if top([up])}{@render F.level(m.base - m.upH, speed(m.up))}{/if}
  {/if}
{/snippet}

<div class="bands" {@attach measured((w, h) => { room = h; })}>
<Frieze
  label={t('mhealth.band.machine')}
  {from}
  {end}
  {now}
  {n}
  bind:at
  bands={spoken}
  {band}
  h={facts.none ? 300 : Math.min(480, Math.max(320, room))}
  chosenBand={chosen && 'band' in chosen ? chosen.band : ''}
  onpick={(id) => onpick({ band: id as 'kafka' })}
  {marks}
  {holes}
  {before}
/>
</div>

<style>
  .bands {
    flex: 1 1 0;
    min-height: 480px;
    overflow: hidden;
  }
  @media (min-width: 1101px) and (min-height: 700px) {
    .bands {
      min-height: 320px;
    }
  }
  .edge :global(path:not([fill='none'])) {
    display: none;
  }
  .plate {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .pick {
    fill: var(--accent);
  }
  text.b.on {
    fill: #fff;
  }
</style>
