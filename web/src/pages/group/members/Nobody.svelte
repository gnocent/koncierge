<script lang="ts">
  // Nobody reads: the partitions that wait, the empty seat before them, one sentence and one button. The thickness is what is left to read.
  import { zoomable } from '../zoom.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { Row } from '../../../lib/groupModel';
  import { count, DASH, kilo } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import { readable, seats } from './seats';

  const zoomAt = zoomable();
  let {
    w,
    h,
    rows,
    chosen,
    kept,
    href,
    lag,
    onpick,
    families,
  }: {
    w: number;
    h: number;
    rows: Row[];
    chosen: Chosen | null;
    /** What the filter keeps, by key of address; null: all. */
    kept: Set<string> | null;
    href: (broker: number) => string;
    /** The address of the unread messages. */
    lag: string;
    onpick: (c: Chosen) => void;
    /** A large consumer group: its families of topics in place of its partitions, the most waited for first. */
    families?: { key: string; name: string; topics: number; lag: number | null; rows: Row[] }[];
  } = $props();

  const CHIP = 74;
  const SEAT = 300;
  const held = $derived(seats(rows));
  const total = $derived(families ? families.reduce((a, f) => a + f.rows.length, 0) : rows.length);
  const sum = (l: Row[]) => (l.some((r) => r.lag === null) ? null : l.reduce((a, r) => a + readable(r)!, 0));
  const chips = $derived(families ? families.map((f) => ({ ...f, row: null as Row | null })) : [
    ...held.shown.map((r) => ({ key: partitionKey(r.topic, r.partition), name: `p${r.partition}`, row: r as Row | null, lag: readable(r), rows: [r] })),
    ...(held.more ? [{ key: '', name: tn('gmembersTab.nobody.more', held.more), row: null, lag: sum(rows.filter((r) => !held.shown.includes(r))), rows: rows.filter((r) => !held.shown.includes(r)) }] : []),
  ]);
  const step = $derived(Math.min(Math.max(families ? 126 : 108, Math.round(w / (families ? 9 : 10.1))), (w - 28) / Math.max(1, chips.length)));
  const x0 = $derived(w / 2 - (chips.length * step) / 2);
  const mid = $derived(w / 2);
  const taller = $derived(h - 612);
  const y0 = $derived(62 + taller / 4);
  const y1 = $derived(288 + taller);
  const big = $derived(Math.max(1, ...held.shown.map((r) => readable(r) ?? 0)));
  const off = (l: Row[]) => kept !== null && !l.some((r) => kept.has(partitionKey(r.topic, r.partition)));
  const unread = (v: number | null) => t('gmembersTab.nobody.unread', { n: kilo(v) });
  const said = (c: (typeof chips)[number]) => `${c.row ? `${c.row.topic} · ${c.name}` : c.name}\n${t('gmembersTab.nobody.unread', { n: c.lag === null ? DASH : count(c.lag) })}`;
  const button = $derived(t('gmembersTab.nobody.go'));
  const wide = $derived(textWidth(button, '600 15px sans-serif') + 40);
</script>

<defs>
  <linearGradient id="mem-lost" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1={y0 + CHIP} y2={y1}><stop offset="0" class="lost" stop-opacity="0.6" /><stop offset="1" class="lost" stop-opacity="0.05" /></linearGradient>
</defs>

