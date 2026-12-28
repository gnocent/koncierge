<script lang="ts">
  // The object the address names is not there: said as of now or as of the date read, with the way out of the page.
  import { t } from '../lib/i18n';
  import { href, router } from '../lib/router.svelte';

  let { live, past, list, testid }: { live: string; past: string; list: string; testid: string } = $props();

  const dated = $derived(!!router.query.get('at'));
</script>

<!-- A screen that holds in the window gives its last block the height left: not to the banner itself. -->
<div>
  <div class="banner warn" data-testid={testid}>
    {dated ? past : live}
    <a href={list} data-testid="{testid}-list">{t('absent.list')}</a>
    {#if dated}<a href={href(router.path, { ...Object.fromEntries(router.query), at: null })} data-testid="{testid}-now">{t('absent.now')}</a>{/if}
  </div>
</div>

<style>
  a {
    margin-left: var(--s2);
  }
</style>
