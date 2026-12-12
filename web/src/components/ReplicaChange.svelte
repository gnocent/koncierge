<script lang="ts">
  // A partition going from some brokers to others. Who leaves and who arrives
  // stand out by a mark, not by colour alone.
  let { from, to }: { from: number[]; to: number[] } = $props();
</script>

<span class="ids">
  {#each from as id (id)}<i class:gone={!to.includes(id)}>{id}</i>{/each}
</span>
<span class="arrow" aria-hidden="true">→</span>
<span class="ids">
  {#each to as id (id)}<i class:new={!from.includes(id)}>{id}</i>{/each}
</span>

<style>
  .ids {
    display: inline-flex;
    gap: 2px;
  }
  i {
    min-width: 1.25rem;
    padding: 0 0.2rem;
    border-radius: 3px;
    font-size: 0.74rem;
    font-style: normal;
    font-weight: 600;
    line-height: 1.25rem;
    text-align: center;
    font-variant-numeric: tabular-nums;
    box-shadow: inset 0 0 0 1px var(--tile-border);
    background: var(--tile);
  }
  .gone {
    color: var(--muted);
    text-decoration: line-through;
  }
  .new {
    color: var(--surface);
    background: var(--role-moving);
    box-shadow: none;
  }
  .arrow {
    margin: 0 0.3rem;
    color: var(--muted);
  }
</style>
