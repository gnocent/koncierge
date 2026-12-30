<script lang="ts">
  // The gradients and textures of a drawing, once per screen: never a flat fill. The surfaces are pale, a full colour is for thin lines
  // only. Produced is blue, read is violet, up to date is green, what is not read is red, light to dark; from green to red is an age. Every
  // colour is a token, so both themes follow. `gt-<tint>-chip|flow|bed`: those of `TINTS`; `gd-body` what a drawing is about, `gd-paper` a
  // big object, `gd-plain` what flows and is no one's.
  // The box is of size 0 and not `display: none`, which would take the gradients away.
  import '../../../lib/heat-palette.css';
  import { TINTS } from '../../../lib/groupDraw';
</script>

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="gd-late" x1="0" x2="1"><stop offset="0" class="late-pale" /><stop offset="1" class="late-low" /></linearGradient>
    <linearGradient id="gd-late-back" x1="1" x2="0"><stop offset="0" class="late-pale" /><stop offset="1" class="late-low" /></linearGradient>
    <linearGradient id="gd-left" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="late-pale" /><stop offset="1" class="late-mid" /></linearGradient>
    <linearGradient id="gd-unread" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="bad" stop-opacity="0.48" /><stop offset="1" class="late-low" stop-opacity="0.22" /></linearGradient>
    <linearGradient id="gd-unread-down" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="late-low" stop-opacity="0.22" /><stop offset="1" class="bad" stop-opacity="0.48" /></linearGradient>
    <linearGradient id="gd-ok" x1="0" x2="1"><stop offset="0" class="ok-low" /><stop offset="1" class="ok-high" /></linearGradient>
    <linearGradient id="gd-read" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="read" stop-opacity="0.46" /><stop offset="1" class="read" stop-opacity="0.12" /></linearGradient>
    <linearGradient id="gd-read-up" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="read" stop-opacity="0.14" /><stop offset="1" class="read" stop-opacity="0.46" /></linearGradient>
    <linearGradient id="gd-produced" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="produced" stop-opacity="0.12" /><stop offset="1" class="produced" stop-opacity="0.46" /></linearGradient>
    <linearGradient id="gd-veil" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="paper" stop-opacity="0.72" /><stop offset="1" class="paper" stop-opacity="0.3" /></linearGradient>
    <linearGradient id="gd-body" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="glow" /><stop offset="0.25" class="paper" /><stop offset="0.8" class="paper" /><stop offset="1" class="glow" /></linearGradient>
    <linearGradient id="gd-paper" x1="0" x2="1"><stop offset="0" class="paper" /><stop offset="1" class="shade" /></linearGradient>
    <linearGradient id="gd-plain" x1="0" x2="1"><stop offset="0" class="plain-low" /><stop offset="1" class="plain-high" /></linearGradient>
    <linearGradient id="gd-off" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="shade" /><stop offset="1" class="plain-low" /></linearGradient>
    {#each Object.entries(TINTS) as [name, colour] (name)}
      <linearGradient id="gt-{name}-chip" x1="0" x2="0" y1="0" y2="1"><stop offset="0" style:stop-color={colour} stop-opacity="0.16" /><stop offset="1" style:stop-color={colour} stop-opacity="0.42" /></linearGradient>
      <linearGradient id="gt-{name}-flow" x1="0" x2="1"><stop offset="0" style:stop-color={colour} stop-opacity="0" /><stop offset="0.07" style:stop-color={colour} stop-opacity="0.6" /><stop offset="1" style:stop-color={colour} stop-opacity="0.95" /></linearGradient>
      <linearGradient id="gt-{name}-bed" x1="0" x2="0" y1="0" y2="1"><stop offset="0" style:stop-color={colour} stop-opacity="0.12" /><stop offset="1" style:stop-color={colour} stop-opacity="0.46" /></linearGradient>
    {/each}
    {#each [['rack0', 'var(--rack-1)'], ['rack1', 'var(--rack-2)'], ['rack2', 'var(--rack-3)'], ['rackn', 'var(--rack-n)'], ['warn', 'var(--warn)'], ['bad', 'var(--bad)']] as [name, colour] (name)}
      <linearGradient id="gd-box-{name}" x1="0" x2="0" y1="0" y2="1"><stop offset="0" style:stop-color="color-mix(in srgb, {colour} 20%, var(--surface))" /><stop offset="1" style:stop-color="color-mix(in srgb, {colour} 8%, var(--surface))" /></linearGradient>
      <linearGradient id="gd-unit-{name}" x1="0" x2="0" y1="0" y2="1"><stop offset="0" style:stop-color="color-mix(in srgb, {colour} 66%, var(--surface))" /><stop offset="1" style:stop-color={colour} /></linearGradient>
    {/each}
    {#each [['warn', 'var(--warn)'], ['bad', 'var(--bad)']] as [name, colour] (name)}
      <linearGradient id="gd-ring-{name}" x1="0" x2="1" y1="0" y2="1"><stop offset="0" style:stop-color="color-mix(in srgb, {colour} 66%, var(--surface))" /><stop offset="1" style:stop-color={colour} /></linearGradient>
    {/each}
    <pattern id="gd-soon" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="4" height="4" class="soon-paper" /><rect width="1.8" height="4" class="soon-line" />
    </pattern>
    <linearGradient id="gd-scale" x1="0" x2="1">
      <stop offset="0" class="a0" /><stop offset="0.3" class="a19" /><stop offset="0.55" class="a26" /><stop offset="0.8" class="a33" /><stop offset="1" class="a39" />
    </linearGradient>
    <pattern id="gd-stuck" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="6" height="6" class="stuck-paper" /><rect width="3" height="6" class="stuck-line" />
    </pattern>
    <pattern id="gd-missing" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="6" height="6" class="missing-paper" /><rect width="2" height="6" class="missing-line" />
    </pattern>
    <pattern id="gd-stripe-bad" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="6" height="6" class="bad-paper" /><rect width="1.6" height="6" class="bad-line" />
    </pattern>
    <pattern id="gd-stripe-warn" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="6" height="6" class="warn-paper" /><rect width="1.6" height="6" class="warn-line" />
    </pattern>
    <pattern id="gd-shut" width="3.5" height="3.5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="3.5" height="3.5" class="shut-paper" /><rect width="1.3" height="3.5" class="shut-line" />
    </pattern>
    <pattern id="gd-unknown" width="5" height="5" patternUnits="userSpaceOnUse">
      <rect width="5" height="5" class="missing-paper" /><circle cx="2.5" cy="2.5" r="1.1" class="unknown-dot" />
    </pattern>
    <linearGradient id="gd-expected" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="expected-low" /><stop offset="1" class="expected-high" /></linearGradient>
  </defs>
</svg>

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .bad {
    stop-color: var(--bad);
  }
  .late-pale {
    stop-color: color-mix(in srgb, var(--bad) 14%, var(--surface));
  }
  .late-mid {
    stop-color: color-mix(in srgb, var(--bad) 28%, var(--surface));
  }
  .late-low {
    stop-color: color-mix(in srgb, var(--bad) 45%, var(--surface));
  }
  .ok-low {
    stop-color: color-mix(in srgb, var(--ok) 12%, var(--surface));
  }
  .ok-high {
    stop-color: color-mix(in srgb, var(--ok) 33%, var(--surface));
  }
  .read {
    stop-color: var(--series-2);
  }
  .produced {
    stop-color: var(--series-1);
  }
  .paper {
    stop-color: var(--surface);
  }
  .glow {
    stop-color: color-mix(in srgb, var(--accent) 9%, var(--surface));
  }
  .shade {
    stop-color: var(--surface-2);
  }
  .plain-low {
    stop-color: color-mix(in srgb, var(--disk) 33%, var(--surface));
  }
  .plain-high {
    stop-color: color-mix(in srgb, var(--disk) 60%, var(--surface));
  }
  .a0 {
    stop-color: var(--hm-a0);
  }
  .a19 {
    stop-color: var(--hm-a19);
  }
  .a26 {
    stop-color: var(--hm-a26);
  }
  .a33 {
    stop-color: var(--hm-a33);
  }
  .a39 {
    stop-color: var(--hm-a39);
  }
  .soon-paper {
    fill: color-mix(in srgb, var(--up-ink) 20%, var(--surface));
  }
  .soon-line {
    fill: var(--up-ink);
  }
  .stuck-paper {
    fill: color-mix(in srgb, var(--bad) 18%, var(--surface));
  }
  .stuck-line {
    fill: var(--bad);
  }
  .missing-paper {
    fill: var(--surface);
  }
  .missing-line {
    fill: color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  .bad-paper {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
  }
  .bad-line {
    fill: color-mix(in srgb, var(--bad) 42%, var(--surface));
  }
  .warn-paper {
    fill: color-mix(in srgb, var(--warn) 9%, var(--surface));
  }
  .warn-line {
    fill: color-mix(in srgb, var(--warn) 58%, var(--surface));
  }
  .shut-paper {
    fill: color-mix(in srgb, var(--muted) 12%, var(--surface));
  }
  .shut-line {
    fill: color-mix(in srgb, var(--muted) 58%, var(--surface));
  }
  .unknown-dot {
    fill: color-mix(in srgb, var(--muted) 70%, var(--surface));
  }
  .expected-low {
    stop-color: color-mix(in srgb, var(--warn) 18%, var(--surface));
  }
  .expected-high {
    stop-color: color-mix(in srgb, var(--warn) 32%, var(--surface));
  }
</style>
