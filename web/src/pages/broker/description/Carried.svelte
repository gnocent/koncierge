<script lang="ts">
  // What the broker carries: the line that weighs, with its partitions, then the others a line each, at a scale of their own.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { BrokerFlow, FlowRow } from '../../../lib/api/brokerFlow';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes, fullRate, num, pct } from '../../../lib/format';
  import { rackPaint, rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { andBytes, meanOf } from '../../../lib/volume';
  import type { Lu } from './address';
  import { pickable } from './pickable';
  import type { Chip, DescriptionPlan } from './plan';

  let { p, flow, rack, lost, chosen, onpick }: { p: DescriptionPlan; flow: BrokerFlow; rack: string | null; lost: boolean; chosen: Lu | null; onpick: (lu: Lu) => void } = $props();

  const font = () => `400 13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const family = $derived(flow.by === 'family');
  const paint = $derived(rackPaint(rack, flow.racks));
  const full = $derived(tint(rackTint(rack, flow.racks), 'chip'));
  const notKept = $derived(flow.rates === 'not_kept');
  /** Why a rate is a dash. */
  const unread = $derived(t(notKept ? 'bdesc.top.notKept' : 'bdesc.top.unmeasured'));

  /** What is written: bytes, else messages (a compacted topic), else nothing; a dash when not measured, never 0. */
  function written(r: { bytes?: number; messages?: number; partial?: boolean }): string {
    if (notKept) return '—';
    // Nothing written is said so: « 0 o/s » and « 0 msg/s » would look like a measure that failed.
    if (r.bytes === 0 && !r.partial) return t('bdesc.draw.nothing');
    // A floor of nothing says nothing.
    if (r.bytes === 0) return '—';
    const v = r.bytes !== undefined ? `${bytes(r.bytes)}/s` : r.messages === undefined ? '—' : r.messages ? t('bdesc.draw.msgs', { rate: fullRate(r.messages) }) : t('bdesc.draw.nothing');
    return r.partial && (r.bytes !== undefined || r.messages !== undefined) ? `≥ ${v}` : v;
  }
  const size = (r: { size?: number; size_partial?: boolean }) => (r.size === undefined ? (lost ? t('bdesc.draw.unknown') : '—') : r.size ? `${r.size_partial ? '≥ ' : ''}${bytes(r.size)}` : t('bdesc.draw.empty'));
  const roles = (r: { leads: number; copies: number }) => [tn('bdesc.top.leads', r.leads), tn('bdesc.top.copies', r.copies)].join(', ');
  const held = (row: FlowRow) => [roles(row), row.of ? t('bdesc.draw.of', { n: num(row.of) }) : ''].filter(Boolean).join(', ');
  /** The size alone where its share of the place would reach the words at the left. */
  function placeSaid(row: FlowRow, room: number): string {
    const long = row.disk_share === undefined ? size(row) : t('bdesc.draw.ofPlace', { size: size(row), share: pct(row.disk_share) });
    return textWidth(held(row), font()) + textWidth(long, font()) + 16 > room ? size(row) : long;
  }
  const isChosen = (name: string) => (chosen?.kind === 'topic' || chosen?.kind === 'family') && chosen.name === name;
  const chipSays = (row: FlowRow, c: Chip) => {
    const rate = row.parts?.find((x) => x.id === c.id)?.messages;
    if (!c.leads) return t('bdesc.draw.copy', { id: c.id });
    return rate === undefined ? t('bdesc.draw.leadHere', { id: c.id }) : andBytes(t('bdesc.draw.leadRate', { id: c.id, rate: fullRate(rate) }), rate, flow.live ? meanOf({ rate: row.messages, bytes_rate: row.bytes, bytes_partial: row.partial }) : undefined);
  };

  /** The rate stands in the chip of the partition written far more than the others, when it has the room. */
  function hotSays(row: FlowRow, c: Chip): string {
    const whole = `p${c.id}, ${t('bdesc.draw.msgs', { rate: fullRate(row.hot?.messages ?? 0) })}`;
    return textWidth(whole, `600 ${font().slice(4)}`) + 29 <= c.w ? whole : `p${c.id}`;
  }

  const f = $derived(p.first);
  /** The first line is the one chosen when the address chooses none of the lines. */
  const others = $derived(p.others);
  const marked = $derived((chosen?.kind === 'topic' || chosen?.kind === 'family') && !!others?.lines.some((l) => l.row.name === chosen.name));
  const rest = $derived(flow.rows.length - 1 + (flow.others?.count ?? 0));
</script>

{#snippet chip(row: FlowRow, c: Chip)}
  <g use:tip={chipSays(row, c)}>
    <rect x={c.x} y={c.y} width={c.w} height={c.h} rx={c.w < 12 ? 3 : 5} fill={c.hot ? 'url(#gt-warn-chip)' : c.leads ? full : 'var(--surface)'} style:stroke={c.hot ? 'var(--warn)' : paint} stroke-width={c.hot ? 2 : 1} />
    {#if c.hot && c.w > 60}
      <DrawPicto name="crown" x={c.x + 6} y={c.y + c.h / 2 - 8} size={15} />
      <text class="b" x={c.x + 25} y={c.y + c.h / 2 + 4.5}>{hotSays(row, c)}</text>
    {:else if c.leads && c.w >= 30 && row !== f?.row}
      <DrawPicto name="crown" x={c.x + 3} y={c.y + c.h / 2 - 6} size={12} />
      <text class="b" x={c.x + 16 + (c.w - 18) / 2} y={c.y + c.h / 2 + 4.3} font-size="12" text-anchor="middle">{c.id}</text>
    {:else if c.w >= 14}
      <text class={c.leads ? 'b' : 'm'} x={c.x + c.w / 2} y={c.y + c.h / 2 + 4.3} font-size="12" text-anchor="middle">{c.id}</text>
    {/if}
  </g>
{/snippet}

{#if !f}
  {@const r = p.room}
  {@const mid = (r.x0 + r.x1) / 2}
  {@const cy = (r.y0 + r.y1) / 2}
  <g data-testid="broker-description-none" data-anchor="porte">
    <rect x={r.x0} y={r.y0} width={r.x1 - r.x0} height={r.y1 - r.y0} rx="12" style:fill="var(--surface)" style:stroke="var(--border-strong)" stroke-width="1.6" stroke-dasharray="6 5" />
    <DrawPicto name="copies" x={mid - 22} y={cy - 78} size={44} />
    <text class="b" x={mid} y={cy} font-size="18" text-anchor="middle">{t('bdesc.draw.none')}</text>
    <text class="m" x={mid} y={cy + 23} text-anchor="middle">{t('bdesc.draw.noneWhy')}</text>
  </g>
{:else}
  {@const b = f.box}
  {@const row = f.row}
  {@const on = !marked}
  {@const right = b.x1 - 12}
  <g data-testid="broker-description-first" data-anchor="porte" {...pickable(row.name, isChosen(row.name), () => onpick({ kind: flow.by, name: row.name }))}>
    <rect x={b.x0} y={b.y0} width={b.x1 - b.x0} height={b.y1 - b.y0} rx="10" style:fill="var(--surface)" style:stroke={on ? 'var(--accent)' : 'var(--border-strong)'} stroke-width={on ? 2 : 1} />
    <DrawPicto name={family ? 'folder' : 'queue'} x={p.cols.name} y={b.y0 + 12} size={24} />
    <g use:tip={row.name}><text class="b" x={p.cols.name + 34} y={b.y0 + 22} font-size="15">{fitMiddle(row.name, right - p.cols.name - 34 - 170, font())}</text></g>
    <text class="m" x={p.cols.name + 34} y={b.y0 + 40}>{held(row)}</text>
    <text class="b" x={right} y={b.y0 + 22} font-size="15" text-anchor="end">{[written(row), row.share === undefined ? '' : pct(row.share)].filter(Boolean).join(', ')}</text>
    <text class="m" x={right} y={b.y0 + 40} text-anchor="end">{placeSaid(row, right - p.cols.name - 34)}</text>
    {#each f.chips as c (c.id)}{@render chip(row, c)}{/each}
    {#each f.squares as s, i (i)}<rect x={s.x} y={s.y} width={s.s} height={s.s} rx="3" fill={s.lead ? full : 'var(--surface)'} style:stroke={paint} />{/each}
  </g>

  {#if others}
    {@const o = others.box}
    {@const c0 = p.cols.name}
    <g data-testid="broker-description-others" data-anchor="porte">
      <rect x={o.x0} y={o.y0} width={o.x1 - o.x0} height={o.y1 - o.y0} rx="10" style:fill="var(--surface)" style:stroke="var(--border-strong)" />
      <text x={c0} y={others.head}>{tn(family ? 'bdesc.draw.families' : 'bdesc.draw.topics', rest)}</text>
      <text class="m" x={p.cols.parts} y={others.head}>{t(family ? 'bdesc.draw.roles' : 'bdesc.draw.parts')}</text>
      <text class="m" x={p.cols.size} y={others.head} text-anchor="end">{t(flow.sizes_estimated && !flow.live ? 'bdesc.draw.placeEstimated' : 'bdesc.draw.place')}</text>
      <text class="m" x={p.cols.rate} y={others.head} text-anchor="end">{t('bdesc.draw.written')}</text>
      {#each others.lines as l (l.row.name)}
        {@const cy = (l.box.y0 + l.box.y1) / 2}
        {@const h = Math.min(20, l.box.y1 - l.box.y0 - 7)}
        <g {...pickable(l.row.name, isChosen(l.row.name), () => onpick({ kind: flow.by, name: l.row.name }))}>
        <rect x={o.x0} y={l.box.y0} width={o.x1 - o.x0} height={l.box.y1 - l.box.y0} fill="transparent" />
        <path d="M{c0} {l.box.y0}H{p.cols.rate}" style:stroke="var(--border)" />
        {#if isChosen(l.row.name)}<rect x={o.x0 + 3} y={l.box.y0 + 1} width={o.x1 - o.x0 - 6} height={l.box.y1 - l.box.y0 - 2} rx="7" fill="none" style:stroke="var(--accent)" stroke-width="2" />{/if}
        <g use:tip={[l.row.name, roles(l.row), size(l.row)].join(', ')}><text x={c0} y={cy + 4.5}>{fitMiddle(l.row.name, p.cols.parts - c0 - 6, font())}</text></g>
        {#if l.bars}
          {@const x = l.bars.x}
          <rect {x} y={cy - 6} width={l.bars.lead} height="12" rx="3" fill={full} style:stroke={paint} />
          <rect x={x + l.bars.lead + 1} y={cy - 6} width={l.bars.copy} height="12" rx="3" style:fill="var(--surface)" style:stroke={paint} />
          <text class="m" x={x + l.bars.lead + l.bars.copy + 9} y={cy + 4.3} font-size="12">{t('bdesc.draw.and', { leads: num(l.row.leads), copies: num(l.row.copies) })}</text>
        {:else if l.chips.length}
          {#each l.chips as c (c.id)}{@render chip(l.row, c)}{/each}
        {:else}
          {@const counts = t('bdesc.draw.counts', { parts: tn('bdesc.top.partitions', l.row.leads + l.row.copies), leads: tn('bdesc.top.leads', l.row.leads) })}
          <text class="m" x={p.cols.parts} y={cy + 4.5}>{textWidth(counts, font()) > l.place.x0 - p.cols.parts - 6 ? t('bdesc.draw.and', { leads: num(l.row.leads), copies: num(l.row.copies) }) : counts}</text>
        {/if}
        <rect x={l.place.x0} y={cy - h / 2} width={l.place.x1 - l.place.x0} height={h} rx="4" fill={l.place.w === null ? 'url(#gd-missing)' : 'url(#gd-off)'} />
        {#if l.place.w}<rect x={l.place.x0} y={cy - h / 2} width={l.place.w} height={h} rx="4" fill={tint('kept', 'bed')} />{/if}
        <text x={p.cols.size - 4} y={cy + 4.5} text-anchor="end">{size(l.row)}</text>
        <g use:tip={written(l.row) === '—' ? unread : undefined}><text class={l.row.bytes ? undefined : 'm'} x={p.cols.rate} y={cy + 4.5} text-anchor="end">{written(l.row)}</text></g>
        </g>
      {/each}
      {#if others.folded && flow.others}
        {@const l = others.folded}
        {@const cy = (l.y0 + l.y1) / 2}
        <path d="M{c0} {l.y0}H{p.cols.rate}" style:stroke="var(--border)" />
        <text class="m" x={c0} y={cy + 4.5}>{tn('bdesc.draw.more', flow.others.count)}</text>
        <text class="m" x={p.cols.parts} y={cy + 4.5}>{roles(flow.others)}</text>
        <text class="m" x={p.cols.size - 4} y={cy + 4.5} text-anchor="end">{size(flow.others)}</text>
        <text class="m" x={p.cols.rate} y={cy + 4.5} text-anchor="end">{written(flow.others)}</text>
      {/if}
    </g>
  {/if}
{/if}
