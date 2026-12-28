<script lang="ts">
  // The zoom on a machine: the board of the places, with the disks and « the machine » (`Drawing.svelte`).
  import PlaceBoard from '../board/PlaceBoard.svelte';
  import type { PlaceProps } from '../screen';

  let props: PlaceProps & { machine: string } = $props();
</script>

<PlaceBoard {...props} kind="machine" name={props.machine} />
