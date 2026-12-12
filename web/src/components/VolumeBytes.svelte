<script lang="ts">
  // The bytes per second beside a rate: an estimate is drawn as one (« ≈ », dotted underline) and its tooltip names the
  // source; « — » says why there is none; zero is plain.
  import { tip } from '../lib/tip';
  import type { Said } from '../lib/volume';

  let { said }: { said: Said | null } = $props();
</script>

{#if said}<span class="vol" class:est={said.est} class:dash={said.dash} data-testid="volume" data-estimate={said.est ? 'true' : undefined} use:tip={said.exact ? (said.tip ? `${said.exact}\n${said.tip}` : said.exact) : said.tip}>{said.text}</span>{/if}

<style>
  .est {
    text-decoration: underline dotted;
    text-underline-offset: 0.18em;
  }
  .dash {
    color: var(--muted);
  }
</style>
