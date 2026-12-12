<script lang="ts">
  // The tools of a view (filters, classes, notes) stand above its block. A view that has none (time, split) draws the same tools, invisible and
  // inert: their room is then the very room they take in the views that show them, from the first drawing on (no memory, no measure).
  // The ghost carries no test id and no id, so it counts for nothing: neither for a test counting the tools, nor for a label.
  import type { Snippet } from 'svelte';

  let { off = false, inline = false, children }: { off?: boolean; inline?: boolean; children: Snippet } = $props();

  function strip(node: HTMLElement) {
    const clean = () => node.querySelectorAll('[data-testid],[id]').forEach((e) => (e.removeAttribute('data-testid'), e.removeAttribute('id')));
    clean();
    const mo = new MutationObserver(clean);
    mo.observe(node, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-testid', 'id'] });
    return { destroy: () => mo.disconnect() };
  }
</script>

{#if off}
  <div class="slot tools-slot ghost" class:inline inert aria-hidden="true" use:strip>{@render children()}</div>
{:else}
  <div class="slot tools-slot" class:inline>{@render children()}</div>
{/if}

<style>
  .slot {
    display: flow-root;
  }
  .slot.inline {
    display: flex;
    align-items: inherit;
    flex-wrap: wrap;
    gap: inherit;
  }
  .ghost {
    visibility: hidden;
    pointer-events: none;
  }
</style>
