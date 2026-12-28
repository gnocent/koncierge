<script lang="ts">
  // The leaders and the ISR: a line for each partition that moved, a bar by column when there are too many, else one calm stretch.
  import type { FriezeBox } from '../../../components/group/draw/frieze.types';
  import { count, hour } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { LeadersMoved, PastFacts } from './facts';
  import { leadersBand } from './frame';

  let { f, box }: { f: PastFacts; box: FriezeBox } = $props();

  const F = $derived(box.F);
  const g = $derived(leadersBand(f, { x: F.x, a: F.a, b: F.b, y: box.y, h: box.h }));
  const mid = $derived(box.y + box.h / 2 + 5);
  const moves = $derived(f.changes.filter((c): c is LeadersMoved => c.kind === 'leaders'));
  // Said on the drawing when it is the only change: with several, each has its words on the first line.
  const first = $derived(moves.length === 1 ? moves[0] : undefined);
  const back = $derived(first ? F.x((first.until ?? f.to) * 1000) + 12 : 0);
  /** Those that lost a copy, and among them their leader: at once, or in turn as the brokers restart. */
  const lost = $derived.by(() => {
    if (!first?.shrunk.length) return [];
    const short = new Set(first.shrunk);
    const n = first.moved.filter((m) => short.has(m.id)).length;
    const [from, to] = [hour(first.at), hour(Math.max(first.at, ...first.spans.map((s) => s.from)))];
    return [
      tn('tpast.change.shrunk', first.shrunk.length),
      ...(n ? [from === to ? tn('tpast.draw.left', n, { time: from }) : tn('tpast.draw.leftInTurn', n, { from, to })] : []),
    ];
  });
  // A narrow drawing has no column for the names: they stand inside.
  const narrow = $derived(F.a < 100);
  // After the move; where the words would leave the drawing, before it.
  const beside = (words: string): [number, { end?: boolean }] =>
    back + words.length * 7.4 <= F.b || !first ? [back, {}] : [F.x(first.at * 1000) - 12, { end: true }];
</script>

{#if g.kind === 'unread'}
  {@render F.said(F.a + 12, mid, t('tpast.draw.unplaced'), { muted: true })}
{:else if g.kind === 'calm'}
  <rect class="calm" x={g.x} y={box.y + 8} width={Math.max(0, F.b - g.x)} height={Math.max(0, box.h - 16)} rx="7" />
  {#each g.replicas as m (m.key)}
    <rect class="moved" x={m.x - 2} y={box.y + 8} width="6" height={Math.max(0, box.h - 16)} rx="2" />
    {@render F.said(m.x + 14, mid, tn('tpast.draw.replicas', m.count, { all: count(f.partitions) }))}
  {/each}
  {#if !g.replicas.length}
    {@render F.said(Math.max(g.x + 12, (g.x + F.b) / 2 - 140), mid, t(f.born === null ? 'tpast.draw.still' : 'tpast.draw.stillBorn'), { muted: true })}
  {/if}
{:else if g.kind === 'rows'}
  {#each g.rows as row, i (row.id)}
    <rect class="track" x={F.a} y={row.y + 2} width={F.b - F.a} height={Math.max(2, row.h - 4)} rx={Math.max(1, (row.h - 4) / 2)} />
    {#if i % Math.ceil(12 / row.h) === 0}<text class="m" x={narrow ? F.a + 2 : F.a - 8} y={row.y + row.h / 2 + 4} font-size="12" text-anchor={narrow ? 'start' : 'end'}>{row.id}</text>{/if}
    {#each row.spans as s, j (j)}
      <rect class={s.level} x={s.x} y={row.y + 1} width={s.w} height={Math.max(3, row.h - 2)} rx="2" />
    {/each}
  {/each}
  {@const move = first?.moved[0]}
  {#if move && move.to >= 0 && F.at === null}
    {@const words = t('tpast.draw.led', { p: move.id, id: move.to })}
    {@const [x, o] = beside(words)}
    {@render F.said(x, g.rows[0].y + g.rows[0].h / 2 + 5, words, o)}
  {/if}
{:else}
  {@const base = box.y + box.h}
  {@const k = (box.h - 6) / g.max}
  {@render F.level(base - g.max * k, count(g.max))}
  <rect class="calm" x={F.a} y={base - g.max * k} width={F.b - F.a} height={g.max * k} />
  {#each g.bars as q (q.x)}
    <!-- The shorter one in front. -->
    {#each [{ level: 'warn', h: q.outH }, { level: 'bad', h: q.leftH }].filter((b) => b.h).sort((a, b) => b.h - a.h) as b (b.level)}
      <rect class={b.level} x={q.x} y={base - b.h} width={q.w} height={b.h} />
    {/each}
  {/each}
  {@render F.base(base)}
  {#if lost.length && F.at === null}
    {@const [x, o] = beside(lost.reduce((a, b) => (b.length > a.length ? b : a)))}
    {#each lost as words, i (words)}{@render F.said(x, base - 10 - 18 * (lost.length - 1 - i), words, o)}{/each}
  {/if}
{/if}

<style>
  .calm {
    fill: color-mix(in srgb, var(--series-1) 8%, transparent);
    stroke: color-mix(in srgb, var(--series-1) 30%, transparent);
  }
  .track {
    fill: color-mix(in srgb, var(--series-1) 16%, transparent);
  }
  .moved {
    fill: color-mix(in srgb, var(--series-1) 45%, transparent);
    stroke: var(--series-1);
  }
  .warn {
    fill: color-mix(in srgb, var(--warn) 22%, var(--surface));
    stroke: var(--warn);
  }
  .bad {
    fill: color-mix(in srgb, var(--bad) 22%, var(--surface));
    stroke: var(--bad);
  }
</style>
