<script lang="ts">
  // The chip of a nature of the journal, in the colour of its columns under the drawing.
  import { NATURE_COLOR, type NatureId } from '../../lib/auditStack';

  let { nature }: { nature: NatureId } = $props();
</script>

<svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><circle cx="5" cy="5" r="4.5" fill={NATURE_COLOR[nature]} /></svg>
