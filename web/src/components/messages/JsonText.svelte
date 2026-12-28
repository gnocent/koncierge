<script lang="ts">
  // The pieces of a JSON text in their colours: hues that say nothing else on the screen, darkened or lightened towards the text.
  import type { Piece } from '../../lib/messages/jsonText';

  let { pieces }: { pieces: Piece[] } = $props();
</script>

{#each pieces as p, i (i)}{#if p.kind === 'space' || p.kind === 'other'}{p.text}{:else}<span class={p.kind}>{p.text}</span>{/if}{/each}

<style>
  .key {
    color: color-mix(in srgb, var(--accent) 75%, var(--text));
  }
  .string {
    color: color-mix(in srgb, var(--rack-1) 65%, var(--text));
  }
  .number {
    color: color-mix(in srgb, var(--rack-3) 75%, var(--text));
  }
  .literal {
    color: color-mix(in srgb, var(--rack-2) 80%, var(--text));
  }
  .punct {
    color: color-mix(in srgb, var(--muted) 90%, var(--text));
  }
</style>
