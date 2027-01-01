<script lang="ts">
  // The day of a cluster: what is produced (area and line) and what is read (line), on ONE scale, the one of this cluster, above its health
  // band, on one axis of time. What was not measured is hatched, never drawn at zero.
  import type { FleetLevels, FleetRates } from '../../lib/api/home';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { area, tint } from '../../lib/groupDraw';
  import { per } from '../../lib/groupSay';
  import { t, type Key } from '../../lib/i18n';
  import { reading, span } from '../../lib/readout';
  import { estimated } from '../../lib/volume';
  import Band from './Band.svelte';
  import { onAxis } from './rates';

  interface Props {
    rates: FleetRates | undefined;
    levels: FleetLevels | undefined;
    /** The height of the curves and of the band. */
    h: number;
    band: number;
    /** The end of the axis and its length, Unix ms. */
    axisEnd: number;
    period: number;
    /** Why there is no curve, when it is not there. */
    why?: 'first' | 'computing' | 'unavailable';
    /** A small card says it in few words. */
    small?: boolean;
  }

  let { rates, levels, h, band, axisEnd, period, why, small = false }: Props = $props();

  let box = $state(0);
  const W = $derived(Math.max(20, box));
  const made = $derived(onAxis(rates?.produced ?? [], rates?.to, axisEnd, period));
  const read = $derived(onAxis(rates?.read ?? [], rates?.to, axisEnd, period));
  const madeBytes = $derived(onAxis(rates?.produced_bytes ?? [], rates?.to, axisEnd, period));
  const readBytes = $derived(onAxis(rates?.read_bytes ?? [], rates?.to, axisEnd, period));
  const measured = $derived(made.cells.some((v) => v !== null) || read.cells.some((v) => v !== null));
  const most = $derived(Math.max(1e-9, ...made.cells.map((v) => v ?? 0), ...read.cells.map((v) => v ?? 0)));
  const k = $derived((h - 3) / most);
  const left = $derived(W * made.start);
  const right = $derived(W * made.end);
  const plot = $derived({ x0: left, x1: right, base: h - 1, k });
  const shapes = $derived(measured ? area(made.cells, plot) : []);
  const lines = $derived(measured ? area(read.cells, plot) : []);
  // The stretches not measured, as columns.
  const gaps = $derived.by(() => {
    if (!measured) return [{ x: 0, w: W }];
    const out: { x: number; w: number }[] = [];
    const step = (right - left) / (made.cells.length || 1);
    made.cells.forEach((v, i) => {
      if (v !== null || read.cells[i] !== null) return;
      const last = out[out.length - 1];
      if (last && Math.abs(last.x + last.w - (left + i * step)) < 0.01) last.w += step;
      else out.push({ x: left + i * step, w: step });
    });
    // The rates may stop before the end of the axis: nothing is drawn as if it were known. Less than a point is only the two axes not falling together.
    if (left > step) out.unshift({ x: 0, w: left });
    if (W - right > step) out.push({ x: right, w: W - right });
    return out;
  });
  const said = $derived(why ? (why === 'first' && small ? t('park.cards.curveSoon') : t(`park.rates.${why}` as Key)) : '');
  const text = $derived(said ? fitMiddle(said, W - 12, '12px sans-serif') : '');
  const plate = $derived(Math.min(W, textWidth(text, '12px sans-serif') + 10));

  const WORDS = { ok: 'park.row.level.ok', warn: 'park.row.level.warn', bad: 'park.row.level.bad', none: 'park.legend.none' } as const;
  const health = (time: number): { word: string; colour: string } => {
    const slots = levels?.slots;
    if (!levels || !slots?.length) return { word: t(WORDS.none), colour: 'var(--muted)' };
    const s = slots[Math.max(0, Math.min(slots.length - 1, Math.floor(((time - levels.from_ms) / (levels.to_ms - levels.from_ms)) * slots.length)))];
    if (s.no_history) return { word: t(WORDS.none), colour: 'var(--muted)' };
    if (s.level === 'high' || s.level === 'unreachable') return { word: t(WORDS.bad), colour: 'var(--bad)' };
    if (s.level === 'medium') return { word: t(WORDS.warn), colour: 'var(--warn)' };
    return { word: t(WORDS.ok), colour: 'var(--ok)' };
  };
  // With no curve, the pointer reads the health, slot by slot.
  const slots = $derived(levels?.slots.length ?? 0);
  const healthAt = (i: number) => {
    const step = (levels!.to_ms - levels!.from_ms) / slots, time = levels!.from_ms + i * step, hl = health(time + step / 2);
    return { when: span(time, step), lines: [{ key: 'health', colour: hl.colour, name: t('park.cards.health'), value: hl.word }] };
  };
  // No message makes no byte, with no bound.
  const bytesOf = (b: number | null | undefined, floor?: boolean) => (b === null || b === undefined ? undefined : estimated(b, floor && b > 0));
  const at = (i: number) => {
    const v = made.cells[i], r = read.cells[i], time = made.from + i * made.step, hl = health(time + made.step / 2);
    return {
      when: span(time, made.step),
      lines: [
        { key: 'produced', colour: 'var(--series-1)', name: t('park.legend.produced'), value: v === null || v === undefined ? null : `${per(v)} msg/s`, also: bytesOf(madeBytes.cells[i], rates?.produced_bytes_partial) },
        { key: 'read', colour: 'var(--series-2)', name: t('park.legend.read'), value: r === null || r === undefined ? null : `${per(r)} msg/s`, also: bytesOf(readBytes.cells[i], rates?.read_bytes_partial) },
        { key: 'health', colour: hl.colour, name: t('park.cards.health'), value: hl.word },
      ],
      more: t('park.cards.scale'),
    };
  };
