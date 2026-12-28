<script lang="ts">
  // The drawing of the axis Broker: who carries what is written, read and copied, rack by rack. The places are those of `brokers.ts`.
  import { nextSaid, type Next } from '../../lib/again.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import type { Flow, FlowBrokerLoad } from '../../lib/api/flow';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { dashSeconds, MAX_ANIMATED } from '../../lib/flow';
  import { link } from '../../lib/groupDraw';
  import { count, kilo, per } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { thenBytes, weighed } from '../../lib/volume';
  import { weightOf } from '../../lib/weight';
  import type { Lu } from './address';
  import { HEAD, loadWeights, numbered, rackTotals, type Bar, type Brokers, type RackBox, type SideLine } from './brokers';
  import { NARROW } from './frame';
  import { floorRate } from './issues';
  import { REST_GROUPS, REST_TOPICS } from './model';

  let {
    f,
    flow,
    chosen,
    open,
    here = false,
    mute,
    moving,
    links,
    onpick,
  }: {
    f: Brokers;
    flow: Flow;
    /** `b:<id>`, `r:<rack>`, `f:<family>`, `g:<group>` or `gf:<family>` of what is chosen. */
    chosen: string | null;
    /** The chosen thing that a second click shows alone. */
    open: (Next & { id: string }) | null;
    /** Some brokers are shown alone: the figures of the sides are their part. */
    here?: boolean;
    mute: boolean;
    moving: boolean;
    /** Where the folded lines lead. */
    links: { topics: string; groups: string };
    onpick: (lu: Lu) => void;
  } = $props();

  const x = $derived(f.x);
  const short = $derived(f.w < NARROW);
  const big = (v: number) => (v >= 1e4 ? kilo(v) : per(v));
  const figure = (v: number, partial = false) => (mute ? '—' : (floorRate(v, partial, big) ?? '—'));
  const speed = (v: number, partial = false) => (mute ? '—' : (floorRate(v, partial, (x) => t('flowp.top.rate', { v: big(x) })) ?? '—'));
  const fit = (s: string, wide: number, bold = true) => fitMiddle(s, wide, `${bold ? '600 ' : ''}13px sans-serif`);

  /** The three lines of a bubble, the bytes of these brokers after the messages. */
  function loads(n: { produced: number; read: number; copied: number; partial: boolean }, own: FlowBrokerLoad[]): string[] {
    const w = loadWeights(own);
    return [
      t('flowp.tip.produced', { v: weighed(speed(n.produced, n.partial), w.produced, n.partial) }),
      t('flowp.tip.read', { v: weighed(speed(n.read, n.partial), w.read, n.partial) }),
      t('flowp.tip.copied', { v: weighed(speed(n.copied, n.partial), w.copied, n.partial) }),
    ];
  }
  /** The three totals of a rack, as the server gives them on its node; none for a rack that is not there or not measured. */
  const rackTip = (name: string) => {
    const n = mute ? null : rackTotals(flow, name);
    // Reduced to some brokers, the loads are not those of the drawing: the bytes would not be those of these figures.
    return n ? [name, ...loads(n, flow.unreduced ? [] : (flow.broker_load ?? []).filter((b) => b.rack === name))].join('\n') : undefined;
  };
  const part = (l: SideLine) => (here && !mute ? t('again.here', { v: speed(l.rate, !!l.node?.rate_partial) }) : speed(l.rate, !!l.node?.rate_partial));
  /** For the bubbles: the messages, then the bytes. Of the part of some brokers, those of its ribbons. */
  function sized(l: SideLine): string {
    const n = l.node;
    const floor = !!n?.rate_partial;
    const words = speed(l.rate, floor);
    if (mute || !n) return words;
    if (!here) return thenBytes(words, n.bytes_rate, floor || n.bytes_partial);
    const own = [...f.into.filter((r) => r.from === l.id), ...f.out.filter((r) => r.to === l.id)];
    return weighed(words, weightOf(own.map((r) => ({ rate: r.rate, bytes_rate: r.bytes, bytes_partial: r.bytesFloor }))), floor);
  }
  const ofHere = (words: string) => (here ? t('again.here', { v: words }) : words);
  const topicName = (l: SideLine) => (l.id === REST_TOPICS ? t('flowp.broker.restTopics') : l.name);
  const groupName = (l: SideLine) => (l.id === REST_GROUPS ? tn('flowp.line.restGroups', l.count, { n: count(l.count) }) : l.name);
  /** The partitions of a consumer group or family read from another rack than its own. */
  function copies(l: SideLine): { words: string; bad: boolean } {
    if (l.node?.stopped) return { words: t('flowp.line.stopped'), bad: true };
    if (here && !l.rest) return { words: part(l), bad: false };
    const c = l.node?.copies;
    if (!c) return { words: l.rest ? '' : part(l), bad: false };
    if (!c.cross_rack) return { words: t('flowp.broker.allInRack'), bad: false };
    const values = { n: count(c.cross_rack), total: count(c.leader + c.rack + c.rack_any) };
    return { words: t(short ? 'flowp.broker.crossRackShort' : 'flowp.broker.crossRack', values), bad: false };
  }

  /** Whose number is written under the standing bars, when they are too close for all: the chosen one, those in trouble, then the others. */
  const numbersOf = (r: RackBox) => {
    const rank = (b: Bar) => (chosen === `b:${b.load.id}` ? 3 : b.state === 'down' ? 2 : b.load.uneven || b.load.id === f.most ? 1 : 0);
    return numbered(r.bars.map((b) => ({ id: b.load.id, at: b.at, rank: rank(b) })), (id) => textWidth(String(id), '600 12px sans-serif'));
  };
  const brokerName = (b: Bar) => t('flowp.broker.name', { n: b.load.id });
  function barTip(b: Bar): string {
    const l = b.load;
    if (b.state !== 'up') return `${brokerName(b)}\n${t(b.state === 'down' ? 'flowp.broker.down' : 'flowp.broker.empty')}`;
    return [brokerName(b), ...(mute ? [] : loads({ produced: l.rate, read: l.read, copied: l.replication, partial: !!l.rate_partial }, [l]))].join('\n');
  }

  const again = (id: string) => (open?.id === id ? `\n${nextSaid(open)}` : '');
  const zoomAt = (id: string, x: number, y: number) => (open?.id === id ? { x, y, name: open.name, open: open.open } : undefined);
  const sideOf = (id: string, list: SideLine[]) => list.find((l) => l.id === id)!;
  const rackName = (id: string) => f.racks.find((r) => r.id === id)!.name || t('flowp.broker.noRack');
  const ribbons = $derived([
    ...f.into.map((r) => ({ key: `i ${r.from} ${r.rack}`, x0: x.t1, x1: x.r0, ...r, w0: r.w, w1: r.wr, paint: 'url(#fl-in)', words: `${topicName(sideOf(r.from, f.topics))} → ${rackName(r.rack)}` })),
    ...f.out.map((r) => ({ key: `o ${r.rack} ${r.to}`, x0: x.r1, x1: x.g0 + 4, ...r, w0: r.wr, w1: r.w, paint: 'url(#fl-read)', words: `${rackName(r.rack)} → ${groupName(sideOf(r.to, f.groups))}` })),
  ]);
  const running = $derived(moving ? [...ribbons].sort((a, b) => b.rate - a.rate).slice(0, MAX_ANIMATED) : []);
  const center = (r: { x0: number; x1: number; y0: number; y1: number; w0: number; w1: number }) => {
    const m = (r.x0 + r.x1) / 2;
    return `M${r.x0} ${r.y0 + r.w0 / 2}C${m} ${r.y0 + r.w0 / 2} ${m} ${r.y1 + r.w1 / 2} ${r.x1} ${r.y1 + r.w1 / 2}`;
  };
  const paint = (kind: string) => (mute ? 'url(#fl-mute)' : `url(#fl-${f.standing ? 'v' : 'k'}-${kind})`);
