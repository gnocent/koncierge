<script lang="ts">
  import { nextNamed, nextSaid, type Next } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  // Too many topics for a name each: one box for each family, all its topics inside at their true surface, named when they have the room.
  // What is at fault is in a frank colour and counted; a family of one topic says what a big tile says.
  import { reading } from '../../lib/readout';
  import { footReading, type FootCurve } from './footReading';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import { tip } from '../../lib/tip';
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import type { Cells } from '../../lib/fil';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { TINTS, agePaint, area, tint, type Tint } from '../../lib/groupDraw';
  import { count, kilo, part, per } from '../../lib/groupSay';
  import { bytes } from '../../lib/format';
  import { t, tk, tn, tnk } from '../../lib/i18n';
  import { meanOf } from '../../lib/volume';
  import { RED_STATES, TOPIC_STATES, stateKey } from '../../lib/topicState';
  import type { MapFamily, MapTile, TopicMap } from './map';
  import { cellAt, split, together, type Cell } from './mass';
  import { familySum, mostOf, redSaid, says, shade, type SaidFact, type SaysAxis } from './says';

  let {
    map,
    rows,
    axis,
    chosen,
    total,
    curves,
    usual,
    onpick,
    family,
    onfamily,
    nextOf,
  }: {
    map: TopicMap<SaidFact>;
    rows: SaidFact[];
    axis: SaysAxis;
    chosen: string | undefined;
    /** Of what the surfaces follow. */
    total: { sum: number; of: (r: SaidFact) => number };
    curves?: Map<string, FootCurve>;
    usual?: Map<string, { now: number; value: number }>;
    onpick: (name: string) => void;
    family: string | undefined;
    onfamily: (name: string) => void;
    /** What a second click does on the chosen topic or family: the magnifying glass. */
    nextOf: (kind: 'topic' | 'family', name: string) => Next | undefined;
  } = $props();

  const G = 2.5;
  const BOLD = '600 13px sans-serif';
  const PLAIN = '13px sans-serif';
  const SMALL = '12px sans-serif';
  const clip = $props.id();
  const ctx = $derived({ most: mostOf(rows), words: { t: tk, tn: tnk } });

  const speed = (v: number) => t('tboard.top.rate', { v: v >= 1e4 ? kilo(v) : per(v) });

  function head(f: MapFamily<SaidFact>) {
    const x = f.x + G, y = f.y + G, w = Math.max(1, f.w - 2 * G), h = Math.max(1, f.h - 2 * G);
    const tall = h > 78;
    const name = f.name.slice(map.prefix && f.name.startsWith(map.prefix) ? map.prefix.length : 0);
    const dot = name.indexOf('.') + 1;
    // A long name goes on the two lines, cut at its first dot: the second line then says nothing else.
    const halves = tall && dot > 0 && textWidth(name, BOLD) + 18 > w && w > 72 ? [name.slice(0, dot), name.slice(dot)] : null;
    const red = redSaid(f.topics);
    const sick = red.n;
    const sickW = sick ? textWidth(count(sick), BOLD) : 0;
    const low = sick > 0 && tall && textWidth(halves?.[0] ?? name, BOLD) + sickW + 30 > w;
    const late = !sick ? '' : w > 210 ? tn(`tboard.crowd.${red.key}`, sick, { n: count(sick) }) : count(sick);
    const topics = tn('tboard.tile.topics', f.topics.length, { n: count(f.topics.length) });
    const { v, partial } = familySum(f.topics, axis === 'produced' || axis === 'read' ? axis : 'size');
    const figure = v === undefined ? '' : axis === 'produced' || axis === 'read' ? speed(v) : bytes(v);
    const whole = v === undefined ? topics : `${topics}, ${partial ? t('tboard.atLeast', { v: figure }) : figure}`;
    const said = tall && !halves ? [whole, topics, count(f.topics.length)].find((s) => textWidth(s, SMALL) < w - 24 - (low ? sickW + 10 : 0)) : undefined;
    const title = [f.name, topics, ...(f.topics.some((r) => r.bytes !== undefined) ? [bytes(familySum(f.topics, 'size').v!)] : []), ...(sick ? [tn(`tboard.crowd.${red.key}`, sick, { n: count(sick) })] : [])].join(', ');
    const room = w - 18 - (low || !sick ? 0 : textWidth(late, BOLD) + 6);
    return { x, y, w, h, tall, name: fitMiddle(halves?.[0] ?? name, halves ? w - 18 : room, BOLD), second: halves && fitMiddle(halves[1], w - 16 - (low ? sickW + 8 : 0), BOLD), said, late, low, title, chosen: f.name === family || f.topics.some((r) => r.name === chosen) };
  }

  // A name is written whole, on the lines the dot has, or not at all.
  function names(z: MapTile<SaidFact>, w: number, h: number, font: string): string[] {
    if (h < 19 || w < 36) return [];
    const lines = h >= 48 ? 3 : h >= 34 ? 2 : 1;
    const out = [''];
    for (const p of z.topic.name.slice(z.topic.name.startsWith(z.prefix) ? z.prefix.length : 0).split(/(?<=[.\-_])/)) {
      if (!out[out.length - 1] || textWidth(out[out.length - 1] + p, font) <= w - 8) out[out.length - 1] += p;
      else out.push(p);
    }
    return out.length <= lines && out.every((l) => textWidth(l, font) <= w - 8) ? out : [];
  }

  /** The colour of a tile, and the same without its gradient. */
  function wash(r: SaidFact): { paint: string; flat: { flat: string; k: number }; k: number } | null {
    const late = RED_STATES.includes(r.state);
    const plain = (paint: string, k: number) => ({ paint, k, flat: { flat: paint, k } });
    // 0.29: the middle of the gradient of a bed (DrawDefs).
    const bed = (name: Tint, k: number) => ({ paint: tint(name, 'bed'), k, flat: { flat: TINTS[name], k: k * 0.29 } });
    if (axis === 'lag') {
      const age = r.reader?.age_s;
      if (!r.reader || age === undefined) return null;
      if (age >= 60 && !r.reader.stopped) return plain(agePaint(age), late ? 0.62 : 0.55);
      return late ? plain('var(--bad)', 0.35) : bed('ok', 0.55);
    }
    if (late) return plain('var(--bad)', 0.35);
    if (axis === 'retention') return bed('kept', 0.6);
    return axis === 'read' ? bed('read', shade(r.read, ctx.most.read)) : bed('produced', shade(r.rate, ctx.most.rate));
  }

  // The family of one topic: the box has the room to say it, and to draw its day at its foot.
  function alone(r: SaidFact, b: ReturnType<typeof head>) {
    const x = b.x + 6, y = b.y + (b.tall ? 40 : 24) + 2, w = b.w - 12, h = b.y + b.h - 6 - y;
    const said = says(r, axis, { ...ctx, usual: usual?.get(r.name) });
    const big = b.w > 180 && b.h > 160;
    const lines = !big
      ? []
      : [...(axis !== 'lag' && said.under.tone === 'bad' ? [{ words: said.under.long, tone: 'b bad' }] : []), ...said.more.map((words) => ({ words, tone: 'm' }))].slice(0, Math.max(0, Math.floor((h - 84) / 20) + 1));
    const over = curves?.get(r.name);
    let curve = null;
    if (over && b.h > 180 && over.cells.length > 1) {
      // The quarter of an hour under way is not measured yet: the one before stands for it.
      const whole = (l: Cells) => [...l.slice(0, -1), l[l.length - 2]];
      const cells = whole(over.cells);
      const ages = axis === 'lag' && over.behind ? whole(over.behind) : undefined;
      const k = (b.h * 0.4) / Math.max(ages ? 1000 : 0.001, ...cells.map((v) => v ?? 0));
      curve = { cells, ages, k, shapes: ages ? [] : area(cells, { x0: x, x1: x + w, base: y + h, k }), said: { cells: over.cells, behind: ages ? over.behind : undefined, from: over.from, step: over.step } };
    }
    return { x, y, w, h, said, big, lines, curve };
  }

  const share = (r: SaidFact) => t('tboard.tile.oneTopic', { p: part(total.of(r), total.sum) });
  const label = (r: SaidFact) => t('tboard.tile.title', { name: r.name, size: r.bytes === undefined ? '–' : bytes(r.bytes), state: t(stateKey(r.state)) });
  function key(e: KeyboardEvent, name: string) {
    if (e.key === 'Enter') onpick(name);
  }
  const lone = $derived(new Set(map.families.filter((f) => f.topics.length === 1).map((f) => f.topics[0].name)));

  interface Dot extends Cell { r: SaidFact; paint: string; k: number; bad: boolean; lines: string[] }
  const dots = $derived(
    map.tiles.filter((z) => !lone.has(z.topic.name)).map((z): Dot => {
      const r = z.topic;
      const stroke = TOPIC_STATES[r.state].stroke;
      const bad = stroke === 'bad';
      const m = Math.min(1, Math.min(z.w, z.h) * 0.07);
      const w = Math.max(1.5, z.w - 2 * m), h = Math.max(1.5, z.h - 2 * m);
      const over = stroke === 'hatched' ? null : wash(r);
      return {
        r, bad, x: z.x + m, y: z.y + m, w, h, rx: Math.min(4, w / 4, h / 4),
        ground: bad ? 'sick' : stroke === 'hatched' ? 'hatched' : '', wash: over && over.flat, paint: over?.paint ?? '', k: over?.k ?? 0,
        edge: stroke, width: bad ? 1 : Math.min(1, Math.min(w, h) / 9), dash: stroke === 'dashed' && w > 9 ? '3 2' : undefined,
        lines: names(z, w, h, bad ? '600 12px sans-serif' : SMALL),
      };
    }),
  );
  const sized = $derived(split(dots, (d) => d.lines.length > 0));
  const layers = $derived(together(sized.small));
  // Of those drawn together, the one chosen and the one under the pointer are elements like the big ones: their edge, their words.
  let aimed = $state('');
  const apart = $derived([...sized.big, ...sized.small.filter((d) => d.r.name === chosen || d.r.name === aimed)]);
  function under(e: MouseEvent): string {
    const m = (e.currentTarget as SVGGraphicsElement).getScreenCTM();
    return (m && cellAt(sized.small, (e.clientX - m.e) / m.a, (e.clientY - m.f) / m.d)?.r.name) ?? '';
  }
  function press(e: MouseEvent) {
    const name = under(e);
    if (name) onpick(name);
  }
