<script lang="ts">
  // Before and after, the drawing: a line a broker (a machine in a crowd) under its rack, what it held at both dates in two columns, and an
  // arc from the line that gave to the line that took. Grey stayed, a dashed frame left, a tinted block arrived, red stripes are a broker
  // gone, grey hatching a source that does not answer. Presentation only: the lines and the arcs come from `model`.
  import { nextSaid, type Next } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { rackTint, tint, TINTS, type Tint } from '../../lib/groupDraw';
  import { t, tnk } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { delta, totals, type Arc, type Line, type Measure, type Model } from './model';

  let { model, open = null, onopen, zoom }: { model: Model; open?: string | null; onopen?: (line: Line) => void; zoom?: (line: Line) => Next | undefined } = $props();

  const ROW = 31;
  const HEAD = 30;
  const GAP = 10;
  const TOP = 26;
  /** Past this many, only the thickest arcs of a column are drawn, and the foot says how many are not. */
  const ARCS = 40;
  const MEASURES: Measure[] = ['replicas', 'leaders'];

  let width = $state(0);
  /** The racks whose « N autres » line is open: its machines follow it. */
  let unfolded = $state<string[]>([]);
  const unfold = (rack: string) => (unfolded = unfolded.includes(rack) ? unfolded.filter((r) => r !== rack) : [...unfolded, rack]);
  const shown = $derived(model.racks.map((r) => ({ rack: r.rack, lines: r.lines.flatMap((l) => (l.rest && unfolded.includes(r.rack) ? [l, ...l.rest] : [l])) })));
  const w = $derived(Math.max(660, width));
  const family = typeof document === 'undefined' ? 'sans-serif' : getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const bold = `600 13px ${family}`;

  const lines = $derived(shown.flatMap((r) => r.lines));
  const racks = $derived(model.racks.map((r) => r.rack));
  const nameOf = (l: Line) => (l.rest ? tnk('comparep.rest', l.rest.length, { n: num(l.rest.length) }) : model.crowd ? l.host : t('comparep.draw.broker', { id: l.brokers[0] }));
  // A name is cut in the middle only past a good quarter of the drawing.
  const nameW = $derived(Math.min(Math.max(96, ...lines.map((l) => textWidth(nameOf(l), bold)), ...racks.map((r) => textWidth(rackName(r), bold))) + 52, w * 0.3));
  const colW = $derived((w - nameW - 8) / 2);
  const colX = (i: number) => nameW + i * colW;

  const rackName = (rack: string) => rack || t('compare.rack.unnamed');
  function sumOf(of: Line[], m: Measure): { text: string; moved: boolean } {
    const s = totals(of, m);
    if (s.mute) return { text: `${num(s.is)} · ${t('compare.b.mute')}`, moved: false };
    return { text: s.was === s.is ? num(s.is) : `${num(s.was)} → ${num(s.is)}`, moved: s.was !== s.is };
  }
  const signed = (d: number) => (d === 0 ? '' : ` (${d > 0 ? '+' : '−'}${num(Math.abs(d))})`);
  const range = (values: number[]) => {
    const [a, b] = [Math.min(...values), Math.max(...values)];
    return a === b ? num(a) : t('comparep.range', { a: num(a), b: num(b) });
  };
  function label(l: Line, m: Measure): string {
    if (l.rest) return range(l.rest.map((x) => x.is?.[m] ?? 0));
    const now = l.is?.[m] ?? 0;
    // Two sums that are not of the same brokers, or old values, give no difference.
    if (l.mute) return num(now);
    if (l.partial) return `${num(l.was?.[m] ?? 0)} → ${num(now)}`;
    return num(now) + signed(now - (l.was?.[m] ?? 0));
  }
  const changed = (l: Line, m: Measure) => !l.rest && !l.mute && (l.was?.[m] ?? 0) !== (l.is?.[m] ?? 0);

  const widest = $derived(
    Object.fromEntries(MEASURES.map((m) => [m, Math.max(1, ...lines.flatMap((l) => (l.rest ?? [l]).flatMap((x) => [x.was?.[m] ?? 0, x.is?.[m] ?? 0])))])) as Record<Measure, number>,
  );
  const labelW = $derived(Math.max(0, ...lines.flatMap((l) => MEASURES.map((m) => textWidth(label(l, m), bold)))));
  // The arcs start past the longest bar and its figure.
  const barMax = $derived(Math.max(30, Math.min(colW * 0.48, colW * 0.66 - labelW - 18)));
  const long = (v: number, m: Measure) => (v ? Math.max(3, (v / widest[m]) * barMax) : 0);

  const placed = $derived.by(() => {
    let y = TOP;
    const zones = shown.map((r) => {
      const top = y;
      const rows = r.lines.map((l, i) => ({ l, y: top + HEAD + i * ROW }));
      const h = HEAD + r.lines.length * ROW + 6;
      y = top + h + GAP;
      return { rack: r.rack, y: top, h, rows };
    });
    return { zones, height: y - GAP };
  });
  const middleOf = $derived(new Map(placed.zones.flatMap((z) => z.rows.map((r) => [r.l.key, { y: r.y + ROW / 2, line: r.l, rack: z.rack }] as const))));

  const columns = $derived.by(() => {
    const all: Record<Measure, Arc[]> = { replicas: model.moves, leaders: model.leads };
    const most = Math.max(1, ...model.moves.map((a) => a.count), ...model.leads.map((a) => a.count));
    return MEASURES.map((m, i) => {
      const drawn = [...all[m]].sort((a, b) => b.count - a.count).slice(0, ARCS);
      const x = colX(i) + colW * 0.67;
      const far = Math.max(1, ...drawn.map((a) => Math.abs(middleOf.get(a.to)!.y - middleOf.get(a.from)!.y)));
      const arcs = drawn.map((a) => {
        const from = middleOf.get(a.from)!;
        const to = middleOf.get(a.to)!;
        const bulge = colW * 0.31 * (0.55 + 0.45 * (Math.abs(to.y - from.y) / far));
        return {
          ...a,
          y1: from.y,
          y2: to.y,
          x,
          d: `M${x} ${from.y} C${x + bulge} ${from.y} ${x + bulge} ${to.y} ${x + 8} ${to.y}`,
          thick: 3 + (a.count / most) * 9,
          colour: TINTS[rackTint(from.rack, racks)],
          said: t(m === 'replicas' ? 'comparep.arc.replicas' : 'comparep.arc.leaders', { n: num(a.count), from: nameOf(from.line), to: nameOf(to.line) }),
        };
      });
      return { m, arcs };
    });
  });
  const unseen = $derived(Math.max(0, model.moves.length - ARCS) + Math.max(0, model.leads.length - ARCS));

  const bubble = (l: Line) =>
    l.rest
      ? l.rest.map((x) => x.host).join(', ')
      : [
          model.crowd ? `${l.host} · ${t('comparep.brokers', { ids: l.brokers.join(', ') })}` : t('compare.b.tip', { id: l.brokers[0], host: l.host }),
          ...MEASURES.map((m) => t(m === 'replicas' ? 'compare.b.tipReplicas' : 'compare.b.tipLeaders', { a: l.was ? num(l.was[m]) : '—', b: l.is ? num(l.is[m]) : '—' })),
          ...(l.gone ? [t('comparep.sign.stopped')] : l.mute ? [t('compare.b.mute')] : []),
        ].join('\n');
  const press = (l: Line, rack: string) => (l.rest ? unfold(rack) : onopen?.(l));
  const pick = (l: Line, rack: string, e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    press(l, rack);
  };

  // The legend says only what is drawn.
  const single = $derived(lines.filter((l) => !l.rest));
  const has = $derived({
    less: single.some((l) => !l.gone && !l.mute && MEASURES.some((m) => (delta(l, m) ?? 0) < 0)),
    more: single.some((l) => l.fresh || MEASURES.some((m) => (delta(l, m) ?? 0) > 0)),
    stopped: single.some((l) => l.gone || (l.partial && MEASURES.some((m) => (l.is?.[m] ?? 0) < (l.was?.[m] ?? 0)))),
    mute: single.some((l) => l.mute),
    arc: model.moves.length + model.leads.length > 0,
  });
  const firstTint = $derived<Tint>(rackTint(racks[0], racks));
  const arcTint = $derived<Tint>(rackTint(middleOf.get([...model.moves, ...model.leads][0]?.from)?.rack, racks));
