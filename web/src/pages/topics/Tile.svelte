<script lang="ts">
  import { nextNamed, nextSaid, type Next } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  // One topic of the map: the bigger the tile, the more it says, and never a sign without a word. Only what is at fault has a frank
  // edge; without a reader it is dashed, without a measure hatched.
  import { reading } from '../../lib/readout';
  import { footReading } from './footReading';
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { andBytes, meanOf } from '../../lib/volume';
  import type { Cells } from '../../lib/fil';
  import { area, tint } from '../../lib/groupDraw';
  import { span } from '../../lib/groupSay';
  import { t } from '../../lib/i18n';
  import { TOPIC_STATES, stateKey } from '../../lib/topicState';
  import type { MapTile } from './map';
  import type { keptWindow, SaidFact, Said } from './says';

  let { tile, said, share = '', chosen, onpick, zoom, size, curve, kept = null }: { /** Chosen, and a second click leads on: the magnifying glass on its corner. */ zoom?: Next; tile: MapTile<SaidFact>; said: Said; share?: string; chosen: boolean; onpick: () => void; /** The bytes, for the bubble. */ size: string; /** Over 24 h, at the foot of the tile. */ curve?: { cells: Cells; /** Lag only: the age of the oldest unread message. */ ages?: Cells; read: boolean; from: number; step: number }; /** The retention axis: the window kept, at the foot of the tile. */ kept?: ReturnType<typeof keptWindow> } = $props();

  const G = 2.5;
  const R = 9;
  const row = $derived(tile.topic);
  const state = $derived(TOPIC_STATES[row.state]);
  const x = $derived(tile.x + G);
  const y = $derived(tile.y + G);
  const w = $derived(Math.max(1, tile.w - 2 * G));
  const h = $derived(Math.max(1, tile.h - 2 * G));
  const clip = $props.id();
  const big = $derived(w >= 300 && h >= 260);
  const pad = $derived(w > 150 ? 13 : 10);
  const room = $derived(w - 2 * pad);
  const blind = $derived(state.stroke === 'hatched');

  // The cut one has a torn right side.
  const shape = $derived.by(() => {
    if (!tile.cut) return null;
    const teeth = Math.max(1, Math.round(h / 14));
    const zig = Array.from({ length: teeth + 1 }, (_, i) => `${x + w - 5 + (i % 2 ? 5 : -2)} ${y + (i * h) / teeth}`);
    return `M${x + R} ${y}L${zig.join('L')}L${x + R} ${y + h}Q${x} ${y + h} ${x} ${y + h - R}V${y + R}Q${x} ${y} ${x + R} ${y}Z`;
  });

  const NAME_FONT = $derived(big ? '600 15px sans-serif' : '600 13px sans-serif');
  // Cut at its dots, dashes and underscores on the lines it has; its middle goes where it still does not fit.
  const names = $derived.by(() => {
    const name = row.name.startsWith(tile.prefix) ? row.name.slice(tile.prefix.length) : row.name;
    const avail = room - (big ? 33 : 0) + (tile.cut ? -6 : 4);
    // A narrow tile takes a second line sooner: its words are short, its name is what does not fit.
    const lines = big ? 1 : h >= 128 ? 3 : h >= 96 || (w < 90 && h >= 72) ? 2 : 1;
    if (textWidth(name, NAME_FONT) <= avail) return [name];
    const out = [''];
    for (const p of name.split(/(?<=[.\-_])/)) {
      if (!out[out.length - 1] || textWidth(out[out.length - 1] + p, NAME_FONT) <= avail) out[out.length - 1] += p;
      else out.push(p);
    }
    const kept = out.length <= lines ? out : [...out.slice(0, lines - 1), out.slice(lines - 1).join('')];
    return (lines === 1 ? [name] : kept).map((l) => fitMiddle(l, avail, NAME_FONT));
  });

  // Words that do not hold on one line go on two, between two of them; on one where nothing holds.
  function split(words: string, font: string): string[] {
    const all = words.split(' ');
    for (let i = all.length - 1; i > 0 && textWidth(words, font) > room + 2; i--) {
      const two = [all.slice(0, i).join(' '), all.slice(i).join(' ')];
      if (two.every((l) => textWidth(l, font) <= room + 2)) return two;
    }
    return [fitMiddle(words, room, font)];
  }

  const head = $derived(y + (big ? 30 : 20));
  const text = $derived(names.length * 17);
  const two = $derived(h - text - 20 >= 46);
  // The figure in the large size when it fits, else in the small one.
  const figure = $derived.by(() => {
    for (const size of two ? [18, 13] : [13]) {
      const found = [said.big, said.short].find((s) => textWidth(s, `600 ${size}px sans-serif`) <= room + 2);
      if (found !== undefined) return { lines: [found], size };
    }
    // A number is written whole or not at all; « no reader » too, which the bubble and the detail also say. Other words are cut.
    return { lines: /\d/.test(said.short) || said.short === t('tboard.tile.noReader') ? [] : split(said.short, '600 13px sans-serif'), size: 13 };
  });
  const under = $derived.by(() => {
    const font = said.under.tone === 'mute' ? '13px sans-serif' : '600 13px sans-serif';
    const whole = [said.under.long, said.under.short, said.under.tiny].find((s) => s && textWidth(s, font) <= room + 2);
    return whole !== undefined ? [whole] : said.under.name ? split(said.under.short, font) : [];
  });
  const lines = $derived(
    [...(said.under.tone === 'mute' ? [] : [{ words: said.under.long, tone: `b ${said.under.tone}` }]), ...said.more.map((words) => ({ words, tone: 'm' }))].slice(
      0,
      Math.max(0, Math.floor((h - (share ? 124 : 98)) / 20) + 1),
    ),
  );
  // The curve takes what the words leave. The quarter of an hour under way is not measured yet: the one before stands for it.
  const foot = $derived.by(() => {
    if (!curve || blind || curve.cells.length < 2) return null;
    const tall = Math.min(h * 0.42, h - text - (two ? 58 : 34));
    if (tall < 12) return null;
    const whole = (l: Cells) => [...l.slice(0, -1), l[l.length - 2]];
    const cells = whole(curve.cells);
    let known = cells.length;
    while (known && cells[known - 1] === null) known--;
    if (!known) return null;
    // The unread under a thousand stay low: a few messages are not a mountain.
    const ages = curve.ages && whole(curve.ages);
    const k = tall / Math.max(ages ? 1000 : 0.001, ...cells.map((v) => v ?? 0));
    const gone = x + (w * known) / cells.length;
    return { shapes: area(cells, { x0: x, x1: x + w, base: y + h, k }), cells, ages, k, late: !!ages?.some((a) => (a ?? 0) >= 60), gone, top: y + h - tall * 0.75, tall: tall * 0.75, holed: known < cells.length };
  });
  // The window takes what the words leave; its two ends are named where it is long enough.
  const bar = $derived(kept && !blind && h - text - (two ? 58 : 34) >= 22 ? { x: x + pad, y: y + h - 16 - pad, w: w - 2 * pad, lost: Math.max(12, (w - 2 * pad) * 0.12) } : null);
  function key(e: KeyboardEvent) {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick();
  }
  const title = $derived(t('tboard.tile.title', { name: row.name, size, state: t(stateKey(row.state)) }));
  // A small block writes its rate alone: its bubble says whether it is produced or read.
  const rated = $derived(said.wash && said.wash.tint !== 'kept' && said.big.includes('/s') ? t(said.wash.tint === 'read' ? 'tboard.tile.titleRead' : 'tboard.tile.titleProduced', { v: andBytes(said.big, said.wash.tint === 'read' ? row.read : row.rate, row.mean_size ?? meanOf(row), said.wash.tint === 'read' ? row.read_partial : row.rate_partial) }) : '');
