<script lang="ts">
  // Before and after, by topic: the topics that changed most, every partition a small square, those that changed in the tint of the rack
  // that took them. Past what a line can hold, a bar says the share that changed.
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import type { DiffFigure, DiffTopic } from '../../lib/api';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { rackTint, tint, TINTS } from '../../lib/groupDraw';
  import { t, tnk } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { topics, total, figures, href }: { topics: DiffTopic[]; total: number; figures: DiffFigure[]; href: (name: string) => string } = $props();

  const ROW = 44;
  const TOP = 26;
  const CHANGED = 90;
  /** A square narrower than this is not one any more. */
  const LEAST = 5;

  let width = $state(0);
  const w = $derived(Math.max(660, width));
  const family = typeof document === 'undefined' ? 'sans-serif' : getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const bold = `600 13px ${family}`;

  const racks = $derived([...new Set(figures.map((f) => f.rack))].sort((a, b) => a.localeCompare(b)));
  const rackOf = $derived(new Map(figures.map((f) => [f.id, f.rack])));
  const nameW = $derived(Math.min(Math.max(140, ...topics.map((x) => textWidth(x.name, bold) + 56)), w * 0.34));
  const room = $derived(w - nameW - CHANGED);

  type Part = DiffTopic['parts'][number];
  const rackTaking = (p: Part) => rackOf.get(p.is.find((r) => !p.was.includes(r)) ?? p.leader_to) ?? '';
  const said = (name: string, p: Part) =>
    [
      t('comparep.topic.cell', { topic: name, p: p.p, was: p.was.join(', '), is: p.is.join(', ') }),
      ...(p.leader_from === p.leader_to ? [] : [t('comparep.topic.cell.leader', { from: p.leader_from, to: p.leader_to })]),
    ].join(', ');

  const rows = $derived(
    topics.map((x, i) => {
      const size = Math.min(15, Math.floor((room / Math.max(1, x.partitions) - 3) * 10) / 10);
      const changed = new Map(x.parts.map((p) => [p.p, p]));
      const cells = size < LEAST ? [] : Array.from({ length: x.partitions }, (_, p) => ({ p, part: changed.get(p) }));
      return { ...x, y: TOP + i * ROW, size, cells, undrawn: x.changed - x.parts.length };
    }),
  );
  const came = $derived(racks.filter((r) => topics.some((x) => x.parts.some((p) => rackTaking(p) === r))));
  const height = $derived(TOP + rows.length * ROW);
  const undrawn = $derived(rows.reduce((n, r) => n + Math.max(0, r.undrawn), 0));
</script>

<div class="scroll" bind:clientWidth={width} data-testid="compare-by-topic-drawing">
  <DrawDefs />
  <svg width={w} height={height} viewBox="0 0 {w} {height}" role="group" aria-label={t('comparep.axis.topic')}>
    <text class="b" x="12" y="16">{t('comparep.topic.head')}</text>
    <text class="b" x={nameW} y="16">{t('comparep.topic.partitions')}</text>
    <text class="b" x={w - 12} y="16" text-anchor="end">{t('comparep.topic.changed')}</text>
    {#each rows as r, i (r.name)}
      {@const mid = r.y + ROW / 2}
      {#if i % 2 === 0}<rect class="band" x="0" y={r.y} width={w} height={ROW} rx="8" />{/if}
      <DrawPicto name="messages" x={12} y={mid - 8} />
      <a href={href(r.name)} data-testid={`compare-topic-${r.name}`}>
        <title>{r.name}</title>
        <text class="b" x="36" y={mid + 4}>{fitMiddle(r.name, nameW - 48, bold)}</text>
      </a>
      {#if r.cells.length}
        {#each r.cells as c (c.p)}
          {@const x = nameW + c.p * (r.size + 3)}
          {#if c.part}
            {@const paint = rackTint(rackTaking(c.part), racks)}
            <g use:tip={said(r.name, c.part)}>
              <rect {x} y={mid - r.size / 2} width={r.size} height={r.size} rx="3" fill={tint(paint, 'chip')} stroke={TINTS[paint]} stroke-width="1.2" />
              {#if c.part.leader_from !== c.part.leader_to}<circle cx={x + r.size / 2} cy={mid} r={r.size / 5} fill={TINTS[paint]} />{/if}
            </g>
          {:else}
            <!-- Past the listed partitions, a square left grey is not known to be unchanged. -->
            <rect class="same" {x} y={mid - r.size / 2} width={r.size} height={r.size} rx="3">
              <title>{r.undrawn > 0 ? `${r.name} p${c.p}` : t('comparep.topic.cell.same', { topic: r.name, p: c.p })}</title>
            </rect>
          {/if}
        {/each}
      {:else}
        {@const paint = rackTint(r.parts[0] ? rackTaking(r.parts[0]) : '', racks)}
        <rect class="same" x={nameW} y={mid - 5} width={room} height="10" rx="3" />
        <rect x={nameW} y={mid - 7} width={Math.max(4, (r.changed / Math.max(1, r.partitions)) * room)} height="14" rx="3" fill={tint(paint, 'chip')} stroke={TINTS[paint]} stroke-width="1.2" />
      {/if}
      <text x={w - 12} y={mid + 4} text-anchor="end">{t('comparep.topic.of', { n: num(r.changed), total: num(r.partitions) })}</text>
    {/each}
  </svg>
</div>
<ul class="legend">
  <li><Sign paint="var(--border)" />{t('comparep.topic.same')}</li>
  {#each came as r (r)}<li><Sign kind="chip" tint={rackTint(r, racks)} />{t('comparep.topic.came', { rack: r || t('compare.rack.unnamed') })}</li>{/each}
  <li><Sign kind="dot" />{t('comparep.topic.leader')}</li>
  {#if undrawn}<li data-testid="compare-topic-undrawn">{tnk('comparep.topic.undrawn', undrawn, { n: num(undrawn) })}</li>{/if}
  {#if total > rows.length}<li data-testid="compare-topic-more">{tnk('comparep.topic.more', total - rows.length, { n: num(total - rows.length) })}</li>{/if}
</ul>

<style>
  .scroll {
    overflow-x: auto;
  }
  svg {
    display: block;
  }
  svg text {
    fill: var(--text);
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  svg text.b {
    font-weight: 600;
  }
  .band {
    fill: color-mix(in srgb, var(--muted) 6%, var(--surface));
  }
  .same {
    fill: color-mix(in srgb, var(--muted) 14%, var(--surface));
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
