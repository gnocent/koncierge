<script lang="ts">
  // Who reads: a card per consumer group, a line each past three, or nobody.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { ConnectorItem } from '../../../lib/api';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { windowHelp } from '../../../lib/flow';
  import { duration, pct, rate, shortDate } from '../../../lib/format';
  import { tint } from '../../../lib/groupDraw';
  import { kilo } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { inBytes } from '../../../lib/volume';
  import { arrange, delayOf, type Seen } from './lanes';

  let { x, w, foot, readers, plan, made, mean, partitions, sinks, chosen, past, onpick }: {
    /** A date is looked at: the connectors are those of now. */
    past: boolean;
    x: number;
    w: number;
    foot: number;
    /** null: not read. */
    readers: Seen[] | null;
    plan: ReturnType<typeof arrange>;
    /** What is written into the topic, msg/s; absent: not measured. */
    made?: number;
    /** The mean size of its messages: the bytes are said under the pointer. */
    mean?: number;
    partitions: number;
    /** By consumer group, the sink connector it belongs to. */
    sinks: Map<string, ConnectorItem>;
    chosen: string | null;
    onpick: (group: string) => void;
  } = $props();

  const bad = (g: Seen) => g.late || g.stopped;
  const state = (g: Seen) => (g.stopped ? 'bad' : g.late ? 'bad' : g.lag === null ? 'none' : 'ok');
  const said = (g: Seen) => {
    if (g.stopped) return g.stoppedAt ? t('tabout.draw.stoppedOn', { d: shortDate(g.stoppedAt) }) : t('tabout.draw.stopped');
    const d = delayOf(g);
    if (d.kind === 'unknown') return t('tabout.draw.lagUnknown');
    if (d.kind === 'upToDate') return t('tabout.draw.upToDate');
    if (d.kind === 'unread') return t('tabout.draw.unread', { n: kilo(g.lag!) });
    return t(d.kind === 'atLeast' ? 'tabout.draw.behindAtLeast' : 'tabout.draw.behind', { d: duration((d as { ms: number }).ms) });
  };
  const part = (g: Seen) => (g.rate === null || !made ? null : Math.min(1, g.rate / made));
  const read = (g: Seen) => (g.stopped ? t('tabout.draw.nothingRead') : g.rate === null ? t('tabout.draw.rateUnknown') : t('tabout.draw.msgs', { n: rate(g.rate) }));
  /** Under the pointer: the bytes of a rate, and over how long it is measured. */
  const more = (v: number) => [inBytes(v, mean), windowHelp(past ? 'slice' : 'flux')].filter(Boolean).join('\n');
  const rest = $derived(plan.folded ? (readers ?? []).slice(-plan.folded) : []);
  const c = $derived(x + w / 2);
  const faces = $derived(w < 280 ? 4 : 6);
</script>

