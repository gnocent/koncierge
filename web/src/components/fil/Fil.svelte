<script lang="ts">
  // The frame of the thread of an object: lanes stacked on one shared time axis. It owns the window, the width of the plot, the axis of
  // hours and the marks of the chronicle (one dashed line over all the lanes); a lane (see `context.ts`) draws only its own <svg>.
  import type { Snippet } from 'svelte';
  import { timeOfDay } from '../../lib/format';
  import { hourTicks, x as colX, type Win } from '../../lib/fil';
  import { MARK_COLOURS, marksIn } from '../../lib/marks';
  import { useMarks } from '../../lib/marksRead.svelte';
  import { placePins, type Pin } from '../../lib/filPins';
  import { prefs } from '../../lib/prefs.svelte';
  import { t } from '../../lib/i18n';
  import { provideFil, type FilLane } from './context';

  let {
    win,
    live,
    nowLabel,
    label = '',
    offsetMin,
    pins = [],
    children,
  }: {
    win: Win;
    /** The right edge is "now". */
    live: boolean;
    nowLabel: string;
    /** Names the frame for assistive technology. */
    label?: string;
    /** UTC offset of the labels of the axis, in minutes; by default the zone of the hours chosen (UTC or the browser's). */
    offsetMin?: number;
    /** Named events of the object (rebalances, restarts), drawn as a line at their hour with their name at the head. */
    pins?: Pin[];
    children: Snippet;
  } = $props();

  let width = $state(0);

  let witness = $state<HTMLElement>();
  let lanes = $state.raw<FilLane[]>([]);
  // The column under the pointer, and the one a click (or the arrows) pinned: the pinned one wins.
  let hover = $state<number | null>(null);
  let pinned = $state<number | null>(null);
  const cursor = $derived(pinned ?? hover);

  provideFil({
    get win() {
      return win;
    },
    get width() {
      return width;
    },
    get cursor() {
      return cursor;
    },
    x: (col) => colX(win, col, width),
    register: (lane) => {
      lanes = [...lanes, lane];
      return () => (lanes = lanes.filter((l) => l !== lane));
    },
  });

  const colAt = (e: PointerEvent): number | null => {
    const r = witness?.getBoundingClientRect();
    if (!r || r.width <= 0) return null;
    const c = Math.floor(((e.clientX - r.left) / r.width) * win.cols);
    return c >= 0 && c < win.cols ? c : null;
  };
  const key = (e: KeyboardEvent) => {
    if (e.key === 'Escape') pinned = null;
    else if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault();
      const d = e.key === 'ArrowLeft' ? -1 : 1;
      pinned = Math.min(Math.max((cursor ?? (d < 0 ? win.cols : -1)) + d, 0), win.cols - 1);
    }
  };
  const cx = $derived(cursor === null ? 0 : colX(win, cursor, width));
  // The bubble follows the order of the lanes on screen, whenever each one registered.
  const lines = $derived(cursor === null ? [] : [...lanes].sort((a, b) => (a.order ?? 0) - (b.order ?? 0)).flatMap((l) => l.at(cursor)));
  // A column pinned in a window does not survive another grain.
  $effect(() => {
    void [win.cols, win.step];
    pinned = null;
  });

  const marks = useMarks();
  const inside = $derived(marks ? marksIn(marks.marks, win.from * 1000, (win.from + win.cols * win.step) * 1000) : []);
  const markX = (ms: number) => Math.min(Math.max(((ms / 1000 - win.from) / (win.cols * win.step)) * width, 0), width);
  // Marks of one kind that fall on the same spot share one line and one label, with their count: twelve changes of the same minute
  // would otherwise print twelve labels over one another.
  const shown = $derived.by(() => {
    const by = new Map<string, { key: string; kind: (typeof inside)[number]['kind']; x: number; n: number }>();
    for (const m of inside) {
      const x = markX(m.at);
      const k = `${m.kind}/${Math.round(x / 12)}`;
      const g = by.get(k);
      if (g) g.n++;
      else by.set(k, { key: k, kind: m.kind, x, n: 1 });
    }
    return [...by.values()];
  });
  const placed = $derived(placePins(pins, win, width));
  const off = $derived(offsetMin ?? (prefs.zone === 'utc' ? 0 : -new Date().getTimezoneOffset()));
  // A tick too close to the right edge would run into "now".
  const ticks = $derived(width > 0 ? hourTicks(win, off, width).filter((k) => !live || k.x < width - 96) : []);
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class="fil"
  style:--fil-left="9rem"
  style:--fil-right="15rem"
  role="application"
  aria-label={label}
  tabindex="0"
  onpointermove={(e) => (hover = colAt(e))}
  onpointerleave={() => (hover = null)}
  onclick={() => (pinned = pinned === null ? hover : null)}
  onkeydown={key}
  data-testid="fil"
