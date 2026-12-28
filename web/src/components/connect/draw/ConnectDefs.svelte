<script lang="ts">
  // The gradients of the drawings of Connect that `DrawDefs` does not have, to lay next to it: the ribbons of what is read in Kafka, of what
  // is written in it, and of what is outside Kafka.
  // The box is of size 0 and not `display: none`, which would take the gradients away.
</script>

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="cn-in" x1="0" x2="1"><stop offset="0" class="read" stop-opacity="0.16" /><stop offset="1" class="read" stop-opacity="0.55" /></linearGradient>
    <linearGradient id="cn-out" x1="0" x2="1"><stop offset="0" class="produced" stop-opacity="0.16" /><stop offset="1" class="produced" stop-opacity="0.55" /></linearGradient>
    <linearGradient id="cn-far" x1="0" x2="1"><stop offset="0" class="far-low" /><stop offset="1" class="far-high" /></linearGradient>
  </defs>
</svg>

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .read {
    stop-color: var(--series-2);
  }
  .produced {
    stop-color: var(--series-1);
  }
  .far-low {
    stop-color: color-mix(in srgb, var(--muted) 30%, var(--surface));
  }
  .far-high {
    stop-color: color-mix(in srgb, var(--muted) 52%, var(--surface));
  }
</style>
