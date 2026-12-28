<script lang="ts">
  // The matters, signs and marks of the drawings, on fixed data, for the page of the bricks. Each is named as in the code. The paints come
  // from the `DrawDefs` of `DrawBench`, on the same page.
  import { TINTS, tint, type Tint } from '../../../lib/groupDraw';

  const NEW: Tint[] = ['gesture', 'cpu', 'ink'];
  import DrawMark from './DrawMark.svelte';
  import DrawPicto from './DrawPicto.svelte';
  import LotBar from './LotBar.svelte';
  import Sign from './Sign.svelte';

  const TONES = ['bad', 'warn', 'note', 'mute'] as const;
  // In the lot, above it, under it, estimated, not known.
  const BARS: { name: string; v: number | null; out?: 'over' | 'under'; estimated?: boolean }[] = [{ name: 'in', v: 48 }, { name: 'over', v: 92, out: 'over' }, { name: 'under', v: 12, out: 'under' }, { name: 'estimated', v: 55, estimated: true }, { name: 'unknown', v: null }];
  const MATTERS = ['stripe-bad', 'stripe-warn', 'shut', 'unknown', 'expected', 'missing'];
</script>

<div class="card" data-testid="bricks-draw-signs">
  <svg width="100%" height="128" aria-hidden="true">
    {#each NEW as name, i (name)}
      {#each ['chip', 'flow', 'bed'] as const as shape, j (shape)}
        <rect x={16 + i * 100 + j * 30} y="12" width="26" height="26" rx="4" fill={tint(name, shape)} stroke={TINTS[name]} />
      {/each}
      <text x={16 + i * 100} y="54">{name}</text>
    {/each}
    {#each MATTERS as name, i (name)}
      <rect x={16 + i * 100} y="66" width="86" height="34" rx="5" fill="url(#gd-{name})" />
      <text x={16 + i * 100} y="118">{name}</text>
    {/each}
  </svg>
  <svg width="100%" height="34">
    {#each ['ok', 'bad', 'warn', 'unknown'] as const as state, i (state)}
      <DrawMark x={26 + i * 100} y={17} {state} label={state} />
      <DrawMark x={50 + i * 100} y={17} r={11} {state} label={state} />
      <text x={66 + i * 100} y="22">{state}</text>
    {/each}
  </svg>
  <svg width="100%" height="44">
    {#each BARS as b, i (b.name)}
      <LotBar x={16 + i * 120} y={8} w={100} v={b.v} max={100} lo={30} hi={65} mid={46} out={b.out} estimated={b.estimated} tint="produced" />
      <text x={16 + i * 120} y="38">{b.name}</text>
    {/each}
  </svg>
  <svg width="100%" height="34">
    {#each ['curve', 'person', 'people', 'bell-off', 'bell', 'eye-off', 'sheet', 'note'] as const as name, i (name)}
      <DrawPicto {name} x={16 + i * 100} y={8} size={20} />
      <text x={40 + i * 100} y="22">{name}</text>
    {/each}
  </svg>
  <p class="signs">
    {#each TONES as tone (tone)}
      <span><Sign kind="frame" {tone} /><Sign kind="frame" {tone} dashed /><Sign kind="rule" {tone} /><Sign kind="dot" {tone} />{tone}</span>
    {/each}
    <span><Sign kind="shades" tint="produced" /><Sign kind="shades" tint="cpu" />shades</span>
    {#each ['stripe-bad', 'stripe-warn', 'shut', 'unknown', 'expected'] as const as kind (kind)}<span><Sign {kind} />{kind}</span>{/each}
  </p>
</div>

<style>
  .card {
    margin-top: var(--s3);
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    overflow: auto;
  }
  svg {
    display: block;
    min-width: 620px;
  }
  .signs,
  .signs span {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .signs {
    gap: var(--s4);
    margin: 0;
    padding: var(--s3);
    font-size: var(--t1);
  }
  text {
    font-size: var(--t1);
    fill: var(--text);
  }
</style>
