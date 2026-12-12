<script lang="ts">
  // The topology of a Kafka Streams application as it is deduced, from left to right as the data
  // flows: the topics read, the sub-topologies (boxes) with their stores, linked by the
  // repartition topics, then the topics written. A plain line is a relation that an internal topic
  // proves; a dotted one is a supposed attachment; a dashed box is what is not seen. The number on
  // an arrow is the lag of the group on the topic, amber or red only when it goes wrong. A topic is
  // a link to its page.
  import type { StreamApp } from '../lib/api';
  import { num } from '../lib/format';
  import { spanWords } from '../lib/heat';
  import { t, tn } from '../lib/i18n';
    import { bytes } from '../lib/format';
  import { barrelPath, cut, draw, lagTone, membersKnown, type Link } from '../lib/streams';

  let {
    app,
    period,
    base,
    keep,
    selected = null,
    onpick,
  }: {
    app: StreamApp;
    /** The window of the time band, as a person says it (1 h, 24 h, 7 j). */
    period: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The node open in the column on the right, `kind:key`; the box is marked. */
    selected?: string | null;
    /** A box was chosen (a click, Enter or Space): its detail opens on the right, the topic page is one of its ways out. */
    onpick: (kind: 'src' | 'rep' | 'store' | 'out', id: string) => void;
  } = $props();

  let open = $state(false);
  const d = $derived(draw(app, open));
  const stopped = $derived(membersKnown(app) === 0);
  const tone = (lag: number) => lagTone(lag, membersKnown(app), app.lag_known);

  const key = (e: KeyboardEvent, kind: 'src' | 'rep' | 'store' | 'out', id: string) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onpick(kind, id);
    }
  };
  /** « pourquoi ? » : the list of what cannot be seen, lower on the page. */
  const why = () => document.querySelector('[data-testid="stream-blind"]')?.scrollIntoView({ block: 'center' });
  const marker = (l: Link) => (l.tone === 'bad' ? 'url(#st-ab)' : l.tone === 'warn' ? 'url(#st-aw)' : 'url(#st-a)');
  const head = (h: { kind: string; index?: number }) =>
    h.kind === 'sub' ? t('streams.draw.sub', { n: h.index ?? 0 }) : h.kind === 'sources' ? t('streams.draw.sources') : h.kind === 'rep' ? t('streams.draw.rep') : h.kind === 'out' ? t('streams.draw.out') : t('streams.draw.structure');
</script>