{#snippet bar(bx: number, y: number, bw: number, h: number, share: number | null, kind: 'produced' | 'read', g?: Seen)}
  <rect x={bx} {y} width={bw} height={h} rx="3.5" fill={share === null ? 'url(#gd-missing)' : 'url(#gd-off)'} />
  {#if share}<rect x={bx} {y} width={Math.max(2, bw * share)} height={h} rx="3.5" fill={tint(kind, 'chip')} style:stroke={kind === 'produced' ? 'var(--series-1)' : 'var(--series-2)'} />{/if}
  {#if g && bad(g) && share !== null && share < 0.98}<rect x={bx + bw * share + 1} {y} width={bw * (1 - share) - 1} height={h} rx="3.5" fill={share > 0 ? tint('bad', 'chip') : 'url(#gd-stuck)'} style:stroke="var(--bad)" />{/if}
{/snippet}

<g data-testid="topic-readers" data-anchor="lisent">
  {#if !readers || !readers.length}
    {@const y = (36 + foot) / 2 - 70}
    <rect {x} {y} width={w} height="140" rx="12" style:fill="var(--surface)" style:stroke="var(--border-strong)" stroke-dasharray="6 5" />
    <DrawPicto name="people" x={c - 17} y={y + 20} size={34} />
    <text class="b" x={c} y={y + 82} font-size="18" text-anchor="middle">{t(readers ? 'tabout.draw.nobody' : 'tabout.top.readersUnknown')}</text>
    {#if readers}
      <text class="m" x={c} y={y + 106} text-anchor="middle">{t('tabout.draw.noPosition')}</text>
      <text class="m" x={c} y={y + 124} text-anchor="middle">{t('tabout.draw.noPositionHere')}</text>
    {/if}
  {:else}
    {#each plan.boxes as box, i (i)}
      {@const g = readers[i]}
      {#if plan.folded && i === plan.boxes.length - 1}
        <rect {x} y={box.y0} width={w} height={box.h} rx="11" style:fill="var(--surface)" style:stroke="var(--border-strong)" />
        <text class="b" x={x + 14} y={box.y0 + 21}>{tn(rest.every((q) => !bad(q) && delayOf(q).kind === 'upToDate') ? 'tabout.draw.othersFine' : 'tabout.draw.others', rest.length)}{#if rest.some((q) => q.stopped)}<tspan class="bad"> · {tn('tabout.top.stoppedAmong', rest.filter((q) => q.stopped).length)}</tspan>{/if}</text>
        {@const lines = Math.max(0, Math.floor((box.h - 30) / 19))}
        {#each rest.slice(0, lines * 2) as q, j (q.group)}
          <DrawPick data-testid="topic-reader-{q.group}" data-state={state(q)} label={q.group} pressed={chosen === q.group} onpick={() => onpick(q.group)}>
            <text class={bad(q) ? 'bad' : 'm'} x={x + 14 + (j % 2) * ((w - 24) / 2)} y={box.y0 + 40 + Math.floor(j / 2) * 19} font-size="12" text-decoration={chosen === q.group ? 'underline' : undefined}>{fitMiddle(q.group, (w - 36) / 2, '400 12px sans-serif')}</text>
          </DrawPick>
        {/each}
      {:else if g}
        <DrawPick data-testid="topic-reader-{g.group}" data-state={state(g)} label="{g.group} : {said(g)}" pressed={chosen === g.group} onpick={() => onpick(g.group)}>
          <rect {x} y={box.y0} width={w} height={box.h} rx="11" style:fill="var(--surface)" style:stroke={chosen === g.group ? 'var(--accent)' : bad(g) ? 'var(--bad)' : 'var(--border-strong)'} stroke-width={chosen === g.group ? 2.5 : bad(g) ? 2 : 1} />
          {#if bad(g)}<rect {x} y={box.y0} width={w} height={box.h} rx="11" fill={tint('bad', 'chip')} opacity="0.3" />{/if}
          <title>{[`${g.group} : ${tn('tabout.draw.members', g.members)}`, sinks.get(g.group)?.name].filter(Boolean).join(' · ')}</title>
          {#if plan.cards}
            {@const inner = box.h - 56}
            {@const step = Math.min(38, (inner - 6) / 4)}
            {@const r0 = box.y0 + 52 + (inner - step * 4) / 2 + step / 2}
            {@const bx = x + 14 + Math.max(62, textWidth(t('tabout.draw.produced'), '13px sans-serif') + 8)}
            {@const bw = x + w - 92 - bx}
            {@const wide = t('tabout.draw.crossWide', { on: g.cross ?? 0, n: partitions })}
            {@const sink = sinks.get(g.group)}
            {#if sink && (inner - step * 4) / 2 >= 14}
              <text class={sink.health === 'FAILED' ? 'bad' : 'm'} x={x + 14} y={box.y0 + box.h - 7} font-size="12">{fitMiddle(`${t('tabout.draw.sink', { name: sink.name })}${past ? ` · ${t('tabout.live.now')}` : ''}`, w - 28, '400 12px sans-serif')}</text>
            {/if}
            <DrawPicto name="people" x={x + 11} y={box.y0 + 12} size={26} />
            <text class="b" x={x + 45} y={box.y0 + 22} font-size={g.group.length > 24 ? 13 : 15}>{fitMiddle(g.group, w - 54, `600 ${g.group.length > 24 ? 13 : 15}px sans-serif`)}</text>
            <text class={bad(g) ? 'b bad' : 'm'} x={x + 45} y={box.y0 + 40} font-size={w < 280 ? 12 : 13}>{said(g)}</text>
            {#if bad(g) && g.lag}<text class="b bad" x={x + w - (w < 280 ? 8 : 14)} y={box.y0 + 40} text-anchor="end" font-size={w < 280 ? 12 : 13}>{t('tabout.draw.unread', { n: kilo(g.lag) })}</text>{/if}
            <path d="M{x + 14} {box.y0 + 50}H{x + w - 14}" style:stroke="var(--border)" />
            <text class="m" x={x + 14} y={r0 + 4.5}>{t('tabout.draw.produced')}</text>
            {@render bar(bx, r0 - 6, bw, 12, made === undefined ? null : 1, 'produced')}
            <text x={x + w - 10} y={r0 + 4.5} text-anchor="end">{made === undefined ? '—' : t('tabout.draw.msgs', { n: rate(made) })}{#if made !== undefined}<title>{more(made)}</title>{/if}</text>
            <text class="m" x={x + 14} y={r0 + step + 4.5}>{t('tabout.draw.read')}</text>
            {@render bar(bx, r0 + step - 6, bw, 12, g.stopped ? 0 : part(g), 'read', g)}
            <text class={bad(g) ? 'b bad' : g.rate === null ? 'm' : undefined} x={x + w - 10} y={r0 + step + 4.5} text-anchor="end" font-size={g.rate === null && !g.stopped ? 11 : 13}>{read(g)}{#if g.rate !== null && !g.stopped}<title>{more(g.rate)}</title>{/if}</text>
            <text class="m" x={x + 14} y={r0 + step * 2 + 4.5}>{t('tabout.draw.readBy')}</text>
            {#each { length: Math.min(g.members, faces) } as _, j (j)}<DrawPicto name="people" x={bx + j * 22 - 1} y={r0 + step * 2 - 9} size={18} />{/each}
            <text class={g.members ? undefined : 'bad'} x={bx + Math.min(g.members, faces) * 22 + (g.members ? 4 : 0)} y={r0 + step * 2 + 4.5}>{g.members ? tn('tabout.draw.members', g.members) : t('tabout.draw.noMember')}</text>
            {#if g.stopped && g.lost}
              <text class="m" x={x + 14} y={r0 + step * 3 + 4.5}>{t('tabout.draw.loses')}</text>
              <text class="bad" x={bx} y={r0 + step * 3 + 4.5}>{t('tabout.draw.erased')}</text>
            {:else if g.cross !== null}
              <text class="m" x={x + 14} y={r0 + step * 3 + 4.5}>{t('tabout.draw.rackWord')}</text>
              <DrawPicto name="rack" x={bx} y={r0 + step * 3 - 8} />
              <text x={bx + 21} y={r0 + step * 3 + 4.5}>{textWidth(wide, '13px sans-serif') > x + w - 10 - bx - 21 ? t('tabout.draw.cross', { on: g.cross, n: partitions }) : wide}</text>
            {/if}
          {:else}
            {@const mid = box.y0 + box.h / 2}
            {@const tight = box.h < 56}
            {@const bw = w - 28 - 112}
            <DrawPicto name="people" x={x + 12} y={mid - (tight ? 19 : 29)} size={18} />
            <text class="b" x={x + 36} y={mid - (tight ? 5 : 15)}>{fitMiddle(g.group, w - 56 - textWidth(said(g), '12px sans-serif'), '600 13px sans-serif')}</text>
            <text class={bad(g) ? 'b bad' : 'm'} x={x + w - 12} y={mid - (tight ? 5 : 15)} text-anchor="end" font-size="12">{said(g)}</text>
            {@render bar(x + 14, mid + 1, bw, tight ? 6 : 9, made === undefined ? null : 1, 'produced')}
            {@render bar(x + 14, mid + (tight ? 10 : 14), bw, tight ? 6 : 9, g.stopped ? 0 : part(g), 'read', g)}
            <text class={bad(g) ? 'bad' : 'm'} x={x + w - 12} y={mid + (tight ? 13 : 17)} text-anchor="end" font-size="12">{bad(g) && g.lag !== null ? [part(g) === null ? '' : t('tabout.draw.reading', { p: pct(100 * part(g)!) }), kilo(g.lag)].filter(Boolean).join(', ') : tn('tabout.draw.members', g.members)}</text>
          {/if}
        </DrawPick>
      {/if}
    {/each}
  {/if}
</g>