</script>

{#snippet body(cls: string, fill: string | undefined = undefined, opacity: number | undefined = undefined)}
  {#if shape}
    <path d={shape} class={cls} {fill} fill-opacity={opacity} />
  {:else}
    <rect {x} {y} width={w} height={h} rx={R} class={cls} {fill} fill-opacity={opacity} />
  {/if}
{/snippet}

<!-- Not DrawPick: handed to a component as its content, `title` and `clipPath` are made outside SVG and clip everything away. -->
<g data-anchor="topics" data-objet={row.name} class="tile" role="button" tabindex="0" aria-label={zoom ? nextNamed(zoom, title) : title} aria-pressed={chosen} data-testid="org-topic-{row.name}" data-state={row.state} onclick={onpick} onkeydown={key}>
  <title>{[title, rated, zoom && nextSaid(zoom)].filter(Boolean).join('\n')}</title>
  <clipPath id={clip}>{@render body('')}</clipPath>
  {@render body(state.niveau === 'bad' ? 'ground sick' : 'ground')}
  {#if blind}
    {@render body('', 'url(#gd-missing)', 0.5)}
  {:else if said.wash && state.niveau !== 'bad'}
    {@render body('', tint(said.wash.tint, 'bed'), said.wash.k * 0.55)}
  {/if}
  {#if foot}
    <g clip-path="url(#{clip})" opacity="0.85" use:reading={{ n: foot.cells.length, x0: x, x1: x + w, top: y + h - foot.tall / 0.75, bottom: y + h, read: (col) => footReading({ cells: curve!.cells, behind: curve!.ages, from: curve!.from, step: curve!.step }, foot.ages ? 'lag' : curve!.read ? 'read' : 'produced', col, meanOf(row)) }}>
      <rect {x} y={y + h - foot.tall / 0.75} width={w} height={foot.tall / 0.75} fill="transparent" />
      {#if !foot.ages}
        {#each foot.shapes as s (s.line)}
          <path d={s.fill} fill={curve!.read ? 'url(#gd-read-up)' : 'url(#gd-produced)'} />
          <path data-curve="v" d={s.line} fill="none" stroke={curve!.read ? 'var(--series-2)' : 'var(--series-1)'} stroke-width="1.5" stroke-linejoin="round" />
        {/each}
      {:else if foot.late}
        <AgedArea curve="v" cells={foot.cells} ages={foot.ages} x0={x} x1={x + w} base={y + h} k={foot.k} />
      {:else if foot.ages.some((a) => a !== null)}
        <rect {x} y={y + h - 7} width={w} height="7" fill="url(#gd-ok)" />
      {/if}
      {#if foot.holed}<rect x={foot.gone} y={foot.top} width={Math.max(0, x + w - foot.gone)} height={foot.tall} fill="url(#gd-missing)" />{/if}
    </g>
  {/if}
  {#if bar && kept}
    <rect x={bar.x} y={bar.y} width={bar.w} height="16" rx="4" class="kept" fill={tint('kept', 'bed')} />
    {#if kept.late}<rect x={bar.x + bar.w * (1 - kept.share)} y={bar.y} width={bar.w * kept.share} height="16" rx="4" class="unread" fill="url(#gd-late)" />{/if}
    {#if kept.lost}<rect x={bar.x} y={bar.y} width={bar.lost} height="16" rx="4" fill="url(#gd-stuck)" />{/if}
    {#if bar.w > 180}
      {@const far = kept.late && bar.w * kept.share > 160}
      <text class="m" x={bar.x} y={bar.y - 8}>{kept.about ? '≈ ' : ''}{t('tboard.tile.ago', { d: span(kept.set) })}</text>
      <text class={far ? 'b bad' : 'm'} x={bar.x + bar.w} y={bar.y - 8} text-anchor="end">{far ? t('tboard.tile.unreadFor', { age: span(kept.behind) }) : t('tboard.tile.now')}</text>
    {/if}
  {/if}
  {@render body(`edge ${chosen ? 'chosen' : state.stroke}`)}
  <g clip-path="url(#{clip})">
    {#if big}<DrawPicto name="messages" x={x + pad} y={y + 13} size={24} />{/if}
    {#each names as line, i (i)}
      <text class="b" x={x + pad + (big ? 33 : 0)} y={head + i * 17} font-size={big ? 15 : 13}>{line}</text>
    {/each}
    {#if blind}
      {@const words = room < 88 ? t('tboard.tile.unknown') : t('tboard.tile.unmeasured')}
      <rect class="ground" x={x + pad - 4} y={head + text - 11} width={textWidth(words, '13px sans-serif') + 8} height="19" rx="5" />
      <text class="m" x={x + pad} y={head + text + 3}>{words}</text>
    {:else if big}
      <text class="b {said.level ?? ''}" x={x + pad} y={y + 74} font-size="24">{said.big}</text>
      {#if share}<text x={x + pad} y={y + 94}>{share}</text>{/if}
      {#each lines as l, i (i)}
        <text class={l.tone} x={x + pad} y={y + (share ? 124 : 98) + i * 20}>{fitMiddle(l.words, room, '13px sans-serif')}</text>
      {/each}
    {:else}
      {#if h >= text + 26}
        {#each figure.lines as line, i (i)}<text class="b {said.level ?? ''}" x={x + pad} y={head + text + 5 + i * 17} font-size={figure.size}>{line}</text>{/each}
      {/if}
      {#if two}
        {#each under as line, i (i)}<text class={said.under.tone === 'mute' ? 'm' : `b ${said.under.tone}`} x={x + pad} y={head + text + 25 + (figure.lines.length - 1 + i) * 17}>{line}</text>{/each}
      {/if}
    {/if}
  </g>
  {#if zoom}<Loupe x={x + w - 3} y={y + 3} />{/if}
</g>

<style>
  .tile {
    cursor: pointer;
  }
  .kept {
    stroke: var(--kept);
    stroke-width: 0.8;
  }
  .unread {
    stroke: var(--bad);
    stroke-width: 0.8;
  }
  .ground {
    fill: var(--surface);
  }
  .sick {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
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
  .tile:hover .edge,
  .tile:focus-visible .edge {
    stroke-width: 2.5;
  }
.tile:focus-visible {
    outline: none;
  }
  .tile:focus-visible .edge {
    stroke: var(--accent);
  }
</style>
