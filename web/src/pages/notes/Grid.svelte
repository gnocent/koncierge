<script lang="ts">
  // Every topic and consumer group of the cluster in one place: how much it counts (rows) by what is written of it (columns).
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { count } from '../../lib/groupSay';
  import { tint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import Chip from './Chip.svelte';
  import { layout, type GridObject } from './grid';
  import type { Words } from './top';

  let { objects, now, chosen, words, onpick, onmore }: { objects: GridObject[]; now: number; chosen: string | null; words: Words; onpick: (o: GridObject) => void; onmore: (level: GridObject['level'], told: GridObject['told']) => void } = $props();

  const BANDS = { alert: { tint: 'bad', icon: 'bell' }, critical: { tint: 'warn', icon: 'critical' }, calm: { tint: 'plain', icon: 'queue' }, unread: { tint: 'plain', icon: 'queue' } } as const;
</script>

<DrawBox label={t('fi.draw.label')} minW={560} minH={420}>
  {#snippet children(W, H)}
    {@const laid = layout(objects, { width: W - 28, height: H + 28, chosen })}
    {#each laid.columns as c, i (c.told)}
      <text class="m" x={c.x + (i ? 2 : 0)} y="25">{t(`fi.col.${c.told}`)} <tspan class="total">{count(c.n)}</tspan></text>
    {/each}
    {#each laid.bands as b (b.level)}
      <rect x="14" y={b.y} width={W - 28} height={b.h} rx="10" fill={tint(BANDS[b.level].tint, 'bed')} opacity="0.2" />
      <rect x="14" y={b.y} width="4" height={b.h} rx="2" fill={tint(BANDS[b.level].tint, 'flow')} />
      <DrawPicto name={BANDS[b.level].icon} x={28} y={b.y + 7} />
      <text class="b" x="50" y={b.y + 20}>{t(`fi.row.${b.level}`)} <tspan class="num">{count(b.n)}</tspan></text>
    {/each}
    {#each laid.chips as chip (`${chip.o.kind}:${chip.o.name}`)}
      <Chip {chip} {now} {words} onpick={() => onpick(chip.o)} />
    {/each}
    {#each laid.squares as s (`${s.o.kind}:${s.o.name}`)}
      <DrawPick label={s.o.name} pressed={s.chosen} onpick={() => onpick(s.o)} data-testid="notes-square">
        <g>
          <title>{s.o.name}</title>
          <rect class="nt-cell {s.o.level} {s.o.told}" class:chosen={s.chosen} x={s.x} y={s.y} width={s.side} height={s.side} rx={s.side / 5} />
        </g>
      </DrawPick>
    {/each}
    {#each laid.more as m (`${m.level}:${m.told}`)}
      <DrawPick label={words.tn('fi.draw.more', m.n, { n: count(m.n) })} pressed={false} onpick={() => onmore(m.level, m.told)} data-testid="notes-more-cell">
        <text class="m link" x={m.x} y={m.y}>{words.tn('fi.draw.more', m.n, { n: count(m.n) })}</text>
      </DrawPick>
    {/each}
  {/snippet}
</DrawBox>

<style>
  .link {
    text-decoration: underline;
  }
  .total {
    fill: var(--text);
    font-weight: 600;
  }
  .num {
    fill: var(--muted);
    font-weight: 400;
  }
  :global(.nt-cell) {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 1.1;
  }
  :global(.nt-cell.alert.none) {
    fill: color-mix(in srgb, var(--bad) 6%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  :global(.nt-cell.critical.none) {
    fill: color-mix(in srgb, var(--warn) 7%, var(--surface));
    stroke: var(--warn);
    stroke-width: 1.8;
  }
  :global(.nt-cell.stale) {
    fill: url(#gt-warn-chip);
    stroke: var(--warn);
  }
  :global(.nt-cell.ok) {
    fill: url(#gt-produced-chip);
    stroke: color-mix(in srgb, var(--series-1) 60%, var(--surface));
  }
  :global(.nt-cell.gone) {
    stroke: var(--bad);
    stroke-dasharray: 4 3;
  }
  :global(.nt-cell.chosen) {
    stroke: var(--accent);
    stroke-width: 2.4;
  }
</style>
