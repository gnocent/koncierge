<script lang="ts">
  // A value on a scale of notches: large steps to click, to drag along or to
  // reach with the arrows, the value said in words beside it, and behind it an
  // exact entry for a value between the notches or past them. The notches that
  // cannot be taken stay in view, greyed; those past a guardrail are marked.
  import { tick, untrack } from 'svelte';
  import { num } from '../lib/format';
  import { t } from '../lib/i18n';
  import { labelsShown } from '../lib/sliderLabels';

  let {
    label,
    marks,
    value,
    onchange,
    words,
    short = (v: number) => num(v),
    impossible = () => false,
    beyond = () => false,
    why,
    exact,
    name,
  }: {
    label: string;
    /** The notches, ascending, evenly spaced on the track. */
    marks: number[];
    /** null while the exact entry holds nothing usable. */
    value: number | null;
    onchange: (v: number | null) => void;
    /** The value in words, beside the track. */
    words: (v: number) => string;
    /** The label of a notch. */
    short?: (v: number) => string;
    /** A value that cannot be taken: greyed, refused when typed. */
    impossible?: (v: number) => boolean;
    /** A value past a guardrail: marked, still taken. */
    beyond?: (v: number) => boolean;
    /** Why a value typed is refused. */
    why?: (v: number) => string;
    /** An exact entry behind the notches: its button, its unit, decimals or not. */
    exact?: { label?: string; unit?: string; decimals?: boolean };
    /** Names the pieces for the tests: the slider itself, `-mark-<v>`, `-words`, `-exact-open`, `-exact`. */
    name: string;
  } = $props();

  let inner = $state<HTMLElement>();
  let field = $state<HTMLInputElement>();
  let dragging = false;
  let open = $state(untrack(() => value !== null && !marks.includes(value)));
  let text = $state(untrack(() => (value === null ? '' : String(value))));

  const last = $derived(marks.length - 1);
  const allowed = $derived(marks.filter((m) => !impossible(m)));
  const at = (i: number) => (last > 0 ? (i / last) * 100 : 50);
  let width = $state(0);
  const named = $derived(labelsShown(marks.map(short), width, value === null || !marks.includes(value) ? null : marks.indexOf(value)));

  /** Where a value stands on the track, between the notches around it. */
  function place(v: number): number {
    if (v <= marks[0]) return 0;
    if (v >= marks[last]) return 100;
    const i = marks.findIndex((m) => m > v) - 1;
    return at(i + (v - marks[i]) / (marks[i + 1] - marks[i]));
  }
  // The track fills from the first value that can be taken.
  const start = $derived(allowed.length && impossible(marks[0]) ? place(allowed[0]) : 0);

  function choose(v: number | undefined) {
    if (v !== undefined && v !== value) onchange(v);
  }

  /** The notch that can be taken nearest the pointer. */
  function fromPointer(e: PointerEvent) {
    if (!inner) return;
    const r = inner.getBoundingClientRect();
    const i = Math.round(Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)) * last);
    let best: number | undefined;
    let gap = Infinity;
    marks.forEach((m, j) => {
      if (!impossible(m) && Math.abs(j - i) < gap) [best, gap] = [m, Math.abs(j - i)];
    });
    choose(best);
  }

  function down(e: PointerEvent) {
    const el = e.currentTarget as HTMLElement;
    el.focus();
    el.setPointerCapture(e.pointerId);
    dragging = true;
    fromPointer(e);
  }

  function key(e: KeyboardEvent) {
    const now = value ?? allowed[0];
    const up = allowed.filter((m) => m > now);
    const below = allowed.filter((m) => m < now);
    const to: Record<string, number | undefined> = {
      ArrowRight: up[0],
      ArrowUp: up[0],
      ArrowLeft: below[below.length - 1],
      ArrowDown: below[below.length - 1],
      Home: allowed[0],
      End: allowed[allowed.length - 1],
    };
    if (!(e.key in to)) return;
    e.preventDefault();
    choose(to[e.key]);
  }

  function parse(s: string): number | null {
    const v = s.trim().replace(',', '.');
    if (!(exact?.decimals ? /^\d+(\.\d+)?$/ : /^\d+$/).test(v)) return null;
    const n = Number(v);
    return n > 0 ? n : null;
  }
  const typed = $derived(open ? parse(text) : null);
  const refused = $derived(open && text.trim() !== '' && (typed === null || impossible(typed)));

  function type(e: Event) {
    text = (e.currentTarget as HTMLInputElement).value;
    const v = parse(text);
    onchange(v === null || impossible(v) ? null : v);
  }

  async function openExact() {
    open = true;
    text = value === null ? '' : String(value);
    await tick();
    field?.focus();
  }

  // A notch taken while the entry is open writes its value there.
  $effect(() => {
    const v = value;
    untrack(() => {
      if (v !== null && parse(text) !== v) text = String(v);
    });
  });
</script>

