<script lang="ts">
  // Partitions to pick, as small round blocks in a dense grid, unlike the
  // square boxes of the brokers: a click takes one or leaves it, « toutes » and
  // « aucune » do it all at once. A topic of hundreds of partitions scrolls in
  // its grid and takes its numbers typed too, as runs: 0-5, 9. The arrows move
  // within the grid, a single stop of the tab key.
  import { compactRanges, parseRanges } from '../lib/actions';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';

  let {
    ids,
    picked,
    onchange,
    title,
    single = false,
    marked,
    markWord,
    name,
    hint,
    all,
    onall,
  }: {
    /** The partitions of the topic. */
    ids: number[];
    picked: number[];
    onchange: (picked: number[]) => void;
    title: string;
    /** One at most: a click takes it, or leaves it for none. */
    single?: boolean;
    /** Partitions to point out, in the colour of a state, with what it means. */
    marked?: Set<number>;
    markWord?: string;
    /** Names the pieces for the tests: `${name}-<id>`, `-all`, `-none`, `-entry`, `-picked`, `-every`. */
    name: string;
    /** A few words beside the title. */
    hint?: string;
    /** With `onall`: a block « Toutes » before the grid, for a reading of every partition. It is taken when `all`, and then no partition is (the grid is left as it is). */
    all?: boolean;
    onall?: () => void;
  } = $props();

  // Past this many partitions, they are typed too.
  const TYPED = 30;

  let grid = $state<HTMLElement>();
  let focused = $state(0);
  let wrong = $state(false);

  const on = $derived(new Set(picked));
  const typedWords = $derived(compactRanges(picked));

  function set(list: number[]) {
    wrong = false;
    onchange(list);
  }

  function flip(id: number) {
    if (single) set(on.has(id) ? [] : [id]);
    else set(on.has(id) ? picked.filter((x) => x !== id) : [...picked, id].sort((a, b) => a - b));
  }

  function enter(e: Event) {
    const got = parseRanges((e.currentTarget as HTMLInputElement).value, ids);
    wrong = got === null || (single && got.length > 1);
    if (got && !wrong) onchange(got);
  }

  function entryKey(e: KeyboardEvent) {
    // Enter applies what is typed, it does not send the form.
    if (e.key !== 'Enter') return;
    e.preventDefault();
    enter(e);
  }

  /** The columns of the grid as laid out, for the arrows up and down. */
  function columns(): number {
    return grid ? getComputedStyle(grid).gridTemplateColumns.split(' ').filter(Boolean).length : 1;
  }

  function move(e: KeyboardEvent, i: number) {
    const to: Record<string, number> = { ArrowRight: i + 1, ArrowLeft: i - 1, ArrowDown: i + columns(), ArrowUp: i - columns(), Home: 0, End: ids.length - 1 };
    if (!(e.key in to)) return;
    e.preventDefault();
    focused = Math.max(0, Math.min(ids.length - 1, to[e.key]));
    (grid?.children[focused] as HTMLElement | undefined)?.focus();
  }
</script>

<div class="parts" data-testid={name}>
  <div class="top" class:lead={!!onall}>
    <span class="title">{title}</span>
    {#if hint}<span class="hint">{hint}</span>{/if}
    <span class="spacer"></span>
    {#if !single}
      <button type="button" class="bulk" onclick={() => set([...ids])} data-testid={`${name}-all`}>{t('parts.all')}</button>
      <button type="button" class="bulk" onclick={() => set([])} data-testid={`${name}-none`}>{t('parts.none')}</button>
      <span class="count" data-testid={`${name}-picked`}>{tn('parts.picked', picked.length, { total: num(ids.length) })}</span>
    {/if}
  </div>
  <div class="line">
  {#if onall}
    <button type="button" class="every" aria-pressed={!!all} onclick={onall} data-testid={`${name}-every`}>{t('parts.all')}</button>
    <span class="sep"></span>
  {/if}
  <div class="cells">
  <div class="grid" class:long={ids.length > TYPED} role="group" aria-label={title} bind:this={grid}>
    {#each ids as id, i (id)}
      {@const mark = !!marked?.has(id)}
      <button type="button" class="part" class:marked={mark} aria-pressed={on.has(id)} title={mark ? markWord : undefined} tabindex={i === focused ? 0 : -1} onclick={() => flip(id)} onkeydown={(e) => move(e, i)} onfocus={() => (focused = i)} data-testid={`${name}-${id}`} data-marked={mark || undefined}>{id}</button>
    {/each}
  </div>
  {#if ids.length > TYPED}
    <label class="entry">
      <span>{t(single ? 'parts.entryOne' : 'parts.entry')}</span>
      <input type="text" autocomplete="off" spellcheck="false" value={typedWords} aria-invalid={wrong} onchange={enter} onkeydown={entryKey} data-testid={`${name}-entry`} />
    </label>
    {#if wrong}<p class="wrong" role="alert">{t('parts.entryBad', { max: ids[ids.length - 1] ?? 0 })}</p>{/if}
  {/if}
  </div>
  </div>
</div>

<style>
  .parts {
    flex: 1 1 100%;
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .lead .title {
    font-weight: 600;
    color: var(--text);
  }
  .hint {
    font-weight: 400;
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--s1) var(--s2);
  }
  .cells {
    flex: 1 1 14rem;
    min-width: 0;
  }
  .every {
    min-height: 1.6rem;
    padding: 0 var(--s3);
    font-weight: 600;
  }
  .every[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .sep {
    align-self: stretch;
    width: 1px;
    min-height: 1.4rem;
    background: var(--border-strong);
  }
  .bulk {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .count {
    font-variant-numeric: tabular-nums;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(2.3rem, 1fr));
    gap: var(--s1);
  }
  /* Hundreds of partitions: a box of its own height that scrolls. */
  .grid.long {
    max-height: 11.5rem;
    overflow-y: auto;
    padding: var(--s1);
    border-radius: var(--r1);
    background: var(--well);
  }
  /* Round, small, a number each: not to be taken for a broker. */
  .part {
    height: 1.35rem;
    padding: 0;
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    background: var(--surface);
    border-color: var(--border-strong);
  }
  .part[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  /* A ring in the colour of what happened to it. */
  .part.marked {
    border-color: var(--warn);
    box-shadow: inset 0 0 0 1.5px var(--warn);
  }
  .entry {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin-top: var(--s1);
  }
  .entry input {
    flex: 1 1 14rem;
    max-width: 30rem;
    font-family: var(--mono);
  }
  .wrong {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--bad-ink);
  }
</style>
