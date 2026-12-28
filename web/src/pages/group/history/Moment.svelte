<script lang="ts">
  // The mark of the moment through every band, over them: what does not move there is not the cause. Without a moment, the frame around the
  // last departure and its return. It takes nothing from the mouse.
  import { textWidth } from '../../../lib/fitText';
  import { hour, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { HistoryFrame } from './frame';
  import { cycleBox, lagScale, lineAt, momentDiscs, nameX } from './marks';

  let { frame: f }: { frame: HistoryFrame } = $props();

  /** Where the drawing of the bands starts. */
  const TOP = 40;
  const FOOT = 28;

  const moment = $derived(f.facts.moment);
  const x = $derived(moment ? f.x(moment.at) : 0);
  const bottom = $derived(f.bands.lag ? f.bands.lag.y + f.bands.lag.h : f.h - FOOT);
  const lagY = $derived.by(() => {
    if (!moment || !f.bands.lag || moment.kind !== 'rises') return bottom;
    const { lagCells, lag } = f.model.total;
    return lineAt(lagCells, f.cols.a, f.read.x1, bottom, lagScale(lagCells, lag, f.bands.lag.h), x);
  });
  const discs = $derived(momentDiscs(f, lagY));
  const cycle = $derived(cycleBox(f));

  const name = $derived.by(() => {
    if (!moment) return '';
    const time = when(moment.at, f.model.now);
    if (moment.kind !== 'gone') return t(moment.kind === 'rises' ? 'ghistoryTab.moment.rises' : 'ghistoryTab.moment.began', { time });
    // « at 14:00 », and on another day « on 12/22 at 14:00 ».
    return tn('ghistoryTab.moment.gone', moment.left ?? 1, { when: time === hour(moment.at) ? t('ghistoryTab.top.at', { time }) : time });
  });
  const middle = $derived(nameX(x, textWidth(name, '600 13px sans-serif'), f.cols.a, f.cols.b));
</script>

<g class="over">
  {#if moment}
    <line class="mark" x1={x} x2={x} y1={TOP - 8} y2={bottom} />
    <text class="b" x={middle} y={TOP - 16} text-anchor="middle">{name}</text>
    {#each discs as d (d.id)}
      <g transform={`translate(${d.x} ${d.y}) scale(${d.k})`} data-disc={d.good ? 'same' : 'changed'}>
        <circle class="disc" class:good={d.good} r="9" />
        <path class="sign" d={d.good ? 'M-4 0l3 3.200 5-6' : 'M-3-3l6 6m0-6l-6 6'} />
      </g>
    {/each}
  {:else if cycle}
    <rect class="cycle" x={cycle.x} y={cycle.y} width={cycle.w} height={cycle.h} rx="5" />
  {/if}
</g>

<style>
  .over {
    pointer-events: none;
  }
  .mark,
  .cycle {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .disc {
    fill: var(--bad);
    stroke: var(--surface);
    stroke-width: 2;
  }
  .disc.good {
    fill: var(--muted);
  }
  .sign {
    fill: none;
    stroke: var(--surface);
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