>
  {@render children()}
  <div class="layer" aria-hidden="true">
    {#each shown as m (m.key)}
      <span class="mark" style:left="{m.x}px" style:--c={MARK_COLOURS[m.kind]} data-testid="fil-mark" data-kind={m.kind} data-n={m.n}>
        <span class="mlabel" class:flip={m.x > width - 96}>{t(`marks.kind.${m.kind}`)}{m.n > 1 ? ` ×${m.n}` : ''}</span>
      </span>
    {/each}
    {#each placed as p (p.key)}
      <span class="pin" class:notch={p.notch} style:left="{p.x}px" title={p.title} data-testid="fil-pin" data-notch={p.notch}>
        {#if !p.notch}<span class="plabel" class:flip={p.flip} title={p.title} data-testid="fil-pin-label">{p.label}</span>{:else}<span class="pnotch" title={p.title} data-testid="fil-pin-notch"></span>{/if}
      </span>
    {/each}
    {#if cursor !== null}
      <span class="cursor" style:left="{cx}px" data-testid="fil-cursor"></span>
      <div class="bubble" data-testid="fil-bubble">
        <b class="when">{timeOfDay((win.from + (cursor + 0.5) * win.step) * 1000)}</b>
        {#each lines as l, i (i)}
          <span class="line {l.tone ?? ''}"><span class="lab">{l.label}</span><span class="val" title={l.value}>{l.value}</span></span>
        {/each}
      </div>
    {/if}
  </div>
  <div class="axis" bind:this={witness} bind:clientWidth={width} data-testid="fil-axis">
    {#each ticks as k (k.col)}
      <span class="tick" style:left="{k.x}px">{k.label}</span>
    {/each}
    {#if live}<span class="now">{nowLabel}</span>{/if}
  </div>
</div>

<style>
  .fil {
    position: relative;
    display: flex;
    flex-direction: column;
    --fil-axis: 1.6rem;
    /* Room for one row of the bubble above the lanes; kept small, the whole thread has to hold in one screen. */
    --fil-top: 24px;
  }
  /* The room is a block, not a padding (the charter allows the steps of the scale only). */
  .fil::before {
    content: '';
    display: block;
    flex: none;
    height: var(--fil-top);
  }
  /* Over the lanes, in the plot only: the marks. The pointer goes through. */
  .layer {
    position: absolute;
    top: var(--fil-top);
    bottom: var(--fil-axis);
    left: var(--fil-left);
    right: var(--fil-right);
    pointer-events: none;
  }
  .cursor {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--text);
  }
  /* Two rows at most, from the top of the thread, over the whole width of the plot (the cursor line says where one reads): the bubble
     never covers the band above; its second row, when there is one, lies on the legend line of the first lane. A value too long is
     cut by an ellipsis rather than adding a row. */
  .bubble {
    position: absolute;
    left: 0;
    right: 0;
    /* From the top of the thread down: one row fits in the room kept above the lanes, a second one covers only the legend line of the first lane. */
    top: calc(-1 * var(--fil-top));
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    padding: var(--s2) var(--s3);
    line-height: 16px;
    max-height: calc(32px + var(--s1) + 2 * var(--s2) + 2px);
    overflow: hidden;
    box-sizing: border-box;
    background: var(--panel);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .when {
    flex: none;
    color: var(--muted);
  }
  .line {
    display: flex;
    gap: var(--s1);
    min-width: 0;
    max-width: 100%;
  }
  .lab {
    flex: none;
    color: var(--muted);
  }
  .val {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    font-weight: 600;
  }
  .ok .val {
    color: var(--ok-ink);
  }
  .warn .val {
    color: var(--warn-ink);
  }
  .bad .val {
    color: var(--bad-ink);
  }
  .fil:focus-visible {
    outline: 2px solid var(--accent-ring);
  }
  .mark {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px dashed var(--c);
  }
  /* A named event: a thin line through the lanes, its name in the room above them; a notch keeps the line and loses the name. */
  .pin {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--accent);
  }
  .plabel {
    position: absolute;
    bottom: 100%;
    left: 4px;
    white-space: nowrap;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
  }
  /* The head of a pin (its name, or the notch that replaced it) takes the pointer, for its bubble; the line itself lets it through. */
  .plabel {
    pointer-events: auto;
  }
  .pnotch {
    position: absolute;
    top: 0;
    left: -4px;
    width: 9px;
    height: 12px;
    pointer-events: auto;
  }
  .plabel.flip {
    left: auto;
    right: 4px;
  }
  .pin.notch {
    border-left-style: dotted;
  }
  .mlabel {
    position: absolute;
    top: 0;
    left: 4px;
    white-space: nowrap;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .mlabel.flip {
    left: auto;
    right: 4px;
  }
  .axis {
    position: relative;
    height: var(--fil-axis);
    left: var(--fil-left);
    width: calc(100% - var(--fil-left) - var(--fil-right));
    border-top: 1px solid var(--border-strong);
  }
  .tick {
    position: absolute;
    top: 0.3rem;
    transform: translateX(-50%);
    font-size: var(--t1);
    font-weight: 500;
    color: var(--muted);
    white-space: nowrap;
  }
  .now {
    position: absolute;
    top: 0.3rem;
    right: 0;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
    white-space: nowrap;
  }
</style>
