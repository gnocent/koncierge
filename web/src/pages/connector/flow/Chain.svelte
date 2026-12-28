<script lang="ts">
  // A sink on one topic: who writes, where each reader stands in what the topic keeps, who reads it, and the system it writes to.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Connector } from '../../../lib/api/ecosystem';
  import { outsideOf } from '../../../lib/connectSay';
  import { count, date, kilo, span } from '../../../lib/groupSay';
  import { bytes } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { blocked, laneOf, unsent } from './facts';
  import { ageSaid, foldSaid, nothingLines } from './say';
  import { axisMarks, chainFrame, OTHERS_SHOWN, type Box } from './frame';
  import { textWidth } from '../../../lib/fitText';
  import { dashed, fit, heads, legend, nobody, paints, outer, plain, reader, ribbon, speed, stop, SYSTEM_PICTO, writers, type Sign } from './Parts.svelte';
  import { delaySaid, foldReaders, rowsOf, type Row } from './table';

  let { connector: c, picked, onpick }: { connector: Connector; picked?: string; onpick: (topic: string) => void } = $props();
  const words = { t, tn };
  /** Seconds: what the dates are reckoned from. */
  const at = $derived(c.at / 1000);

  const flow = $derived(c.flows![0]);
  const rows = $derived(rowsOf(c));
  const own = $derived(rows[0]);
  const others = $derived(rows.slice(1).filter((r) => r.group !== null));
  /** The readers were had: without them, nothing says that nobody else reads. */
  const listed = $derived(flow.readers_total !== undefined);
  const total = $derived(Math.max(others.length, (flow.readers_total ?? 0) - (flow.readers?.some((r) => r.own) ? 1 : 0)));
  const partial = $derived(!!flow.readers_partial);
  const shown = $derived(foldReaders(others, OTHERS_SHOWN, total, partial));
  const late = $derived(rows.filter((r) => delaySaid(r) === 'late').length);
  /** Every reader is there and judged: only then is the count of the late ones the whole of it. */
  const complete = $derived(listed && !unsent(flow) && rows.every((r) => ['late', 'upToDate'].includes(delaySaid(r))));
  const made = $derived(own.produced);
  const retention = $derived(flow.retention_ms ?? own.loss?.retention_ms);
  const members = (r: Row) => flow.readers?.find((x) => x.group === r.group)?.members ?? (r.own ? c.sink?.members : undefined);
  const failed = $derived(c.state === 'FAILED' || c.tasks.some((x) => x.state === 'FAILED'));
  const running = $derived(c.tasks.filter((x) => x.state === 'RUNNING').length);
  const system = $derived(outsideOf(c.outside, { t }) ?? t('csay.system.other'));
  const sub = $derived([
    flow.partitions === undefined ? t('cflow.draw.partitionsUnread') : tn('cflow.fig.partitions', flow.partitions),
    flow.compacted ? t('cflow.draw.isCompacted') : retention === undefined ? t('cflow.draw.retentionUnread') : retention < 0 ? t('cflow.draw.keptAll') : t('cflow.draw.keptFor', { age: span(retention / 1000) }),
  ].join(', '));
  const extra = (r: Row) => {
    if (r.own) return failed && blocked(r) ? tn('cflow.draw.tasksIdle', c.tasks.length) : tn('cflow.draw.running', running);
    const n = members(r);
    return n === undefined ? undefined : tn('cflow.draw.members', n);
  };
  const signs = $derived<Sign[]>([
    { kind: 'ribbon', tint: 'produced', text: t('cflow.draw.sign.produced') },
    { kind: 'ribbon', tint: 'read', text: t('cflow.draw.sign.read') },
    ...(rows.some((r) => laneOf(r, retention).state === 'waiting') ? [{ kind: 'waits' as const, text: t('cflow.draw.sign.waits') }] : []),
    ...(rows.some(blocked) ? [{ kind: 'stop' as const, text: t('cflow.draw.sign.stop') }] : []),
    ...(rows.some((r) => laneOf(r, retention).state === 'unknown') ? [{ kind: 'unknown' as const, text: t('cflow.draw.sign.unknown') }] : []),
    { kind: 'words', text: t('cflow.draw.sign.thick') },
  ]);
  /** The thickness of a ribbon: its share of what is produced. */
  const thick = (rate: number | null, tall: number) => (rate === 0 ? 0 : rate === null || !made ? 6 : 40 * tall * Math.min(1, rate / made));
  const family = () => (typeof document === 'undefined' ? 'sans-serif' : getComputedStyle(document.body).fontFamily);
</script>

