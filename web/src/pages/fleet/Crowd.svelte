<script lang="ts">
  // Six clusters and more: cards, then tiles by environment. A click chooses one; its name enters it.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Gauge from '../../components/group/draw/Gauge.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api/home';
  import { fitLines, fitMiddle, textWidth } from '../../lib/fitText';
  import { per as rate } from '../../lib/groupSay';
  import { nextSaid } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { tip } from '../../lib/tip';
  import { t, type Key } from '../../lib/i18n';
  import { clusterLevel } from '../../lib/level';
  import { enc, href } from '../../lib/router.svelte';
  import { rowKey } from './address';
  import Band from './Band.svelte';
  import { APART, fold, GAP, grid, inside, perLine, rows, shorten, split, told } from './crowd';
  import Shape from './Shape.svelte';
  import { runs } from './shape';
  import { faults, later, type Morning } from './detail';
  import { noPoint, point, problems, statePoint, type Words } from './says';

  interface Props {
    items: FleetItem[];
    blocks: Record<string, FleetBlock | undefined>;
    chosen: string | null;
    words: Words;
    morning: Morning;
    w: number;
    h: number;
    onpick: (id: string | null) => void;
    /** The cluster the address chooses: a second click on it enters it. */
    asked: string | null;
    /** The height the drawing takes: the card scrolls past its own. */
    needs?: number;
    /** The signs the drawing holds, for the legend under it. */
    drawn?: string[];
  }

  let { items, blocks, chosen, words, morning, w, h, onpick, asked, needs = $bindable(0), drawn = $bindable([]) }: Props = $props();

  const short = $derived(shorten(items.map((c) => c.name)));
  const members = $derived(
    items.map((c, i) => {
      const level = clusterLevel(c).niveau;
      const lost = statePoint(c, words);
      const lines = problems(blocks[c.id]?.lines ?? []);
      const said = [...(lost ? [lost] : []), ...lines.map((l) => point(l, words))];
      const fault = faults(c, blocks[c.id]?.summary ?? c.summary, morning, lines, words);
      return { c, id: c.id, environment: c.environment || 'none', ill: level !== 'ok', level, said, fault, soon: later(c, words), unread: said.length ? null : noPoint(c, words), short: short[i] };
    }),
  );
  const crowd = $derived(split(members, perLine(w), rows(members, w, h)));
  const at = $derived(grid(crowd.cards.length, crowd.tiles.map((g) => g.clusters.length), w, h));
  const per = $derived(perLine(w));
  const most = $derived(Math.max(1, ...items.filter((c) => c.state === 'ok').flatMap((c) => [c.summary.produce ?? 0, c.summary.read ?? 0])));
  const groups = $derived.by(() => {
    let x = 14;
    return crowd.tiles.map((g, i) => {
      const group = { ...g, x, cols: at.cols[i], w: at.cols[i] * at.unit + 14 };
      x += group.w + GAP;
      return group;
    });
  });
  $effect(() => {
    needs = at.needs;
  });

  const FONT = '13px sans-serif';
  const cards = $derived(
    crowd.cards.map((m, i) => {
      const x = 14 + (i % per) * (at.cardW + GAP);
      const y = 8 + Math.floor(i / per) * (at.cardH + GAP);
      const box = inside(x, y, at.cardW, at.cardH);
      const topology = blocks[m.id]?.topology;
      const head = m.said[0]?.text ?? m.unread ?? t('park.row.clear');
      const two = (text: string, font: string) => fold(text, box.textW, 2, (s) => textWidth(s, font));
      const first = two(head, `600 ${FONT}`);
      // The other points and what is in default count in « + n »; what is to come does not.
      const points = [...m.said.slice(1).map((p) => p.text), ...(m.fault ? [m.fault] : [])];
      const queue = [...points, ...(m.soon ? [m.soon] : [])].map((text) => ({ text, lines: two(text, FONT) }));
      const produced = m.c.state === 'ok' ? `${rate(m.c.summary.produce)} ${t('park.row.produced')}` : null;
      const n = told(box.room - first.length * box.line, queue.map((q) => q.lines.length), produced !== null);
      const more = Math.max(0, points.length - n);
      const racks = topology?.racks.length ?? 0;
      let next = box.textY + first.length * box.line;
      const lines = queue.slice(0, n).flatMap((q) => {
        next += APART;
        return q.lines.map((text) => ({ text, y: (next += box.line) - box.line }));
      });
      return {
        ...m, x, y, box, topology, first, lines, produced, more, racks,
        tone: m.said.length ? m.level : m.unread ? 'm' : 'ok',
        // The rate and « + n » at the foot of the words, above the band.
        foot: y + at.cardH - 22,
        env: env(m.environment),
        bubble: [m.c.name, env(m.environment), head, ...queue.map((q) => q.text), produced].filter(Boolean).join('. '),
      };
    }),
  );

  // What the foot explains: only the signs that are drawn.
  $effect(() => {
    const shown = [...crowd.cards, ...crowd.tiles.flatMap((g) => g.clusters)];
    const signs = new Set<string>();
    for (const m of shown) {
      const slots = m.c.levels?.slots;
      for (const r of slots?.length ? runs(slots, 0, 1) : [{ tone: 'none' }]) signs.add(r.tone);
      if (m.c.state === 'never') signs.add('none');
    }
    for (const m of cards) {
      if (m.racks || disks(m.c) !== null) signs.add('disk');
      if (!m.racks || m.c.state !== 'ok') signs.add('none');
      if (m.c.state !== 'ok') continue;
      if ((m.c.summary.produce ?? 0) > 0) signs.add('produced');
      if ((m.c.summary.read ?? 0) > 0) signs.add('read');
    }
    if (crowd.tiles.some((g) => g.clusters.some((m) => calm(m) && disks(m.c) !== null))) signs.add('disk');
    drawn = [...signs];
  });

  const key = (e: KeyboardEvent, id: string) => {
    const to = rowKey(items.map((c) => c.id), id, e.key);
    if (to === undefined || (to === id && e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    onpick(to);
    if (to !== null) (e.currentTarget as SVGGElement).ownerSVGElement?.querySelector<SVGGElement>(`[data-row="${CSS.escape(to)}"]`)?.focus();
  };
  const disks = (c: FleetItem) => (c.summary.storage?.total ? c.summary.storage.used / c.summary.storage.total : null);
  const env = (e: string) => t(`home.environment.${e}` as Key);
  const calm = (m: (typeof members)[number]) => !m.said.length && !m.unread && m.c.state === 'ok';
  const label = (m: (typeof members)[number]) => t('park.row.label', { name: m.c.name, env: env(m.environment), level: t(`park.row.level.${m.level}` as Key) });
</script>

{#each cards as m (m.id)}
  <g data-anchor="carte" data-objet={m.c.name} data-testid={`fleet-block-${m.id}`} data-level={m.level} class:stale={m.c.failing_since}>
    <g class="pick" data-row={m.id} role="button" tabindex="0" aria-pressed={chosen === m.id} use:tip={asked === m.id ? nextSaid({ name: m.c.name, open: true }) : ''} aria-label={label(m)} onclick={() => onpick(m.id)} onkeydown={(e) => key(e, m.id)}>
      <title>{m.bubble}</title>
      <rect class="box {m.level}" class:never={m.c.state === 'never'} class:on={chosen === m.id} x={m.x} y={m.y} width={at.cardW} height={at.cardH} rx="10" />
      <DrawPicto name="cluster" x={m.x + 11} y={m.y + 8} size={17} />
      {#if asked === m.id}<Loupe x={m.x + at.cardW - 40} y={m.y + 28} />{/if}
      <text class="m" x={m.x + at.cardW - 12} y={m.y + 22} text-anchor="end" font-size="12">{m.env}</text>
      <Shape c={m.c} topology={m.topology} {most} xIn={m.box.xIn} xTopo={m.box.xTopo} xOut={m.box.xOut} xEnd={m.box.xEnd} mid={m.box.mid} height={m.box.height} names={(m.box.xOut - m.box.xTopo) / Math.max(1, m.racks) >= 44} />
      {#if !m.racks && disks(m.c) !== null}
        <g opacity={m.c.state === 'ok' ? 1 : 0.45}><Gauge x={m.box.xTopo + 8} y={m.box.mid - 4} w={m.box.xOut - m.box.xTopo - 16} h={8} v={disks(m.c)!} warn={0.85} bad={0.95} /></g>
      {/if}
      {#each m.first as line, j (j)}<text class="b {m.tone}" x={m.box.textX} y={m.box.textY + j * m.box.line}>{line}</text>{/each}
      {#each m.lines as line (line.y)}<text class="m" x={m.box.textX} y={line.y}>{line.text}</text>{/each}
      {#if m.produced}<text class="m" x={m.box.textX} y={m.foot} font-size="12">{fitLines(m.produced, m.box.textW - (m.more ? 28 : 0), '12px sans-serif', 1)}</text>{/if}
      {#if m.more}<text class="more" x={m.x + at.cardW - 12} y={m.foot} text-anchor="end" font-size="12">+ {m.more}</text>{/if}
    </g>
    <g data-anchor="sante"><Band levels={m.c.levels} x={m.x + 12} y={m.y + at.cardH - 15} w={at.cardW - 24} h={6} /></g>
    <a href={href(`/c/${enc(m.id)}`)} data-testid={`fleet-enter-${m.id}`}>
      <title>{m.c.name}</title>
      <text class="b" x={m.x + 35} y={m.y + 22}>{fitMiddle(m.c.name, at.cardW - 55 - textWidth(m.env, '12px sans-serif'), '600 13px sans-serif')}</text>
    </a>
  </g>
{/each}
{#each groups as g (g.environment)}
  <rect class="env" data-anchor="reste" x={g.x} y={at.top} width={g.w} height={30 + at.deep * at.tileH} rx="10" />
  <text class="b" x={g.x + 11} y={at.top + 19}>{fitLines(env(g.environment), g.w - 40, '600 13px sans-serif', 1)}</text>
  <text class="m" x={g.x + g.w - 11} y={at.top + 19} text-anchor="end">{g.clusters.length}</text>
  {#each g.clusters as m, j (m.id)}
    {@const x = g.x + 9 + (j % g.cols) * at.unit}
    {@const y = at.top + 28 + Math.floor(j / g.cols) * at.tileH}
    {@const tw = at.unit - 4}
    <g data-testid={`fleet-block-${m.id}`} data-level={m.level} class:stale={m.c.failing_since}>
      <g class="pick" data-row={m.id} role="button" tabindex="0" aria-pressed={chosen === m.id} aria-label={label(m)} onclick={() => onpick(m.id)} onkeydown={(e) => key(e, m.id)}>
        <title>{[m.c.name, m.said[0]?.text, m.soon, m.fault].filter(Boolean).join('. ')}</title>
        <rect class="box {m.level}" class:never={m.c.state === 'never'} class:on={chosen === m.id} {x} {y} width={tw} height={at.tileH - 4} rx="7" />
        {#if m.said.length}<text class={m.level} x={x + 7} y={y + 32} font-size="12">{fitLines(m.said[0].short, tw - 12, '12px sans-serif', 1)}</text>
        {:else}<text class="m" x={x + 7} y={y + 32} font-size="12">{m.unread ?? rate(m.c.summary.produce)}</text>{/if}
        {#if calm(m) && disks(m.c) !== null}<Gauge x={x + tw * 0.55} y={y + 24} w={tw * 0.45 - 8} h={8} v={disks(m.c)!} warn={0.85} bad={0.95} />{/if}
      </g>
      <Band levels={m.c.levels} x={x + 7} y={y + at.tileH - 15} w={tw - 14} h={5} />
      <a href={href(`/c/${enc(m.id)}`)} data-testid={`fleet-enter-${m.id}`}>
        <title>{m.c.name}</title>
        <text class="b" x={x + 7} y={y + 16} font-size="12">{fitMiddle(m.short, tw - 12, '600 12px sans-serif')}</text>
      </a>
    </g>
  {/each}
{/each}

<style>
  .stale {
    filter: grayscale(1);
  }
  .pick {
    cursor: pointer;
  }
  .pick text:not(.b, .more) {
    font-weight: 400;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.warn {
    stroke: var(--warn);
    stroke-width: 1.4;
  }
  .box.bad {
    fill: color-mix(in srgb, var(--bad) 4%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .box.never,
  .box.mute {
    stroke-dasharray: 5 4;
  }
  .box.on,
  .pick:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .env {
    fill: var(--muted);
    opacity: 0.07;
  }
  text.ok {
    fill: var(--ok-ink);
  }
  text.warn {
    fill: var(--warn-ink);
  }
  text.bad {
    fill: var(--bad-ink);
  }
  text.more {
    fill: var(--accent);
    font-weight: 600;
  }
</style>
