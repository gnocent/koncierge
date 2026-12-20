<script lang="ts">
  // The tile of every band (0.42), 64 px high. Line 1: the pictogram of the level, the label, the arrow to the pane that details it.
  // Line 2: the figure and its unit. Line 3: one line of explanation. A micro-curve (48 × 28) stands on the right of lines 2-3.
  // The whole tile leads to `href` (the arrow stretches over it); what has its own action stays above (`.tile :global(.vol)`…).
  // `state` 'none': no measure (dash, hatched ground); 'error': the reading failed (dash, red edge, the sub-line says how to retry).
  import { getContext, type Snippet } from 'svelte';
  import type { Niveau } from '../../lib/frame.svelte';
  import LevelMark from './LevelMark.svelte';
  import { tip } from '../../lib/tip';
  import { capLevel } from '../../lib/level';

  let {
    label,
    niveau: asked,
    markTestid,
    value,
    unit,
    valueTitle,
    valueTip,
    valueWindow,
    valueTestid,
    state,
    sub,
    subTitle,
    subTestid,
    draw,
    href,
    goLabel,
    goTitle,
    goTestid,
    testid,
    rowTestid,
    rowTitle,
    chosen,
    corner,
    nocap = false,
    fitStyle,
    fitLayout,
  }: {
    /** The label of line 1: a snippet when it carries its own help. */
    label: Snippet;
    niveau?: Niveau;
    markTestid?: string;
    value?: string;
    unit?: string;
    valueTitle?: string;
    /** The figure's own bubble (the tip of the app), for what a native title cannot say well. */
    valueTip?: string;
    valueWindow?: string;
    valueTestid?: string;
    state?: 'none' | 'error';
    sub: Snippet;
    subTitle?: string;
    subTestid?: string;
    /** The micro-curve, 48 × 28. */
    draw?: Snippet;
    href?: string;
    goLabel?: string;
    goTitle?: string;
    goTestid?: string;
    testid?: string;
    rowTestid?: string;
    rowTitle?: string;
    /** The tile of the one the screen shows below it (a band that chooses): underlined, `aria-current`. Absent on every other band. */
    chosen?: boolean;
    /** An action in the corner (a pin): shown on hover or focus of the tile, above the stretched link. */
    corner?: Snippet;
    /** Without its first line (a dashboard block says the label in its title). */
    nocap?: boolean;
    /** Dashboard block: the measured size of the figure and of the curve (CSS variables), and where the curve stands. */
    fitStyle?: string;
    fitLayout?: 'right' | 'below' | 'none';
  } = $props();

  const cap = getContext<(() => Niveau | undefined) | undefined>('bandCap');
  const niveau = $derived(capLevel(asked, cap?.()));
  const shown = $derived(state ? undefined : value);
  // The figure and the sub-line stay above the stretched link (their bubbles): a click on them leads where the arrow leads.
  function lead(e: MouseEvent) {
    if (!href || e.defaultPrevented || (e.target as Element).closest('a,button,input,select,textarea,label,.corner')) return;
    (e.currentTarget as Element).querySelector('a.go')?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, ctrlKey: e.ctrlKey, metaKey: e.metaKey, shiftKey: e.shiftKey, button: e.button }));
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div onclick={lead} style={fitStyle} data-fit={fitLayout} class="tile {state ? '' : (niveau ?? '')}" class:none={state === 'none'} class:error={state === 'error'} class:chosen data-chosen={chosen ? 'true' : undefined} data-testid={testid} data-niveau={state ? undefined : niveau} data-indisponible={state === 'none' ? 'true' : undefined}>
  {#if !nocap}<div class="cap">
    <LevelMark niveau={state === 'none' ? 'mute' : niveau} testid={markTestid} />
    <span class="name">{@render label()}</span>
    {#if corner}<span class="corner">{@render corner()}</span>{/if}
    {#if href}<a class="go" {href} aria-label={goLabel} aria-current={chosen ? 'true' : undefined} title={goTitle ?? rowTitle} data-testid={goTestid}>↗</a>{/if}
  </div>{/if}
  <div class="row" title={href ? undefined : rowTitle} data-testid={state ? undefined : rowTestid}>
    <div class="main">
      <b class="fig" class:lift={!!(valueTitle || valueTip)} class:dash={shown === undefined || shown === '—'} title={valueTitle} use:tip={valueTip} data-window={valueWindow} data-testid={valueTestid}>{shown === undefined ? '—' : shown}{#if shown !== undefined && unit}<small class="unit">{unit}</small>{/if}</b>
      <span class="sub" class:lift={!!subTitle} title={subTitle} data-testid={subTestid}>{@render sub()}</span>
    </div>
    {#if draw && state !== 'error'}<span class="draw">{@render draw()}</span>{/if}
  </div>
</div>

<style>
  .tile {
    --tone: var(--border);
    position: relative;
    display: flex;
    flex-direction: column;
    box-sizing: border-box;
    height: 64px;
    min-width: 0;
    padding: var(--s1) var(--s1) var(--s1) var(--s2);
    overflow: hidden;
    border: 1px solid var(--tile-border);
    border-left: 3px solid var(--tone);
    border-radius: var(--r2);
    background: linear-gradient(135deg, color-mix(in srgb, var(--tone) 9%, var(--panel)), var(--panel) 70%);
  }
  .tile.ok {
    --tone: var(--ok);
  }
  .tile.warn {
    --tone: var(--warn);
  }
  .tile.bad {
    --tone: var(--bad);
  }
  .tile.mute {
    --tone: var(--mute);
    background: var(--mute-hatch);
  }
  .tile.none {
    background: var(--mute-hatch);
  }
  .tile.chosen {
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }
  .tile.chosen::after {
    content: '';
    position: absolute;
    left: var(--s2);
    right: var(--s2);
    bottom: 0;
    height: 3px;
    border-radius: var(--r1) var(--r1) 0 0;
    background: linear-gradient(90deg, var(--accent), color-mix(in srgb, var(--accent) 35%, transparent));
  }
  .tile.error {
    --tone: var(--bad);
  }
  .cap {
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    line-height: 14px;
    color: var(--muted);
    white-space: nowrap;
  }
  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .corner {
    position: relative;
    z-index: 1;
    margin-left: auto;
    display: inline-flex;
    opacity: 0;
  }
  .corner + .go {
    margin-left: var(--s1);
  }
  .tile:hover .corner,
  .tile:focus-within .corner,
  .corner:has(:popover-open) {
    opacity: 1;
  }
  .go {
    margin-left: auto;
    flex: none;
    color: var(--muted);
    text-decoration: none;
  }
  .go:hover {
    color: var(--text);
  }
  /* The whole tile leads to its pane. */
  .go::after {
    content: '';
    position: absolute;
    inset: 0;
  }
  .row {
    display: flex;
    flex: 1;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    min-height: 0;
    min-width: 0;
  }
  .main {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
    line-height: 1.15;
  }
  .fig {
    overflow: hidden;
    font-size: var(--t4);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .fig.dash {
    font-weight: 400;
    color: var(--muted);
  }
  .unit {
    margin-left: var(--s1);
    font-size: var(--t2);
    font-weight: 400;
    color: var(--muted);
  }
  .sub {
    display: flex;
    align-items: center;
    gap: var(--s1);
    overflow: hidden;
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  /* A flex line does not ellipsize its items: each span of the sub-line may shrink and ends with « … » rather than a cut word. */
  .sub > :global(span) {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sub :global(.vol) {
    color: var(--text);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .error .sub {
    color: var(--bad-ink, var(--bad));
  }
  .draw {
    flex: none;
    width: 48px;
    height: 28px;
    overflow: hidden;
  }
  .draw :global(svg) {
    display: block;
    width: 48px;
    height: 28px;
  }
  /* What carries its own bubble (the figure, the sub-line, the spans of the sub-line) stays above the stretched link: a click elsewhere on the tile still leads to it. */
  .fig.lift,
  .sub.lift,
  .sub :global(span),
  .tile :global(.dev),
  .tile :global(.vol),
  .tile :global(.rate),
  .tile :global(.over-link),
  .sub :global(a) {
    position: relative;
    z-index: 1;
  }
</style>
