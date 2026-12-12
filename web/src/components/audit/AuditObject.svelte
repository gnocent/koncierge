<script lang="ts">
  // The object of a line: a click on its name keeps only the lines of that object, and ↗ (with the pictogram of the tab it arrives on)
  // leads to its page.
  import GoMark from '../fleet/GoMark.svelte';
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';

  let {
    cluster,
    name,
    filter,
    path,
    extra,
    onfilter,
  }: {
    cluster: string;
    name: string;
    /** What the filter "Objet" takes; none when the name is no object. */
    filter?: string;
    /** The page of the object, with the parameters that the address adds; none when it has no page. */
    path?: string;
    extra?: Record<string, string>;
    onfilter?: (object: string) => void;
  } = $props();

  // A long name is cut in the middle: the beginning and the end say the most; the whole name is in the bubble and in the export.
  const shorten = (s: string) => (s.length > 60 ? `${s.slice(0, 30)}…${s.slice(-26)}` : s);
</script>

<span class="object">
  {#if onfilter && filter}
    <button type="button" class="name" title={t('audit.object.only', { name })} onclick={() => onfilter(filter)} data-testid="audit-object-filter">{shorten(name)}</button>
  {:else}
    <span title={name}>{shorten(name)}</span>
  {/if}
  {#if path}
    <a class="go" href={href(path, extra)} aria-label={name} data-testid="audit-object-go"><GoMark {cluster} {path} /></a>
  {/if}
</span>

<style>
  .name {
    all: unset;
    cursor: pointer;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    line-height: inherit;
    color: var(--accent);
    overflow-wrap: anywhere;
  }
  .name:hover,
  .name:focus-visible {
    text-decoration: underline;
  }
  .go {
    margin-left: var(--s1);
    text-decoration: none;
  }
</style>
