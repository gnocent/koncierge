<script lang="ts">
  // The copy of a job in time: a layer for each broker that receives, what is copied up to the last reading, dotted what is estimated,
  // and at the right who receives and when each is done. Nothing is estimated that the server does not say.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { MoveJob, MoveProgress } from '../../lib/api/actions';
  import { bytes, timeOfDay } from '../../lib/format';
  import { rackTint, timeAxis, TINTS } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import type { Next } from '../../lib/again.svelte';
  import { minutesAt } from '../../lib/localDate';
  import { pauses } from '../../lib/moves';
  import { fewest, reading, span, type Reading } from '../../lib/readout';
  import { atTime, marked, pictureOf, spread, type Layer, type Picture } from './time';

  let {
    job,
    progress,
    racks,
    silent,
    picked,
    pickedHost,
    nextOf,
    nextHost,
    onpick,
    onhost,
  }: {
    job: MoveJob;
    progress: MoveProgress;
    racks: string[];
    silent?: number;
    picked: number | null;
    pickedHost: string | null;
    /** What a second click on this broker, on this machine, does. */
    nextOf: (id: number, name: string) => Next | undefined;
    nextHost: (host: string) => Next | undefined;
    onpick: (id: number) => void;
    onhost: (host: string) => void;
  } = $props();

  const p = $derived(pictureOf(job, progress, silent !== undefined));
  const stops = $derived(pauses(progress.samples));
  // A rack has no sheet of its own: a click only sets its layer apart.
  let rack = $state<string | null>(null);

  const colour = (l: Layer) => (l.unit === 'total' ? TINTS.plain : TINTS[rackTint(l.rack, racks)]);
  const name = (l: Layer) =>
    l.unit === 'total' ? t('movesp.time.all') : l.unit === 'broker' ? t('movesp.draw.broker', { id: l.name }) : l.others ? t('movesp.time.others', { rack: l.name }) : l.name;
  const chosen = (l: Layer) => (l.unit === 'broker' ? picked === l.brokers[0] : l.unit === 'machine' ? pickedHost === l.name : l.unit === 'rack' && rack === l.key);
  const choose = (l: Layer) => {
    if (l.unit === 'broker') onpick(l.brokers[0]);
    else if (l.unit === 'machine') onhost(l.name);
    else if (l.unit === 'rack') rack = rack === l.key ? null : l.key;
  };
  const nextL = (l: Layer) => (l.unit === 'broker' ? nextOf(l.brokers[0], name(l)) : l.unit === 'machine' && !l.others ? nextHost(l.name) : undefined);
  const lastEnd = $derived(p ? Math.max(0, ...p.layers.filter((l) => !l.done).map((l) => l.end ?? 0)) : 0);
  // The words of the Drawing: cancelled, over with failures; done only at the date the server says.
  const word = (l: Layer) =>
    l.cancelled ? t('movesp.draw.cancelled') : l.done && l.failed ? t('movesp.draw.ended') : l.end === null ? '—' : t(l.done ? 'movesp.time.done' : 'movesp.time.around', { time: timeOfDay(l.end) });
  const note = $derived.by(() => {
    if (!p) return '';
    if (p.why === 'silent') return t('movesp.time.silent', { time: timeOfDay(silent!) });
    if (p.why === 'muted') return tn('movesp.time.why.muted', p.muted.length, { ids: p.muted.join(', ') });
    if (p.why === 'interrupted') return p.sizesAt ? t('movesp.time.why.interrupted', { time: timeOfDay(p.sizesAt) }) : t('movesp.interrupted');
    return p.why && p.why !== 'over' ? t(`movesp.time.why.${p.why}`) : '';
  });

  // A column of the pointer is a few pixels: a layer is a stock, said at the end of its step.
  function read(pic: Picture, n: number, col: number, aimed?: string): Reading | null {
    const step = (pic.to - pic.from) / n;
    const said = atTime(pic, Math.min(pic.to, pic.from + (col + 1) * step));
    if (!said) return null;
    // The one aimed at also says what it has to receive.
    const lines = pic.layers.map((l, i) => ({ key: l.key, colour: colour(l), name: l.key === aimed ? t('movesp.time.nameOf', { name: name(l), total: bytes(l.total) }) : name(l), value: marked(bytes(said.values[i]), l.atLeast, said.estimated), rank: said.values[i], on: l.key === aimed }));
    const few = fewest(lines);
    return { when: span(pic.from + col * step, step), lines: few.lines, more: few.more };
  }

  /** The steps of the axis of the bytes: round in binary units, six marks at most. */
  function marks(most: number): number[] {
    let unit = 1;
    while (most / unit >= 1024 * 4) unit *= 1024;
    const step = [1, 2, 5, 10, 25, 50, 100, 250, 512, 1024, 2048].find((s) => most / (s * unit) < 6)! * unit;
    return Array.from({ length: Math.floor(most / step) + 1 }, (_, i) => i * step);
  }

  function geometry(pic: Picture, W: number, H: number) {
    const x0 = 66;
    const x1 = W - 150;
    const base = H - 26;
    const y1 = 34;
    const x = (ms: number) => x0 + ((ms - pic.from) / (pic.to - pic.from || 1)) * (x1 - x0);
    const tops = pic.layers.reduce((a, l) => a + Math.max(l.past[l.past.length - 1], l.next[l.next.length - 1] ?? 0), 0);
    const most = Math.max(pic.total, tops);
    const y = (v: number) => base - (v / most) * (base - y1);
    let underPast = pic.past.map(() => 0);
    let underNext = pic.next.map(() => 0);
    const at = (times: number[], values: number[]) => times.map((time, i) => `${x(time).toFixed(1)} ${y(values[i]).toFixed(1)}`);
    const area = (times: number[], over: number[], under: number[]) => `M${at(times, over).join('L')}L${at(times, under).reverse().join('L')}Z`;
    const flat = pic.next.length ? [...pic.next, pic.to] : [];
    const hold = (v: number[]) => (v.length ? [...v, v[v.length - 1]] : []);
    const shapes = pic.layers.map((l) => {
      const over = l.past.map((v, i) => underPast[i] + v);
      const next = l.next.map((v, i) => underNext[i] + v);
      const shape = {
        l,
        past: area(pic.past, over, underPast),
        line: `M${at(pic.past, over).join('L')}`,
        next: next.length ? area(flat, hold(next), hold(underNext)) : '',
        ahead: next.length ? `M${at(flat, hold(next)).join('L')}` : '',
        middle: next.length ? (y(next[next.length - 1]) + y(underNext[underNext.length - 1])) / 2 : (y(over[over.length - 1]) + y(underPast[underPast.length - 1])) / 2,
      };
      underPast = over;
      underNext = next;
      return shape;
    });
    const labels = spread(shapes.map((s) => s.middle), y1, base - 16, 36);
    const axis = timeAxis({ from: pic.from / 1000, now: pic.now / 1000, ahead: (pic.to - pic.now) / 1000, short: true, x0, x1, offsetMin: minutesAt });
    return { x0, x1, x, y, base, y1, most, shapes, labels, hours: axis.hours.filter((h) => h.x - x0 > 56 && x1 - h.x > 14) };
  }
