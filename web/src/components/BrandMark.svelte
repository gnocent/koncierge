<script lang="ts">
  // The mark of Koncierge, as on the website: three streams that settle. One drawing for the header and the login screen.
  let { size = 28 }: { size?: number } = $props();
</script>

<svg class="mark" viewBox="0 0 26 26" width={size} height={size} aria-hidden="true"><path d="M2 5c9 0 13 6 22 6" fill="none" stroke="#4655d4" stroke-width="5" stroke-linecap="round" /><path d="M2 13c9 0 13 4 22 4" fill="none" stroke="#0ea5c6" stroke-width="3.5" stroke-linecap="round" /><path d="M2 20c9 0 13 2 22 2" fill="none" stroke="#2e9468" stroke-width="2.5" stroke-linecap="round" /></svg>

<style>
  .mark {
    flex: none;
  }
</style>