<div class="stepper">
  <span class="label">{label}</span>
  <div class="line">
    <div
      class="track"
      role="slider"
      tabindex="0"
      aria-label={label}
      aria-valuemin={allowed[0] ?? marks[0]}
      aria-valuemax={allowed[allowed.length - 1] ?? marks[last]}
      aria-valuenow={value ?? undefined}
      aria-valuetext={value === null ? t('slider.none') : words(value)}
      data-testid={name}
      onpointerdown={down}
      onpointermove={(e) => dragging && fromPointer(e)}
      onpointerup={() => (dragging = false)}
      onpointercancel={() => (dragging = false)}
      onkeydown={key}
    >
      <div class="inner" bind:this={inner} bind:clientWidth={width}>
        <div class="rail">
          {#each marks.slice(1) as m, i (m)}
            <i class="seg" class:off={impossible(marks[i]) && impossible(m)} class:beyond={beyond(m)} style:left="{at(i)}%" style:width="{at(i + 1) - at(i)}%"></i>
          {/each}
          {#if value !== null}<i class="fill" style:left="{start}%" style:width="{Math.max(0, place(value) - start)}%"></i>{/if}
        </div>
        {#each marks as m, i (m)}
          <span class="mark" class:off={impossible(m)} class:beyond={beyond(m)} class:on={value === m} style:left="{at(i)}%" data-testid={`${name}-mark-${m}`}>
            <i></i>
            {#if named.has(i)}<b>{short(m)}</b>{/if}
          </span>
        {/each}
        {#if value !== null}<span class="thumb" class:warn={beyond(value)} style:left="{place(value)}%"></span>{/if}
      </div>
    </div>
    <output class="words" class:warn={value !== null && beyond(value)} data-testid={`${name}-words`}>{value === null ? t('slider.none') : words(value)}</output>
    {#if exact}
      {#if open}
        <span class="exact">
          <input
            bind:this={field}
            type="text"
            inputmode={exact.decimals ? 'decimal' : 'numeric'}
            autocomplete="off"
            spellcheck="false"
            aria-label={`${label} : ${exact.label ?? t('slider.exact')}`}
            aria-invalid={refused}
            value={text}
            oninput={type}
            data-exact
            data-testid={`${name}-exact`}
          />
          {#if exact.unit}<span class="unit">{exact.unit}</span>{/if}
        </span>
      {:else}
        <button type="button" class="more" onclick={openExact} data-testid={`${name}-exact-open`}>{exact.label ?? t('slider.exact')}</button>
      {/if}
    {/if}
  </div>
  {#if refused}
    <p class="why" role="alert" data-testid={`${name}-why`}>{typed === null ? t(exact?.decimals ? 'slider.notNumber' : 'slider.notWhole') : (why?.(typed) ?? t('slider.impossible'))}</p>
  {/if}
</div>

<style>
  /* A line of its own in a form: the steps stay wide apart. */
  .stepper {
    display: grid;
    gap: 0.1rem;
    flex: 1 1 100%;
    min-width: 0;
  }
  .label {
    font-size: 0.74rem;
    color: var(--muted);
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 0.8rem;
  }
  .track {
    flex: 1 1 14rem;
    min-width: 12rem;
    height: 2.6rem;
    padding: 0.2rem 1rem 0;
    border-radius: var(--radius);
    cursor: pointer;
    touch-action: none;
    user-select: none;
  }
  .track:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .inner {
    position: relative;
    height: 100%;
  }
  .rail {
    position: absolute;
    left: 0;
    right: 0;
    top: 0.5rem;
    height: 0.3rem;
    border-radius: 999px;
    overflow: hidden;
    background: var(--slider-rail);
    box-shadow: inset 0 1px 1px rgb(0 0 0 / 8%);
  }
  .seg {
    position: absolute;
    top: 0;
    bottom: 0;
  }
  /* What cannot be taken is hatched, what passes a guardrail is tinted. */
  .seg.off {
    background: repeating-linear-gradient(135deg, var(--well) 0 3px, var(--border) 3px 6px);
  }
  .seg.beyond {
    background: color-mix(in srgb, var(--warn) 55%, var(--border));
  }
  .fill {
    position: absolute;
    top: 0;
    bottom: 0;
    background: var(--slider-fill);
  }
  /* A notch: a tall tick through the rail, its value under it. */
  .mark {
    position: absolute;
    top: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    width: 1rem;
    transform: translateX(-50%);
  }
  .mark i {
    width: 1px;
    height: 1.1rem;
    background: var(--border-strong);
  }
  /* A label wider than its notch is read, not clicked: the track takes the click. */
  .mark b {
    margin-top: 0.05rem;
    font-size: 0.7rem;
    font-weight: 500;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }
  .mark.off {
    opacity: 0.4;
  }
  .mark.beyond i {
    background: var(--warn);
  }
  .mark.on b {
    font-weight: 700;
    color: var(--accent);
  }
  .thumb {
    position: absolute;
    top: 0.17rem;
    width: 0.95rem;
    height: 0.95rem;
    border-radius: 50%;
    transform: translateX(-50%);
    background: linear-gradient(180deg, var(--surface), var(--surface-2));
    border: 2px solid color-mix(in srgb, var(--accent) 65%, var(--surface));
    box-shadow: 0 1px 3px rgb(23 32 56 / 22%);
    pointer-events: none;
  }
  .thumb.warn {
    border-color: var(--warn);
  }
  .words {
    min-width: 5rem;
    font-size: 0.9rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .words.warn {
    color: var(--warn-ink);
  }
  .more {
    padding: 0 0.45rem;
    font-size: 0.76rem;
  }
  .exact {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.8rem;
  }
  .exact input {
    width: 6.5rem;
    font-variant-numeric: tabular-nums;
  }
  .unit {
    color: var(--muted);
  }
  .why {
    margin: 0;
    font-size: 0.78rem;
    color: var(--bad-ink);
  }
</style>
