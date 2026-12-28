<script lang="ts">
  import { nextNamed, nextSaid, type Next } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  // One family as a basin: its 24 hours on the axis taken, then its bar, then one strand for each consumer group. Small, its name and its
  // figure only. Only what is at fault has a frank edge; without a reader it is dashed, without a measure hatched.
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import type { Cells } from '../../lib/fil';
  import { count, per, span } from '../../lib/groupSay';
  import { bytes } from '../../lib/format';
  import { area } from '../../lib/groupDraw';
  import { t, tk, tn, tnk } from '../../lib/i18n';
  import { reading } from '../../lib/readout';
  import { TOPIC_STATES } from '../../lib/topicState';
  import { andBytes, meanOf, thenBytes } from '../../lib/volume';
  import { footReading } from '../topics/footReading';
  import { barOf } from './bar';
  import { redOf, readOf } from './top';
  import type { Axis } from './address';
  import { inSaid, liveOf, readMeanOf, says, topicsLate, trouble, type SaidFamily } from './says';
  import { streams, type Streams } from './streams';

  let {
    family: f,
    tile,
    axis,
    common,
    prefix,
    chosen,
    onpick,
    zoom,
    curve,
    share,
  }: {
    family: SaidFamily;
    tile: { x: number; y: number; w: number; h: number; cut: boolean };
    axis: Axis;
    /** One consumer group holds most of the late families: their trouble is not repeated on each. */
    common: boolean;
    prefix: string;
    chosen: boolean;
    onpick: () => void;
    /** Chosen, and a second click leads on: the magnifying glass on its corner. */
    zoom?: Next;
    /** Over 24 h, at the foot; `ages`: the lag only. */
    curve?: { cells: Cells; ages?: Cells; read: boolean; from: number; step: number };
    /** Its share of the place, in per cent; none at a date, where the bytes are not kept. */
    share?: number;
  } = $props();

  const G = 2.5;
  const R = 10;
  const words = { t: tk, tn: tnk };
  const clip = $props.id();
  const x = $derived(tile.x + G);
  const y = $derived(tile.y + G);
  const w = $derived(Math.max(1, tile.w - 2 * G));
  const h = $derived(Math.max(1, tile.h - 2 * G));
  const pad = $derived(w > 170 ? 14 : 8);
  const roomy = $derived(w >= 330 && h >= 190);
  const state = $derived(TOPIC_STATES[f.topic_state]);
  const sick = $derived(redOf(f));
  const loud = $derived(sick && (!common || !!f.offline || axis === 'lag'));
  const blind = $derived(f.topic_state === 'unmeasured');
  const stroke = $derived(chosen ? 'chosen' : sick ? (loud ? 'bad' : 'plain') : state.stroke);
  const said = $derived(says(f, axis, words));
  const label = $derived(f.name.startsWith(prefix) ? f.name.slice(prefix.length) : f.name);
  const team = $derived(f.team ?? t('fboard.noTeam'));
  const read = $derived(readOf(f));
  const bad = $derived(sick && axis !== 'lag');
  const readMean = $derived(readMeanOf(f));

  // The cut one has a torn right side.
  const shape = $derived.by(() => {
    if (!tile.cut) return null;
    const teeth = Math.max(1, Math.round(h / 14));
    const zig = Array.from({ length: teeth + 1 }, (_, i) => `${x + w - 5 + (i % 2 ? 5 : -2)} ${y + (i * h) / teeth}`);
    return `M${x + R} ${y}L${zig.join('L')}L${x + R} ${y + h}Q${x} ${y + h} ${x} ${y + h - R}V${y + R}Q${x} ${y} ${x + R} ${y}Z`;
  });

  const tall = $derived(h > 82);
  const short = $derived.by(() => {
    const room = w - 2 * pad;
    // A value is never cut: smaller, else left to the bubble and the table.
    const fits = (tall ? [18, 15, 13, 12] : [13, 12]).find((s) => textWidth(said.big, `600 ${s}px sans-serif`) <= room);
    const size = fits ?? 12;
    // The short word goes beside the figure where both hold on one.
    const beside = !!said.few && textWidth(said.big, `600 ${size}px sans-serif`) + textWidth(said.few, '13px sans-serif') + 12 <= room;
    return { size, beside, big: fits ? said.big : '', few: beside ? said.few : '' };
  });
  // What the words leave to the curve: below the figure, the red delay (else the topics), the short word where it did not fit beside.
  const lines = $derived.by(() => {
    if (roomy) {
      const room = w - 2 * pad;
      const all = [
        ...(bad ? [{ words: trouble(f, words), bad: true }] : []),
        ...(said.under && said.under !== said.big ? [{ words: said.under, bad: false }] : []),
        ...(share !== undefined ? [{ words: t('fboard.says.share', { n: share }), bad: false }] : []),
        { words: liveOf(f).length ? tn('fboard.says.reads', f.live_readers ?? liveOf(f).length, { n: count(f.live_readers ?? liveOf(f).length) }) : t('fboard.says.nobodyReads'), bad: false },
      ];
      return all.filter((l) => textWidth(l.words, '13px sans-serif') <= room);
    }
    if (blind || w < 90) return [];
    const room = w - 2 * pad;
    const more = [
      ...(bad ? [{ words: trouble(f, words), bad: true }] : f.topics > 1 ? [{ words: topicsLate(f, words), bad: false }] : []),
      ...(said.few && !short.beside ? [{ words: said.few, bad: false }] : []),
    ];
    return more.filter((l) => textWidth(l.words, '600 13px sans-serif') <= room).slice(0, h > 150 ? 2 : h > 104 ? 1 : 0);
  });
  // The foot: the curve up to the bar, the bar in floors, the strands to the consumer groups. Nothing for a family that is not measured.
  const foot = $derived.by(() => {
    if (blind || w < 84) return null;
    const used = roomy ? 104 : 43 + 18 * lines.length;
    const bas = roomy ? Math.min(h * 0.42, 200, h - used - 20 * lines.length) : Math.min(h * 0.5, h - used - 12);
    if (bas < 14) return null;
    const m = x + w * (roomy ? 0.52 : 0.6);
    const tw = roomy ? 16 : 8;
    const top = y + h - bas;
    const bh = bas - 6;
    const b1 = m + tw;
    const named = roomy && w > 400 ? Math.min(196, x + w - b1 - 40) : 0;
    const strands = streams(f, { x1: x + w - pad + (roomy ? -(tile.cut ? 6 : 0) : 6), b1: b1 - 2, y: top + 4, h: bh - 8, named });
    return { bas, m, tw, top, bh, named, strands, bar: barOf(f) };
  });
  // The quarter of an hour under way is not measured yet: the one before stands for it. The unread under a thousand stay low.
  const course = $derived.by(() => {
    if (!curve || !foot || curve.cells.length < 2) return null;
    const tallest = foot.bas - 4;
    const whole = (l: Cells) => [...l.slice(0, -1), l[l.length - 2]];
    const cells = whole(curve.cells);
    let known = cells.length;
    while (known && cells[known - 1] === null) known--;
    if (!known) return null;
    const ages = curve.ages && whole(curve.ages);
    const k = tallest / Math.max(ages ? 1000 : 0.001, ...cells.map((v) => v ?? 0));
    const gone = x + ((foot.m - x) * known) / cells.length;
    return { shapes: area(cells, { x0: x, x1: foot.m, base: y + h, k }), cells, ages, k, late: !!ages?.some((a) => (a ?? 0) >= 60), gone, holed: known < cells.length, top: y + h - tallest, tall: tallest };
  });
  // A trouble that the outline does not say, on a basin too small for its foot: the red mark of its corner.
  const marked = $derived(sick && !loud && !foot && w >= 30 && h >= 26);
  const topicsN = $derived(f.topics);
  const title = $derived(t('fboard.title', { name: f.name, topics: tn('fboard.top.topics', topicsN, { n: count(topicsN) }), size: f.past ? tn('fboard.partitions', f.partitions, { n: count(f.partitions) }) : bytes(f.bytes) }));
  /** What a consumer group reads of the family, « at least » when a topic of it is not measured. */
  const strandSaid = (r: NonNullable<SaidFamily['readers']>[number]) => {
    const v = t('fboard.top.rate', { v: per(r.rate ?? 0) });
    return thenBytes(r.rate_partial ? t('fboard.top.atLeast', { v }) : v, r.bytes_rate, r.bytes_partial || r.rate_partial);
  };
  const outSaid = $derived(!liveOf(f).length ? t('fboard.lane.nothing') : read.v === null ? t('fboard.says.unmeasured') : read.floor ? t('fboard.top.atLeast', { v: t('fboard.top.rate', { v: per(read.v) }) }) : t('fboard.top.rate', { v: per(read.v) }));
  // The bubble keeps what the foot of the old drawing said: what goes in and what goes out, with their bytes.
  const bubble = $derived([title, team, `${t('fboard.lane.in')} : ${andBytes(inSaid(f, words), f.rate, meanOf(f))}`, `${t('fboard.lane.out')} : ${andBytes(outSaid, read.v, readMean)}`].join('\n'));
  function key(e: KeyboardEvent) {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick();
  }
