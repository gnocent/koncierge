<script lang="ts">
  // What is drawn behind the lines: the rail where each message stands at its true hour, the ribbons to the lines shown, the places of the
  // partitions and the heads of the columns. The geometry is `frameOf`'s; nothing here takes the pointer.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitEnd } from '../../../lib/fitText';
  import { t } from '../../../lib/i18n';
  import type { Frame } from './frame';
  import type { Column } from './rows';

  let { order, frame, forms, partitions, chosen, columns, spanLabel, font, odd, json }: {
    order: 'written' | 'size';
    /** The values are read as JSON text: the partitions hold in one column, the value in one. */
    json: boolean;
    frame: Frame;
    /** By message, in the order of the rail. */
    forms: ('bad' | 'warn' | null)[];
    partitions: number[];
    /** The index of the chosen message. */
    chosen: number;
    columns: Column[];
    spanLabel: string;
    font: string;
    /** Those to look at: their partition is named beside the rail when no line shows them. */
    odd: { i: number; text: string }[];
  } = $props();

  const x = $derived(frame.x);
  const mid = $derived((x.rail1 + x.time) / 2);
  const each = $derived((x.lanes1 - x.lanes0) / Math.max(1, partitions.length));
  // The unfolded line may begin above the list or below it: nothing is drawn to it from there.
  const inside = $derived(frame.lines.filter((l) => l.c >= frame.top && l.c <= frame.bottom));
  const on = $derived(json ? undefined : inside.find((l) => l.i === chosen));
  const same = $derived(on ? inside.filter((l) => l.lane === on.lane) : []);
  const seen = $derived(new Set(frame.lines.map((l) => l.i)));
  // Far enough from each other.
  const named = $derived.by(() => {
    let before = -20;
    return odd.filter((o) => !seen.has(o.i)).flatMap((o) => {
      const y = frame.rail[o.i].y;
      if (y - before < 14) return [];
      before = y;
      return [{ ...o, y }];
    });
  });
  const headOf = (c: Column) => c.head || t('mread.list.value');
  // Over the columns that are fields of the value, a word and a line say so; the value as a whole has it as its head already.
  const fields = $derived(frame.columns.filter((c) => c.name));
</script>

