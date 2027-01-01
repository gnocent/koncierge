<script lang="ts">
  // The detail of the object chosen in a drawing, in the right column: its name, what `children` draws of it (a small curve), its figures (a row
  // may say the value before and carry a mark), what can be done to it (`actions`: one that is shut stays, off, its reason in a bubble), the
  // ways to its other screens (one box, see Ways) and what keeps an eye on it. No card around: the
  // column is one. What does not hold beside its label goes under it, on the whole width; a name still too long is then cut in the middle, and a
  // bubble says it; words and figures never are: they wrap, between words. The name of the object takes a second line before it is cut.
  import type { Snippet } from 'svelte';
  import Ways from '../../frame/Ways.svelte';
  import RowBars from './RowBars.svelte';
  import { held, measured } from '../../../lib/boldNames';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { pictos, type Picto } from '../../../lib/pictos';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { Pin, Way } from '../../../lib/ways';

  let {
    icon,
    title,
    sub,
    rows,
    links,
    pin,
    actions = [],
    children,
    aside,
    after,
    below,
    around,
    titleTestid,
    onclose,
    closeTestid = 'object-detail-close',
  }: {
    icon: Picto;
    title: string;
    titleTestid?: string;
    /** The cross at the end of the line of the title: gives the column back. */
    onclose?: () => void;
    closeTestid?: string;
    sub?: string;
    /** A value too long for its line is cut in the middle when it is a name, goes under its label when it is words or figures; one marked `whole` wraps instead. `before` is the older value, written ahead of it. */
    rows: { label: string; value: string | number; before?: string | number; mark?: 'ok' | 'bad' | 'warn' | 'unknown'; tone?: 'ok' | 'warn' | 'bad'; title?: string; testid?: string; whole?: boolean; bars?: { id: number | string; label: string; v?: number; me: boolean; tip: string }[] }[];
    links: Way[];
    /** « Épingler », in the row that keeps an eye on the thing. */
    pin?: Pin | Pin[];
    /** `shut`: why it cannot be done now. `danger` is light red; `primary` changes nothing any more. `pressed`: of a button that opens and closes. */
    actions?: { text: string; onclick: () => void; shut?: string; testid?: string; danger?: boolean; primary?: boolean; pressed?: boolean }[];
    children?: Snippet;
    /** A link at the end of the line of the title. */
    aside?: { text: string; href: string };
    /** What comes under the ways out. */
    after?: Snippet;
    /** What comes between the figures and the ways out. */
    below?: Snippet;
    /** The box of the links of the object (see frame/Around), in place of the one of `links`. */
    around?: Snippet;
  } = $props();

  let width = $state(0);

  const MARKS = { ok: '✓', bad: '✗', warn: '!', unknown: '?' };

  /** Words or figures, as opposed to a name. */
  const words = (v: string) => /\s/.test(v);

  /** Where a name may break: after a separator, which stays at the end of its line. */
  const bits = (name: string) => name.split(/(?<=[-._/:])/);
  /** Whether a name holds in two lines broken after a separator, the first one filled as the browser fills it. */
  const inTwo = (name: string, line: number, font: string) => {
    const all = bits(name);
    let i = 0;
    while (i < all.length && textWidth(all.slice(0, i + 1).join(''), font) <= line) i++;
    return i > 0 && textWidth(all.slice(i).join(''), font) <= line;
  };

  const cut = $derived.by(() => {
    const family = width ? getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif' : '';
    const line = width - 26 - (onclose ? 24 : 0) - (aside ? textWidth(aside.text, `600 13px ${family}`) + 12 : 0);
    // A title of several words wraps between them, a name after its separators, on two lines at most; what is wider still is cut in the middle.
    const wraps = !!width && (words(title) ? Math.max(...title.split(/[ \t\n]/).map((w) => textWidth(w, `600 15px ${family}`))) <= line : inTwo(title, line, `600 15px ${family}`));
    return {
      wraps,
      title: wraps ? title : fitMiddle(title, line, `600 15px ${family}`),
      sub: sub === undefined || !width || words(sub) ? sub : fitMiddle(sub, width, `13px ${family}`),
      // What stands before a value takes its room from it: the older value and its arrow, the mark.
      values: rows.map((r): { text: string; place?: 'under' | 'whole' | 'wrap' } => {
        const text = measured(String(r.value));
        if (!width) return { text, place: r.whole ? 'whole' : undefined };
        const ahead = (r.before === undefined ? 0 : textWidth(`${r.before} → `, `400 13px ${family}`)) + (r.mark ? 22 : 0);
        // Each line stands alone: a short label leaves its room to its value (the gap of the line, and 2 px for what the measure rounds).
        const room = width - textWidth(r.label, `13px ${family}`) - 14 - ahead;
        const wide = textWidth(text, `600 13px ${family}`);
        if (r.whole) return { text, place: Math.max(...text.split(/[ \t\n]/).map((w) => textWidth(w, `600 13px ${family}`))) <= room ? 'whole' : 'wrap' };
        if (!words(text)) return wide <= room ? { text } : { text: fitMiddle(text, width - ahead, `600 13px ${family}`), place: 'under' };
        return { text, place: wide <= room ? undefined : wide + ahead <= width ? 'under' : 'wrap' };
      }),
    };
  });