{#if open}<button type="button" class="fold" onclick={() => (open = false)} data-testid="stream-fold">{t('streams.draw.fold')}</button>{/if}
<div class="scroll" data-testid="stream-drawing">
  <svg class="topo" viewBox="0 0 {d.width} {d.height}" style:min-width="{Math.round(d.width * 0.76)}px" style:max-width="{d.width}px" role="img" aria-label={t('streams.draw.label', { name: app.name })}>
    <defs>
      <marker id="st-a" viewBox="0 0 8 8" refX="7" refY="4" markerUnits="userSpaceOnUse" markerWidth="9" markerHeight="9" orient="auto"><path d="M0,0 L8,4 L0,8 z" style="fill:var(--muted)" /></marker>
      <marker id="st-aw" viewBox="0 0 8 8" refX="7" refY="4" markerUnits="userSpaceOnUse" markerWidth="9" markerHeight="9" orient="auto"><path d="M0,0 L8,4 L0,8 z" style="fill:var(--warn)" /></marker>
      <marker id="st-ab" viewBox="0 0 8 8" refX="7" refY="4" markerUnits="userSpaceOnUse" markerWidth="9" markerHeight="9" orient="auto"><path d="M0,0 L8,4 L0,8 z" style="fill:var(--bad)" /></marker>
    </defs>

    {#each d.headings as h, i (i)}<text class="h" x={h.x} y="14" text-anchor="middle">{head(h)}</text>{/each}

    <!-- The links first, so that the boxes sit over their ends. -->
    {#each d.links as l (l.id)}
      <path class="lk {l.tone}" class:sup={l.sup} class:unk={l.unk} d={l.d} marker-end={marker(l)} data-testid="stream-link" data-sup={l.sup} />
    {/each}
    {#each d.links as l (l.id)}
      {#if l.lag !== undefined && app.lag_known}<text class="lbl {l.tone}" x={l.lx} y={l.ly} text-anchor="middle" data-testid="stream-lag-label">{t('streams.draw.lag', { n: num(l.lag) })}</text>{/if}
    {/each}

    {#each d.sources as s (s.topic)}
      <g class="hit" class:sel={selected === `src:${s.topic}`} role="link" tabindex="0" onclick={() => onpick('src', s.topic)} onkeydown={(e) => key(e, 'src', s.topic)} data-testid="stream-source" data-menu-node={`src:${s.topic}`} data-topic={s.topic}>
        <title>{t('streams.draw.open', { topic: s.topic })}</title>
        <rect class="topic" x={s.x} y={s.y} width={s.w} height={s.h} rx="7" />
        <text class="t" x={s.x + 10} y={s.y + 19}>{cut(s.topic, 24)}</text>
        <text class="s" x={s.x + 10} y={s.y + 35}>{tn('streams.draw.partitions', s.partitions)}</text>
        <!-- The lag of the group on the topic is in the box, away from the links that converge on the sub-topology. -->
        {#if s.lag !== undefined && app.lag_known}<text class="lbl in {tone(s.lag)}" x={s.x + s.w - 8} y={s.y + 35} text-anchor="end" data-testid="stream-lag-label">{t('streams.draw.lag', { n: num(s.lag) })}</text>{/if}
      </g>
    {/each}

    {#if d.moreSources}
      <g class="hit" role="button" tabindex="0" onclick={() => (open = true)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && ((open = true), e.preventDefault())} data-testid="stream-sources-more">
        <rect class="topic" x={d.moreSources.x} y={d.moreSources.y} width={d.moreSources.w} height={d.moreSources.h} rx="7" />
        <text class="s" x={d.moreSources.x + 10} y={d.moreSources.y + 18}>+ {tn('streams.draw.moreSources', d.moreSources.n)} ▾</text>
      </g>
    {/if}

    {#if d.ghost}
      <g data-testid="stream-nostructure">
        <rect class="ghost" x={d.ghost.x} y={d.ghost.y} width={d.ghost.w} height={d.ghost.h} rx="7" />
        <text class="s" x={d.ghost.x + 10} y={d.ghost.y + 24}>{t('streams.draw.noStructure')}</text>
        <text class="s" x={d.ghost.x + 10} y={d.ghost.y + 40}>{t('streams.draw.noStructure2')}</text>
      </g>
    {/if}

    {#each d.subs as sb (sb.index)}
      <g data-testid="stream-subtopology" data-index={sb.index}>
        <title>{t('streams.draw.sub', { n: sb.index })}</title>
        <rect class="sb" class:idle={stopped} x={sb.x} y={sb.y} width={sb.w} height={sb.h} rx="9" />
        <text class="t" x={sb.x + 12} y={sb.y + 20}>{t('streams.draw.sub', { n: sb.index })}</text>
        <text class="s" x={sb.x + 12} y={sb.y + 35}>{tn('streams.draw.stores', sb.total)}</text>
        {#each sb.stores as st (st.changelog)}
          <g class="hit" class:sel={selected === `store:${st.name}`} role="link" tabindex="0" onclick={() => onpick('store', st.name)} onkeydown={(e) => key(e, 'store', st.name)} data-testid="stream-store" data-menu-node={`store:${st.name}`} data-store={st.name} data-approx={st.approx}>
            <title>{st.name} · {st.changelog}{st.approx ? ` (${t('streams.draw.approx')})` : ''}</title>
            <rect class="store" x={st.x} y={st.y} width={st.w} height={st.h} rx="6" />
            <text class="t" x={st.x + 8} y={st.y + 16}>{cut(st.name, st.nameChars)}{st.approx ? ' ≈' : ''}</text>
            <text class="s" x={st.x + 8} y={st.y + 31}>← {cut(st.changelog, st.logChars, true)}</text>
            <path class="barrel" class:unknown={st.barrel.fill === null} d={barrelPath(st.barrel.x, st.barrel.y, st.barrel.w, st.barrel.h)} data-testid="stream-barrel" data-fill={st.barrel.fill === null ? '' : st.barrel.fill.toFixed(2)} />
            {#if st.barrel.fill}<path class="barrel-fill" d={barrelPath(st.barrel.x, st.barrel.y + st.barrel.h * (1 - Math.max(st.barrel.fill, 0.2)), st.barrel.w, st.barrel.h * Math.max(st.barrel.fill, 0.2))} />{/if}
            <text class="s" x={st.barrel.x + st.barrel.w + 6} y={st.barrel.y + 18}>{st.barrel.bytes === null ? '?' : bytes(st.barrel.bytes)}</text>
          </g>
        {/each}
        {#if sb.more > 0 && sb.stores.length}
          {@const ls = sb.stores[sb.stores.length - 1]}
          <g class="hit" role="button" tabindex="0" onclick={() => (open = true)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && ((open = true), e.preventDefault())} data-testid="stream-stores-more">
            <text class="s" x={sb.x + 12} y={ls.y + ls.h + 14}>+ {tn('streams.draw.moreStores', sb.more)} ▾</text>
          </g>
        {/if}
        {#if sb.curve}
          <g data-testid="stream-curve" data-rising={sb.curve.rising}>
            <text class="s" x={sb.curve.x} y={sb.curve.y - 4}>{t('streams.draw.curve', { w: period })}</text>
            <g transform="translate({sb.curve.x},{sb.curve.y})"><path class="curve" class:rise={sb.curve.rising} d={sb.curve.d} /></g>
            <text class="lbl in {sb.curve.rising ? 'bad' : ''}" x={sb.curve.x + sb.curve.w} y={sb.curve.y + sb.curve.h + 14} text-anchor="end">{t(sb.curve.now === null ? 'streams.draw.curveRangeUnknown' : 'streams.draw.curveRange', { a: num(sb.curve.first), b: sb.curve.now === null ? '' : num(sb.curve.now), w: spanWords(Math.max(60, Math.round(sb.curve.span / 60_000) * 60)) })}</text>
          </g>
        {/if}
      </g>
    {/each}

    {#each d.repartitions as r (r.topic)}
      <g class="hit" class:sel={selected === `rep:${r.topic}`} role="link" tabindex="0" onclick={() => onpick('rep', r.topic)} onkeydown={(e) => key(e, 'rep', r.topic)} data-testid="stream-repartition" data-menu-node={`rep:${r.topic}`} data-topic={r.topic} data-certain={r.certain}>
        <title>{r.topic}</title>
        <rect class="rep" class:alarm={!!r.stranger} x={r.x} y={r.y} width={r.w} height={r.h} rx="7" />
        <text class="t" x={r.x + 10} y={r.y + 19}>{t('streams.draw.repartition')}</text>
        <text class="s" x={r.x + 10} y={r.y + 35}>{cut(r.topic.slice(app.name.length + 1), 32, true)}</text>
      </g>
      {#if r.stranger}<text class="lbl bad" x={r.x + r.w / 2} y={r.y + r.h + 18} text-anchor="middle" data-testid="stream-stranger">{t('streams.anomaly.readBy', { group: r.stranger })}</text>{/if}
    {/each}

    {#each d.written as w (w.topic)}
      <g class="hit" class:sel={selected === `out:${w.topic}`} role="link" tabindex="0" onclick={() => onpick('out', w.topic)} onkeydown={(e) => key(e, 'out', w.topic)} data-testid="stream-written-topic" data-menu-node={`out:${w.topic}`} data-topic={w.topic}>
        <title>{t('streams.draw.open', { topic: w.topic })}</title>
        <rect class="topic" x={w.x} y={w.y} width={w.w} height={w.h} rx="7" />
        <text class="t" x={w.x + 10} y={w.y + 28}>{cut(w.topic, 24)}</text>
      </g>
    {/each}
    {#if d.unseen}
      <g class="hit" role="link" tabindex="0" onclick={why} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), why())} data-testid="stream-unseen">
        <rect class="ghost" x={d.unseen.x} y={d.unseen.y} width={d.unseen.w} height={d.unseen.h} rx="7" />
        <text class="s" x={d.unseen.x + 10} y={d.unseen.y + 19}>{t('streams.draw.unseen')}</text>
        <text class="s" x={d.unseen.x + 10} y={d.unseen.y + 35}>{t('streams.draw.unseen2')}</text>
      </g>
    {/if}
  </svg>
</div>

<style>
  .fold {
    margin-bottom: var(--s1);
  }
  .scroll {
    overflow-x: auto;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
    padding: var(--s1) var(--s2);
  }
  svg.topo {
    display: block;
    width: 100%;
    height: auto;
  }
  svg :global(.t) {
    fill: var(--text);
    font-family: var(--font);
    font-weight: 600;
    font-size: var(--t1);
  }
  svg :global(.s) {
    fill: var(--muted);
    font-family: var(--mono);
    font-size: var(--t1);
  }
  svg :global(.h) {
    fill: var(--muted);
    font-family: var(--font);
    font-weight: 600;
    font-size: var(--t1);
  }
  svg :global(.lbl) {
    font-family: var(--font);
    font-weight: 600;
    font-size: var(--t1);
    fill: var(--muted);
    paint-order: stroke;
    stroke: var(--panel);
    stroke-width: 4px;
    font-variant-numeric: tabular-nums;
  }
  svg :global(.lbl.in) {
    stroke: none; /* on the box itself: the bottom of the box needs no halo */
  }
  svg :global(.lbl.warn) {
    fill: var(--warn-ink);
  }
  svg :global(.lbl.bad) {
    fill: var(--bad-ink);
  }
  .topic {
    fill: var(--well);
    stroke: var(--border-strong);
  }
  .rep {
    fill: var(--well);
    stroke: var(--series-4);
    stroke-width: 1.5;
  }
  .rep.alarm {
    stroke: var(--bad);
  }
  .sb {
    fill: var(--layer);
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .sb.idle {
    stroke-dasharray: 6 4;
  }
  .store {
    fill: var(--accent-soft);
    stroke: var(--accent-ring);
  }
  .barrel {
    fill: var(--layer);
    stroke: var(--accent);
  }
  .barrel.unknown {
    stroke-dasharray: 3 3;
    stroke: var(--border-strong);
  }
  .barrel-fill {
    fill: var(--accent);
    fill-opacity: 0.55;
  }
  .curve {
    fill: none;
    stroke: var(--muted);
    stroke-width: 2;
  }
  .curve.rise {
    stroke: var(--bad);
  }
  .ghost {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 5 4;
  }
  .lk {
    fill: none;
    stroke: var(--muted);
    stroke-opacity: 0.6;
    stroke-width: 3;
  }
  .lk.warn {
    stroke: var(--warn);
  }
  .lk.bad {
    stroke: var(--bad);
  }
  .lk.sup {
    stroke-dasharray: 2 6;
    stroke-linecap: round;
  }
  .lk.unk {
    stroke-width: 2;
    stroke-opacity: 0.45;
  }
  .hit {
    cursor: pointer;
  }
  /* The dashed box has no fill: without this a click in its body falls through to the svg, and only its stroke and its two lines of text answer. */
  .hit rect {
    pointer-events: all;
  }
  .hit:hover rect,
  .hit:focus-visible rect {
    stroke: var(--accent);
  }
  .hit:focus-visible {
    outline: none;
  }
  svg :global(.hit.sel > rect) {
    stroke: var(--accent);
    stroke-width: 2px;
  }
</style>
