<script lang="ts">
  // The ways out of one thing: one box, a line each. A link that writes a rule is no view: it goes under the box, with
  // « Épingler », in the row that keeps an eye on the thing.
  import Keep from './Keep.svelte';
  import See from './See.svelte';
  import { isKeep, type Pin, type Way } from '../../lib/ways';

  let { ways, pin }: { ways: Way[]; pin?: Pin | Pin[] } = $props();

  const keeps = (w: Way) => !!w.href && isKeep(w.href);
  const box = $derived(ways.filter((w) => !keeps(w)));
  const keep = $derived(ways.filter(keeps));
</script>

{#if box.length}
  <div class="box" data-ways>
    {#each box as w, i (i)}<See {...w} row />{/each}
  </div>
{/if}
{#if keep.length || pin}<Keep items={keep} {pin} />{/if}

<style>
  .box {
    display: flex;
    flex-direction: column;
    align-self: stretch;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
    font-size: var(--t2);
    font-weight: 400;
  }
  .box > :global(* + *) {
    border-top: 1px solid var(--border);
  }
</style>
