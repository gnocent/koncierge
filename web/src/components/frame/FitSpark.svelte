<script lang="ts">
  // The micro-curve of a compact indicator: it takes the width its box is given (the free room beside or under the figure), not the estimate.
  import Spark from '../Spark.svelte';
  let { cells, from, step, w, h, testid, read }: { cells: (number | null)[]; from: number; step: number; w: number; h: number; testid: string; read?: (v: number) => string } = $props();
  let bw = $state(0);
</script>

<div class="fs" bind:clientWidth={bw}><Spark {cells} {from} {step} w={bw > 0 ? bw : w} {h} {testid} {read} rich /></div>

<style>
  .fs {
    width: 100%;
    height: 100%;
  }
</style>
