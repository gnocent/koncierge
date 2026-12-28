<script lang="ts">
  // A rate over the period in a row of the fleet, each on its own scale. What was not measured is hatched, never drawn at zero.
  import { area, tint } from '../../lib/groupDraw';
  import { per } from '../../lib/groupSay';
  import { t } from '../../lib/i18n';
  import { reading, span } from '../../lib/readout';
  import { onAxis } from './rates';

  let { cells, x, y, w, h, side, to, axisEnd, period }: { cells: (number | null)[] | undefined; x: number; y: number; w: number; h: number; side: 'produced' | 'read'; /** The end of the rates, of the axis, and the length of both, Unix ms. */ to: number | undefined; axisEnd: number; period: number } = $props();

  const placed = $derived(onAxis(cells ?? [], to, axisEnd, period));
  const list = $derived(placed.cells);
  const left = $derived(x + w * placed.start);
  const right = $derived(x + w * placed.end);
  const measured = $derived(list.some((v) => v !== null));
  const k = $derived(h / Math.max(1e-9, ...list.map((v) => v ?? 0)));
  const shapes = $derived(measured ? area(list, { x0: left, x1: right, base: y + h, k }) : []);
  // The stretches not measured, as columns.
  const gaps = $derived.by(() => {
    if (!measured) return [{ from: 0, to: 1 }];
    const out: { from: number; to: number }[] = [];
    list.forEach((v, i) => {
      if (v !== null) return;
      const last = out[out.length - 1];
      if (last?.to === i) last.to = i + 1;
      else out.push({ from: i, to: i + 1 });
    });
    return out;
  });
  const step = $derived((measured ? (right - left) / list.length : w));

  const read = (i: number) => {
    const v = list[i];
    const name = t(side === 'read' ? 'park.legend.read' : 'park.legend.produced');
    return { when: span(placed.from + i * placed.step, placed.step), lines: [{ key: side, colour: side === 'read' ? 'var(--series-2)' : 'var(--series-1)', name, value: v === null ? null : `${per(v)} msg/s` }] };
  };
</script>

<g data-testid="fleet-curve" use:reading={{ n: list.length, x0: left, x1: right, top: y, bottom: y + h, read }}>
{#each gaps as g (g.from)}
  <rect x={(measured ? left : x) + g.from * step} {y} width={(g.to - g.from) * step} height={h} fill="url(#gd-missing)" />
{/each}
{#if measured && right < x + w}<rect x={right} {y} width={x + w - right} height={h} fill="url(#gd-missing)" />{/if}
{#each shapes as s (s.line)}
  <path d={s.fill} fill={tint(side, 'bed')} />
  <path class={side} d={s.line} data-curve={side} />
{/each}
</g>

<style>
  path.produced,
  path.read {
    fill: none;
    stroke-width: 1.8;
    stroke-linejoin: round;
  }
  .produced {
    stroke: var(--series-1);
  }
  .read {
    stroke: var(--series-2);
  }
</style>
