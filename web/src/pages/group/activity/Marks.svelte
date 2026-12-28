<script lang="ts">
  // The facts of the chronicle that the foot asks for (`marks=self|near`), on the scale of time of the drawing: a thin line each, and at
  // its head the pictogram of what it is. Facts too close to be told apart share one head; its bubble says each with its hour.
  import { markTitle } from '../../../lib/markTitle';
  import { MARK_COLOURS, MARK_PICTOS, marksIn, marksOf, pilesOf, startOf, type MarksScope } from '../../../lib/marks';
  import { pictos } from '../../../lib/pictos';
  import type { ChronicleItem } from '../../../lib/api';
  import { tip } from '../../../lib/tip';
  import type { DayFrame } from './frame';
  import { date, hour } from './say';

  let { f, items, scope }: { f: DayFrame; items: ChronicleItem[]; scope: MarksScope } = $props();

  const marks = $derived(marksIn(marksOf({ items }, scope), f.model.win.from * 1000, f.model.now * 1000));
  const x = (ms: number) => f.axis.x(Math.max(f.model.win.from, ms / 1000));
  const piles = $derived(pilesOf(marks, x));
  const head = $derived(f.y.flux.y - 6);
  const when = (ms: number) => (f.model.now - ms / 1000 < 86_400 ? hour(ms / 1000) : `${date(ms / 1000)} ${hour(ms / 1000)}`);
</script>

<g>
  {#each marks as m (m.key)}
    <line class="fact" x1={x(startOf(m))} x2={x(startOf(m))} y1={head + 14} y2={f.h - 28} style={`stroke: ${MARK_COLOURS[m.kind]}`} />
  {/each}
  {#each piles as p (p.marks[0].key)}
    {@const first = p.marks[0]}
    <g class="head" data-testid="activity-mark" data-kind={first.kind} use:tip={p.marks.map((m) => `${when(startOf(m))} ${markTitle(m.kind, m.type, m.details)}`).join(' · ')}>
      <rect x={p.x - 9} y={head - 2} width="18" height="18" rx="4" style={`stroke: ${MARK_COLOURS[first.kind]}`} />
      <svg x={p.x - 7} y={head} width="14" height="14" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round">{@html pictos[MARK_PICTOS[first.kind]]}</svg>
    </g>
  {/each}
</g>

<style>
  .fact {
    stroke-width: 1.2;
    pointer-events: none;
  }
  .head rect {
    fill: var(--surface);
    stroke-width: 1.2;
  }
  /* The colours of the pictogram, as in `CurveIcon`. */
  .head :global(.k) {
    stroke: var(--pic-line);
  }
  .head :global(.w) {
    fill: var(--pic-paper);
  }
  .head :global(.i) {
    fill: var(--pic-line);
  }
  .head :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