<svg width={frame.width} height={frame.height} viewBox={`0 0 ${frame.width} ${frame.height}`} font-size="13" aria-hidden="true">
  <rect class="rail" x={x.rail0} y={frame.top} width={x.rail1 - x.rail0} height={frame.bottom - frame.top} rx="9" />
  {#if frame.shown}
    {@const a = frame.shown.y}
    {@const b = a + frame.shown.h}
    <path class="from" d={`M${x.rail1} ${a}C${mid} ${a} ${mid} ${frame.top} ${x.time - 31} ${frame.top}V${frame.bottom}C${mid} ${frame.bottom} ${mid} ${b} ${x.rail1} ${b}Z`} />
  {/if}
  {#each frame.rail as tick, i (i)}
    <line class={forms[i] ?? 'tick'} x1={x.rail0 + 5} x2={x.rail0 + 5 + (forms[i] ? 30 : tick.length)} y1={tick.y} y2={tick.y} />
  {/each}
  {#if frame.shown}<rect class="seen" x={x.rail0 - 1} y={frame.shown.y} width={x.rail1 - x.rail0 + 2} height={frame.shown.h} rx="5" />{/if}
  {#each named as o (o.i)}<text class={forms[o.i] === 'bad' ? 'badText' : 'warnText'} x={x.rail1 + 7} y={o.y + 4} font-size="12">{o.text}</text>{/each}

  <rect class="lanes" x={x.lanes0} y={frame.top} width={x.lanes1 - x.lanes0} height={frame.bottom - frame.top} rx="9" />
  {#each json ? [] : partitions as p, i (p)}
    {#if partitions.length <= 100 || i % 50 === 0}
      <line class="lane" x1={x.lanes0 + (i + 0.5) * each} x2={x.lanes0 + (i + 0.5) * each} y1={frame.top + 3} y2={frame.bottom - 3} />
    {/if}
  {/each}
  {#if on}<rect class="chosenLane" x={on.lane - frame.chip / 2 - 3} y={frame.top} width={frame.chip + 6} height={frame.bottom - frame.top} rx="6" />{/if}
  {#if same.length > 1}<path class="same" d={`M${on!.lane} ${same[0].c}V${same[same.length - 1].c}`} />{/if}

  {#each inside as l (l.i)}
    <path class="ribbon" class:strong={l.i === chosen || !!forms[l.i]} d={`M${x.rail1} ${l.at}C${(x.rail1 + x.time) / 2} ${l.at} ${(x.rail1 + x.time) / 2} ${l.c} ${x.time - 30} ${l.c}`} />
  {/each}

  <g class="heads">
    <text class="b" x={x.rail0} y="74">{spanLabel}</text>
    <text class="m" x={x.time} y="74">{t('mread.list.written')}{order === 'written' ? ' ↓' : ''}</text>
    {#each frame.names as n (n.partition)}<text class="m" x={n.x} y="74" font-size="12" text-anchor="middle">p{n.partition}</text>{/each}
    {#if x.read !== null}<text class="m" x={x.read} y="74">{t('mread.readers.title')}</text>{/if}
    <text class="m" x={x.size} y="74" text-anchor="end">{t('mread.list.size')}{order === 'size' ? ' ↓' : ''}</text>
    <text class="m" x={x.key} y="74">{t('mread.list.key')}</text>
    {#if fields.length}
      {@const first = fields[0]}
      {@const last = fields[fields.length - 1]}
      <text class="m" x={first.x} y="57" font-size="12" data-testid="messages-value-head">{t('mread.list.value')}</text>
      <line class="of" x1={first.x} x2={Math.min(last.x + last.w - 12, x.end)} y1="61.5" y2="61.5" />
    {/if}
    {#if json}<text class="m" x={x.columns} y="74" data-testid="messages-value-head">{t('mread.list.value')}</text>{/if}
    {#each frame.columns as c (c.name)}
      {@const col = columns.find((o) => o.name === c.name)!}
      {#if col.masked}<DrawPicto name="lock" x={c.x - 4} y={62} size={14} />{/if}
      <text class="m" x={c.number ? c.x + c.w - 16 : c.x + (col.masked ? 14 : 0)} y="74" text-anchor={c.number ? 'end' : 'start'}>{fitEnd(headOf(col), c.w - (col.masked ? 22 : 8), `13px ${font}`)}</text>
    {/each}
  </g>
</svg>

<style>
  svg {
    position: absolute;
    top: 0;
    left: 0;
    pointer-events: none;
  }
  .rail {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .from {
    fill: url(#gt-read-chip);
    opacity: 0.35;
  }
  .tick {
    stroke: var(--series-2);
    stroke-width: 1.5;
    stroke-linecap: round;
    opacity: 0.5;
  }
  line.bad,
  line.warn {
    stroke-width: 3;
    stroke-linecap: round;
  }
  line.bad {
    stroke: var(--bad);
  }
  line.warn {
    stroke: var(--warn);
  }
  .seen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .lanes {
    fill: var(--muted);
    opacity: 0.07;
  }
  .lane {
    stroke: var(--surface);
    stroke-width: 1.6;
  }
  .chosenLane {
    fill: var(--accent);
    opacity: 0.09;
  }
  .same {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .ribbon {
    fill: none;
    stroke: var(--series-2);
    stroke-width: 2;
    opacity: 0.35;
  }
  .ribbon.strong {
    stroke-width: 3;
    opacity: 0.75;
  }
  text {
    fill: var(--text);
  }
  .b {
    font-weight: 600;
  }
  .m {
    fill: var(--muted);
  }
  .of {
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .badText {
    fill: var(--bad-ink);
  }
  .warnText {
    fill: var(--warn-ink);
  }
</style>