</script>

<div class="jour" bind:clientWidth={box}>
  <svg width={W} height={h + 2 + band} role="img" aria-label={t(levels?.span === '7d' ? 'park.band.7d' : 'park.band.24h')}>
    <g data-testid="fleet-curve" use:reading={measured ? { n: made.cells.length, x0: left, x1: right, top: 0, bottom: h, read: at } : { n: slots || 1, x0: 0, x1: W, top: 0, bottom: h, read: slots ? healthAt : () => null }}>
      <!-- The pointer reads the day above the curves as well as on them. -->
      <rect x="0" y="0" width={W} height={h} fill="transparent" />
      {#each gaps as g (g.x)}<rect x={g.x} y="0" width={g.w} height={h} fill="url(#gd-missing)" />{/each}
      {#each shapes as s (s.line)}
        <path d={s.fill} fill={tint('produced', 'bed')} />
        <path class="made" d={s.line} data-curve="produced" />
      {/each}
      {#each lines as s (s.line)}<path class="lus" d={s.line} data-curve="read" />{/each}
    </g>
    {#if text}
      <rect class="plate" x={W / 2 - plate / 2} y={h / 2 - 8} width={plate} height="16" />
      <text x={W / 2} y={h / 2 + 4} font-size="12" text-anchor="middle">{text}</text>
    {/if}
    <!-- The rect gives « Expliquer » a zone that is seen: a band is 5 px high. -->
    <g data-anchor="sante"><rect x="0" y={h - 1} width={W} height={band + 3} fill="none" /><Band {levels} x={0} y={h + 2} w={W} h={band} /></g>
  </svg>
</div>

<style>
  .jour {
    min-width: 0;
  }
  svg {
    display: block;
  }
  .made,
  .lus {
    fill: none;
    stroke-width: 1.5;
    stroke-linejoin: round;
  }
  .made {
    stroke: var(--series-1);
  }
  .lus {
    stroke: var(--series-2);
  }
  .plate {
    fill: var(--surface);
  }
  text {
    fill: var(--muted);
  }
</style>
