<script lang="ts" module>
  import type { Gesture } from '../../lib/flow';
  import type { Fold } from '../../lib/tablePick';

  /** A column of boxes before the name. The selection is the page's: the table is given the keys and tells the new ones. */
  export interface Picks<R> {
    /** The prefix of the testids: `<testid>-all`, `<testid>-<key>`. */
    testid: string;
    keys: readonly string[];
    onchange: (keys: string[]) => void;
    /** The name of a row said by the label of its box; without it, its key. */
    name?: (r: R) => string;
  }

  export interface Column<R> {
    id: string;
    label: string;
    /** The key of the API's sort; a column without it does not sort. */
    sort?: string;
    /** The testid of the sort of the head, in place of `sort-<id>`. */
    sortTestid?: string;
    /** The text of a cell; `rows` are those of the page, for a figure written in the unit of the whole column (bytesFit). */
    text: (r: R, rows: R[]) => string | number;
    num?: boolean;
    /** What a column of rates counts, for the tests: its label says it to the reader. */
    gesture?: Gesture;
    help?: string;
    /** A second key to sort the column on, drawn as a small block beside its head (the bytes/s of a column of messages/s). */
    alt?: { sort: string; label: string; help?: string; testid: string };
    /** A tooltip of a cell. */
    hint?: (r: R, rows: R[]) => string | undefined;
    /** The words of the cell take this tone (bad, warn, ok, unk; anything else is neutral); none: plain text. */
    tone?: (r: R) => string | undefined;
    /** The column leaves when the table is wider than its box: the 'wide' ones first, then 'panel', then true, each time the last first. 'always': never shown until the person asks for it. */
    fold?: Fold;
    /** The cell drawn by this snippet instead of the text. */
    cell?: import('svelte').Snippet<[R, R[]]>;
  }
</script>

