<script lang="ts">
  // What can be chosen in a drawing: a click, Enter or Space, and a ring when the keyboard is on it.
  import type { Snippet } from 'svelte';
  import { nextNamed, nextSaid } from '../../../lib/again.svelte';
  import { tip } from '../../../lib/tip';
  import Loupe from './Loupe.svelte';

  let {
    label,
    pressed,
    onpick,
    zoom,
    children,
    ...marks
  }: {
    label: string;
    pressed: boolean;
    onpick: () => void;
    /** Chosen, and a second click shows it alone, or opens its page (`open`): its corner, and its name in the words. */
    zoom?: { x: number; y: number; name: string; open?: boolean };
    children: Snippet;
    [data: `data-${string}`]: unknown;
  } = $props();

  function key(e: KeyboardEvent) {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick();
  }
</script>

<g {...marks} role="button" tabindex="0" aria-label={zoom ? nextNamed(zoom, label) : label} aria-pressed={pressed} class:zoom={!!zoom} use:tip={zoom ? nextSaid(zoom) : ''} onclick={onpick} onkeydown={key}>
  {@render children()}
  {#if zoom}<Loupe x={zoom.x} y={zoom.y} />{/if}
</g>

<style>
  g {
    cursor: pointer;
    user-select: none;
  }
  g.zoom {
    cursor: zoom-in;
  }
  g:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
</style>
