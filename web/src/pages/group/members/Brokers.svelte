<script lang="ts">
  // The brokers by rack, and what each one serves to each member: a ribbon by partition that stands out, one for the others of the pair.
  // Beyond 14 brokers a rack is one box.
  import { fitMiddle } from '../../../lib/fitText';
  import { partitionKey } from '../../../lib/groupChoice';
  import { link } from '../../../lib/groupDraw';
  import type { GroupModel } from '../../../lib/groupModel';
  import { rated } from '../../../lib/groupBytes';
  import { count, DASH, list } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { MembersFrame, RackBox, Ribbon } from './frame';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';

  let { f, model, kept, href }: { f: MembersFrame; model: GroupModel; kept: Set<string> | null; href: (id: number) => string } = $props();

  const off = (rows: { topic: string; partition: number }[]) => kept !== null && !rows.some((r) => kept.has(partitionKey(r.topic, r.partition)));

  const b0 = $derived(f.x.b0);
  const b1 = $derived(f.x.b1);
  // Three figures of partitions: the names give room to the count.
  const tight = $derived(model.brokers.some((b) => b.partitions > 99));
  const labels = $derived(new Map(model.members.map((m) => [m.id, m.label])));
  const rackName = (rack: string | null) => (rack === null ? t('gmembersTab.noRack') : t('gmembersTab.rack', { rack }));

  const path = (r: Ribbon) => {
    const w = Math.max(1, r.w - 0.8);
    return link(b1 - 4, r.y0 + 0.4, f.x.m0 + 1, r.y1 + 0.4, w, w);
  };
  const said = (r: Ribbon) =>
    t('gmembersTab.ribbonTip', {
      from: r.broker === null ? rackName(r.rack) : t('gmembersTab.broker', { id: r.broker }),
      member: labels.get(r.member) ?? r.member,
      list: r.rows.length > 8 ? tn('gmembersTab.held', r.rows.length) : list(r.rows.map((row) => `p${row.partition}`)),
    });

  const box = (r: RackBox) => {
    const of = model.brokers.filter((b) => b.rack === r.rack);
    const sum = (v: (number | null)[]) => (v.includes(null) ? null : (v as number[]).reduce((a, x) => a + x, 0));
    const produced = sum(of.map((b) => b.produced));
    const lag = sum(of.map((b) => b.lag));
    const partitions = of.reduce((a, b) => a + b.partitions, 0);
    return {
      partitions,
      tip: tn('gmembersTab.boxTip', lag ?? 2, { rack: r.rack ?? DASH, n: tn('gmembersTab.brokers', r.n), held: tn('gmembersTab.held', partitions), produced: rated({ rows: of.flatMap((b) => b.rows), partitions, read: null, produced }, 'produced'), lag: lag === null ? DASH : count(lag) }),
    };
  };
</script>

{#each f.ribbons as r (`${r.broker}|${r.rack}|${r.member}|${r.rows[0].key}`)}
  <path class="ribbon {r.tone}" class:off={off(r.rows)} d={path(r)} use:tip={said(r)} />
{/each}

{#each f.racks as r (r.rack)}
  <rect class="rack" x={b0} y={r.y0} width={b1 - b0} height={r.y1 - r.y0} rx="9" />
  <Pic name="rack" x={b0 + 9} y={r.y0 + 6} size={14} />
  <text class="m" x={b0 + 29} y={r.y0 + 18}>{fitMiddle(rackName(r.rack), b1 - b0 - 36, '13px sans-serif')}</text>
  {#if !r.brokers.length}
    {@const info = box(r)}
    {@const y = r.y0 + 24}
    {@const h = r.y1 - 6 - y}
    <g use:tip={info.tip}>
      <rect class="box" x={b0 + 5} {y} width={b1 - b0 - 10} height={h} rx="6" />
      <text class="b" x={b0 + 14} y={y + h / 2 + 4.5}>{tn('gmembersTab.brokers', r.n)}</text>
      <text class="m" x={b1 - 13} y={y + h / 2 + 4.5} text-anchor="end">{info.partitions}</text>
    </g>
  {/if}
  {#each r.brokers as b (b.broker.id)}
    {@const h = b.y1 - b.y0}
    <a
      class:off={off(b.broker.rows)}
      href={href(b.broker.id)}
      aria-label={t('gmembersTab.brokerLink', { id: b.broker.id })}
      use:tip={tn('gmembersTab.brokerTip', b.broker.lag ?? 2, { id: b.broker.id, rack: b.broker.rack ?? DASH, held: tn('gmembersTab.held', b.broker.partitions), produced: rated(b.broker, 'produced'), lag: b.broker.lag === null ? DASH : count(b.broker.lag) })}
    >
      <rect class="box" class:heavy={b.heavy} x={b0 + 5} y={b.y0 + 1.5} width={b1 - b0 - 10} height={h - 3} rx="6" />
      <Pic name="broker" x={b0 + (tight ? 10 : 12)} y={b.c - 7} size={14} />
      <text class="b" x={b0 + (tight ? 28 : 33)} y={b.c + 4.5}>{t('gmembersTab.broker', { id: b.broker.id })}{#if !tight}<tspan class="go" dx="4">↗</tspan>{/if}</text>
      <text class={b.heavy ? 'b' : 'm'} x={b1 - 13} y={b.c + 4.5} text-anchor="end">{b.broker.partitions}</text>
      {#if b.heavy && h > 50}<text class="m" x={b1 - 13} y={b.c + 21} text-anchor="end">{t('gmembersTab.of', { n: model.total.partitions })}</text>{/if}
    </a>
  {/each}
{/each}

<style>
  .ribbon.plain {
    fill: url(#mem-flux);
    opacity: 0.9;
  }
  .ribbon.hot {
    fill: var(--series-1);
    opacity: 0.72;
  }
  .ribbon.late {
    fill: url(#gd-late);
    opacity: 0.9;
  }
  .ribbon.waited {
    fill: url(#gd-stuck);
    opacity: 0.75;
  }
  .ribbon.off,
  a.off {
    opacity: 0.25;
  }
  .rack {
    fill: url(#mem-back);
    stroke: var(--border-strong);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border);
  }
  .box.heavy {
    stroke: var(--muted);
    stroke-width: 1.75;
  }
  .go {
    fill: var(--accent);
  }
  a:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
