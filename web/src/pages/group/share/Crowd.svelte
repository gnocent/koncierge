<script lang="ts">
  // « Now » of a large share group: a column a partition, else a topic or a family, as high as what waits and coloured by the age of the
  // oldest, and under them a line a machine, else a rack, the deeper a cell the more of its members may read that column.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitEnd, textWidth } from '../../../lib/fitText';
  import type { Chosen } from '../../../lib/groupChoice';
  import { agePaint } from '../../../lib/groupDraw';
  import { count, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { CrowdColumn, CrowdLine, ShareCrowd } from './crowd';
  import type { Day } from './frame';

  let { c, d, w, onpick }: { c: ShareCrowd; d: Day; w: number; onpick: (c: Chosen) => void } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const font = (size: number) => `${size}px ${family}`;
  const colour = (k: CrowdColumn) => (k.lag === 0 ? agePaint(0) : k.state === 'unknown' || k.age === null ? 'var(--muted)' : agePaint(k.age));
  const title = (k: CrowdColumn) =>
    k.folded ? tn('gshare.crowd.folded', k.folded, { n: count(k.folded) }) : k.partition !== null ? `${k.topic}, p${k.partition}` : k.key;
  const said = (k: CrowdColumn) =>
    [title(k), k.lag === null ? t('gshare.tanks.unknown') : tn('gshare.tanks.waits', k.lag, { count: count(k.lag) }), k.lag && k.age !== null && k.state !== 'unknown' ? t('gshare.top.age', { d: span(k.age) }) : '', k.unknown ? notMeasured(k.unknown) : ''].filter(Boolean).join(', ');
  const pick = (k: CrowdColumn) => onpick(k.partition !== null ? { kind: 'partition', key: k.key } : { kind: 'topic', key: k.key });
  const notMeasured = (n: number) => tn('gshare.crowd.unknown', n, { n: count(n) });
  const late = (n: number, unknown: number, of: number) =>
    [n ? t('gshare.crowd.late', { n: count(n), total: count(of) }) : '', unknown ? notMeasured(unknown) : ''].filter(Boolean).join(', ') || t('gshare.crowd.upToDate');
  const lineName = (l: CrowdLine) => l.key || t('gshare.crowd.noRack');
  const about = (l: CrowdLine) => {
    const members = tn('gshare.top.members', l.members, { n: count(l.members) });
    return c.lineBy === 'host' && l.rack ? `${members}, ${l.rack}` : members;
  };
  const inner = (k: CrowdColumn) => Math.max(1, k.w - 1.4);
  const chosen = $derived(c.columns.find((k) => k.chosen));
  const foot = $derived(c.lines.length ? c.lines[c.lines.length - 1].y + c.lines[c.lines.length - 1].h : c.base);
</script>

<g data-testid="group-share-crowd" data-by={c.by} data-lines={c.lineBy}>
  <line class="sep" x1="14" x2={w - 14} y1={c.top - 6} y2={c.top - 6} />
  <text class="b" x="14" y={c.top + 13}>{t('gshare.tanks.now')}</text>
  <text class="b" x="14" y={c.base - 22}>{t(c.by === 'partition' ? 'gshare.tanks.partitions' : c.by === 'topic' ? 'gshare.tanks.topics' : 'gshare.crowd.families')}</text>
  <text class="m" x="14" y={c.base - 5}>{t('gshare.tanks.waiting')}</text>

  {#each c.heads as h (h.topic)}
    {@const state = late(h.late, h.unknown, h.partitions)}
    <text x={h.x} y={c.top + 13}><tspan class="b">{fitEnd(h.name, h.w - textWidth(`, ${state}`, font(13)), `600 ${font(13)}`)}</tspan><tspan class={h.late ? 'bad' : h.unknown ? 'm' : 'ok'}>, {state}</tspan></text>
    <line class="base" x1={h.x} x2={h.x + h.w} y1={c.base} y2={c.base} />
  {/each}
  {#if c.by !== 'partition'}<line class="base" x1={d.x0} x2={d.x1} y1={c.base} y2={c.base} />{/if}

  {#each c.columns as k (k.key)}
    <DrawPick label={said(k)} pressed={k.chosen} onpick={() => !k.folded && pick(k)} data-testid="group-share-column" data-key={k.key} data-state={k.state}>
      <rect class="hit" x={k.x} y={c.base - c.th} width={k.w} height={c.th} />
      <rect x={k.x + 0.7} y={c.base - k.level} width={inner(k)} height={k.level} rx="1.5" style:fill={colour(k)} />
      {#if k.lag === null}<rect x={k.x + 0.7} y={c.base - c.th} width={inner(k)} height={c.th} fill="url(#gd-missing)" opacity="0.5" />{/if}
      <title>{said(k)}</title>
    </DrawPick>
    {#if c.by !== 'partition' && k.w >= 56}
      <text x={k.x + 2} y={c.base - c.th - 4} font-size="12">{fitEnd(k.folded ? title(k) : k.key, k.w - 4, font(12))}</text>
    {/if}
  {/each}

  {#each c.lines as l (l.key)}
    <g data-testid="group-share-line" data-line={l.key}>
      <DrawPick label={`${lineName(l)}, ${about(l)}`} pressed={l.chosen} onpick={() => c.lineBy === 'host' && onpick({ kind: 'host', key: l.key })}>
        <rect class="hit" x="12" y={l.y} width={d.x0 - 16} height={l.h} />
        {#if c.lineBy === 'host'}<DrawPicto name="host" x={14} y={l.y + l.h / 2 - 7} size={14} />{/if}
        <text class:b={l.chosen} x="34" y={l.y + l.h / 2 + 4.5} font-size="12">{fitEnd(lineName(l), d.x0 - 40, font(12))}</text>
      </DrawPick>
      {#each c.columns as k, i (k.key)}
        <rect class={l.cells[i] ? 'read' : 'none'} x={k.x + 0.7} y={l.y + 1} width={inner(k)} height={Math.max(1, l.h - 2)} rx="1.5" opacity={l.cells[i] ? Math.min(1, 0.25 + 0.25 * l.cells[i]) : 1} />
      {/each}
      <text class="m" x={d.x1 + 14} y={l.y + l.h / 2 + 4.5} font-size="12">{about(l)}</text>
    </g>
  {/each}
  {#if chosen}<rect class="chosen" x={chosen.x - 1.5} y={c.base - c.th - 3} width={chosen.w + 3} height={foot - c.base + c.th + 4} rx="3" />{/if}
</g>

<style>
  .sep {
    stroke: var(--border);
  }
  .base {
    stroke: var(--border-strong);
  }
  .hit {
    fill: transparent;
  }
  .read {
    fill: var(--series-2);
  }
  .none {
    fill: var(--surface-2, color-mix(in srgb, var(--accent) 7%, var(--surface)));
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
    pointer-events: none;
  }
  tspan.ok {
    fill: var(--ok-ink);
  }
  tspan.bad {
    fill: var(--bad-ink);
  }
</style>
