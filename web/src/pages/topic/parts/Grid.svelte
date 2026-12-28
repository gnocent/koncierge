<script lang="ts">
  // The drawing of the Partitions tab of a topic past thirty partitions: a square per partition, the brokers in their racks, and the ways
  // of the partitions that stand out and of the chosen one.
  import { num } from '../../../lib/format';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import { times } from '../../../lib/format';
  import { TINTS, rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { LOST_GROUP } from './facts';
  import { overShare, type PartsFacts, type WeightKey } from './facts';
  import type { GridBroker, GridCell, GridFrame } from './grid';
  import { brokerBubble, cellBubble, named, weightSaid } from './top';

  let { facts, f, weight, median, kept, onpick, onbroker, chosenBroker, opens }: { facts: PartsFacts; f: GridFrame; weight: WeightKey; median: number | null; kept: Set<number> | null; onpick: (partition: number) => void; onbroker: (id: number) => void; chosenBroker: number | null; opens: (id: number) => boolean } = $props();

  const names = $derived(f.racks.map((r) => r.name).filter((n) => n && n !== LOST_GROUP));
  const rackOf = $derived(new Map(f.racks.flatMap((r) => r.brokers.map((b) => [b.b.id, r.name] as const))));
  const tintOf = (id: number) => rackTint(rackOf.get(id), names);
  const colourOf = (id: number) => TINTS[tintOf(id)];
  const BASE = { size: 'kept', produced: 'produced', read: 'read', lag: 'kept' } as const;

  const said = (v: number | null, late = false) => weightSaid(v, weight, late, { t, tn });
  const bubble = (c: GridCell) => cellBubble(c, weight, { t, tn });
  const edge = (c: GridCell): [string, number, string] =>
    c.chosen ? ['var(--accent)', 2.6, ''] : c.p.off || c.broken ? ['var(--bad)', 2.2, ''] : c.hot ? [TINTS[c.hot], 2.2, ''] : c.p.behind.length ? ['var(--bad)', 1.5, '3.5 2.5'] : c.p.away ? ['var(--warn)', 1.8, ''] : c.p.adding?.length ? ['var(--series-1)', 1.5, '3.5 2.5'] : [TINTS[BASE[weight]], 0.7, ''];

  /** One square is a stop of the keyboard, the chosen one; the arrows move the choice. */
  let box = $state<SVGGElement>();
  const stop = $derived(f.cells.find((c) => c.chosen)?.p.id ?? f.cells[0]?.p.id);
  const key = (e: KeyboardEvent, i: number) => {
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -f.cols, ArrowDown: f.cols, Enter: 0, ' ': 0 }[e.key];
    if (step === undefined) return;
    e.preventDefault();
    const next = f.cells[i + step];
    if (!next) return;
    onpick(next.p.id);
    box?.querySelector<SVGGElement>(`[data-testid="partition-row-${next.p.id}"]`)?.focus();
  };

  const tail = (b: GridBroker) => {
    if (b.b.lost) return t('tparts.grid.lost');
    if (b.b.behind.length) return t('tparts.grid.late', { n: b.b.behind.length });
    if (b.hot.length) return named(b.hot, { t, tn }, 2);
    if (facts.heavyBrokers.includes(b.b.id)) return b.w > 150 ? t('tparts.draw.timesShare', { times: num(Math.round(overShare(facts, b.b) * 10) / 10) }) : times(overShare(facts, b.b));
    if (!b.b.copies.length) return t('tparts.grid.none');
    return b.w > 150 ? t('tparts.grid.held', { copies: b.b.copies.length, leads: b.b.leads.length }) : String(b.b.copies.length);
  };
  const whole = (b: GridBroker) => brokerBubble(facts, b.b, { t, tn });
  const copiesIn = (brokers: GridBroker[]) => brokers.reduce((n, k) => n + k.b.copies.length, 0);
</script>

<text class="m" x="14" y="20">{t('tparts.grid.note', { what: t(`tparts.grid.what.${weight}` as Key) })}{f.cells.some((c) => c.hot) || median === null ? '' : t('tparts.grid.usual', { value: said(median) })}</text>

