<script lang="ts">
  // A group of fields that folds: its title and a line that sums it up stay in view when it is closed, and the number of its errors with
  // them. A group that holds an error opens when the error comes.
  import type { Snippet } from 'svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import type { Picto } from '../../lib/pictos';
  import { tn } from '../../lib/i18n';

  let {
    title,
    summary,
    errors = 0,
    open = $bindable(false),
    testid,
    picto,
    children,
  }: {
    title: string;
    /** What the group holds, in a line, shown beside the title (and when it is closed). */
    summary?: string;
    /** How many errors it holds. */
    errors?: number;
    open?: boolean;
    testid?: string;
    /** A box of a row: its pictogram, the title and under it what it holds. */
    picto?: Picto;
    children: Snippet;
  } = $props();

  $effect(() => {
    if (errors > 0) open = true;
  });
</script>

<details class="grp" class:boxed={!!picto} class:err={errors > 0} bind:open data-testid={testid}>
  <summary>
    {#if picto}<CurveIcon name={picto} size={20} />{/if}
    <b class="ttl">{title}</b>
    {#if errors > 0}<span class="tg bad" data-testid="settings-group-errors">{tn('settings.form.errors', errors)}</span>{/if}
    {#if summary}<span class="gsum" title={summary}>{summary}</span>{/if}
  </summary>
  <div class="gb">{@render children()}</div>
</details>

<style>
  .boxed summary {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: center;
    gap: 0 var(--s2);
  }
  .boxed:not([open]) .gsum {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .boxed .ttl::after {
    content: ' ›';
    font-weight: 400;
    color: var(--muted);
  }
  .boxed summary > :global(:not(.picto)) {
    grid-column: 2;
  }
  .grp {
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .grp.err {
    border-color: color-mix(in srgb, var(--bad) 50%, var(--border));
  }
  summary {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    padding: var(--s2) var(--s2);
    cursor: pointer;
    min-width: 0;
  }
  .ttl {
    font-size: var(--t2);
  }
  .gsum {
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .gb {
    display: grid;
    gap: var(--s3);
    padding: var(--s2) var(--s3) var(--s3);
    border-top: 1px solid var(--border);
  }
  .tg {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    white-space: nowrap;
  }
  .tg.bad {
    background: color-mix(in srgb, var(--bad) 12%, var(--surface));
    border-color: color-mix(in srgb, var(--bad) 50%, var(--border));
    color: var(--bad-ink);
    font-weight: 600;
  }
</style>
