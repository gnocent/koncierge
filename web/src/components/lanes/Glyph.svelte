<script lang="ts">
  // The sign of a tone, alone, centred on (x, y): a square, a triangle or a round for a gravity, lilac for what a person did, hollow,
  // crossed or dotted for the rest. `DrawDefs` is on the screen.
  import type { Tone } from './types';

  let { tone, x, y, r = 5.5 }: { tone: Tone; x: number; y: number; r?: number } = $props();

  const ROUND: Partial<Record<Tone, string>> = { info: 'soft', grey: 'soft', person: 'person', read: 'hollow', off: 'off', outside: 'outside', pending: 'pending', nobody: 'nobody', refused: 'refused' };
</script>

<g class="glyph" data-tone={tone}>
  {#if tone === 'bad'}
    <rect class="bad" x={x - r} y={y - r} width={2 * r} height={2 * r} rx="1.5" />
  {:else if tone === 'warn'}
    <path class="warn" d="M{x} {y - r - 1}l{r + 1} {2 * r}h{-2 * r - 2}z" />
  {:else if tone === 'expected'}
    <rect class="expected" x={x - r} y={y - r} width={2 * r} height={2 * r} rx="3" />
  {:else}
    <circle class={ROUND[tone]} cx={x} cy={y} r={tone === 'info' || tone === 'grey' ? r - 1 : r} />
    {#if tone === 'refused'}
      <path class="cross" d="M{x - r * 0.4} {y - r * 0.4}l{r * 0.8} {r * 0.8}m0 {-r * 0.8}l{-r * 0.8} {r * 0.8}" />
    {/if}
  {/if}
</g>

<style>
  .glyph {
    --ln-lilac: color-mix(in srgb, var(--series-2) 45%, var(--accent));
  }
  .bad,
  .warn,
  .soft {
    stroke: var(--surface);
    stroke-linejoin: round;
  }
  .bad {
    fill: var(--bad);
  }
  .warn {
    fill: var(--warn);
  }
  .soft {
    fill: color-mix(in srgb, var(--muted) 50%, var(--surface));
  }
  .expected {
    fill: color-mix(in srgb, var(--warn) 45%, var(--surface));
  }
  .person,
  .read,
  .hollow,
  .off,
  .outside,
  .pending,
  .nobody,
  .refused {
    stroke-width: 1.5;
  }
  .person {
    fill: url(#gt-read-chip);
    stroke: var(--ln-lilac);
  }
  .hollow {
    fill: var(--surface);
    stroke: var(--ln-lilac);
  }
  .pending {
    fill: var(--surface);
    stroke: var(--ln-lilac);
    stroke-dasharray: 2.5 2;
  }
  .outside {
    fill: var(--surface);
    stroke: var(--disk);
    stroke-dasharray: 2.5 2;
  }
  .off {
    fill: color-mix(in srgb, var(--warn) 30%, var(--surface));
    stroke: var(--warn);
  }
  .nobody {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-dasharray: 2.5 2;
  }
  .refused {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .cross {
    stroke: var(--bad);
    stroke-width: 1.6;
    stroke-linecap: round;
  }
</style>