</script>

{#each map.families as f (f.name)}
  {@const b = head(f)}
  <rect class="frame" class:chosen={b.chosen} x={b.x} y={b.y} width={b.w} height={b.h} rx="9" />
  {@const fz = nextOf('family', f.name)}
  {@const zoomed = !!fz}
  <DrawPick label={b.title} pressed={f.name === family} zoom={fz && { x: b.x, y: b.y, ...fz }} onpick={() => onfamily(f.name)} data-testid="org-family-{f.name}">
    <g class="family" use:tip={zoomed ? '' : b.title}>
      <rect class="hit" x={b.x} y={b.y} width={b.w} height={Math.min(b.h, b.tall ? 40 : 24)} />
      <text class="b" x={b.x + 9} y={b.y + 18}>{b.name}</text>
      {#if b.second}<text class="b" x={b.x + 9} y={b.y + 33}>{b.second}</text>{/if}
      {#if b.said}<text class="m" x={b.x + 9} y={b.y + 34} font-size="12">{b.said}</text>{/if}
      {#if b.late}<text class="b bad" x={b.x + b.w - 9} y={b.y + (b.low ? 35 : 18)} text-anchor="end">{b.late}</text>{/if}
    </g>
  </DrawPick>
  {#if f.topics.length === 1}
    {@const r = f.topics[0]}
    {@const a = alone(r, b)}
    {@const state = TOPIC_STATES[r.state]}
    <!-- Out of the order of the keyboard, like the dots beside it. -->
    {@const told = label(r)}
    {@const nz = nextOf('topic', r.name)}
    <g data-anchor="topics" data-objet={r.name} class="dot" role="button" tabindex="-1" data-testid="org-topic-{r.name}" data-state={r.state} aria-label={nz ? nextNamed(nz, told) : told} aria-pressed={r.name === chosen} onclick={() => onpick(r.name)} onkeydown={(e) => key(e, r.name)}>
      <title>{nz ? `${told}\n${nextSaid(nz)}` : told}</title>
      <clipPath id="{clip}-{r.name}"><rect x={a.x} y={a.y} width={a.w} height={Math.max(1, a.h)} rx="6" /></clipPath>
      <rect class="one {state.stroke}" x={a.x} y={a.y} width={a.w} height={Math.max(1, a.h)} rx="6" />
      {#if a.curve}
        <g clip-path="url(#{clip}-{r.name})" opacity="0.85" use:reading={{ n: a.curve.cells.length, x0: a.x, x1: a.x + a.w, top: a.y + a.h * 0.5, bottom: a.y + a.h, read: (col) => footReading(a.curve!.said, a.curve!.ages ? 'lag' : axis === 'read' ? 'read' : 'produced', col, meanOf(r)) }}>
          <rect x={a.x} y={a.y + a.h * 0.5} width={a.w} height={a.h * 0.5} fill="transparent" />
          {#if a.curve.ages}
            <AgedArea curve="v" cells={a.curve.cells} ages={a.curve.ages} x0={a.x} x1={a.x + a.w} base={a.y + a.h} k={a.curve.k} />
          {:else}
            {#each a.curve.shapes as s (s.line)}
              <path d={s.fill} fill={axis === 'read' ? 'url(#gd-read-up)' : 'url(#gd-produced)'} />
              <path data-curve="v" d={s.line} fill="none" stroke={axis === 'read' ? 'var(--series-2)' : 'var(--series-1)'} stroke-width="1.5" stroke-linejoin="round" />
            {/each}
          {/if}
        </g>
      {/if}
      {#if nz && a.big}<Loupe x={a.x + a.w - 3} y={a.y + 3} />{/if}
      {#if a.big}
        <text class="b {a.said.level ?? ''}" x={a.x + 14} y={a.y + 32} font-size="24">{a.said.big}</text>
        <text x={a.x + 14} y={a.y + 52}>{fitMiddle(share(r), a.w - 24, PLAIN)}</text>
        {#each a.lines as l, i (i)}
          <text class={l.tone} x={a.x + 14} y={a.y + 78 + i * 20}>{fitMiddle(l.words, a.w - 24, PLAIN)}</text>
        {/each}
      {/if}
    </g>
  {/if}
{/each}

{#if layers.length}
  <!-- Out of the order of the keyboard, like the dots over it: the table has them all. -->
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <g class="dot" data-testid="org-topics-together" onpointermove={(e) => (aimed = under(e))} onclick={press}>
    {#each layers as l (l.key)}<path d={l.d} class={l.kind} fill={l.fill} fill-opacity={l.k} stroke-width={l.width} stroke-dasharray={l.dash} />{/each}
  </g>
{/if}
{#each apart as { r, x, y, w, h, rx, ...d } (r.name)}
  {@const told = label(r)}
  {@const nz = nextOf('topic', r.name)}
  <!-- Out of the order of the keyboard: there are too many of them to step through. -->
  <g data-anchor="topics" data-objet={r.name} class="dot" role="button" tabindex="-1" data-testid="org-topic-{r.name}" data-state={r.state} aria-label={nz ? nextNamed(nz, told) : told} aria-pressed={r.name === chosen} onclick={() => onpick(r.name)} onkeydown={(e) => key(e, r.name)}>
    <title>{nz ? `${told}\n${nextSaid(nz)}` : told}</title>
    <rect class="cell {d.ground}" {x} {y} width={w} height={h} {rx} />
    {#if d.wash}<rect {x} {y} width={w} height={h} {rx} fill={d.paint} fill-opacity={d.k} />{/if}
    <rect class="edge {d.edge}" class:chosen={r.name === chosen} {x} {y} width={w} height={h} {rx} stroke-width={r.name === chosen ? 2 : d.width} stroke-dasharray={d.dash} />
    {#each d.lines as line, i (i)}
      <text class:b={d.bad} x={x + 6} y={y + Math.min(15.5, h / 2 + 4.5) + i * 14} font-size="12">{line}</text>
    {/each}
  </g>
{/each}

<style>
  .frame {
    fill: color-mix(in srgb, var(--muted) 8%, transparent);
    stroke: var(--border-strong);
  }
  .frame.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .family:hover text.b:not(.bad) {
    text-decoration: underline;
  }
  .dot {
    cursor: pointer;
  }
  .one,
  .cell {
    fill: var(--surface);
  }
  .one {
    stroke: var(--border-strong);
  }
  .one.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .one.warn {
    stroke: var(--warn);
    stroke-width: 1.6;
  }
  .one.hatched {
    fill: url(#gd-missing);
  }
  .cell.sick {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .cell.hatched {
    fill: url(#gd-missing);
  }
  .edge {
    fill: none;
    stroke: var(--border-strong);
  }
  .edge.bad {
    stroke: var(--bad);
  }
  .edge.warn {
    stroke: var(--warn);
  }
  .edge.dashed {
    stroke: var(--mute);
  }
  .edge.chosen {
    stroke: var(--accent);
  }
  .dot text {
    pointer-events: none;
  }
</style>