<script lang="ts" generics="R">
  // The dense table of a list: described columns, sort by the heads. It holds
  // nothing of the data: the caller gives the rows, the sort and the chosen row,
  // and is told what is asked for. The columns a person keeps are in the browser.
  // In a box of bounded height the rows scroll under the head.
  import { flushSync, getContext, untrack, type Snippet } from 'svelte';
  import { MediaQuery } from 'svelte/reactivity';
  import { nextSaid } from '../../lib/again.svelte';
  import { t, tn } from '../../lib/i18n';
  import { chooseColumn, columnChoice, resetColumns } from '../../lib/tableColumns.svelte';
  import { foldOf, leaving, onScreen, pickOne, pickShown, pickState } from '../../lib/tablePick';
  import { tip } from '../../lib/tip';
  import Loupe from '../group/draw/Loupe.svelte';

  let {
    columns,
    onshown,
    rows,
    cle,
    name,
    sort,
    down,
    onsort,
    testid,
    rowClass,
    rowAttrs,
    stale,
    choisi,
    onchoisi,
    zoom,
    colonnes,
    picks,
    whole,
  }: {
    columns: Column<R>[];
    /** Told the ids of the columns drawn, each time they change. */
    onshown?: (ids: string[]) => void;
    rows: R[];
    /** What identifies a row. */
    cle: (r: R) => string;
    /** First cell of a row. */
    name: Snippet<[R]>;
    /** The key the rows are sorted on. */
    sort: string;
    down: boolean;
    onsort: (cle: string, down: boolean) => void;
    testid: string;
    /** A class of the row (a liseré, a row that is simplified). */
    rowClass?: (r: R) => string | undefined;
    /** Attributes of the row (a testid, data-*). */
    rowAttrs?: (r: R) => Record<string, string>;
    /** The rows are those of an earlier reading. */
    stale?: boolean;
    /** The key of the chosen row. */
    choisi?: string;
    /** With it, a row is chosen by a click or by Enter and Space. */
    onchoisi?: (cle: string) => void;
    /** The chosen row that a second click shows alone, or opens (`open`): its magnifying glass, and the name in its words. */
    zoom?: { key: string; name: string; open?: boolean };
    /** The key of the choice of columns kept in the browser; without it, a table that folds a column takes its testid, another has no choice. */
    colonnes?: string;
    picks?: Picks<R>;
    /** A row that is a note about the table rather than one of its things: one cell over every column. */
    whole?: { when: (r: R) => boolean; cell: Snippet<[R]> };
  } = $props();

  const small = new MediaQuery('max-width: 700px');
  // A column that the width folds can always be asked back.
  const choice = $derived(colonnes ?? (small.current || columns.some((c) => c.fold) ? testid : undefined));
  const chosen = $derived(choice ? columnChoice(choice) : {});
  // The first column names the row: it cannot be removed.
  const shown = $derived(columns.filter((c, i) => i === 0 || chosen[c.id] !== false));
  const fold = (c: Column<R>) => foldOf(c.fold, chosen[c.id]);
  // A column hidden until asked for is not rendered at all: its cells would be computed for nothing.
  const asked = $derived(shown.filter((c) => fold(c) !== 'always'));
  // Who draws the cells of a column can ask for its data only while the column is drawn.
  $effect(() => onshown?.(asked.map((c) => c.id)));
  const keys = $derived(picks ? rows.map(cle) : []);
  const all = $derived(picks ? pickState(picks.keys, keys) : 'none');

  function pick(e: MouseEvent, r: R) {
    // A link or a button of the row keeps its own effect.
    if ((e.target as Element).closest('a, button, input, select, textarea, label, summary')) return;
    onchoisi?.(cle(r));
  }
  function key(e: KeyboardEvent, r: R) {
    if (e.target !== e.currentTarget || (e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    // Enter held would choose the row, then narrow the view.
    if (!e.repeat) onchoisi?.(cle(r));
  }

  let box = $state<HTMLDivElement>();
  // The head sticks only where the table scrolls in itself: elsewhere nothing changes.
  let tall = $state(false);
  $effect(() => {
    const el = box;
    if (!el) return;
    const size = new ResizeObserver(() => (tall = el.scrollHeight > el.clientHeight + 1));
    size.observe(el);
    size.observe(el.firstElementChild!);
    return () => size.disconnect();
  });

  // The columns that find no room in the box. They are measured with every column drawn, in one frame: nothing flashes.
  let gone = $state<string[]>([]);
  const mayLeave = $derived(leaving(asked.map((c) => ({ id: c.id, fold: fold(c), sort: c.sort, alt: c.alt, asked: chosen[c.id] === true })), sort, small.current));
  // Rows are measured again when their columns or their number change, not at each reading.
  const measured = $derived(`${asked.map((c) => c.id).join()}|${mayLeave.join()}|${rows.length}`);
  $effect(() => {
    const el = box;
    void measured;
    if (!el) return;
    const ids = untrack(() => mayLeave);
    if (!ids.length) {
      if (untrack(() => gone.length)) gone = [];
      return;
    }
    const table = el.firstElementChild as HTMLElement;
    let frame = 0;
    let width = 0;
    let wide = 0;
    let alive = true;
    const fit = () => {
      if (!alive) return;
      frame = 0;
      width = el.offsetWidth;
      flushSync(() => (gone = []));
      let over = el.scrollWidth - el.clientWidth;
      if (over > 0) {
        const heads = new Map([...el.querySelectorAll<HTMLElement>('th[data-head]')].map((th) => [th.dataset.head, th.offsetWidth]));
        const out: string[] = [];
        for (const id of ids) {
          if (over <= 0) break;
          over -= heads.get(id) ?? 0;
          out.push(id);
        }
        flushSync(() => (gone = out));
      }
      wide = table.offsetWidth;
    };
    // Once this effect is over, still before anything is painted: what `fit` writes at once must not be written from inside an effect.
    queueMicrotask(fit);
    // The outer width: a scroll bar that comes or goes with a column does not measure again. The table counts only when what it says grows out of the box.
    const size = new ResizeObserver(() => {
      if (el.offsetWidth !== width || (table.offsetWidth !== wide && el.scrollWidth > el.clientWidth)) frame ||= requestAnimationFrame(fit);
    });
    size.observe(el);
    size.observe(table);
    return () => {
      alive = false;
      cancelAnimationFrame(frame);
      size.disconnect();
    };
  });

  const drawn = $derived(asked.filter((c) => !gone.includes(c.id)).length);
  // The button of the columns is on the head of the card, before its filter; without a card, in the last head.
  const card = getContext<{ readonly host: HTMLElement | null } | undefined>('card-columns');
  let mover = $state<HTMLElement>();
  $effect(() => {
    const moved = mover;
    if (!card?.host || !moved) return;
    card.host.append(moved);
    // Svelte takes away what lies between its own marks: the button, moved out of them, would outlive its table on a card that stays.
    return () => moved.remove();
  });

  const uid = $props.id();
  let button = $state<HTMLButtonElement>();
  let menu = $state<HTMLDivElement>();
  let open = $state(false);
  // The list is in the top layer (the table clips what overflows it), placed under its button.
  function place() {
    if (!button || !menu) return;
    const r = button.getBoundingClientRect();
    menu.style.left = `${Math.max(8, Math.min(r.right - menu.offsetWidth, innerWidth - menu.offsetWidth - 8))}px`;
    menu.style.top = `${Math.max(8, Math.min(r.bottom + 4, innerHeight - menu.offsetHeight - 8))}px`;
  }
  function toggled(e: ToggleEvent) {
    open = e.newState === 'open';
    if (open) place();
  }
  $effect(() => {
    if (!open) return;
    addEventListener('scroll', place, { capture: true, passive: true });
    return () => removeEventListener('scroll', place, { capture: true });
  });

  function order(c: Column<R>, key = c.sort) {
    if (!key) return;
    // The first click on a figure shows the biggest first.
    onsort(key, sort === key ? !down : Boolean(c.num));
  }
</script>

{#snippet pickcols()}
  <button type="button" class="pickcols" bind:this={button} popovertarget={uid} aria-haspopup="dialog" aria-expanded={open} aria-label={t('frame.table.columns.pick')} title={t('frame.table.columns.pick')} data-testid="{testid}-columns">
    {#if card?.host}<span class="count">{tn('frame.table.columns.count', drawn, { total: columns.length })} ▾</span>{/if}<span class="dots">⋯</span>
  </button>
{/snippet}

<div class="scroll" class:tall bind:this={box} data-table>
<table class="data dense" class:stale data-testid={testid}>
  <thead>
    <tr>
      {#if picks}
        <th class="tick">
          <input type="checkbox" checked={all === 'all'} indeterminate={all === 'some'} disabled={!rows.length} onchange={() => picks.onchange(pickShown(picks.keys, keys))} aria-label={t('frame.table.pick.all')} data-testid="{picks.testid}-all" />
        </th>
      {/if}
      {#each asked as c (c.id)}
        <th data-head={c.id} data-gesture={c.gesture} class:num={c.num} class:gone={gone.includes(c.id)} aria-sort={c.sort && sort === c.sort ? (down ? 'descending' : 'ascending') : undefined} use:tip={c.help}>
          {#if c.sort}
            <button class="sort" onclick={() => order(c)} data-testid={`sort-${c.id}`} {...c.sortTestid ? { 'data-testid': c.sortTestid } : {}}>{c.label}{sort === c.sort ? (down ? '\u00a0↓' : '\u00a0↑') : ''}</button>
          {:else}
            {c.label}
          {/if}
          {#if c.alt}
            <button class="sort alt" aria-pressed={sort === c.alt.sort} onclick={() => order(c, c.alt?.sort)} use:tip={c.alt.help} data-testid={c.alt.testid}>{c.alt.label}{sort === c.alt.sort ? (down ? '\u00a0↓' : '\u00a0↑') : ''}</button>
          {/if}
        </th>
      {/each}
      {#if choice && !card?.host}
        <th class="choose">{@render pickcols()}</th>
      {/if}
    </tr>
  </thead>
  <tbody>
    {#each rows as r (cle(r))}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
      <tr
        {...rowAttrs?.(r)}
        class={rowClass?.(r)}
        class:pickable={onchoisi}
        class:chosen={choisi === cle(r)}
        data-class={rowClass?.(r)}
        tabindex={onchoisi ? 0 : undefined}
        aria-selected={onchoisi ? choisi === cle(r) : undefined}
        onclick={onchoisi ? (e) => pick(e, r) : undefined}
        onkeydown={onchoisi ? (e) => key(e, r) : undefined}
      >
        {#if picks}
          <td class="tick">
            <input type="checkbox" checked={picks.keys.includes(cle(r))} onchange={(e) => picks.onchange(pickOne(picks.keys, cle(r), e.currentTarget.checked))} aria-label={t('frame.table.pick', { name: picks.name?.(r) ?? cle(r) })} data-testid="{picks.testid}-{cle(r)}" />
          </td>
        {/if}
        {#if whole?.when(r)}
          <td colspan={drawn + (choice && !card?.host ? 1 : 0)}>{@render whole.cell(r)}</td>
        {:else}
          {#each asked as c, i (c.id)}
            {@const tone = c.tone?.(r)}
            <td class:num={c.num} class:gone={gone.includes(c.id)} data-col={c.id} use:tip={c.hint?.(r, rows)}>
              {#if i === 0}{@render name(r)}{#if zoom?.key === cle(r)}<span class="glass" use:tip={nextSaid(zoom)}><svg width="20" height="20" aria-hidden="true"><Loupe x={10} y={10} /></svg></span>{/if}{:else if c.cell}{@render c.cell(r, rows)}{:else if tone}<span class="said {tone}">{c.text(r, rows)}</span>{:else}{c.text(r, rows)}{/if}
            </td>
          {/each}
          {#if choice && !card?.host}<td class="choose"></td>{/if}
        {/if}
      </tr>
    {/each}
  </tbody>
</table>
</div>

{#if choice && card?.host}<span class="mover" bind:this={mover}>{@render pickcols()}</span>{/if}
{#if choice}
  <div class="cols" id={uid} popover="auto" role="dialog" aria-label={t('frame.table.columns')} bind:this={menu} ontoggle={toggled} data-testid="{testid}-columns-list">
    {#each columns as c, i (c.id)}
      <label title={i === 0 ? t('frame.table.columns.kept') : undefined}>
        <input type="checkbox" checked={i === 0 || onScreen(fold(c), chosen[c.id], gone.includes(c.id))} disabled={i === 0} onchange={(e) => chooseColumn(choice, c.id, e.currentTarget.checked)} data-testid="{testid}-column-{c.id}" />
        {c.label}
      </label>
    {/each}
    <button type="button" onclick={() => resetColumns(choice)} data-testid="{testid}-columns-reset">{t('frame.table.columns.reset')}</button>
  </div>
{/if}

<style>
  .glass {
    display: inline-flex;
    margin-left: var(--s1);
    vertical-align: middle;
    cursor: zoom-in;
  }
  /* A table wider than the panel (a column of type, of team) scrolls in it, and does not widen the page. */
  .scroll {
    max-width: 100%;
    /* Nothing where the box around has no height of its own; in a bounded one the table scrolls here, once. */
    max-height: 100%;
    overflow-x: auto;
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    white-space: nowrap;
    vertical-align: middle;
  }
  /* The table fills its card: what it says keeps clear of the edges. */
  .dense :global(tr > :first-child) {
    padding-left: var(--s3);
  }
  .dense :global(tr > :last-child) {
    padding-right: var(--s3);
  }
  /* The headings take two lines: the figures never push the last column out, and the name keeps a word. */
  .dense :global(th) {
    white-space: normal;
    vertical-align: bottom;
    font-weight: 500;
    letter-spacing: 0;
  }
  /* The name takes the room: the figures stay together, on the right. */
  .dense :global(td:first-child),
  .dense :global(td.tick + td) {
    width: 100%;
    /* Enough for most names on one line: the columns that may leave go before the name is cut. On a phone, twenty signs: the table scrolls sideways in its box rather than set a name one letter to a line. */
    min-width: 28ch;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  @media (max-width: 700px) {
    .dense :global(td:first-child),
    .dense :global(td.tick + td) {
      min-width: 20ch;
    }
    .dense :global(td[data-col='state']) {
      white-space: normal;
    }
    /* A pictogram keeps its width, on the first line of a name that takes two. */
    .dense :global(td:first-child svg) {
      flex: none;
    }
    .dense :global(td:first-child :has(> svg)) {
      align-items: flex-start;
    }
  }
  .dense :global(td.tick:first-child) {
    width: 0;
    min-width: 0;
  }
  .gone {
    display: none;
  }
  .said.bad,
  .said.warn {
    font-weight: 600;
  }
  .said.bad {
    color: var(--bad-ink);
  }
  .said.warn {
    color: var(--warn-ink);
  }
  .said.ok {
    color: var(--ok-ink);
  }
  .said.unk {
    color: var(--muted);
  }
  .sort {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0;
    font-weight: 500;
    font-size: var(--t2);
    color: inherit;
  }
  .sort:hover {
    color: var(--accent);
  }
  /* The second key of a column: a small block beside the head, pressed when the list is sorted on it. */
  .sort.alt {
    margin-left: var(--s1);
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-weight: 500;
    font-size: var(--t1);
    color: var(--muted);
  }
  .sort.alt[aria-pressed='true'] {
    color: var(--accent);
    border-color: var(--accent);
  }
  /* The class of a group (lag): a bar at the left of the row says it to deal with; a row that drains is simplified, greyed and never coloured as an alert. No line is added to the table. */
  tr.cls-act :global(td:first-child) {
    box-shadow: inset 3px 0 0 var(--bad);
  }
  tr.cls-easing :global(td) {
    color: var(--muted);
  }
  tr.cls-easing :global(td:first-child) {
    box-shadow: inset 3px 0 0 var(--border-strong);
  }
  tr.cls-easing :global(.said),
  tr.cls-easing :global(.rc b),
  tr.cls-easing :global(.lt b) {
    color: var(--muted);
  }
  .tall {
    scroll-padding-top: 3rem;
  }
  .tall th {
    position: sticky;
    top: 0;
    z-index: 1;
    background: var(--surface);
    /* A collapsed border does not follow a sticky cell. */
    box-shadow: inset 0 -1px 0 var(--border);
  }
  .dense th.choose,
  .dense td.choose {
    width: 0;
    text-align: right;
  }
  .choose .pickcols {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0 var(--s1);
    color: var(--muted);
  }
  .choose .pickcols:hover {
    color: var(--accent);
  }
  /* On the head of a card it is a button like the others; a phone keeps the three dots. */
  .mover .pickcols {
    white-space: nowrap;
  }
  .mover .dots {
    display: none;
  }
  @media (max-width: 700px) {
    .mover .count {
      display: none;
    }
    .mover .dots {
      display: inline;
    }
  }
  .cols {
    position: fixed;
    inset: auto;
    margin: 0;
    max-width: calc(100vw - var(--s4));
    max-height: calc(100vh - var(--s4));
    overflow: auto;
    padding: var(--s2) var(--s3);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
    font-size: var(--t1);
  }
  .cols:popover-open {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .cols label {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  tr.pickable {
    cursor: pointer;
  }
  table.dense tr.chosen {
    background: var(--accent-soft);
  }
  .stale {
    opacity: 0.55;
  }
  .sort:active {
    transform: none;
  }
</style>
