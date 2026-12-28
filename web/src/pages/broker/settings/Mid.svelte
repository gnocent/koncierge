<script lang="ts">
  // A value of a setting on one line, cut in its middle: it is its end that tells class names and listeners apart. The box keeps the
  // width of the whole value (written unseen), so that what is cut does not shrink it again. The whole value is in the bubble around.
  import { fitMiddle } from '../../../lib/fitText';

  let { text, weight = 400 }: { text: string; /** The weight the value is written in: it is measured so. */ weight?: number } = $props();
  let width = $state(0);
</script>

<span class="mid" data-full={text} bind:clientWidth={width}><span>{width ? fitMiddle(text, width + 1, `${weight} 13px sans-serif`) : text}</span></span>

<style>
  .mid {
    display: block;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
  /* After, not before: the first line box, and so the baseline, is that of the value shown. */
  .mid::after {
    content: attr(data-full);
    display: block;
    height: 0;
    overflow: hidden;
    visibility: hidden;
  }
</style>
