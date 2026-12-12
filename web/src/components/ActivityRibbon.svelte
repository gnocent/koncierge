<script lang="ts">
  // The ribbon of the Activity tab (v33, lot D4a, step 29): one lane per object, the object first, one time scale. A duration is a stroke, an
  // instant is a dot, dots that touch are a pile; a hatched band is a hole of the collection. The neighbours that do not fit are folded in a
  // line that opens them. Nothing here says that one thing caused another.
  import { MARK_COLOURS } from '../lib/marks';
  import { ribbonOf, type Entry, type Lane, type Ribbon } from '../lib/ribbon';
  import { timeOfDay } from '../lib/format';
  import { t, tn, type Key, type PluralKey } from '../lib/i18n';

  let {
    ribbon,
    from,
    to,
    width = $bindable(0),
    picked = '',
    onpick,
  }: {
    ribbon: Ribbon;
    from: number;
    to: number;
    /** The width of the scale, px (measured here, read by the page to cut the ribbon). */
    width?: number;
    /** The key of the entry that is open. */
    picked?: string;
    onpick: (entries: Entry[]) => void;
  } = $props();

  let rest = $state(false);
  const x = (ms: number) => Math.min(width, Math.max(0, ((ms - from) / (to - from)) * width));
  const TICKS = 5;
  const ticks = $derived(Array.from({ length: TICKS }, (_, i) => from + ((to - from) * i) / (TICKS - 1)));
  const label = (l: Lane) => (l.role === 'cluster' ? t('act.lane.cluster') : l.object.kind === 'broker' ? t('act.lane.broker', { name: l.object.name }) : l.object.kind === 'team' ? t('act.lane.team', { name: l.object.name }) : l.object.name);
  const relation = (l: Lane) => {
    const k = `marks.relation.${l.relation}` as Key;
    const s = l.role === 'cluster' ? '' : t(k);
    return s === k ? '' : s;
  };
  // « 3 groupes » in the words of the page; a kind with no word of its own is said as it comes.
  const KINDS = ['broker', 'topic', 'group', 'connector', 'schema', 'team', 'cluster'];
  const restKind = (k: string, n: number) => (KINDS.includes(k) ? tn(`act.kind.${k}` as PluralKey, n) : `${n} ${k}`);
  const restWords = $derived(ribbon.rest.map((r) => (r.entries === r.lanes ? t('act.rest', { what: restKind(r.kind, r.lanes) }) : t('act.rest.n', { what: restKind(r.kind, r.lanes), count: tn('before.count', r.entries) }))).join(' ; '));
</script>

<div class="rib" data-testid="act-ribbon">
  <div class="axis">
    <span class="head"></span>
    <div class="track" bind:clientWidth={width}>
      {#each ticks as ms, i (i)}<span class="tick" style:left="{x(ms)}px">{timeOfDay(ms)}</span>{/each}
    </div>
  </div>
  {#snippet row(l: Lane)}
    <div class="lane" data-testid={`act-lane-${l.key}`} data-role={l.role}>
      <span class="head"><b>{label(l)}</b>{#if relation(l)}<span class="muted small">{relation(l)}</span>{/if}</span>
      <div class="track">
        {#each ribbon.gaps as g, i (i)}<span class="gap" style:left="{x(g.from)}px" style:width="{Math.max(2, x(g.to) - x(g.from))}px" data-testid="act-gap"></span>{/each}
        {#each l.spans as s (s.entry.key)}
          <button class="span" class:on={picked === s.entry.key} style:left="{s.x0}px" style:width="{Math.max(6, s.x1 - s.x0)}px" style:--c={MARK_COLOURS[s.entry.kind]} data-testid="act-span" data-kind={s.entry.kind} data-count="1" aria-label={t(`marks.kind.${s.entry.kind}` as Key)} onclick={() => onpick([s.entry])}></button>
        {/each}
        {#each l.piles as p (p.entries[0].key)}
          <button class="dot" class:on={p.entries.some((e) => e.key === picked)} style:left="{p.x}px" style:--c={MARK_COLOURS[p.entries[0].kind]} data-testid="act-pile" data-kind={p.entries[0].kind} data-count={p.entries.length} aria-label={p.entries.length > 1 ? `${p.entries.length}` : t(`marks.kind.${p.entries[0].kind}` as Key)} onclick={() => onpick(p.entries)}>{#if p.entries.length > 1}{p.entries.length}{/if}</button>
        {/each}
      </div>
    </div>
  {/snippet}
  {#each ribbon.lanes as l (l.key)}{@render row(l)}{/each}
  {#if ribbon.folded.length}
    <button class="more" aria-expanded={rest} onclick={() => (rest = !rest)} data-testid="act-rest-toggle">{restWords} {rest ? '▴' : '▾'} <span class="muted">{t(rest ? 'act.restClose' : 'act.restOpen')}</span></button>
    {#if rest}{#each ribbon.folded as l (l.key)}{@render row(l)}{/each}{/if}
  {/if}
</div>

<style>
  .rib {
    display: grid;
    gap: var(--s2);
    padding: var(--s3) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .axis,
  .lane {
    display: grid;
    grid-template-columns: 13rem minmax(0, 1fr);
    gap: var(--s3);
    align-items: center;
  }
  .head {
    display: grid;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .track {
    position: relative;
    height: 2rem;
    border-bottom: 1px solid var(--border);
  }
  .axis .track {
    height: 1.1rem;
    border: 0;
  }
  .tick {
    position: absolute;
    font-size: var(--t1);
    color: var(--muted);
    transform: translateX(-50%);
  }
  .axis .tick:first-child {
    transform: none;
  }
  .axis .tick:last-child {
    transform: translateX(-100%);
  }
  .dot,
  .span {
    position: absolute;
    top: 50%;
    padding: 0;
    border: 2px solid var(--surface);
    background: var(--c);
    color: #fff;
    cursor: pointer;
  }
  .dot {
    width: 1.4rem;
    height: 1.4rem;
    margin: calc(-1 * var(--s2)) 0 0 calc(-1 * var(--s2));
    border-radius: 50%;
    font-size: var(--t1);
    line-height: 1;
  }
  .span {
    height: 0.6rem;
    margin-top: calc(-1 * var(--s1));
    border-radius: var(--r1);
  }
  .on {
    outline: 2px solid var(--text);
  }
  .gap {
    position: absolute;
    top: 0;
    bottom: 0;
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--muted) 35%, transparent) 0 2px, transparent 2px 6px);
  }
  .more {
    justify-self: start;
    border: 0;
    background: none;
    color: var(--text);
    cursor: pointer;
    padding: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
