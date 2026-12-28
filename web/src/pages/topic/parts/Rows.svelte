<script lang="ts">
  // The drawing of the Partitions tab of a topic up to thirty partitions: on the left each partition with its weight, on the right the
  // racks and their brokers, and between them what is written, to the leader.
  import { num } from '../../../lib/format';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import { bytes, times } from '../../../lib/format';
  import { TINTS, rackTint, tint } from '../../../lib/groupDraw';
  import { kilo, per } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { LOST_GROUP } from './facts';
  import type { PartsFacts, WeightKey } from './facts';
  import { brokerBubble } from './top';
  import type { Row, RowsCopy, RowsFrame } from './rows';

  let { facts, f, weight, onpick, onbroker, chosenBroker, opens }: { facts: PartsFacts; f: RowsFrame; weight: WeightKey; onpick: (partition: number) => void; onbroker: (id: number) => void; chosenBroker: number | null; opens: (id: number) => boolean } = $props();

  const names = $derived(f.racks.map((r) => r.name).filter((n) => n && n !== LOST_GROUP));
  const rackOf = $derived(new Map(f.brokers.map((b) => [b.b.id, b.b.rack])));
  const tintOf = (id: number) => rackTint(rackOf.get(id), names);
  const colourOf = (id: number) => TINTS[tintOf(id)];
  const BAR = { size: 'kept', produced: 'produced', read: 'read', lag: 'plain' } as const;
  const HEAD = { size: 'tparts.draw.head.size', produced: 'tparts.draw.head.produced', read: 'tparts.draw.head.read', lag: 'tparts.draw.head.lag' } as const;

  const said = (r: Row) => {
    if (r.p.off) return t('tparts.draw.offline');
    if (r.value === null) return t('tparts.top.notMeasured');
    if (weight === 'size') return bytes(r.value);
    if (weight === 'lag') return r.value < 100 && !r.hot ? t('tparts.draw.upToDate') : t('tparts.draw.unread', { n: kilo(r.value) });
    return t('tparts.top.rate', { v: per(r.value) });
  };
  const ink = (r: Row) => (r.p.off ? 'b bad' : r.hot ? `b ${r.hot}` : weight === 'lag' && r.value !== null && r.value < 100 ? 'ok' : '');
  const role = (c: RowsCopy, r: Row) =>
    c.lead ? (c.away ? t('tparts.draw.role.away', { id: r.p.preferred! }) : t('tparts.draw.role.leader')) : r.p.last.includes(c.broker) ? t('tparts.draw.role.last') : c.behind ? t('tparts.draw.role.behind') : c.coming ? t('tparts.draw.role.coming') : t('tparts.draw.role.copy');
  const rackName = (name: string) => (name === LOST_GROUP ? t('tparts.draw.lostGroup') : name ? t('tparts.draw.rack', { rack: name }) : t('tparts.draw.noRack'));
  const bubble = (c: RowsCopy, r: Row) => t('tparts.draw.copy', { p: r.p.id, id: c.broker, rack: rackName(rackOf.get(c.broker) ?? ''), role: role(c, r) });
  const stroke = (c: RowsCopy) => (c.behind ? 'var(--bad)' : c.coming ? 'var(--series-1)' : c.away ? 'var(--warn)' : colourOf(c.broker));
  const dash = (c: RowsCopy) => (c.behind || c.coming ? '4 3' : c.preferred ? '3 3' : undefined);
  const leftmost = (r: Row) => Math.min(...r.copies.map((c) => c.x)) - f.copy.w / 2;
  const key = (e: KeyboardEvent, id: number) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick(id);
  };
</script>

<text class="m" x={f.x.p} y="31">{t('tparts.draw.partition')}</text>
<text class="m" x={f.x.v - 8} y="31" text-anchor="end">{t(HEAD[weight])}</text>