</script>

<div class="time" data-testid="move-time" data-unit={p?.unit} data-why={p?.why ?? undefined} data-series={p?.noSeries ? 'none' : 'kept'}>
  {#if !p}
    <p class="muted" data-testid="move-time-empty">{t(progress.bytes_known ? 'movesp.time.noReading' : 'movesp.time.noSizes')}</p>
  {:else}
    {#if note}<p class="muted note" data-testid="move-time-note">{note}</p>{/if}
    {#if p.noSeries}<p class="muted note" data-testid="move-time-total">{t('movesp.time.noSeries')}</p>{/if}
    <DrawBox label={t('movesp.time.label')} minH={360}>
      {#snippet children(W: number, H: number)}
        {@const g = geometry(p, W, H)}
        {@const nowX = g.x(p.now)}
        <defs>
          {#each g.shapes as s, i (s.l.key)}
            <linearGradient id="mt-{job.id}-{i}" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" style="stop-color: {colour(s.l)}; stop-opacity: .08" />
              <stop offset="1" style="stop-color: {colour(s.l)}; stop-opacity: .45" />
            </linearGradient>
          {/each}
          <pattern id="mt-{job.id}-pause" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <line x1="0" y1="0" x2="0" y2="6" style="stroke: var(--mute); stroke-width: 2; opacity: .45" />
          </pattern>
        </defs>
        <text class="m" x="8" y="14">{t('movesp.time.copied')}</text>
        <text class="m" x={g.x1 + 14} y="14">{t('movesp.draw.take')}</text>
        {#each marks(g.most) as v (v)}
          <line class="grid" x1={g.x0} x2={g.x1} y1={g.y(v)} y2={g.y(v)} />
          <text class="m" x={g.x0 - 8} y={g.y(v) + 4} font-size="12" text-anchor="end">{v ? bytes(v) : '0'}</text>
        {/each}
        {@const n = Math.max(1, Math.round((g.x1 - g.x0) / 6))}
        <g use:reading={{ n, x0: g.x0, x1: g.x1, top: g.y1, bottom: g.base, read: (col, aimed) => read(p, n, col, aimed) }}>
        <rect x={g.x0} y={g.y1} width={Math.max(0, g.x1 - g.x0)} height={Math.max(0, g.base - g.y1)} fill="transparent" />
        {#each g.shapes as s, i (s.l.key)}
          <g class={['layer', chosen(s.l) && 'picked']} data-testid="move-time-layer-{s.l.key}">
            <path d={s.past} fill="url(#mt-{job.id}-{i})" />
            <path class="edge" data-curve={s.l.key} d={s.line} style="stroke: {colour(s.l)}" />
            {#if s.ahead}
              <path d={s.next} fill="url(#mt-{job.id}-{i})" opacity=".35" />
              <path class="edge ahead" data-curve={s.l.key} data-testid="move-time-proj" d={s.ahead} style="stroke: {colour(s.l)}" />
            {/if}
          </g>
        {/each}
        {#each stops as stop (stop.from)}
          {@const from = g.x(Math.max(p.from, stop.from))}
          {@const w = Math.max(2, g.x(stop.to) - from)}
          <g data-testid="move-time-pause">
            <rect x={from} y={g.y1} width={w} height={g.base - g.y1} fill="url(#mt-{job.id}-pause)" />
            <text class="m halo" x={Math.min(Math.max(from + w / 2, g.x0 + 90), g.x1 - 90)} y={g.y1 + 14} font-size="12" text-anchor="middle">{t('movesp.time.pause', { from: timeOfDay(stop.from), to: timeOfDay(stop.to) })}</text>
          </g>
        {/each}
        {#if p.full !== null}
          <path class="full" data-testid="move-time-full" d="M{nowX} {g.y(p.copied)}L{g.x(p.full)} {g.y(p.total)}" />
        {/if}
        </g>
        <line class="now" x1={nowX} x2={nowX} y1={g.y1 - 8} y2={g.base} />
        <text class="b" x={nowX} y={g.base + 18} font-size="12" text-anchor="middle">{p.why === 'silent' || p.why === 'interrupted' || p.why === 'over' ? timeOfDay(p.now) : t('movesp.time.now')}</text>
        {#if p.end !== null}
          {@const ex = g.x(p.end)}
          <g data-testid="move-time-end">
            {#if p.range}<rect class="range" x={g.x(p.range.low)} y={g.y1 - 8} width={Math.max(2, g.x(p.range.high) - g.x(p.range.low))} height={g.base - g.y1 + 8}><title>{t('movesp.time.range', { from: timeOfDay(p.range.low), to: timeOfDay(p.range.high) })}</title></rect>{/if}
            <line class="end" x1={ex} x2={ex} y1={g.y1 - 8} y2={g.base} />
            <text class="b warn halo" x={ex - 8} y={g.base - 10} text-anchor="end">{t('movesp.time.around', { time: timeOfDay(p.end) })}</text>
          </g>
        {/if}
        <!-- An hour that would touch « now » is not written. -->
        {#if nowX - g.x0 >= 73}<text class="m" x={g.x0} y={g.base + 18} font-size="12">{timeOfDay(p.from)}</text>{/if}
        {#each g.hours as h (h.t)}<text class="m" x={h.x} y={g.base + 18} font-size="12" text-anchor="middle">{h.label}</text>{/each}
        <g class="halo">
          <text class="b" x={Math.max(g.x0 + 40, nowX - 66)} y={Math.max(g.y1 + 40, g.y(p.copied) - 26)} font-size="24" text-anchor="middle">{p.atLeast ? '—' : `${Math.round((100 * p.copied) / p.total)} %`}</text>
          <text x={Math.max(g.x0 + 40, nowX - 66)} y={Math.max(g.y1 + 56, g.y(p.copied) - 10)} font-size="12" text-anchor="middle">{t('movesp.time.share')}</text>
        </g>
        {#each g.shapes as s, i (s.l.key)}
          {@const y = g.labels[i]}
          {#if s.l.unit === 'total'}
            <text class="b" x={g.x1 + 14} {y}>{name(s.l)}</text>
          {:else}
            {@const next = nextL(s.l)}
            <DrawPick label={name(s.l)} pressed={chosen(s.l)} zoom={next && { x: g.x1 + 146, y: y - 12, ...next }} onpick={() => choose(s.l)} data-testid="move-time-name-{s.l.key}">
              <rect class={['name', chosen(s.l) && 'picked']} x={g.x1 + 8} y={y - 14} width="140" height="33" rx="6" />
              <text class="b" x={g.x1 + 14} {y}>{name(s.l)}</text>
              <text class={!s.l.done && s.l.end !== null && s.l.end === lastEnd ? 'warn' : 'm'} x={g.x1 + 14} y={y + 15} font-size="12">{word(s.l)}</text>
            </DrawPick>
          {/if}
        {/each}
      {/snippet}
    </DrawBox>
    <p class="legend muted">
      <span><i class="key"></i>{t('movesp.time.sign.copied')}</span>
      {#if p.next.length}<span><i class="key dash"></i>{t('movesp.time.sign.estimated')}</span>{/if}
      {#if p.full !== null}<span><i class="key thin"></i>{t('movesp.time.sign.full', { time: timeOfDay(p.full) })}</span>{/if}
      <span>{t(`movesp.time.sign.layer.${p.unit}`)}</span>
      {#if p.unit !== 'total'}
        {#each racks as r (r)}<span><i class="key rack" style="background: {TINTS[rackTint(r, racks)]}"></i>{r}</span>{/each}
      {/if}
    </p>
  {/if}
</div>

<style>
  .time {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .note,
  .time > p[data-testid='move-time-empty'] {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .grid {
    stroke: var(--border);
  }
  .edge {
    fill: none;
    stroke-width: 1.8;
  }
  .edge.ahead {
    stroke-width: 1.5;
    stroke-dasharray: 4 4;
  }
  .layer.picked .edge {
    stroke-width: 3.5;
  }
  .full {
    fill: none;
    stroke: var(--mute);
    stroke-width: 1;
  }
  .now {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .end {
    stroke: var(--warn);
    stroke-width: 1.6;
    stroke-dasharray: 4 4;
  }
  .range {
    fill: var(--warn);
    opacity: 0.12;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 5;
    stroke-linejoin: round;
  }
  rect.name {
    fill: transparent;
  }
  rect.name.picked {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .key {
    display: inline-block;
    width: 22px;
    height: 10px;
    border: 1px solid var(--rack-n);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--rack-n) 32%, var(--surface));
  }
  .key.dash {
    height: 0;
    border-width: 2px 0 0;
    border-style: dashed;
    border-radius: 0;
  }
  .key.thin {
    height: 0;
    border-width: 1px 0 0;
  }
  .key.rack {
    width: 14px;
    border: 0;
    opacity: 0.7;
  }
</style>
