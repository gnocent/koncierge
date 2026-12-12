<script lang="ts">
  // A rate named by its gesture: produced, with an arrow that comes in on its
  // left; read, with an arrow that goes out on its right. Given a figure, it
  // writes it with its word, a read of several groups saying how many; given a
  // text, it is the label of a figure written beside it. The gap to the usual (usual) is written right after it, then the bytes, the same rate in bytes/s. A window (over) says what the rate is computed over: in a
  // tooltip where there is no room, and written beside it with say.
  import { producedWords, readWords, windowHelp, windowWords, type Gesture, type RateWindow } from '../lib/flow';
  import type { UsualFigure } from '../lib/api';
  import type { Said } from '../lib/volume';
  import Deviation from './Deviation.svelte';
  import Icon from './Icon.svelte';
  import VolumeBytes from './VolumeBytes.svelte';

  let {
    gesture,
    n = 0,
    groups,
    text,
    over,
    say,
    bytes,
    usual,
  }: { gesture: Gesture; n?: number; groups?: number; text?: string; over?: RateWindow; say?: boolean; bytes?: Said | null; usual?: UsualFigure } = $props();

  const words = $derived(text ?? (gesture === 'produced' ? producedWords(n) : readWords(n, groups)));
</script>

<span class="rate" data-gesture={gesture} data-window={over} title={over ? windowHelp(over) : undefined}>{#if gesture === 'produced'}<Icon name="produced" size={12} />{/if}{words}{#if usual}&nbsp;<Deviation figure={usual} unit="rate" />{/if}{#if bytes}&nbsp;· <VolumeBytes said={bytes} />{/if}{#if gesture === 'read'}<Icon name="read" size={12} />{/if}{#if over && say}<span class="win muted" data-testid="rate-window">&nbsp;· {windowWords(over)}</span>{/if}</span>

<style>
  .rate {
    white-space: nowrap;
  }
  .rate :global(svg) {
    margin-inline: 0.12em;
  }
</style>