</script>

{#snippet bar(l: Line, m: Measure, x: number, y: number, paint: Tint)}
  {@const was = l.was?.[m] ?? 0}
  {@const now = l.is?.[m] ?? 0}
  {#if l.rest}
    {@const values = l.rest.map((r) => r.is?.[m] ?? 0)}
    <rect class="same" {x} y={y - 4} width={long(Math.max(...values), m)} height="8" rx="3" />
    {#each values as v, i (i)}
      <path class="tick" d="M{x + long(v, m)} {y - 7}v14" />
    {/each}
  {:else if l.mute}
    <rect x={x} y={y - 7} width={long(Math.max(was, now), m)} height="14" rx="3" fill="url(#gd-missing)" class="mute" />
  {:else if !changed(l, m)}
    <rect class="same" {x} y={y - 4} width={long(now, m)} height="8" rx="3" />
  {:else}
    {@const kept = long(Math.min(was, now), m)}
    {@const rest = Math.max(4, long(Math.max(was, now), m) - kept)}
    <rect class="kept" {x} y={y - 8} width={kept} height="16" rx="3" />
    {#if now > was}
      <rect x={x + kept} y={y - 8} width={rest} height="16" rx="3" fill={tint(paint, 'chip')} stroke={TINTS[paint]} stroke-width="1.2" />
    {:else if l.gone || l.partial}
      <rect class="stopped" x={x + kept} y={y - 8} width={rest} height="16" rx="3" fill="url(#gd-stripe-bad)" />
    {:else}
      <rect class="left" x={x + kept} y={y - 8} width={rest} height="16" rx="3" />
    {/if}
  {/if}
{/snippet}

<div class="scroll" bind:clientWidth={width} data-testid="compare-racks">
  <DrawDefs />
  <svg width={w} height={placed.height} viewBox="0 0 {w} {placed.height}" role="group" aria-label={t('compare.title')}>
    {#each MEASURES as m, i (m)}
      {@const all = sumOf(lines, m)}
      <text class="b" x={colX(i)} y="16">{t(m === 'replicas' ? 'comparep.draw.replicas' : 'comparep.draw.leaders')}<tspan class="sum" dx="10" data-testid={`compare-total-${m}`}>{all.text}</tspan></text>
    {/each}
    {#each placed.zones as z (z.rack)}
      {@const paint = rackTint(z.rack, racks)}
      <g data-testid={`compare-rack-${z.rack || 'none'}`}>
        <Zone x={0} y={z.y} {w} h={z.h} tint={paint} icon="rack" title={fitMiddle(rackName(z.rack), nameW - 44, bold)} />
        {#each MEASURES as m, i (m)}
          {@const sum = sumOf(model.racks.find((r) => r.rack === z.rack)!.lines, m)}
          <text class={sum.moved ? 'b' : 'm'} x={colX(i)} y={z.y + 21} data-testid={`compare-rack-${z.rack || 'none'}-${m}`}>{sum.text}</text>
        {/each}
        {#each z.rows as { l, y } (l.key)}
          {@const on = open === l.key}
          {@const mid = y + ROW / 2}
          <g
            class="line button"
            role="button"
            tabindex="0"
            aria-pressed={l.rest ? undefined : on}
            aria-expanded={l.rest ? unfolded.includes(z.rack) : undefined}
            aria-label={l.rest ? `${nameOf(l)} : ${bubble(l)}` : bubble(l)}
            onclick={() => press(l, z.rack)}
            onkeydown={(e) => pick(l, z.rack, e)}
            use:tip={zoom?.(l) ? nextSaid(zoom(l)!) : bubble(l)}
            data-menu-node={model.crowd ? undefined : l.key}
            data-testid={l.rest ? `compare-rest-${z.rack || 'none'}` : model.crowd ? `compare-machine-${l.host}` : `compare-broker-${l.brokers[0]}`}
          >
            <rect class="row" class:touched={l.touched && !l.rest} class:on x="8" y={y + 1} width={w - 16} height={ROW - 2} rx="7" />
            {#if zoom?.(l)}<Loupe x={w - 30} y={y + 12} />{/if}
            <DrawPicto name={model.crowd ? 'host' : 'broker'} x={16} y={mid - 8} />
            <text class={l.touched && !l.rest ? 'b' : 'm'} class:bad={l.gone} x="38" y={mid + 4}>{fitMiddle(nameOf(l), nameW - 44, bold)}</text>
            {#each MEASURES as m, i (m)}
              {@const x = colX(i)}
              {@const reach = l.rest ? Math.max(...l.rest.map((r) => r.is?.[m] ?? 0)) : Math.max(l.was?.[m] ?? 0, l.is?.[m] ?? 0)}
              {@render bar(l, m, x, mid, paint)}
              <text class={changed(l, m) ? 'b' : 'm'} x={x + (reach ? long(reach, m) + 8 : 8)} y={mid + 4}>{label(l, m)}</text>
            {/each}
          </g>
        {/each}
      </g>
    {/each}
    {#if has.arc}
      <g data-testid="compare-moves">
        {#each columns as c (c.m)}
          {#each c.arcs as a (`${a.from}>${a.to}`)}
            <g class="arc" use:tip={a.said} data-testid={`compare-arc-${c.m}-${a.from}-${a.to}`}>
              <path d={a.d} fill="none" stroke={a.colour} stroke-width={a.thick} opacity="0.5" />
              <circle class="from" cx={a.x} cy={a.y1} r="4.5" stroke={a.colour} />
              <path d="M{a.x - 1} {a.y2}l10 -6v12z" fill={a.colour} />
            </g>
          {/each}
        {/each}
      </g>
    {/if}
  </svg>
</div>
<ul class="legend">
  <li><Sign paint="var(--border)" />{t('comparep.sign.same')}</li>
  {#if has.less}<li><Sign kind="frame" dashed />{t('comparep.sign.left')}</li>{/if}
  {#if has.more}<li><Sign kind="chip" tint={firstTint} />{t('comparep.sign.came')}</li>{/if}
  {#if has.stopped}<li><Sign kind="stripe-bad" />{t('comparep.sign.stopped')}</li>{/if}
  {#if has.mute}<li><Sign kind="missing" />{t('compare.b.mute')}</li>{/if}
  {#if has.arc}<li><Sign kind="flow" tint={arcTint} />{t('comparep.sign.arc')}</li>{/if}
  {#if model.inside}<li data-testid="compare-inside">{tnk('comparep.arc.inside', model.inside, { n: num(model.inside) })}</li>{/if}
  {#if model.added}<li data-testid="compare-added">{tnk('comparep.arc.added', model.added, { n: num(model.added) })}</li>{/if}
  {#if model.removed}<li data-testid="compare-removed">{tnk('comparep.arc.removed', model.removed, { n: num(model.removed) })}</li>{/if}
  {#if unseen}<li data-testid="compare-arcs-more">{tnk('comparep.arc.more', unseen, { n: num(unseen) })}</li>{/if}
</ul>

<style>
  .scroll {
    overflow-x: auto;
  }
  svg {
    display: block;
  }
  /* The names of the zones are texts of their own component. */
  svg :global(text) {
    fill: var(--text);
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  svg :global(text.b) {
    font-weight: 600;
  }
  svg :global(text.m) {
    fill: var(--muted);
  }
  svg .sum {
    fill: var(--muted);
    font-weight: 400;
  }
  svg text.bad {
    fill: var(--bad-ink);
  }
  .button {
    cursor: pointer;
  }
  .row {
    fill: transparent;
  }
  .row.touched {
    fill: var(--surface);
    opacity: 0.75;
  }
  .row.on,
  .line:focus-visible .row {
    fill: var(--accent-soft);
    stroke: var(--accent);
    opacity: 1;
  }
  .same {
    fill: color-mix(in srgb, var(--muted) 14%, var(--surface));
  }
  .kept {
    fill: color-mix(in srgb, var(--muted) 20%, var(--surface));
  }
  .left {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-width: 1.2;
    stroke-dasharray: 4 3;
  }
  .stopped {
    stroke: var(--bad);
    stroke-width: 1.2;
  }
  .mute {
    stroke: var(--muted);
  }
  .tick {
    stroke: var(--muted);
    stroke-width: 1.5;
  }
  .from {
    fill: var(--surface);
    stroke-width: 2.5;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
</style>