{#each chips as c, i (c.key)}
  {@const x = x0 + i * step + 6}
  {@const cw = step - 12}
  {@const cx = x + cw / 2}
  {@const xb = mid + (i - (chips.length - 1) / 2) * Math.min(34, (SEAT - 40) / chips.length)}
  <g class:off={off(c.rows)}>
    <path class="way" d="M{cx} {y0 + CHIP}C{cx} {y0 + CHIP + 82} {xb} {y1 - 86} {xb} {y1}" stroke="url(#mem-lost)" stroke-width={8 + Math.min(18, (18 * (c.lag ?? 0)) / big)} />
    <rect class="chip" class:on={chosen?.kind === 'partition' && chosen.key === c.key} {x} y={y0} width={cw} height={CHIP} rx="9" />
    {#if c.row}
      <DrawPick label={t('gmembersTab.pick', { p: c.row.partition, topic: c.row.topic })} pressed={chosen?.kind === 'partition' && chosen.key === c.key} onpick={() => onpick({ kind: 'partition', key: c.key })}>
        <g use:tip={said(c)}>
          <rect class="hit" {x} y={y0} width={cw} height="48" rx="9" />
          <text class="b" x={cx} y={y0 + 23} font-size="15" text-anchor="middle">{c.name}</text>
          <text class="m" x={cx} y={y0 + 42} text-anchor="middle">{fitMiddle(unread(c.lag), cw - 4, '13px sans-serif')}</text>
        </g>
      </DrawPick>
      {#if c.row.leader !== null}
        <a href={href(c.row.leader)} aria-label={t('gmembersTab.brokerLink', { id: c.row.leader })}>
          <text class="go" x={cx} y={y0 + 62} text-anchor="middle">{t('gmembersTab.broker', { id: c.row.leader })} ↗</text>
        </a>
      {/if}
    {:else if 'topics' in c && c.key}
      <DrawPick label={c.name} pressed={chosen?.kind === 'family' && chosen.key === c.key} zoom={zoomAt({ kind: 'family', key: c.key }, x + cw - 4, y0 + 4)} onpick={() => onpick({ kind: 'family', key: c.key })}>
        <g use:tip={said(c)}>
          <rect class="hit" class:on={chosen?.kind === 'family' && chosen.key === c.key} {x} y={y0} width={cw} height={CHIP} rx="9" />
          <text class="b" x={cx} y={y0 + 24} font-size="15" text-anchor="middle">{fitMiddle(c.name, cw - 6, '600 15px sans-serif')}</text>
          <text class="m" x={cx} y={y0 + 45} text-anchor="middle">{fitMiddle(unread(c.lag), cw - 4, '13px sans-serif')}</text>
          <text class="m" x={cx} y={y0 + 64} text-anchor="middle">{fitMiddle(tn('gmembersTab.crowd.topics', c.topics as number), cw - 4, '13px sans-serif')}</text>
        </g>
      </DrawPick>
    {:else}
      <g use:tip={said(c)}>
        <rect class="hit" {x} y={y0} width={cw} height={CHIP} rx="9" />
        <text class="b" x={cx} y={y0 + 30} font-size="15" text-anchor="middle">{fitMiddle(c.name, cw - 4, '600 15px sans-serif')}</text>
        <text class="m" x={cx} y={y0 + 52} text-anchor="middle">{fitMiddle(unread(c.lag), cw - 4, '13px sans-serif')}</text>
      </g>
    {/if}
  </g>
{/each}

<rect class="seat" x={mid - SEAT / 2} y={y1} width={SEAT} height="104" rx="14" />
<Pic name="people" x={mid - 23} y={y1 + 29} size={46} />
<text class="b" x={mid} y={y1 + 152} font-size="24" text-anchor="middle" data-testid="group-members-nobody">{tn('gmembersTab.nobody.title', total, { n: count(total) })}</text>
<a class="button" href={lag} data-testid="group-members-nobody-go">
  <rect x={mid - wide / 2} y={y1 + 178} width={wide} height="36" rx="8" />
  <text x={mid} y={y1 + 201} font-size="15" text-anchor="middle">{button}</text>
</a>

<style>
  .lost {
    stop-color: var(--bad);
  }
  .way {
    fill: none;
  }
  .chip {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .chip.on {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
  .off {
    opacity: 0.25;
  }
  a .go {
    fill: var(--accent);
    font-weight: 600;
  }
  a:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .seat {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 6 5;
  }
  .button rect {
    fill: var(--accent);
  }
  .button text {
    fill: var(--surface);
    font-weight: 600;
  }
</style>
