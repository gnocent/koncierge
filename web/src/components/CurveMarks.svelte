<script lang="ts">
  // The marks over a curve (v33, lot D4a): a line at the moment of each one, solid for what stands on the object of the page, dashed for a
  // neighbour or the cluster, and its pictogram on a rail at the foot; a pile when marks are closer than 28 px. What a person announced
  // (a declared change over a span) is hatched pink. A mark opens, at the pointer or on a click, in a bubble: the old and the new value
  // first, then the key, who did it, and the shortcuts. It says what lies close in time, never what caused the curve.
  import { BUBBLE, onEscape } from '../lib/keys';
  import { MARK_COLOURS, MARK_PICTOS, PILE_LINES, boundsOf, hasSpan, marksIn, pilesOf, startOf, valuesOf, whenKind, type Mark, type Pile } from '../lib/marks';
  import { activityHref, markLinks } from '../lib/marksLinks';
  import { useMarks } from '../lib/marksRead.svelte';
  import { eventLabel } from '../lib/events';
  import { duration, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { markTitle } from '../lib/markTitle';
  import { noteDraft, noteKey } from '../lib/noteDraft.svelte';
  import AnnotationCard from './AnnotationCard.svelte';
  import CurveIcon from './CurveIcon.svelte';

  let { marks, from, to }: { marks: Mark[]; /** The window of the curve, Unix seconds. */ from: number; to: number } = $props();

  const ctx = useMarks();
  let width = $state(0);
  // The pile opened by a click stays; the one under the pointer shows while it is there.
  let pinned = $state<string | null>(null);
  let hovered = $state<string | null>(null);
  // A pile is found by any of its marks: a new mark close to it changes its first one, not the bubble.
  const has = (p: Pile, k: string | null) => k !== null && p.marks.some((m) => m.key === k);
  const isShown = (p: Pile) => (pinned !== null ? has(p, pinned) : has(p, hovered));
  // A note being written or changed in the bubble keeps it: neither another foot nor a new mark takes it away.
  const writing = () => noteDraft.changing(ctx?.cluster ?? '').length > 0;
  const inside = $derived(marksIn(marks, from * 1000, to * 1000));
  const pct = (ms: number) => Math.min(Math.max(((ms / 1000 - from) / (to - from)) * 100, 0), 100);
  const piles = $derived(width > 0 && to > from ? pilesOf(inside, (ms) => (pct(ms) / 100) * width) : []);
  // A span announced by a person: from its start to its end, hatched.
  const spans = $derived(inside.filter(hasSpan));
  const say = (m: Mark) => t(`marks.kind.${m.kind}`) + (m.actor ? ` · ${t('marks.by', { who: m.actor })}` : '');
  const idOf = (p: Pile) => p.marks[0].key;
  const title = (m: Mark) => markTitle(m.kind, m.type, m.details);
  // A value that is a duration in ms is read as one ("7 d" and not "604800000").
  const word = (key: string, v: string) => (key.endsWith('.ms') && /^\d+$/.test(v) && Number(v) > 0 ? duration(Number(v)) : v);
  const when = (m: Mark) => {
    const k = whenKind(m);
    return k === 'instant' ? timeOfDay(m.at, true) : k === 'since' ? t('marks.since', { from: timeOfDay(m.from || m.at) }) : t(k === 'between' ? 'marks.between' : 'marks.span', { from: timeOfDay(m.from), to: timeOfDay(m.at) });
  };
  // A form being written in the bubble is not closed by Escape: the text would be lost with it.
  $effect(() =>
    onEscape(BUBBLE, () => {
      if (writing() || (pinned === null && hovered === null)) return false;
      pinned = null;
      hovered = null;
      return true;
    }),
  );
</script>

<div class="marks" bind:clientWidth={width} data-testid="curve-marks">
  {#each spans as m (m.key)}
    <span class="announce" style:left="{pct(startOf(m))}%" style:width="{pct(m.at) - pct(startOf(m))}%" data-testid="curve-announce"></span>
  {/each}
  {#each piles as p (idOf(p))}
    {@const first = p.marks[0]}
    {@const label = p.marks.length > 1 ? t('marks.pile', { n: p.marks.length }) : say(first)}
    <span class="trait" class:near={p.marks.every((m) => m.near || m.object.kind === 'cluster' || m.object.kind === 'team')} style:left="{pct(startOf(first))}%" style:--c={MARK_COLOURS[first.kind]} data-testid="curve-mark" data-kind={first.kind} data-count={p.marks.length} data-near={first.near} data-keys={p.marks.map((m) => m.key).join(' ')}></span>
    <button
      class="foot"
      class:on={isShown(p)}
      style:left="{pct(startOf(first))}%"
      aria-label={label}
      aria-expanded={isShown(p)}
      onclick={() => !writing() && (pinned = has(p, pinned) ? null : idOf(p))}
      onmouseenter={() => !writing() && (hovered = idOf(p))}
      onmouseleave={() => (hovered = null)}
      onfocus={() => !writing() && (hovered = idOf(p))}
      onblur={() => (hovered = null)}
      data-testid="curve-mark-foot"
      data-kind={first.kind}
      data-count={p.marks.length}
    >
      <CurveIcon name={MARK_PICTOS[first.kind]} size={16} testid="curve-mark-icon" />
      {#if p.marks.length > 1}<b class="count">{p.marks.length}</b>{/if}
    </button>
  {/each}
  <!-- Outside the loop of the piles: a new mark that becomes the first of its pile changes the key of the pile, not the bubble that is open. -->
  {#each piles.filter(isShown).slice(0, 1) as p ('bubble')}
    {@const first = p.marks[0]}
    {@const label = p.marks.length > 1 ? t('marks.pile', { n: p.marks.length }) : say(first)}
      <div class="bubble" class:right={pct(startOf(first)) > 55} style:left={pct(startOf(first)) > 55 ? undefined : `${pct(startOf(first))}%`} style:right={pct(startOf(first)) > 55 ? `${100 - pct(startOf(first))}%` : undefined} role="dialog" aria-label={label} data-testid="mark-bubble" data-count={p.marks.length}>
        {#if p.marks.length === 1}
          {@const m = first}
          {@const v = valuesOf(m)}
          <h5>
            <CurveIcon name={MARK_PICTOS[m.kind]} size={18} />
            <span data-testid="mark-title">{title(m)}</span>
            <span class="muted when" data-testid="mark-when">{when(m)}</span>
            {#if m.gesture && m.actor}<span class="badge" data-testid="mark-gesture-by"><CurveIcon name="gesture" size={14} />{t('marks.gesture', { who: m.actor })}</span>{/if}
          </h5>
          {#if (m.kind === 'note' || m.kind === 'declared') && m.ref}<AnnotationCard cluster={ctx?.cluster ?? ''} id={m.ref} onchanged={() => ctx?.reload()} />{/if}
          {#if m.near}<p class="muted small" data-testid="mark-object">{m.object.name}</p>{/if}
          {#if v}
            <div class="ba" data-testid="mark-values"><span data-testid="mark-old">{word(v.key, v.old)}</span> → <span class="to" data-testid="mark-new">{word(v.key, v.now)}</span>{#if v.key} <span class="muted mono" data-testid="mark-key" title={t('marks.key')}>{v.key}</span>{/if}</div>
          {/if}
          {#if m.author && !(m.gesture && m.actor)}<p class="muted small" data-testid="mark-author">{t('marks.by', { who: m.author })}</p>{/if}
          {#if m.actor && !m.gesture}<p class="muted small" data-testid="mark-actor">{t('marks.by', { who: m.actor })}</p>{/if}
          <div class="acts">
            {#each markLinks(m, ctx?.cluster ?? '', ctx?.gestures ?? false) as l (l.id)}
              <a class="xl" href={l.href} data-testid={`mark-link-${l.id}`}><CurveIcon name={l.picto} size={14} />{t(l.label)} <span class="ext">↗</span></a>
            {/each}
          </div>
          <p class="muted small near-time">{t('marks.nearTime')}</p>
        {:else}
          <!-- A note being changed keeps its card when its mark is joined by another: the text is not lost with the single mark. -->
          {#each p.marks.filter((m) => (m.kind === 'note' || m.kind === 'declared') && m.ref && noteDraft.has(noteKey.of(ctx?.cluster ?? '', m.ref))) as m (m.key)}
            <AnnotationCard cluster={ctx?.cluster ?? ''} id={m.ref!} onchanged={() => ctx?.reload()} />
          {/each}
          <h5 data-testid="mark-pile-title">{t('marks.pileBetween', { n: p.marks.length, from: timeOfDay(boundsOf(p.marks).from), to: timeOfDay(boundsOf(p.marks).to) })}</h5>
          {#each p.marks.slice(0, PILE_LINES) as m (m.key)}
            {@const v = valuesOf(m)}
            <p class="line" data-testid="mark-pile-line"><CurveIcon name={MARK_PICTOS[m.kind]} size={14} /> <span class="mono">{timeOfDay(m.at)}</span> {title(m)}{#if v} <span class="muted">{word(v.key, v.old)} → {word(v.key, v.now)}</span>{/if}</p>
          {/each}
          {#if p.marks.length > PILE_LINES}<p class="muted small" data-testid="mark-pile-more">{tn('marks.pileMore', p.marks.length - PILE_LINES)}</p>{/if}
          <p class="muted"><a class="xl" href={activityHref(ctx?.cluster ?? '', ctx?.kind ?? 'cluster', ctx?.name ?? '')} data-testid="mark-pile-activity">{t('marks.go.activity')} <span class="ext">↗</span></a></p>
        {/if}
      </div>
  {/each}
</div>

<style>
  .marks {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }
  .trait {
    position: absolute;
    top: 0;
    bottom: 22px;
    border-left: 2px solid var(--c);
  }
  .trait.near {
    border-left-style: dashed;
  }
  .foot {
    position: absolute;
    bottom: 2px;
    transform: translateX(-50%);
    display: inline-flex;
    align-items: center;
    gap: 1px;
    padding: 1px 3px;
    border-radius: var(--radius);
    background: var(--surface, #fff);
    border: 1px solid var(--border);
    pointer-events: auto;
    cursor: pointer;
    font: inherit;
  }
  .foot.on {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-ring);
  }
  .count {
    font: 600 0.7rem/1 var(--font);
    color: var(--muted);
  }
  .announce {
    position: absolute;
    top: 0;
    bottom: 22px;
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--mark-announce, #e56fa0) 35%, transparent) 0 2px, transparent 2px 7px);
  }
  .bubble {
    position: absolute;
    bottom: 30px;
    z-index: 5;
    min-width: 15rem;
    max-width: min(30rem, 90%);
    padding: 0.7rem 0.85rem;
    display: grid;
    gap: 0.4rem;
    pointer-events: auto;
    background: var(--panel, var(--surface, #fff));
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow);
    transform: translateX(-12px);
  }
  .bubble.right {
    transform: translateX(12px);
  }
  .bubble :global(p),
  .bubble :global(h5) {
    margin: 0;
  }
  h5 {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.95rem;
  }
  .when {
    font-weight: 400;
  }
  .ba {
    font-size: 1.1rem;
    font-weight: 600;
  }
  .ba .to {
    color: var(--accent);
  }
  .mono {
    font-family: var(--mono);
    font-size: 0.8rem;
    font-weight: 400;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 0.9rem;
    margin-top: 0.15rem;
  }
  .xl {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--accent);
    text-decoration: none;
  }
  .xl:hover {
    text-decoration: underline;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }
  .near-time {
    font-size: 0.8rem;
  }
</style>
