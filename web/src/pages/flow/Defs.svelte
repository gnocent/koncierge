<script lang="ts">
  // The paints of the Flow drawing.
</script>

<!-- The paints of the Flow drawing: ribbons run from pale to full, left to right. The box is of size 0 and not `display: none`, which would
     take the gradients away. -->
<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="fl-in" x1="0" x2="1"><stop offset="0" class="in" stop-opacity="0.12" /><stop offset="1" class="in" stop-opacity="0.46" /></linearGradient>
    <linearGradient id="fl-ok" x1="0" x2="1"><stop offset="0" class="read" stop-opacity="0.34" /><stop offset="1" class="read" stop-opacity="0.7" /></linearGradient>
    <linearGradient id="fl-warn" x1="0" x2="1"><stop offset="0" class="warn" stop-opacity="0.55" /><stop offset="1" class="warn" /></linearGradient>
    <linearGradient id="fl-bad" x1="0" x2="1"><stop offset="0" class="bad" stop-opacity="0.55" /><stop offset="1" class="bad" /></linearGradient>
    <linearGradient id="fl-late" x1="0" x2="1"><stop offset="0" class="warn" /><stop offset="1" class="bad" /></linearGradient>
    <linearGradient id="fl-mute" x1="0" x2="1"><stop offset="0" class="mute" stop-opacity="0.12" /><stop offset="1" class="mute" stop-opacity="0.32" /></linearGradient>
    <linearGradient id="fl-soft" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="paper" /><stop offset="1" class="shade" /></linearGradient>
    <linearGradient id="fl-k-out" x1="0" x2="1"><stop offset="0" class="in" stop-opacity="0.2" /><stop offset="1" class="in" stop-opacity="0.62" /></linearGradient>
    <linearGradient id="fl-v-out" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="in" stop-opacity="0.85" /><stop offset="1" class="in" stop-opacity="0.45" /></linearGradient>
    <linearGradient id="fl-k-in" x1="0" x2="1"><stop offset="0" class="read" stop-opacity="0.2" /><stop offset="1" class="read" stop-opacity="0.62" /></linearGradient>
    <linearGradient id="fl-v-in" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="read" stop-opacity="0.85" /><stop offset="1" class="read" stop-opacity="0.45" /></linearGradient>
    <linearGradient id="fl-k-far" x1="0" x2="1"><stop offset="0" class="far" stop-opacity="0.2" /><stop offset="1" class="far" stop-opacity="0.62" /></linearGradient>
    <linearGradient id="fl-v-far" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="far" stop-opacity="0.85" /><stop offset="1" class="far" stop-opacity="0.45" /></linearGradient>
    <linearGradient id="fl-read" x1="0" x2="1"><stop offset="0" class="read" stop-opacity="0.12" /><stop offset="1" class="read" stop-opacity="0.46" /></linearGradient>
  </defs>
</svg>

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .in {
    stop-color: var(--series-1);
  }
  .read {
    stop-color: var(--series-2);
  }
  .far {
    stop-color: var(--disk);
  }
  .warn {
    stop-color: var(--warn);
  }
  .bad {
    stop-color: var(--bad);
  }
  .mute {
    stop-color: var(--muted);
  }
  .paper {
    stop-color: var(--surface);
  }
  .shade {
    stop-color: color-mix(in srgb, var(--muted) 8%, var(--surface));
  }
</style>
