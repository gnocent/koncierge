<script lang="ts">
  // The layout of one lane of the thread, and nothing else: the title on the left, a header line (the legend) then the plot in the
  // middle, the present state on the right. The lane registers itself with the frame (`register`, with its `order`) and fills the
  // plot with its own <svg> of `fil.width` px.
  import type { Snippet } from 'svelte';

  interface Props {
    title: string;
    subtitle?: string;
    testid?: string;
    /** Height of the plot row in px. */
    height: number;
    /** On the header line, next to the title. */
    legend?: Snippet;
    /** Left of the plot (the scale of the lane), in the column of the title. */
    left?: Snippet;
    /** The plot: the <svg> of the lane. */
    children: Snippet;
    /** The present state of the lane, in the right column. */
    present?: Snippet;
  }
  let { title, subtitle, testid, height, legend, left, children, present }: Props = $props();
</script>

<div class="head" aria-hidden="true">
  <div class="hd">
    <span class="title" title={subtitle ? `${title} · ${subtitle}` : title}>{title}{#if subtitle}<small>{subtitle}</small>{/if}</span>
    <span class="legend">{@render legend?.()}</span>
  </div>
</div>
<div class="lane" data-testid={testid} style:height="{height}px">
  <div class="left" aria-hidden="true">{@render left?.()}</div>
  <div class="plot">{@render children()}</div>
  <div class="right">{@render present?.()}</div>
</div>

<style>
  .head, .lane { display: grid; grid-template-columns: var(--fil-left) auto var(--fil-right); }
  .head { margin-bottom: var(--s1); font-size: var(--t1); color: var(--muted); }
  /* The title and the legend share one line, above the plot and aligned on its left edge. */
  .hd { grid-column: 2; display: flex; align-items: baseline; gap: var(--s3); min-width: 0; }
  .title { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; letter-spacing: 0.02em; line-height: 1.25; }
  .title small { font-size: var(--t1); opacity: 0.8; margin-left: var(--s2); }
  .legend { flex: 1 1 0; min-width: 0; display: flex; flex-wrap: wrap; gap: 0 var(--s3); align-items: center; }
  .lane { align-items: start; }
  .left { position: relative; height: 100%; text-align: right; padding-right: var(--s2); font-size: var(--t1); color: var(--muted); }
  .plot { min-width: 0; }
  .right { padding-left: var(--s2); font-size: var(--t1); min-width: 0; }
</style>
