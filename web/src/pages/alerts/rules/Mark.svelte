<script lang="ts">
  // One rule as a rounded square, the sign of its state: in the boxes of the families as in the legend.
  let { tone, title, kind }: { tone: string; title?: string; kind?: string } = $props();
</script>

{#snippet drawn()}
  <rect class={tone} x="1" y="1" width="10" height="10" rx="3" />
  {#if tone === 'off' || tone === 'hot'}<path class={tone} d="M3 9L9 3" />{/if}
{/snippet}
{#if title}
  <svg width="12" height="12" role="img" aria-label={title} data-testid="rules-square" data-kind={kind} data-tone={tone}><title>{title}</title>{@render drawn()}</svg>
{:else}
  <svg width="12" height="12" aria-hidden="true">{@render drawn()}</svg>
{/if}

<style>
  rect,
  path {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-width: 1.2;
  }
  .calm {
    fill: url(#gt-ok-chip) color-mix(in srgb, var(--ok) 35%, var(--surface));
    stroke: var(--ok);
  }
  .warn {
    fill: url(#gt-warn-chip) color-mix(in srgb, var(--warn) 35%, var(--surface));
    stroke: var(--warn);
  }
  .bad {
    fill: url(#gt-bad-chip) color-mix(in srgb, var(--bad) 35%, var(--surface));
    stroke: var(--bad);
  }
  .past,
  .hot {
    stroke: var(--warn);
    stroke-width: 1.6;
  }
  .covered {
    fill: color-mix(in srgb, var(--muted) 35%, var(--surface));
  }
  .unmeasured,
  .unknown {
    stroke-dasharray: 3 2;
  }
  .idle {
    stroke: var(--border-strong);
  }
</style>
