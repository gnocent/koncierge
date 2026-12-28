<script lang="ts">
  // The drawing of the axes Family and Topic: producers, topics, ribbons, consumer groups and their lag. The places are those of `frame.ts`.
  import { nextSaid, type Next } from '../../lib/again.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import Strip from '../../components/group/draw/Strip.svelte';
  import type { Flow } from '../../lib/api/flow';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { copiesWords, dashSeconds, MAX_ANIMATED } from '../../lib/flow';
  import { agePaint, link } from '../../lib/groupDraw';
  import { count, kilo, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { thenBytes } from '../../lib/volume';
  import type { Mark } from '../../lib/flowcompare';
  import type { Lu } from './address';
  import type { Marks } from './compare';
  import { heldAges, NARROW, type Frame, type GroupBox, type Ribbon, type TopicBox } from './frame';
  import { floorRate } from './issues';
  import { idOf, REST_GROUPS, groupPaint } from './model';
  import { lagColumns } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';

  let {
    f,
    flow,
    crowd,
    period,
    chosen,
    open,
    lit,
    mute,
    moving,
    links,
    marks,
    onpick,
  }: {
    f: Frame;
    flow: Flow;
    /** The consumer groups are gathered by family. */
    crowd: boolean;
    /** The period of the foot, in words. */
    period: string;
    /** The id of the line that is chosen. */
    chosen: string | null;
    /** The chosen thing that a second click shows alone. */
    open: (Next & { id: string }) | null;
    /** The ids of the topics named upstream of the chosen consumer group. */
    lit: string[];
    mute: boolean;
    moving: boolean;
    /** What changed since the date compared with. */
    marks: Marks;
    /** Where the folded lines lead. */
    links: { topics: string; unread: string; groups: string };
    onpick: (lu: Lu) => void;
  } = $props();

  /** Dashes would wash out a thinner ribbon. */
  const MIN_LATE = 4;
  const x = $derived(f.x);
  const short = $derived(f.w < NARROW);
  const producersOfBlock = $derived.by(() => {
    const p = flow.producers?.find((n) => n.id === `p:${flow.scope?.[0]?.id}`);
    return !p || p.uncounted ? null : p.count;
  });

  const big = (v: number) => (v >= 1e4 ? kilo(v) : per(v));
  const speed = (v: number, partial = false) => (mute ? '—' : (floorRate(v, partial, (x) => t('flowp.top.rate', { v: big(x) })) ?? '—'));
  /** For the bubbles: the messages, then the bytes. */
  const sized = (l: { rate: number; partial: boolean; bytes?: number; bytesFloor?: boolean }) => (mute ? '—' : thenBytes(speed(l.rate, l.partial), l.bytes, l.bytesFloor));
  const fit = (s: string, wide: number, size = 13, bold = true) => fitMiddle(s, wide, `${bold ? '600 ' : ''}${size}px sans-serif`);
  const wideOf = (s: string, size = 13) => textWidth(s, `${size}px sans-serif`);

  // ── the topics
  const topicName = (b: TopicBox) => (b.line.kind === 'rest' ? tn('flowp.line.restTopics', b.line.count, { n: count(b.line.count) }) : b.line.kind === 'unread' ? tn('flowp.line.noReaderTopics', b.line.count, { n: count(b.line.count) }) : b.line.name);
  /** What a family or a fold holds, after its rate. */
  function held(b: TopicBox): string {
    const l = b.line;
    if (l.kind === 'unread' || (l.kind !== 'rest' && l.count < 2)) return '';
    const topics = l.kind === 'rest' ? '' : tn('flowp.line.topics', l.count, { n: count(l.count) });
    const silent = l.noReader && !short ? t(crowd ? 'flowp.line.andNoReader' : 'flowp.line.ofWhichNoReader', { n: count(l.noReader) }) : '';
    // Said whole or not at all on a line of one family: the column has the rate first.
    const both = [topics, silent].filter(Boolean).join(', ');
    return !crowd && silent && wideOf(`${speed(l.rate, l.partial)}, ${both}`) > x.t1 - x.t0 - 44 ? topics : both;
  }
  const again = (id: string) => (open?.id === id ? nextSaid(open) : '');
  const zoomAt = (id: string, x: number, y: number) => (open?.id === id ? { x, y, name: open.name, open: open.open } : undefined);
  const topicHref = (b: TopicBox) => (b.line.kind === 'rest' ? links.topics : b.line.kind === 'unread' ? links.unread : null);
  const luOfTopic = (b: TopicBox): Lu => ({ kind: b.line.kind === 'family' ? 'family' : 'topic', name: b.line.name });
  const makers = (b: TopicBox) => (b.line.makers === null ? '—' : crowd ? count(b.line.makers) : short ? t('flowp.line.producersShort', { n: count(b.line.makers) }) : tn('flowp.line.producers', b.line.makers, { n: count(b.line.makers) }));
  const topicTip = (b: TopicBox) => [topicName(b), mute ? '' : t('flowp.tip.produced', { v: sized(b.line) }), held(b), b.stub ? t('flowp.line.noReader') : '', b.line.node?.never_written ? t('flowp.of.neverWritten') : '', again(b.line.id)].filter(Boolean).join('\n');

  // ── the consumer groups
  const groupName = (g: GroupBox) => (g.line.id === REST_GROUPS ? tn('flowp.line.restGroups', g.line.count, { n: count(g.line.count) }) : g.line.name);
  function groupWords(g: GroupBox): string {
    const l = g.line;
    if (l.id === REST_GROUPS) {
      // The late are readings: a consumer group of the fold may have several.
      const state = l.late ? tn('flowp.line.lateReads', l.late, { n: count(l.late) }) : l.unjudged ? t('flowp.line.unmeasured') : l.stoppedGroups || mute ? '' : t('flowp.line.restUpToDate');
      return [state, l.stoppedGroups ? tn('flowp.line.restStopped', l.stoppedGroups, { n: count(l.stoppedGroups) }) : ''].filter(Boolean).join(', ');
    }
    if (crowd) return tn('flowp.top.groups', l.count, { n: count(l.count) });
    const n = l.node;
    // `tn` would write the count itself: the figure here is the short one.
    const unread = !n || n.lag === undefined || n.lag_unknown ? '' : t(n.lag === 1 ? 'flowp.line.unread.one' : 'flowp.line.unread.other', { n: kilo(n.lag) });
    if (l.tone === 'stopped') return [t('flowp.line.stopped'), unread].filter(Boolean).join(', ');
    const reads = l.unknown ? (l.unjudged ? '' : t('flowp.line.unmeasured')) : t('flowp.line.reads', { v: speed(l.rate, l.partial) });
    // The unread count is what matters on a late line: the rate gives way to it.
    const both = [reads, unread].filter(Boolean).join(', ');
    if (l.late) return unread && (short || wideOf(both) > x.g1 - x.g0 - 34) ? unread : both;
    if (l.unjudged) return [reads, unread, t('flowp.line.unmeasured')].filter(Boolean).join(', ');
    return [reads, short || !groupPaint(l.tone, crowd, mute).fresh ? '' : t('flowp.line.upToDate')].filter(Boolean).join(', ');
  }
  const groupTip = (g: GroupBox) => [groupName(g), mute || g.line.unknown ? '' : t('flowp.tip.read', { v: sized(g.line) }), again(g.line.id)].filter(Boolean).join('\n');
  const inked = (g: GroupBox) => (g.line.id === REST_GROUPS || crowd ? 'm' : g.line.tone === 'stopped' || g.line.tone === 'bad' ? 'bad' : g.line.tone === 'warn' ? 'warn' : 'm');
  const barPaint = (g: GroupBox) => groupPaint(g.line.tone, crowd, mute).bar;
  const luOfGroup = (g: GroupBox): Lu => ({ kind: g.line.kind === 'group_family' ? 'group_family' : 'group', name: g.line.name });
  const kept = (id: string) => heldAges(flow.behind_series?.[id]?.cells, flow.series_step ?? 1);
  const ages = (id: string) => kept(id)?.map((s) => agePaint(s));
  /** The date and the age under the pointer, over the bar of a consumer group. */
  const aged = (id: string, x0: number, x1: number) => {
    const cells = kept(id) ?? [];
    return lagColumns(x0, x1, (flow.series_from ?? 0) * 1000, (flow.series_step ?? 0) * 1000 * cells.length, cells);
  };
  // Said once for the column when no consumer group of the drawing has a measure.
  const unmeasured = $derived(!crowd && !f.groups.some((g) => g.line.id !== REST_GROUPS && ages(g.line.id)));

  // ── the ribbons: the up to date under the others
  const drawn = $derived([...f.ribbons].sort((a, b) => Number(a.parts.some((p) => p.tone !== 'ok')) - Number(b.parts.some((p) => p.tone !== 'ok'))));
  const running = $derived(moving ? [...f.ribbons].filter((r) => r.w >= 6 && !r.link.stopped).sort((a, b) => b.link.rate - a.link.rate).slice(0, MAX_ANIMATED) : []);
  const nameAt = $derived(new Map([...f.topics.map((b) => [b.line.id, topicName(b)] as const), ...f.groups.map((g) => [g.line.id, groupName(g)] as const)]));
  function ribbonTip({ link: l }: Ribbon): string {
    return [
      `${nameAt.get(l.source)} → ${nameAt.get(l.target)}`,
      mute ? '' : t('flowp.tip.read', { v: thenBytes(`${l.approx ? '≈ ' : ''}${speed(l.rate)}`, l.bytes, l.bytesFloor) }),
      l.lag ? t('flowp.tip.unread', { n: kilo(l.lag) }) : '',
      l.age !== null && (l.parts.bad || l.parts.warn || l.stopped) ? t('flowp.tip.age', { age: span(l.age) }) : '',
      l.never ? t('flowp.tip.never') : l.eta !== null ? t('flowp.tip.eta', { time: span(l.eta / 1000) }) : '',
      copiesWords(l.copies),
      !l.pairs && !l.stopped ? t('flowp.line.unmeasured') : '',
    ].filter(Boolean).join('\n');
  }
  function pickRibbon(r: Ribbon) {
    const g = f.groups.find((b) => b.line.id === r.link.target);
    if (g && g.line.id !== REST_GROUPS) onpick(luOfGroup(g));
  }
  const fill = (tone: string) => (mute ? 'url(#fl-mute)' : tone === 'stopped' ? 'url(#gd-stuck)' : tone === 'unknown' ? 'url(#fl-mute)' : `url(#fl-${tone})`);
  const center = (r: Ribbon) => {
    const m = (x.t1 + x.g0) / 2;
    return `M${x.t1} ${r.y0 + r.w / 2}C${m} ${r.y0 + r.w / 2} ${m} ${r.y1 + r.w / 2} ${x.g0} ${r.y1 + r.w / 2}`;
  };
  // Written this way for the guard of the identifiers.
  const uncounted = { testid: 'flow-uncounted' };
</script>

<!-- A mark of the comparison: a pill ending at `end`. -->
{#snippet pill(m: Mark, end: number, cy: number, id: string)}
  {@const wide = textWidth(m.text, '600 13px sans-serif') + 12}
  <g class="mark {m.kind}" data-testid={id}>
    <rect x={end - wide} y={cy - 9} width={wide} height="18" rx="9" />
    <text x={end - wide / 2} y={cy + 4} text-anchor="middle">{m.text}</text>
  </g>
{/snippet}

<!-- One group around the whole: the compiler then knows that everything here, the links included, is SVG. -->
<g>
<!-- the heads -->
<text class="m" x="14" y="22">{t('flowp.head.producers')}</text>
<text class="m" x={x.t0} y="22">{crowd || f.topics.some((b) => b.line.kind === 'family') ? t('flowp.head.topicsByFamily') : t('flowp.head.topics')}</text>
{#if crowd}<text class="m" x={x.t1 - 9} y="22" text-anchor="end">msg/s</text>{/if}
<text class="m" x={x.g0} y="22">{t('flowp.head.groups')}</text>
<text class="m" x={x.d0} y="22">{crowd ? t('flowp.of.lateReads') : t('flowp.head.lag', { period })}</text>

{#if unmeasured && f.groups.length}<text class="m" x={x.d0} y={f.groups[0].c - 2}>{t('flowp.line.unmeasured')}</text>{/if}

<!-- the ribbons -->
{#each drawn as r (`${r.link.source} ${r.link.target}`)}
  <!-- The keyboard chooses a consumer group on its line. -->
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <g class="ribbon" data-anchor="lectures" data-to={r.link.target} use:tip={ribbonTip(r)} onclick={() => pickRibbon(r)}>
    {#each r.parts as p (p.tone)}
      <!-- A reading in trouble keeps a width that shows, however little it reads. -->
      {@const wide = p.tone === 'ok' || p.tone === 'unknown' ? p.w : Math.max(p.w, MIN_LATE)}
      <path d={link(x.t1, p.y0 - (wide - p.w) / 2, x.g0, p.y1 - (wide - p.w) / 2, wide, wide)} fill={fill(p.tone)} />
    {/each}
  </g>
{/each}
{#each running as r (`${r.link.source} ${r.link.target}`)}
  <path class="run" d={center(r)} stroke-width={Math.min(3, Math.max(1, r.w / 2))} style:animation-duration="{dashSeconds(r.link.rate)}s" />
{/each}
{#each f.ribbons as r (`${r.link.source} ${r.link.target}`)}
  {@const m = marks.ribbons.get(`${r.link.source}|${r.link.target}`)}
  {#if m}{@render pill(m, (x.t1 + x.g0) / 2 + 30, (r.y0 + r.y1 + r.w) / 2, `flow-mark-pair-${r.link.source}>${r.link.target}`)}{/if}
{/each}

<!-- the producers, the topics -->
{#if f.block}
  <rect class="source" x={x.p1 + 5} y={f.block.y} width="7" height={f.block.h} rx="3" />
  <text class="b" x={x.p1 - 4} y={f.block.y + f.block.h / 2 - 2} font-size="15" text-anchor="end">{count(producersOfBlock)}</text>
  <text class="m" x={x.p1 - 4} y={f.block.y + f.block.h / 2 + 15} text-anchor="end">{t('flowp.head.producers')}</text>
{/if}
{#each f.topics as b, i (b.line.id)}
  {@const h = b.h}
  {@const two = h >= 35 && (!crowd || b.line.kind === 'rest')}
  {@const size = h < 20 ? 12 : 13}
  {@const name = topicName(b)}
  {@const href = topicHref(b)}
  {@const said = crowd ? (mute ? '—' : (floorRate(b.line.rate, b.line.partial, big) ?? '—')) : speed(b.line.rate, b.line.partial)}
  {@const on = chosen === b.line.id}
  {#if f.block}
    {@const top = f.block.y + f.topics.slice(0, i).reduce((a, v) => a + v.w, 0)}
    <path d={link(x.p1 + 12, top, x.t0, b.c - b.w / 2, b.w, b.w)} fill={fill('in')} />
  {:else if b.line.kind !== 'unread'}
    {@const bar = Math.max(b.w, 10)}
    <path d={link(x.p1 + 12, b.c - b.w / 2, x.t0, b.c - b.w / 2, b.w, b.w)} fill={fill('in')} />
    <rect class="source" x={x.p1 + 5} y={b.c - bar / 2} width="7" height={bar} rx="3" />
    <g data-anchor="topics" use:tip={b.line.makers === null ? t(flow.live ? 'flowp.of.producersUnknown' : 'flowp.of.producersPast') : ''} data-testid={b.line.makers === null ? uncounted.testid : undefined}>
      <text class:m={b.line.makers === null} x={x.p1 - 2} y={b.c + 4.5} text-anchor="end">{makers(b)}</text>
    </g>
  {/if}
  {#snippet body()}
    <g use:tip={topicTip(b)}>
      <rect class="box" class:lit={lit.includes(b.line.id)} class:on class:bad={!crowd && b.line.bad > 0} class:warn={!crowd && !b.line.bad && b.line.late > 0} x={x.t0} y={b.y} width={x.t1 - x.t0} height={h} rx={Math.min(8, h / 3)} />
      <Pic name={(b.line.kind === 'topic' || b.line.kind === 'family') && b.line.count < 2 ? 'messages' : 'folder'} x={x.t0 + 8} y={b.c - (size + 4) / 2} size={size + 4} />
      {#if two}
        <text class="b" x={x.t0 + 34} y={b.c - 3}>{fit(name, x.t1 - x.t0 - 44)}</text>
        <text class="m" x={x.t0 + 34} y={b.c + 13}>{fit([speed(b.line.rate, b.line.partial), held(b)].filter(Boolean).join(', '), x.t1 - x.t0 - 44, 13, false)}</text>
      {:else}
        {@const mid = crowd && b.line.kind !== 'topic' ? held(b) : ''}
        <text class="b" x={x.t0 + 30} y={b.c + size * 0.35} font-size={size}>{fit(name, mid ? (short ? 122 : 128) : x.t1 - x.t0 - 48 - wideOf(said, size), size)}</text>
        {#if mid}<text class="m" x={x.t0 + 162} y={b.c + size * 0.35}>{fit(mid, x.t1 - x.t0 - 180 - wideOf(said, size), 13, false)}</text>{/if}
        <text class="m" x={x.t1 - 9} y={b.c + size * 0.35} font-size={size} text-anchor="end">{said}</text>
      {/if}
    </g>
  {/snippet}
  {#if href}
    <a {href} data-testid="flow-rest">{@render body()}</a>
  {:else}
    <DrawPick label={name} pressed={on} zoom={zoomAt(b.line.id, x.t1, b.y + 7)} onpick={() => onpick(luOfTopic(b))} data-testid="flow-topic" data-anchor="topics" data-objet={name}>{@render body()}</DrawPick>
  {/if}
  {@const changed = marks.lines.get(b.line.id)}
  {#if changed}{@render pill(changed, x.t1 - 8, b.y, `flow-mark-${b.line.id}`)}{/if}
  {#if b.stub}
    <g data-testid="flow-noreader" data-anchor="orphelins" use:tip={t('flowp.line.noReader')}>
      <path class="dead" d={`M${x.t1 + 1} ${b.c}h26`} stroke-dasharray="4 3" />
      <path class="dead end" d={`M${x.t1 + 28} ${b.c - 6}v12`} />
    </g>
  {/if}
{/each}

<!-- the consumer groups and their lag -->
{#each f.groups as g (g.line.id)}
  {@const rest = g.line.id === REST_GROUPS}
  {@const on = chosen === g.line.id}
  {@const tx = x.g0 + 34}
  {@const name = groupName(g)}
  {@const rate = crowd && !rest ? (g.line.unknown ? t('flowp.line.unmeasured') : speed(g.line.rate, g.line.partial)) : ''}
  <rect x={x.g0} y={g.c - g.bar / 2} width="7" height={g.bar} rx="3" fill={barPaint(g)} />
  {#snippet words()}
    <!-- One group around the whole: the compiler then knows that it draws SVG. -->
    <g use:tip={groupTip(g)}>
    {#if on}<rect class="box on" x={x.g0 + 9} y={g.c - 17} width={x.g1 - x.g0 - 6} height="35" rx="8" />{/if}
    <Pic name={g.line.kind === 'group' ? 'people' : 'folder'} x={x.g0 + 12} y={g.c - 9} size={18} />
    <text x={tx} y={g.c - 2}><tspan class="b">{fit(name, x.g1 - tx - (rate ? wideOf(rate) + 10 : 0))}</tspan>{#if rate}<tspan class="m" dx="8">{rate}</tspan>{/if}</text>
    <text class={inked(g)} x={tx} y={g.c + 14}>{fit(groupWords(g), x.g1 - tx, 13, false)}</text>
    </g>
  {/snippet}
  {#if rest}
    <a href={links.groups} data-testid="flow-rest">{@render words()}</a>
  {:else}
    <DrawPick label={name} pressed={on} zoom={zoomAt(g.line.id, x.g1 + 3, g.c - 17)} onpick={() => onpick(luOfGroup(g))} data-testid="flow-group" data-anchor="groupes" data-objet={name}>{@render words()}</DrawPick>
  {/if}
  {@const changed = marks.lines.get(g.line.id)}
  {#if changed}{@render pill(changed, x.g1, g.c - 13, `flow-mark-${g.line.id}`)}{/if}
  {#if crowd}
    {@const wide = x.d1 - x.d0}
    <rect x={x.d0} y={g.c - 13} width={wide} height="13" rx="4" fill={g.line.unjudged ? 'url(#gd-missing)' : fill('ok')} />
    {#if g.line.late}<rect x={x.d0} y={g.c - 13} width={(wide * g.line.late) / (g.line.pairs || 1)} height="13" rx="4" fill="url(#fl-late)" />{/if}
    <text x={x.d0} y={g.c + 15}><tspan class="b" class:bad={g.line.late > 0}>{count(g.line.late)}</tspan><tspan class="m">{t('flowp.of.ofTotal', { n: '', total: count(g.line.pairs) })}{g.line.unjudged ? ` · ${t('flowp.line.unmeasured')}` : ''}</tspan></text>
  {:else if !rest}
    {@const paints = ages(g.line.id)}
    {#if paints}<g data-anchor="groupes" data-objet={name} use:reading={aged(g.line.id, x.d0, x.d1)}><Strip {paints} x0={x.d0} x1={x.d1} y={g.c - 13} h={13} /></g>{:else if !unmeasured}<text class="m" x={x.d0} y={g.c - 2}>{t('flowp.line.unmeasured')}</text>{/if}
    {#if (g.line.late || g.line.tone === 'stopped') && g.line.age !== null}
      <text class="b {g.line.tone === 'warn' ? 'warn' : 'bad'}" x={x.d1} y={g.c + 15} text-anchor="end">{span(g.line.age)}</text>
    {/if}
  {/if}
{/each}
</g>

<style>
  .box {
    fill: url(#fl-soft);
    stroke: var(--border-strong);
  }
  .box.bad {
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .box.warn {
    stroke: var(--warn);
    stroke-width: 1.4;
  }
  .box.lit {
    stroke: var(--accent);
    stroke-width: 2.4;
    stroke-dasharray: 6 3;
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .mark {
    pointer-events: none;
    font-size: var(--t2);
    font-weight: 600;
  }
  .mark rect {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 1.4;
  }
  /* The words of a consumer group: two spans of one text. */
  tspan.b {
    font-weight: 600;
  }
  tspan.m {
    fill: var(--muted);
  }
  .source {
    fill: var(--series-1);
    opacity: 0.75;
  }
  .dead {
    fill: none;
    stroke: var(--disk);
    stroke-width: 2;
  }
  .dead.end {
    stroke-width: 2.4;
    stroke-linecap: round;
  }
  .ribbon {
    cursor: pointer;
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
</style>