<DrawBox label={t('cflow.question')} minW={835} minH={468}>
  {#snippet children(width, height)}
    <DrawDefs />
    {@render paints()}
    {@const f = chainFrame(width, height, total)}
    {@const tall = Math.min(1.5, height / 568)}
    {@const mid = f.topic.y + f.topic.h / 2}
    {@render heads([[f.writers.x, t('cflow.draw.head.writers')], [f.topic.x, t('cflow.draw.head.stands')], [f.readers[0].x, complete ? t('cflow.draw.head.readersLate', { late: count(late), total: count(total + 1) }) : late ? t('cflow.draw.headLate', { late: count(late) }) : t('cflow.draw.head.readers')], [f.outer.x, t('cflow.draw.head.writes')]])}
    {#if made === null}{@render dashed(f.writers.x + f.writers.w + 4, f.topic.x - 4, mid)}
    {:else}{@render ribbon(f.writers.x + f.writers.w - 1, f.topic.x, mid, made ? 40 * tall : 0, 'produced')}{/if}
    {@render writers(f.writers, c.producers, made)}

    <DrawPick label={flow.topic} pressed={picked === flow.topic} onpick={() => onpick(flow.topic)} data-testid="connector-flow-node">
      {@render plain(f.topic, undefined, picked === flow.topic, 'url(#gd-body)')}
      <DrawPicto name="messages" x={f.topic.x + 14} y={f.topic.y + 12} size={28} />
      <text class="b" x={f.topic.x + 52} y={f.topic.y + 25} font-size="15">{fit(flow.topic, f.topic.w - 62, 15, true)}</text>
      <text class="m" x={f.topic.x + 52} y={f.topic.y + 44}>{fit(sub, f.topic.w - 58)}</text>
    </DrawPick>

    {#each f.lanes as lane, i (i)}
      {@const r = i ? shown.shown[i - 1] : own}
      {#if r}{@render stands(lane, r, i)}{/if}
    {/each}

    {#each f.readers as box, i (i)}
      {@const r = i ? shown.shown[i - 1] : own}
      {#if r}
        {@const y = f.lanes[i].y + f.lanes[i].h / 2 - (i ? 0 : 8)}
        {@const x0 = f.topic.x + f.topic.w}
        {#if r.read === null}{@render dashed(x0 + 4, box.x - 4, y)}
        {:else if blocked(r)}{@render stop(x0, box.x - 2, y, 'var(--bad)')}
        {:else}{@render ribbon(x0 - 1, box.x, y, thick(r.read, tall), laneOf(r, retention).state === 'waiting' ? 'bad' : 'read')}{/if}
        {#if r.own}{@render reader(box, r, c.name, made, extra(r), members(r))}
        {:else}
          <DrawPick label={r.group!} pressed={picked === `group:${r.group}`} onpick={() => onpick(`group:${r.group}`)} data-testid="connector-flow-reader">
            <g>
              {@render reader(box, r, r.group!, made, extra(r), members(r))}
              {#if picked === `group:${r.group}`}<rect x={box.x + 4} y={box.y + 4} width={box.w - 8} height={box.h - 8} rx="9" fill="none" stroke="var(--accent)" stroke-width="2" />{/if}
            </g>
          </DrawPick>
        {/if}
        {#if r.own}
          {@const to = box.x + box.w}
                    {#if r.read === null}{@render dashed(to + 4, f.outer.x - 4, y)}
          {:else if blocked(r)}{@render stop(to, f.outer.x - 2, y, 'var(--disk)')}
          {:else}{@render ribbon(to - 1, f.outer.x, y, thick(r.read, tall), 'plain')}{/if}
          {@render outer(f.outer, SYSTEM_PICTO[c.outside?.system ?? 'other'], system, c.outside?.place,
            r.read === null ? [t('cflow.draw.whatItReceives'), t('cflow.draw.notKnown')] : blocked(r) ? nothingLines(c, r, words) : [`≈ ${speed(r.read)}`],
            blocked(r))}
        {/if}
      {/if}
    {/each}
    {#if f.alone}{@render nobody(f.alone, listed && !partial ? t('cflow.draw.nobodyElse') : t('cflow.draw.readersUnread'), listed && !partial ? [t('cflow.draw.noOtherGroup'), t('cflow.draw.noOtherGroup2')] : [])}{/if}
    {#if f.fold}
      <text class="m" x={f.fold.x + f.fold.w / 2} y={f.fold.y + 15} text-anchor="middle">{foldSaid(shown, words)}</text>
    {/if}

    {#if retention !== undefined && retention > 0}
      {@const erased = t('cflow.draw.erasedBefore', { date: date(at - retention / 1000) })}
      <!-- On the narrowest card the two words of the axis do not fit under the lanes: the axis takes the box of the topic. -->
      {@const wide = textWidth(erased, `12px ${family()}`) + textWidth(t('cflow.draw.now'), `600 12px ${family()}`) + 10 > f.lanes[0].w}
      {@const x = wide ? f.topic.x + 7 : f.lanes[0].x}
      {@const w = wide ? f.topic.w - 14 : f.lanes[0].w}
      <path d={`M${x} ${f.axis}H${x + w}`} stroke="var(--border-strong)" />
      {#each axisMarks(retention) as mark (mark)}<path d={`M${x + w * mark} ${f.axis - 3}v6`} stroke="var(--border-strong)" />{/each}
      <text class="m" {x} y={f.axis + 17} font-size="12">{erased}</text>
      <text class="b" x={x + w} y={f.axis + 17} font-size="12" text-anchor="end">{t('cflow.draw.now')}</text>
    {/if}
    {@render legend(signs, width, height - 36)}
  {/snippet}
</DrawBox>

{#snippet stands(b: Box, r: Row, i: number)}
  {@const lane = laneOf(r, retention)}
  {@const h = Math.min(34, b.h - 8)}
  <!-- Its own lane says what waits above the bar and what is left under it. -->
  {@const y = b.y + b.h / 2 - h / 2 - (i ? 0 : 8)}
  {@const part = lane.state === 'waiting' ? Math.max(0.04, Math.min(0.96, lane.part ?? 0.2)) : 0}
  {@const px = b.x + b.w * (1 - part)}
  {#if i}<path d={`M${b.x} ${b.y - 7}H${b.x + b.w}`} stroke="var(--border)" />{/if}
  {#if lane.state === 'unknown'}
    <rect x={b.x} {y} width={b.w} height={h} rx="6" fill="url(#gd-missing)" stroke="var(--disk)" />
    <text class="b" x={b.x + b.w / 2} y={y + h / 2 + 4.5} text-anchor="middle">{fit(t('cflow.draw.standsUnknown'), b.w - 8, 13, true)}</text>
  {:else}
    <rect x={b.x} {y} width={px - b.x} height={h} rx="6" fill="url(#gt-read-chip)" stroke="var(--series-2)" />
    <text x={b.x + 10} y={y + h / 2 + 4.5}>{px - b.x < 90 ? t('cflow.draw.read') : lane.state === 'read' && (r.unread === 0 || r.oldest !== null) ? t('cflow.draw.allRead') : t('cflow.draw.read')}</text>
    {#if lane.state === 'read'}
      <circle cx={b.x + b.w} cy={y + h / 2} r="6" fill="var(--panel)" stroke="var(--series-2)" stroke-width="3" />
    {:else}
      <rect x={px} y={y - 5} width={b.x + b.w - px} height={h + 10} rx="5" fill="url(#cf-unread)" stroke="var(--bad)" stroke-width="1.5" />
      {@const unread = r.unread === null ? t('cflow.loss.unread') : t('csheet.top.unread', { v: r.unread >= 10_000 ? kilo(r.unread) : count(r.unread) })}
      {#if !i}
        <text class="b bad" x={b.x + b.w} y={y - 30} font-size="18" text-anchor="end">{unread}</text>
        <text class="bad" x={b.x + b.w} y={y - 11} text-anchor="end">{r.unread === null || flow.mean_size === undefined || r.oldest === null ? t('cflow.draw.sizeUnread') : t('cflow.draw.unreadSize', { size: bytes(r.unread * flow.mean_size), age: ageSaid(r, words) })}</text>
        {#if lane.part !== null && r.loss?.ms !== undefined}
          {@const slack = Math.max(b.x + 120, (b.x + px) / 2)}
          {@const foot = y + h + 14}
          <path d={`M${b.x + 1} ${foot - 6}v12M${px - 1} ${foot - 6}v12M${b.x + 1} ${foot}H${px - 1}`} stroke="var(--bad)" stroke-width="1.5" fill="none" />
          <text class="b bad" x={slack} y={foot + 28} font-size="18" text-anchor="middle">{r.loss.open ? t('cflow.loss.atMost', { age: span(r.loss.ms / 1000) }) : span(r.loss.ms / 1000)}</text>
          <!-- The sentence may use the whole box of the topic, and stays inside it. -->
          {@const said = fit(t(r.loss.open ? 'cflow.draw.beforeLossOpen' : 'cflow.draw.beforeLoss', { date: date(at + r.loss.ms / 1000) }), b.w + 24)}
          {@const half = textWidth(said, `13px ${family()}`) / 2}
          <text x={Math.min(Math.max(slack, b.x - 12 + half), b.x + b.w + 12 - half)} y={foot + 47} text-anchor="middle">{said}</text>
          {#if r.loss.bytes_too}<text class="m" x={b.x + b.w / 2} y={foot + 65} text-anchor="middle">{fit(t('cflow.loss.bytesToo'), b.w + 24)}</text>{/if}
        {/if}
      {:else}
        <text class="b bad" x={px - 8} y={y + h / 2 + 4.5} text-anchor="end">{unread}</text>
      {/if}
    {/if}
  {/if}
{/snippet}