</script>

{#snippet body(cls: string, fill: string | undefined = undefined, opacity: number | undefined = undefined)}
  {#if shape}
    <path d={shape} class={cls} {fill} fill-opacity={opacity} />
  {:else}
    <rect {x} {y} width={w} height={h} rx={R} class={cls} {fill} fill-opacity={opacity} />
  {/if}
{/snippet}

{#snippet drawn(flows: Streams, named: number)}
  {#each flows.strands as s (s.reader.group)}
    {@const r = s.reader}
    <path class="strand {s.kind}" class:late={s.late} d={s.d} stroke-width={s.width} />
    <rect class="mark" class:late={s.late} x={flows.mark.x - flows.mark.size / 2} y={s.y - flows.mark.size / 2} width={flows.mark.size} height={flows.mark.size} rx={flows.mark.size * 0.3}>
      <title>{(s.kind === 'stopped' ? t('fboard.strand.stopped', { group: r.group }) : s.kind === 'unmeasured' ? t('fboard.strand.unmeasured', { group: r.group }) : t('fboard.strand.read', { group: r.group, v: strandSaid(r) })) + ((r.age_s ?? 0) >= 60 ? `, ${t('fboard.strand.behind', { d: span(r.age_s) })}` : '')}</title>
    </rect>
    {#if named}<text class={s.late ? 'b bad' : ''} x={flows.mark.x + 12} y={s.y + 4.5}>{fitMiddle(r.group.replace(/-consumer$/, ''), named - 24, s.late ? '600 13px sans-serif' : '13px sans-serif')}</text>{/if}
  {/each}
  {#if flows.rest}
    {#if named}
      <text class="m" x={flows.mark.x + 12} y={flows.rest.y + 4.5}>{tn('fboard.rest', flows.rest.count, { n: count(flows.rest.count) })}</text>
    {:else}
      <rect class="mark" x={flows.mark.x - flows.mark.size / 2} y={flows.rest.y - flows.mark.size / 2} width={flows.mark.size} height={flows.mark.size} rx={flows.mark.size * 0.3} />
    {/if}
  {/if}
  {#if flows.none}
    <path class="none" d="M{flows.none.x0} {flows.none.y}H{flows.none.x1}" />
    <path class="stop" d="M{flows.none.x1} {flows.none.y - 6}v12" />
  {/if}
{/snippet}

<g class="basin" role="button" tabindex="0" aria-label={zoom ? nextNamed(zoom, title) : title} aria-pressed={chosen} data-testid="org-family-{f.name}" data-anchor="familles" data-objet={f.name} data-state={f.topic_state} onclick={onpick} onkeydown={key}>
  <title>{zoom ? `${bubble}\n${nextSaid(zoom)}` : bubble}</title>
  <clipPath id={clip}>{@render body('')}</clipPath>
  {@render body(loud ? 'ground sick' : 'ground')}
  {#if blind}{@render body('', 'url(#gd-missing)', 0.5)}{/if}
  <g clip-path="url(#{clip})">
    {#if course && foot}
      <g opacity="0.85" use:reading={{ n: course.cells.length, x0: x, x1: foot.m, top: course.top, bottom: y + h, read: (col) => footReading({ cells: curve!.cells, behind: curve!.ages, from: curve!.from, step: curve!.step }, course.ages ? 'lag' : curve!.read ? 'read' : 'produced', col, curve!.read ? readMean : meanOf(f)) }}>
        <rect {x} y={course.top} width={foot.m - x} height={course.tall} fill="transparent" />
        {#if !course.ages}
          {#each course.shapes as s (s.line)}
            <path d={s.fill} fill={curve!.read ? 'url(#gd-read-up)' : 'url(#gd-produced)'} />
            <path data-curve="v" d={s.line} fill="none" stroke={curve!.read ? 'var(--series-2)' : 'var(--series-1)'} stroke-width="1.5" stroke-linejoin="round" />
          {/each}
        {:else if course.late}
          <AgedArea curve="v" cells={course.cells} ages={course.ages} x0={x} x1={foot.m} base={y + h} k={course.k} />
        {:else if said.tone === 'ok' && course.ages.some((a) => a !== null)}
          <rect {x} y={y + h - 7} width={foot.m - x} height="7" fill="url(#gd-ok)" />
        {/if}
        {#if course.holed}<rect x={course.gone} y={course.top} width={Math.max(0, foot.m - course.gone)} height={course.tall} fill="url(#gd-missing)" />{/if}
      </g>
    {/if}
    {#if foot}
      {@const { m, tw, top, bh, bar, strands, named } = foot}
      {@render drawn(strands, named)}
      <rect class="ground" x={m} y={top} width={tw} height={bh} rx="4" />
      <rect class="kept" x={m} y={top} width={tw} height={bh} rx="4" />
      {#if bar.red}<rect class="redbar" x={m} y={top} width={tw} height={bh * bar.red} rx="4" />{/if}
      {#each Array.from({ length: bar.floors - 1 }, (_, i) => i + 1) as i (i)}
        <path class="floor" d="M{m} {top + (bh * i) / bar.floors}h{tw}" />
      {/each}
    {/if}
    {#if roomy}
      <DrawPicto name="folder" x={x + pad} y={y + 13} size={24} />
      {@const teamW = textWidth(team, '13px sans-serif')}
      <text class="b" x={x + pad + 33} y={y + 25} font-size="15">{fitMiddle(label, w - 2 * pad - 45 - teamW, '600 15px sans-serif')}</text>
      <text class="m" x={x + pad + 33} y={y + 44}>{tn('fboard.counts', topicsN, { n: count(topicsN), p: tn('fboard.partitions', f.partitions, { n: count(f.partitions) }) })}</text>
      <text class={f.team ? '' : 'm'} x={x + w - pad - (tile.cut ? 8 : 0)} y={y + 25} text-anchor="end">{team}</text>
      <text class="b {said.tone}" x={x + pad} y={y + 80} font-size={[24, 18, 15].find((s) => textWidth(said.big, `600 ${s}px sans-serif`) <= w - 2 * pad) ?? 12}>{said.big}</text>
      {#each lines as l, i (i)}
        {#if !foot || y + 104 + i * 20 < foot.top - 4}<text class={l.bad ? 'b bad' : 'm'} x={x + pad} y={y + 104 + i * 20}>{l.words}</text>{/if}
      {/each}
    {:else}
      {#if h >= 26 && w >= 30}<text class="b" x={x + pad} y={y + 20}>{fitMiddle(label, w - 2 * pad - (marked ? 16 : 0), '600 13px sans-serif')}</text>{/if}
      {#if marked}<rect class="mark late" x={x + w - pad - 10} y={y + 10} width="10" height="10" rx="3"><title>{trouble(f, words)}</title></rect>{/if}
      {#if h >= 46 && w >= 44}<text class="b {said.tone}" x={x + pad} y={y + (tall ? 43 : 37)} font-size={short.size}>{short.big}</text>{/if}
      {#if short.few && short.beside && h >= 46}<text class="m" x={x + w - pad} y={y + (tall ? 43 : 37)} text-anchor="end">{short.few}</text>{/if}
      {#each lines as l, i (i)}
        <text class={l.bad ? 'b bad' : 'm'} x={x + pad} y={y + 43 + 18 * (i + 1)}>{l.words}</text>
      {/each}
    {/if}
  </g>
  {@render body(`edge ${stroke}`)}
  {#if zoom}<Loupe x={x + w - 3} y={y + 3} />{/if}
</g>

<style>
  .basin {
    cursor: pointer;
  }
  .ground {
    fill: var(--surface);
  }
  .sick {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .strand,
  .none,
  .stop {
    fill: none;
  }
  .strand.read {
    stroke: color-mix(in srgb, var(--series-2) 45%, transparent);
  }
  .strand.read.late {
    stroke: color-mix(in srgb, var(--bad) 55%, transparent);
  }
  .strand.idle {
    stroke: var(--mute);
  }
  .strand.idle.late {
    stroke: var(--bad);
  }
  .strand.stopped {
    stroke: var(--bad);
    stroke-dasharray: 4 4;
  }
  .strand.unmeasured {
    stroke: url(#gd-missing);
  }
  .none,
  .stop {
    stroke: var(--mute);
    stroke-width: 1.5;
  }
  .none {
    stroke-dasharray: 4 4;
  }
  .mark {
    fill: var(--surface);
    stroke: var(--series-2);
    stroke-width: 1.4;
  }
  .mark.late {
    stroke: var(--bad);
    stroke-width: 1.8;
  }
  .redbar {
    fill: color-mix(in srgb, var(--bad) 70%, var(--surface));
  }
  .floor {
    fill: none;
    stroke: var(--surface);
    stroke-width: 1.4;
  }
  .kept {
    fill: color-mix(in srgb, var(--kept) 22%, var(--surface));
    stroke: color-mix(in srgb, var(--kept) 70%, var(--surface));
    stroke-width: 1.4;
  }
  .edge {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .edge.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .edge.warn {
    stroke: var(--warn);
    stroke-width: 1.6;
  }
  .edge.dashed {
    stroke: var(--mute);
    stroke-width: 1.3;
    stroke-dasharray: 5 4;
  }
  .edge.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .basin:focus-visible {
    outline: none;
  }
  .basin:hover .edge,
  .basin:focus-visible .edge {
    stroke-width: 2.5;
  }
  .basin:focus-visible .edge {
    stroke: var(--accent);
  }
</style>