{#each f.racks as r (r.name)}
  <Zone x={r.x} y={8} w={r.w} h={f.h - 10} edge="top" tint={rackTint(r.name, names)} icon={r.w > 100 ? 'rack' : undefined} title={rackName(r.name)} right={r.w > 175 ? tn('tparts.draw.copies', r.copies) : undefined} />
{/each}

{#each f.rows as r, i (r.p.id)}
  {@const y = r.y}
  <g class="row" role="button" tabindex="0" aria-pressed={r.chosen} aria-label={`p${r.p.id}, ${said(r)}`} data-testid={`partition-row-${r.p.id}`} onclick={() => onpick(r.p.id)} onkeydown={(e) => key(e, r.p.id)}>
    <rect class="hit" class:on={r.chosen} x={f.x.p - 7} y={y - f.line / 2 + 0.5} width={f.x.b - f.x.p + 14} height={f.line - 1} rx="7" />
    {#if i && !r.chosen}<path class="rule" d={`M${f.x.p} ${y - f.line / 2}H${f.x.b}`} />{/if}
    {#if r.lead !== null}
      <DrawFlow points={[{ x: f.x.v + 4, y, w: r.ribbon }, { x: r.lead, y, w: r.ribbon }]} tint={tintOf(r.p.leader)} />
      {#each r.copies.filter((c) => !c.lead) as c (c.broker)}
        <path class="way" d={`M${r.lead} ${y}H${c.x}`} stroke={c.behind ? 'var(--bad)' : colourOf(r.p.leader)} stroke-dasharray={c.behind || c.coming ? '4 4' : undefined} />
      {/each}
    {:else if r.copies.length}
      {@const end = leftmost(r) - 10}
      <path class="gone" d={`M${f.x.v + 4} ${y}H${end}`} />
      <path class="cross" d={`M${end - 4} ${y - 6}l8 12M${end + 4} ${y - 6}l-8 12`} />
    {/if}
    {#each r.copies as c (c.broker)}
      {@const w = f.copy.w}
      {@const h = f.copy.h}
      <g use:tip={bubble(c, r)}>
        <rect class="paper" x={c.x - w / 2} y={y - h / 2} width={w} height={h} rx={Math.min(5, h / 3)} />
        <rect class:late={c.behind} x={c.x - w / 2} y={y - h / 2} width={w} height={h} rx={Math.min(5, h / 3)} fill={c.lead ? tint(tintOf(c.broker), 'chip') : c.behind ? undefined : 'none'} stroke={stroke(c)} stroke-width={c.away || c.behind ? 2 : c.lead ? 1.6 : 1.1} stroke-dasharray={dash(c)} />
        {#if c.lead}<DrawPicto name="crown" x={c.x - Math.min(15, h - 3) / 2} y={y - Math.min(15, h - 3) / 2} size={Math.min(15, h - 3)} />{:else if c.behind && h >= 12}<path class="cross" d={`M${c.x - 3} ${y - 3}l6 6M${c.x + 3} ${y - 3}l-6 6`} />{/if}
      </g>
    {/each}
    <text class="b {r.p.off ? 'bad' : ''}" x={f.x.p + 2} y={y + 4.5}>p{r.p.id}</text>
    {#if r.value === null}
      <rect x={f.x.a} y={y - f.bar / 2} width={f.x.v - f.x.a - (f.w >= 1000 ? 112 : 96)} height={f.bar} rx="3" fill="url(#gd-missing)" />
    {:else}
      <rect x={f.x.a} y={y - f.bar / 2} width={r.len} height={f.bar} rx={Math.min(4, f.bar / 2)} fill={tint(r.hot ?? BAR[weight], 'bed')} stroke={TINTS[r.hot ?? BAR[weight]]} stroke-width={r.hot ? 1.8 : 1} />
    {/if}
    <text class={ink(r)} x={f.x.v - 8} y={y + 4.5} text-anchor="end">{said(r)}</text>
  </g>
{/each}

{#if f.median !== null}
  <path class="median" d={`M${f.median} ${f.top - 6}V${f.end + 4}`} />
  <text class="m" x={f.median} y={f.end + 19} font-size="12" text-anchor="middle">{t('tparts.draw.median')}</text>
{/if}

<!-- Under the copies, what each broker holds of the topic. -->
{#each f.brokers as k (k.b.id)}
  {@const bx = k.x - f.brokerWidth / 2}
  {@const marked = k.heavy || k.b.behind.length > 0 || k.b.lost}
  {@const top = f.brokerBase - Math.max(k.copies, k.b.lost ? 36 : 0)}
  <DrawPick data-testid={`topic-broker-${k.b.id}`} label={brokerBubble(facts, k.b, { t, tn })} pressed={chosenBroker === k.b.id} onpick={() => onbroker(k.b.id)} zoom={opens(k.b.id) ? { x: k.x, y: top - 11, name: t('tabout.draw.broker', { id: k.b.id }) } : undefined}>
    <g use:tip={opens(k.b.id) ? '' : brokerBubble(facts, k.b, { t, tn })}>
      <rect class="hit" class:on={chosenBroker === k.b.id} x={k.x - f.column / 2} y={f.brokerBase - 38} width={f.column} height={f.h - f.brokerBase + 36} rx="7" />
      {#if k.b.copies.length}
        <rect class="paper" x={bx} y={f.brokerBase - k.copies} width={f.brokerWidth} height={k.copies} rx="3" />
        <rect x={bx} y={f.brokerBase - k.copies} width={f.brokerWidth} height={k.copies} rx="3" fill="none" stroke={k.b.behind.length ? 'var(--bad)' : k.heavy ? 'var(--warn)' : colourOf(k.b.id)} stroke-width={marked ? 1.8 : 1} />
        {#if k.b.leads.length}<rect x={bx} y={f.brokerBase - k.leads} width={f.brokerWidth} height={k.leads} rx="3" fill={tint(tintOf(k.b.id), 'chip')} stroke={colourOf(k.b.id)} />{/if}
      {:else}
        <path class="empty" d={`M${bx} ${f.brokerBase}h${f.brokerWidth}`} />
      {/if}
      {#if k.b.lost}<rect x={bx} y={f.brokerBase - 36} width={f.brokerWidth} height="36" rx="3" fill="url(#gd-stripe-bad)" fill-opacity="0.75" stroke="var(--bad)" />{/if}
      <text class={marked ? 'b' : 'm'} x={k.x} y={f.h - 8} font-size={f.column < 22 ? 12 : 13} text-anchor="middle">{k.b.id}</text>
    </g>
  </DrawPick>
{/each}
<text x={f.x.v - 8} y={f.brokerBase - 14} text-anchor="end">{t('tparts.draw.byBroker')}</text>
<text class="m" x={f.x.v - 8} y={f.h - 8} text-anchor="end">{f.uneven ? t('tparts.draw.uneven', { id: f.uneven.id, times: num(Math.round(f.uneven.times * 10) / 10) }) : t('tparts.draw.even')}</text>

<style>
  .row {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    fill: color-mix(in srgb, var(--accent) 6%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .row:focus-visible {
    outline: none;
  }
  .row:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .rule {
    stroke: var(--border);
    stroke-width: 0.7;
  }
  .way {
    fill: none;
    stroke-width: 1.6;
    opacity: 0.75;
  }
  .gone {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.4;
    stroke-dasharray: 4 4;
  }
  .cross {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.7;
    stroke-linecap: round;
  }
  .paper {
    fill: var(--surface);
  }
  .late {
    fill: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .median {
    stroke: var(--text);
    stroke-width: 1.1;
    stroke-dasharray: 3 3;
    opacity: 0.65;
  }
  .empty {
    stroke: var(--border-strong);
    stroke-width: 1.4;
  }
</style>