</script>

{#snippet picture(p: Picto)}
  <svg class="picto" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[p]}</svg>
{/snippet}

<div class="detail" data-testid="object-detail" bind:clientWidth={width}>
  <h4 class:wraps={cut.wraps} use:tip={cut.title === title ? '' : title}>{@render picture(icon)}<span data-testid={titleTestid}>{#if cut.wraps && !words(title)}{#each bits(cut.title) as bit, i (i)}{bit}<wbr />{/each}{:else}{cut.title}{/if}</span>{#if aside}<a class="aside" data-go href={aside.href}>{held(aside.text)}</a>{/if}{#if onclose}<button type="button" class="shut" class:alone={!aside} aria-label={t('again.close')} use:tip={t('again.close')} onclick={onclose} data-testid={closeTestid}>×</button>{/if}</h4>
  {#if sub !== undefined}<p use:tip={cut.sub === sub ? '' : sub}>{cut.sub}</p>{/if}
  {@render children?.()}
  <dl>
    {#each rows as r, i (i)}
      <div class:under={cut.values[i].place === 'under' || cut.values[i].place === 'wrap'}>
        <dt>{r.label}</dt>
        <dd class={r.tone} class:whole={cut.values[i].place === 'whole' || cut.values[i].place === 'wrap'} data-testid={r.testid} use:tip={r.title ?? (cut.values[i].text === measured(String(r.value)) ? '' : String(r.value))}>{#if r.mark}<span class="mark {r.mark}" role="img" aria-label={t(`frame.mark.${r.mark}`)}>{MARKS[r.mark]}</span>{/if}{#if r.before !== undefined}<span class="before">{r.before}</span>{' → '}{/if}{#if r.whole}{#each cut.values[i].text.split(/(?<=[._])/) as bit, j (j)}{bit}<wbr />{/each}{:else}{cut.values[i].text}{/if}</dd>
      </div>
      {#if r.bars?.length}<RowBars bars={r.bars} testid={r.testid ? `${r.testid}-bars` : undefined} />{/if}
    {/each}
  </dl>
  {@render below?.()}
  {#if actions.length}
    <p class="acts">
      {#each actions as a, i (i)}
        <span use:tip={a.shut}><button type="button" class="act" class:danger={a.danger} disabled={!!a.shut} aria-pressed={a.pressed} onclick={a.onclick} data-testid={a.testid}>{a.text}</button></span>
      {/each}
    </p>
  {/if}
  {#if around}<div class="ways">{@render around()}</div>{/if}
  {#if links.length || pin}
    <div class="ways"><Ways ways={links} {pin} /></div>
  {/if}
  {@render after?.()}
</div>

<style>
  .detail {
    min-width: 0;
    font-size: var(--t2);
  }
  h4 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    /* The weight the title is measured with. */
    font-weight: 600;
    white-space: nowrap;
  }
  h4.wraps {
    white-space: normal;
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    font-size: var(--t2);
  }
  dl {
    display: grid;
    gap: var(--s1);
    margin: var(--s2) 0;
  }
  dl div {
    display: flex;
    gap: 0 var(--s3);
    min-width: 0;
  }
  dl div.under {
    flex-direction: column;
    gap: var(--s1);
  }
  dt {
    color: var(--muted);
    white-space: nowrap;
  }
  dd {
    flex: 1;
    min-width: 0;
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  dd.whole {
    white-space: normal;
    overflow-wrap: anywhere;
  }
  dd.ok {
    color: var(--ok-ink);
  }
  dd.warn {
    color: var(--warn-ink);
  }
  dd.bad {
    color: var(--bad-ink);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s3) 0;
  }
  .before {
    color: var(--muted);
    font-weight: 400;
  }
  .mark {
    display: inline-block;
    box-sizing: border-box;
    width: 18px;
    height: 18px;
    margin-right: var(--s1);
    border: 1.5px solid currentColor;
    border-radius: 50%;
    font-size: var(--t1);
    font-weight: 700;
    line-height: 15px;
    text-align: center;
    vertical-align: text-bottom;
  }
  .mark.ok {
    color: var(--ok-ink);
  }
  .mark.warn {
    color: var(--warn-ink);
  }
  .mark.bad {
    color: var(--bad-ink);
  }
  .mark.unknown {
    color: var(--muted);
  }
  .ways {
    margin: var(--s2) 0;
  }
  .ways:last-child {
    margin-bottom: 0;
  }
  a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-weight: 600;
  }
  /* The sign stands above the end of the values, in little room: the name keeps its line. */
  .shut {
    position: relative;
    flex: none;
    width: 16px;
    height: 20px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: var(--t3);
    line-height: 20px;
    text-align: right;
    cursor: pointer;
  }
  /* What a finger touches is wider than the sign, towards the name only: nothing goes past the column. */
  .shut::before {
    position: absolute;
    inset: calc(-1 * var(--s1)) 0 calc(-1 * var(--s1)) calc(-1 * var(--s2));
    content: '';
  }
  .shut.alone {
    margin-left: auto;
  }
  .aside {
    margin-left: auto;
    font-size: var(--t2);
  }
  .picto {
    flex: none;
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