{#each f.racks as r (r.name)}
  <Zone x={r.x} y={r.y} w={r.w} h={r.h} tint={rackTint(r.name, names)} icon="rack" title={r.name === LOST_GROUP ? t('tparts.draw.lostGroup') : r.name ? t('tparts.draw.rack', { rack: r.name }) : t('tparts.draw.noRack')} right={`${tn('tparts.draw.leads', r.leads)} · ${tn('tparts.draw.copies', copiesIn(r.brokers))}`} />
{/each}

{#each f.ways as w (`${w.partition} ${w.broker}`)}
  <path class="way" d={w.d} stroke={w.behind ? 'var(--bad)' : colourOf(w.broker)} stroke-width={w.lead ? (w.hot ? 10 : 6) : 1.8} stroke-opacity={w.lead ? 0.42 : 0.9} stroke-dasharray={w.behind ? '4 4' : undefined} />
{/each}

{#each f.racks as r (r.name)}
  {#each r.brokers as k (k.b.id)}
    {@const sick = k.b.behind.length > 0 || k.b.lost}
    {@const heavy = k.hot.length > 0 || facts.heavyBrokers.includes(k.b.id)}
    {@const on = chosenBroker === k.b.id}
    <DrawPick data-testid={`topic-broker-${k.b.id}`} label={whole(k)} pressed={on} onpick={() => onbroker(k.b.id)} zoom={opens(k.b.id) ? { x: k.x, y: k.y, name: t('tabout.draw.broker', { id: k.b.id }) } : undefined}>
      <g use:tip={opens(k.b.id) ? '' : whole(k)}>
        <rect class="box" class:sick x={k.x} y={k.y} width={k.w} height={k.h} rx="7" stroke={on ? 'var(--accent)' : sick ? 'var(--bad)' : heavy ? 'var(--warn)' : k.tied ? colourOf(k.b.id) : 'var(--border-strong)'} stroke-width={on ? 2.6 : sick || heavy ? 2 : k.tied ? 1.6 : 1} />
        {#if k.b.lost}<rect x={k.x} y={k.y} width={k.w} height={k.h} rx="7" fill="url(#gd-stripe-bad)" />{/if}
        <text class="b" x={k.x + 10} y={k.tall ? k.y + 19 : k.y + k.h / 2 + 4.5}>{k.tall ? t('tparts.grid.box', { id: k.b.id }) : k.b.id}</text>
        <text class={sick ? 'b bad' : heavy ? 'b warn' : 'm'} x={k.x + k.w - (k.tall ? 10 : 8)} y={k.tall ? k.y + 19 : k.y + k.h / 2 + 4.5} font-size={k.tall ? 13 : 12} text-anchor="end">{tail(k)}</text>
        {#if k.bar.w > 0}
          <rect x={k.bar.x} y={k.bar.y} width={k.bar.copies} height="9" rx="3" fill="none" stroke={sick ? 'var(--bad)' : colourOf(k.b.id)} />
          {#if k.b.leads.length}<rect x={k.bar.x} y={k.bar.y} width={k.bar.leads} height="9" rx="3" fill={tint(tintOf(k.b.id), 'chip')} stroke={colourOf(k.b.id)} />{/if}
        {/if}
      </g>
    </DrawPick>
  {/each}
{/each}

{#each f.labels as l (l.y)}<text class="m" x="36" y={l.y + 4.3} font-size="12" text-anchor="end">{l.id}</text>{/each}

<g bind:this={box}>
  {#each f.cells as c, i (c.p.id)}
    {@const [stroke, width, dash] = edge(c)}
    {@const r = Math.min(6, f.cell.h / 4)}
    <g class="cell" class:filtered={!!kept && !kept.has(c.p.id)} role="button" tabindex={c.p.id === stop ? 0 : -1} aria-pressed={c.chosen} aria-label={bubble(c)} data-testid={`partition-row-${c.p.id}`} onclick={() => onpick(c.p.id)} onkeydown={(e) => key(e, i)} use:tip={bubble(c)}>
      <rect class="paper" x={c.x} y={c.y} width={f.cell.w} height={f.cell.h} rx={r} />
      <rect x={c.x} y={c.y} width={f.cell.w} height={f.cell.h} rx={r} fill={c.value === null ? 'url(#gd-missing)' : tint(c.p.off ? 'bad' : (c.hot ?? BASE[weight]), c.p.off || c.hot ? 'bed' : 'chip')} fill-opacity={c.value === null || c.hot || c.p.off ? 1 : c.depth} {stroke} stroke-width={width} stroke-dasharray={dash || undefined} />
      {#if c.broken}<path d={`M${c.x + f.cell.w - Math.min(9, f.cell.w / 2)} ${c.y}h${Math.min(9, f.cell.w / 2)}v${Math.min(9, f.cell.h / 2)}z`} fill="var(--bad)" />{/if}
      {#if f.told}
        <text class="b {c.hot ?? ''}" x={c.x + 7} y={c.y + 17}>p{c.p.id}</text>
        <text class={c.hot ? `b ${c.hot}` : 'm'} x={c.x + 7} y={c.y + f.cell.h - 8} font-size="12">{said(c.value, !!c.p.late)}</text>
      {:else if f.numbered}
        <text class={c.hot || c.chosen ? `b ${c.hot ?? ''}` : 'quiet'} x={c.x + f.cell.w / 2} y={c.y + f.cell.h / 2 + 4.3} font-size="12" text-anchor="middle">{c.p.id}</text>
      {/if}
    </g>
  {/each}
</g>

<style>
  .filtered {
    opacity: 0.18;
  }
  .way {
    fill: none;
    pointer-events: none;
  }
  .box {
    fill: var(--surface);
  }
  .box.sick {
    fill: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .cell {
    cursor: pointer;
  }
  .cell:focus-visible {
    outline: 2px solid var(--accent);
  }
  .paper {
    fill: var(--surface);
  }
  .quiet {
    opacity: 0.72;
  }
</style>
