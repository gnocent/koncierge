<script lang="ts">
  // What is produced, at the head of the drawing: its rate on the same scale of ages as the readers, what is kept and what it takes.
  import { TINTS } from '../../../lib/groupDraw';
  import { reading, span as when, type Reading } from '../../../lib/readout';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { bytes } from '../../../lib/format';
  import type { CurvePoint } from '../../../lib/api';
  import { DASH, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { inBytes } from '../../../lib/volume';
  import type { Facts } from './facts';
  import { madeAt, type Frame } from './frame';
  import { keptSay } from './say';

  let { f, facts, points, now, rate, producers, messages, copy, mean, to, failed = false }: {
    f: Frame;
    facts: Facts;
    /** msg/s, oldest first; `t` in seconds. */
    points: CurvePoint[];
    now: number;
    rate?: number;
    producers?: number;
    messages?: number;
    /** One copy, bytes. */
    copy?: number;
    /** The mean size of a message, bytes. */
    mean?: number;
    /** The flow of the topic. */
    to: string;
    failed?: boolean;
  } = $props();

  // The rate is kept 15 days.
  const KEPT_S = 15 * 86_400;
  const yb = $derived(f.head.y + f.head.h);
  const mid = $derived(f.head.y + f.head.h / 2 + 4);
  const from = $derived(f.scale.x(Math.min(facts.limit?.age ?? f.scale.span, KEPT_S)));

  // The mean of the few pixels around, so that neither the scale nor the step of the measures makes teeth.
  const crest = $derived.by(() => {
    const known = points.map((p) => [f.scale.x(now - p.t), p.v]);
    const out: [number, number][] = [];
    for (let x = from; x <= f.cols.a1; x += 2) {
      let sum = 0, weight = 0;
      for (const [px, v] of known) {
        const e = Math.exp(-(((px - x) / 2.4) ** 2));
        sum += e * v;
        weight += e;
      }
      if (weight > 0.02) out.push([x, sum / weight]);
    }
    return out;
  });
  // The last slice is not over: the rate of the moment goes on to « now ».
  const RECENT_S = 900;
  const line = $derived.by(() => {
    if (!crest.length) return '';
    const last = points[points.length - 1];
    const tail = rate !== undefined && now - last.t < RECENT_S ? rate : undefined;
    const k = (f.head.h - 24) / Math.max(...crest.map((p) => p[1]), tail ?? 0, 1e-9);
    const at = (v: number) => (yb - v * k).toFixed(1);
    return `M${crest.map(([x, v]) => `${x.toFixed(1)} ${at(v)}`).join('L')}${tail === undefined ? '' : `L${f.cols.a1} ${at(tail)}`}`;
  });
  // The scale of ages is not even: a column says the measure drawn nearest to it.
  const cols = $derived(Math.max(1, Math.round((f.cols.a1 - from) / 3)));
  function said(col: number): Reading | null {
    const p = madeAt(points, col, cols, from, f.cols.a1, now, f.scale.x);
    return p && { when: when(p.from * 1000, p.step * 1000), lines: [{ key: 'made', colour: TINTS.produced, name: t('tread.made'), value: `${per(p.v)} msg/s`, also: inBytes(p.v, mean) }] };
  }
  const keptFor = $derived(facts.limit ? t('tread.made.copy', { d: span(facts.limit.age) }) : facts.endless ? t('tread.made.copyNoEnd') : t('tread.made.copyAny'));
</script>

{#if line}
  <g use:reading={{ n: cols, x0: from, x1: f.cols.a1, top: f.head.y + 24, bottom: yb, read: said }}>
    <rect x={from} y={f.head.y + 24} width={Math.max(0, f.cols.a1 - from)} height={Math.max(0, yb - f.head.y - 24)} fill="transparent" />
    <path d={`${line}V${yb}H${crest[0][0].toFixed(1)}Z`} fill="url(#gd-produced)" />
    <path class="crest" data-curve="made" d={line} />
  </g>
{/if}
{#if f.scale.span > KEPT_S && !facts.limit}
  <rect x={f.cols.a0} y={f.head.y + 24} width={Math.max(0, from - f.cols.a0)} height={f.head.h - 24} fill="url(#gd-missing)" />
  <text class="m" x={f.cols.a0 + 4} y={f.head.y + 18} font-size="12">{t('tread.made.only15')}</text>
{/if}
{#if failed && !line}<text class="m" x={f.cols.a0 + 4} y={f.head.y + 18} font-size="12">{t('tread.made.failed')}</text>{/if}
<path class="base" d={`M${f.scale.x(facts.limit?.age ?? f.scale.span)} ${yb}H${f.cols.a1}`} />
<a href={to} data-testid="consumers-produced">
  <DrawPicto name="messages" x={f.cols.name + 2} y={mid - 27} size={24} />
  <text class="b" x={f.cols.name + 35} y={mid - 10} font-size="15">{t('tread.made')}</text>
  <text class="m" x={f.cols.name + 35} y={mid + 9}>{rate === undefined ? DASH : `${per(rate)} msg/s`}</text>
  {#if producers !== undefined}<text class="m" x={f.cols.name + 35} y={mid + 27}>{tn('tread.made.by', producers)}</text>{/if}
</a>
<text class="b" x={f.cols.read} y={mid - 10} font-size="18">{keptSay(messages)}</text>
<text class="m" x={f.cols.read} y={mid + 9}>{t('tread.made.kept')}</text>
<text class="b" x={f.cols.lag} y={mid - 10} font-size="18">{copy === undefined ? DASH : bytes(copy)}</text>
<text class="m" x={f.cols.lag} y={mid + 9}>{keptFor}</text>

<style>
  .crest {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.6;
    stroke-linejoin: round;
  }
  .base {
    stroke: var(--border-strong);
  }
</style>
