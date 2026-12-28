<script lang="ts">
  // The gradients of the drawings of the Streams screens, once per screen. Every colour is a token, so both themes follow. The hatching of
  // what is not measured is that of `group/draw/DrawDefs` (`gd-missing`). Size 0, not `display: none`, which would take the gradients away.
</script>

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="s-store" x1="0" x2="1"><stop offset="0" class="store-mid" /><stop offset="0.45" class="store-low" /><stop offset="1" class="store-high" /></linearGradient>
    <linearGradient id="s-glass" x1="0" x2="1"><stop offset="0" class="glass" /><stop offset="0.45" class="paper" /><stop offset="1" class="glass" /></linearGradient>
    <linearGradient id="s-rep" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="rep-low" /><stop offset="1" class="rep-high" /></linearGradient>
    <linearGradient id="s-store-l" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="store-pale" /><stop offset="1" class="store-low" /></linearGradient>
    <linearGradient id="s-idle" x1="0" x2="1"><stop offset="0" class="idle-high" /><stop offset="1" class="idle-low" /></linearGradient>
    <linearGradient id="s-tile" x1="0" x2="1" y1="0" y2="1"><stop offset="0" class="store-pale" /><stop offset="1" class="store-low" /></linearGradient>
    <linearGradient id="s-fade" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="paper" stop-opacity="0.72" /><stop offset="1" class="paper" stop-opacity="0.12" /></linearGradient>
  </defs>
</svg>

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .paper {
    stop-color: var(--surface);
  }
  .glass {
    stop-color: color-mix(in srgb, var(--accent) 12%, var(--surface));
  }
  .store-pale {
    stop-color: color-mix(in srgb, var(--accent) 14%, var(--surface));
  }
  .store-low {
    stop-color: color-mix(in srgb, var(--accent) 34%, var(--surface));
  }
  .store-mid {
    stop-color: color-mix(in srgb, var(--accent) 58%, var(--surface));
  }
  .store-high {
    stop-color: color-mix(in srgb, var(--accent) 76%, var(--surface));
  }
  .rep-low {
    stop-color: color-mix(in srgb, var(--accent-2) 16%, var(--surface));
  }
  .rep-high {
    stop-color: color-mix(in srgb, var(--accent-2) 38%, var(--surface));
  }
  .idle-high {
    stop-color: color-mix(in srgb, var(--warn) 34%, var(--surface));
  }
  .idle-low {
    stop-color: color-mix(in srgb, var(--warn) 16%, var(--surface));
  }
</style>
