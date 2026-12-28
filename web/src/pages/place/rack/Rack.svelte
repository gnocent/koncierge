<script lang="ts">
  // The zoom on a rack.
  import PlaceBoard from '../board/PlaceBoard.svelte';
  import type { PlaceProps } from '../screen';

  let props: PlaceProps & { rack: string } = $props();
</script>

<PlaceBoard {...props} kind="rack" name={props.rack} />
