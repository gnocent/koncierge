<script lang="ts">
  // The paints of the axis Write, once for the whole plan: the columns of the steps, the amber one, the hatching of what is not measured,
  // the wash of the broker that the others wait for.
</script>

<defs>
  <linearGradient id="wr-step" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.44" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.72" /></linearGradient>
  <linearGradient id="wr-warn" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--warn)" stop-opacity="0.34" /><stop offset="1" stop-color="var(--warn)" stop-opacity="0.72" /></linearGradient>
  <linearGradient id="wr-wash" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--warn)" stop-opacity="0.04" /><stop offset="1" stop-color="var(--warn)" stop-opacity="0.2" /></linearGradient>
  <pattern id="wr-hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
    <rect width="6" height="6" fill="var(--surface)" />
    <rect width="2" height="6" fill="color-mix(in srgb, var(--muted) 45%, var(--surface))" />
  </pattern>
</defs>