</script>

<!-- One group around the whole: the compiler then knows that everything here, the links included, is SVG. -->
<g>
<text class="m" x={x.t0} y="22">{f.topics.some((l) => l.node?.kind === 'topic') ? t('flowp.head.topics') : t('flowp.head.topicsByFamily')}</text>
<text class="m" x={x.r0} y="22">{t('flowp.head.brokers')}</text>
<text class="m" x={x.g0 + 14} y="22">{short ? t('flowp.head.groups') : t('flowp.head.groupsRead')}</text>

{#each ribbons as r (r.key)}
  <path d={link(r.x0, r.y0, r.x1, r.y1, r.w0, r.w1)} fill={mute ? 'url(#fl-mute)' : r.paint} use:tip={`${r.words}\n${mute ? speed(r.rate) : thenBytes(speed(r.rate), r.bytes, r.bytesFloor)}`} />
{/each}
{#each running as r (r.key)}
  <path class="run" d={center(r)} stroke-width={Math.min(3, Math.max(1, r.w / 2))} style:animation-duration="{dashSeconds(r.rate)}s" />
{/each}

{#each f.topics as l (l.id)}
  {@const name = topicName(l)}
  {#snippet words()}
    <g use:tip={`${name}\n${mute ? '' : ofHere(t('flowp.tip.produced', { v: sized(l) }))}${again(l.id)}`}>
      {#if chosen === l.id}<rect class="box on" x={x.t0 - 6} y={l.c - 16} width={x.t1 - x.t0} height="34" rx="8" />{/if}
      <text class="b" x={x.t0} y={l.c - 2}>{fit(name, x.t1 - x.t0 - 12)}</text>
      <text class="m" x={x.t0} y={l.c + 14}>{part(l)}</text>
    </g>
  {/snippet}
  {#if l.rest}
    <a href={links.topics} data-testid="flow-rest">{@render words()}</a>
  {:else}
    <DrawPick label={name} pressed={chosen === l.id} zoom={zoomAt(l.id, x.t1 - 6, l.c - 16)} onpick={() => onpick({ kind: l.node?.kind === 'topic' ? 'topic' : 'family', name: l.name })} data-testid="flow-topic">{@render words()}</DrawPick>
  {/if}
{/each}

{#each f.racks as r (r.id)}
  <rect class="box" x={x.r0} y={r.y} width={x.r1 - x.r0} height={r.h} rx="10" />
  {@const total = rackTip(r.name)}
  {#snippet title()}
    <g use:tip={total ? `${total}${again(r.id)}` : r.name ? `${r.name}${again(r.id)}` : ''}>
      {#if r.name}<rect class="hit" x={x.r0 + 2} y={r.y + 1} width={x.r1 - x.r0 - 4} height={HEAD - 2} rx="8" class:on={chosen === r.id} />{/if}
      <Pic name="rack" x={x.r0 + 10} y={r.y + 7} size={16} />
      <text class="b" x={x.r0 + 32} y={r.y + 19}>{r.name || t('flowp.broker.noRack')}</text>
    </g>
  {/snippet}
  {#if r.name}
    <DrawPick label={t('flowp.broker.rack', { name: r.name })} pressed={chosen === r.id} zoom={zoomAt(r.id, x.r1 - 14, r.y + 14)} onpick={() => onpick({ kind: 'rack', name: r.name })} data-testid="flow-rack">{@render title()}</DrawPick>
  {:else}{@render title()}{/if}
  {#if r.median !== null && !mute}
    {#if f.standing}
      <line class="median" x1={x.r0 + 12} x2={x.r1 - 12} y1={r.median} y2={r.median} />
    {:else}
      <line class="median" x1={r.median} x2={r.median} y1={r.y + HEAD - 2} y2={r.y + r.h - 6} />
    {/if}
  {/if}
  {@const numbers = numbersOf(r)}
  {#each r.bars as b (b.load.id)}
    {@const id = `b:${b.load.id}`}
    {@const on = chosen === id}
    {@const down = b.state === 'down'}
    {@const marked = b.load.uneven}
    <DrawPick label={brokerName(b)} pressed={on} zoom={zoomAt(id, f.standing ? b.at : x.r0 + 14, f.standing ? r.y + 30 : b.at)} onpick={() => onpick({ kind: 'broker', name: String(b.load.id) })} data-testid="flow-broker">
      <g use:tip={barTip(b) + again(id)}>
        {#if f.standing}
          {@const left = b.at - r.thick / 2}
          <rect class="hit" x={left - 2} y={r.y + 21} width={r.thick + 4} height={r.h - 24} rx="4" class:on />
          {#if down}
            <rect x={left} y={r.base - 40} width={r.thick} height="40" rx="2.5" fill="url(#gd-stuck)" />
          {:else if b.state === 'empty'}
            <path class="bare" d={`M${left} ${r.base}h${r.thick}`} />
          {/if}
          {#each b.segments as s (s.kind)}
            <rect x={left} y={s.from} width={r.thick} height={Math.max(1, s.length - 1)} rx="2.5" fill={paint(s.kind)} />
          {/each}
          {#if b.load.id === f.most}
            <text class="b" x={b.at} y={b.segments[2].from - 5} font-size="12" text-anchor="middle">{figure(b.total, b.load.rate_partial)}</text>
          {/if}
          {#if numbers.has(b.load.id)}<text class={down ? 'b bad' : marked ? 'b warn' : b.load.id === f.most ? 'b' : 'm'} x={b.at} y={r.base + 15} font-size="12" text-anchor="middle">{b.load.id}</text>{/if}
        {:else}
          {@const bx = x.r0 + 100}
          <rect class="hit" x={x.r0 + 8} y={b.at - r.thick / 2 - 3} width={x.r1 - x.r0 - 16} height={r.thick + 6} rx="4" class:on />
          <text class={down ? 'b bad' : marked ? 'b' : ''} x={bx - 10} y={b.at + 4.5} text-anchor="end">{brokerName(b)}</text>
          {#if b.state === 'empty'}
            <path class="bare" d={`M${bx} ${b.at - r.thick / 2}v${r.thick}`} />
            <text class="m over" x={bx + 8} y={b.at + 4.5}>{t('flowp.broker.empty')}</text>
          {:else if down}
            <rect x={bx} y={b.at - r.thick / 2} width={Math.max(120, (r.median ?? 0) - bx)} height={r.thick} rx="3" fill="url(#gd-stuck)" />
            <text class="b bad over" x={bx + 12} y={b.at + 4.5}>{t('flowp.broker.down')}</text>
          {:else}
            {#each b.segments as s (s.kind)}
              <rect x={s.from} y={b.at - r.thick / 2} width={Math.max(1, s.length - 1)} height={r.thick} rx="3" fill={paint(s.kind)} />
            {/each}
            <text class={marked ? 'b warn' : 'm'} x={x.r1 - 12} y={b.at + 4.5} text-anchor="end">{figure(b.total, b.load.rate_partial)}</text>
          {/if}
        {/if}
      </g>
    </DrawPick>
  {/each}
{/each}

{#each f.groups as l (l.id)}
  {@const name = groupName(l)}
  {@const said = copies(l)}
  {#snippet words()}
    <g use:tip={`${name}\n${mute ? '' : ofHere(t('flowp.tip.read', { v: sized(l) }))}${again(l.id)}`}>
      {#if chosen === l.id}<rect class="box on" x={x.g0 + 8} y={l.c - 16} width={x.g1 - x.g0 - 6} height="34" rx="8" />{/if}
      <text class="b" x={x.g0 + 14} y={l.c - 2}>{fit(name, x.g1 - x.g0 - 14)}</text>
      <text class={said.bad ? 'bad' : 'm'} x={x.g0 + 14} y={l.c + 14}>{fit(said.words, x.g1 - x.g0 - 14, false)}</text>
    </g>
  {/snippet}
  {#if l.rest}
    <a href={links.groups} data-testid="flow-rest">{@render words()}</a>
  {:else}
    <DrawPick label={name} pressed={chosen === l.id} zoom={zoomAt(l.id, x.g1 + 2, l.c - 16)} onpick={() => onpick({ kind: l.node?.kind === 'group_family' ? 'group_family' : 'group', name: l.name })} data-testid="flow-group">{@render words()}</DrawPick>
  {/if}
{/each}
</g>

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.on {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .median {
    stroke: var(--text);
    stroke-width: 1.3;
    stroke-dasharray: 2 3;
  }
  .bare {
    stroke: var(--disk);
    stroke-width: 1.4;
  }
  /* Words on the hatching and on the line of the median keep a margin of paper. */
  .over {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 5;
  }
  .run {
    fill: none;
    stroke: var(--surface);
    stroke-dasharray: 2 14;
    stroke-linecap: round;
    opacity: 0.4;
    pointer-events: none;
    animation: run 1s linear infinite;
  }
  @keyframes run {
    to {
      stroke-dashoffset: -16;
    }
  }
  a {
    cursor: pointer;
  }
  /* A finger finds the head of a rack: 40 px of it, over the air above its first broker. */
  @media (pointer: coarse) {
    :global([data-testid='flow-rack']) .hit {
      height: 40px;
    }
  }
</style>
