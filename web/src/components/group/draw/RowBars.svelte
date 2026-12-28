<script lang="ts">
  // A small row of bars under a figure of the detail: one per object, the chosen one in blue, the number under each when it fits. A bar with
  // no value is empty; the bubble says the figure.
  import { tip } from '../../../lib/tip';

  let { bars, testid }: { bars: { id: number | string; label: string; v?: number; me: boolean; tip: string }[]; testid?: string } = $props();
  const top = $derived(Math.max(0, ...bars.map((b) => b.v ?? 0)));
</script>

<div class="bars" data-testid={testid} role="img" aria-label={bars.map((b) => b.tip).join('; ')}>
  {#each bars as b (b.id)}
    <span class="bar" class:me={b.me} use:tip={b.tip}>
      <i class:none={b.v === undefined} class:zero={b.v === 0} style:height="{top && b.v ? Math.max(8, (b.v / top) * 100) : 0}%"></i>
      {#if b.label}<small>{b.label}</small>{/if}
    </span>
  {/each}
</div>

<style>
  .bars {
    display: flex;
    gap: var(--s1);
    align-items: flex-end;
    height: 44px;
    margin: 0 0 var(--s2);
  }
  .bar {
    flex: 1;
    min-width: 2px;
    max-width: 22px;
    height: 100%;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    align-items: stretch;
    text-align: center;
  }
  i {
    display: block;
    border-radius: var(--r1) var(--r1) 0 0;
    background: linear-gradient(to top, color-mix(in srgb, var(--muted) 35%, var(--surface)), color-mix(in srgb, var(--muted) 55%, var(--surface)));
    border-top: 2px solid var(--muted);
    min-height: 0;
  }
  i.zero,
  i.none {
    height: 0 !important;
    min-height: 0;
    border-top: 2px solid color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  i.none {
    border-top-style: dashed;
  }
  .me i {
    background: linear-gradient(to top, color-mix(in srgb, var(--accent) 45%, var(--surface)), var(--accent));
    border-top-color: var(--accent);
  }
  small {
    margin-top: var(--s1);
    font-size: var(--t1);
    line-height: 1;
    color: var(--muted);
  }
  .me small {
    color: var(--accent);
    font-weight: 600;
  }
</style>
