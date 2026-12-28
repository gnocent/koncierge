<script lang="ts">
  // The bar of a member: a segment a partition held, read up to its part read and not read beyond; then what it must give back, then what it
  // waits for. Drawn twice: the segments under the line of the fair share, the words that the line must not cross over it.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { Row } from '../../../lib/groupModel';
  import { rated } from '../../../lib/groupBytes';
  import { count, DASH, part, per, when } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { Line, MembersFrame, Part, Stuck } from './frame';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';

  let {
    f,
    line,
    layer,
    stuck,
    now,
    since,
    fair,
    value,
    kept,
    onpick,
  }: {
    f: MembersFrame;
    line: Line;
    layer: 'under' | 'over';
    /** From when a partition has not moved, in seconds, by `<topic>/<partition>`; `least`: no advance was ever seen since then. */
    stuck: Map<string, Stuck>;
    /** The date of the view, in seconds. */
    now: number;
    /** When the member arrived, in seconds. */
    since: number | null;
    /** The fair share, and what the member carries, on the axis shown. */
    fair: number | null;
    value: number | null;
    /** What the filter keeps, by key of address; null: all. */
    kept: Set<string> | null;
    onpick: (c: Chosen) => void;
  } = $props();

  const uid = $props.id();
  const y = $derived(line.c - f.barH / 2);
  const key = (r: Row) => partitionKey(r.topic, r.partition);
  const off = (p: Part) => kept !== null && !kept.has(key(p.row));
  const full = (p: Part) => (p.done ?? 0);
  const wide = (p: Part) => Math.max(0.5, p.x1 - p.x);
  const rateOf = (p: Part) => (p.hot && p.row.produced !== null ? t('gmembersTab.rate', { v: per(p.row.produced) }) : '');
  const nameWide = (p: Part) => textWidth(`p${p.row.partition}`, '600 15px sans-serif') + 5;
  const idWide = (p: Part) => textWidth(String(p.row.leader ?? DASH), '13px sans-serif');
  // The rate of a hot partition is said when it fits in its segment.
  const fitsRate = (p: Part) => p.tx + nameWide(p) + 27 + idWide(p) + textWidth(rateOf(p), '600 13px sans-serif') <= p.x1 - 4;
  const fitsBroker = (p: Part) => p.row.leader !== null && p.tx + nameWide(p) + 17 + idWide(p) <= p.x1 - 2;
  const crossed = (p: Part) => f.fairX !== null && p.say === 'number' && Math.abs(p.tx - f.fairX) < 13;
  const moved = (p: Part) => (p.how === 'gives' ? t('gmembersTab.gives', { p: p.row.partition }) : t('gmembersTab.waits', { p: p.row.partition }));
  const movedSaid = (p: Part) => (textWidth(moved(p), '600 15px sans-serif') + 26 <= wide(p) ? moved(p) : `p${p.row.partition}`);

  const said = (p: Part) => {
    const r = p.row;
    const at = stuck.get(key(r));
    const first = t('gmembersTab.partTip', { p: r.partition, topic: r.topic, broker: r.leader ?? DASH, rack: r.rack ?? DASH, produced: rated(r, 'produced'), read: rated(r, 'read'), lag: r.lag === null ? DASH : count(r.lag) });
    const past = r.past ? `\n${t('gmembersTab.d.tooFar')} : ${count(r.past)}` : '';
    return at === undefined ? first + past : `${first}${past}\n${t(at.least ? 'gmembersTab.blockedLeast' : 'gmembersTab.blocked', { time: when(at.at, now) })}`;
  };

  // How far beyond the fair share, written between the line and the end of the bar.
  const over = $derived(line.over && f.fairX !== null && fair && value !== null ? { from: f.fairX, mid: (f.fairX + line.x1) / 2, text: t('gmembersTab.over', { p: part((value - fair) / fair, 1) }) } : null);
</script>

{#if layer === 'under'}
  {#if !line.parts.length}
    <text class="m" x={f.x.s0} y={line.c + 5}>{t('gmembersTab.none')}</text>
  {/if}
  {#each line.parts as p, i (`${p.how}|${p.row.key}`)}
    {@const id = `mem-${uid}-${i}`}
    {@const w = wide(p)}
    <DrawPick label={t('gmembersTab.pick', { p: p.row.partition, topic: p.row.topic })} pressed={p.on} onpick={() => onpick({ kind: 'partition', key: key(p.row) })}>
      <g class:off={off(p)} use:tip={said(p)} data-testid={stuck.has(key(p.row)) ? 'group-bar-stuck' : undefined}>
        <clipPath {id}><rect x={p.x} {y} width={w} height={f.barH} rx="5" /></clipPath>
        <g clip-path="url(#{id})">
          <rect class="paper" x={p.x} {y} width={w} height={f.barH} />
          {#if p.how === 'gives' || stuck.has(key(p.row))}
            <rect x={p.x} {y} width={w} height={f.barH} fill="url(#gd-stuck)" />
          {:else if p.how === 'waits' || p.done === null}
            <rect x={p.x} {y} width={w} height={f.barH} fill="url(#gd-missing)" />
          {:else}
            <rect x={p.x} {y} width={w} height={f.barH} fill="url(#gd-unread)" />
            <rect class="paper" x={p.x} {y} width={w * full(p)} height={f.barH} />
            <rect x={p.x} {y} width={w * full(p)} height={f.barH} fill="url(#{p.hot ? 'mem-hot' : 'mem-read'})" />
            {#if full(p) > 0 && full(p) < 1}<rect class="crest" x={p.x + w * full(p) - 2} {y} width="2" height={f.barH} />{/if}
          {/if}
        </g>
        <rect class="edge {p.how}" class:late={p.row.late} class:on={p.on} x={p.x} {y} width={w} height={f.barH} rx="5" />
        {#if p.how === 'held'}
          {#if p.say === 'full'}
            <text class="b" x={p.tx} y={p.ty} font-size="15">p{p.row.partition}</text>
            {#if fitsBroker(p)}
              <Pic name="broker" x={p.tx + nameWide(p)} y={p.ty - 11.5} size={13} />
              <text x={p.tx + nameWide(p) + 17} y={p.ty - 0.5}>{p.row.leader}</text>
              {#if rateOf(p) && fitsRate(p)}<text class="b" x={p.tx + nameWide(p) + 27 + idWide(p)} y={p.ty - 0.5}>{rateOf(p)}</text>{/if}
            {/if}
          {:else if p.say === 'name'}
            <text class="b" x={p.tx} y={p.ty} font-size="15">p{p.row.partition}</text>
          {:else if p.say === 'number' && !crossed(p)}
            <text x={p.tx} y={p.ty} font-size="12" text-anchor="middle">{p.row.partition}</text>
          {/if}
        {/if}
      </g>
    </DrawPick>
  {/each}
{:else}
  <g class="over">
    {#each line.parts as p (`${p.how}|${p.row.key}`)}
      <g class:off={off(p)}>
      {#if p.how !== 'held'}
        {@const text = movedSaid(p)}
        {#if wide(p) >= 34}
          <rect class="plate" x={p.tx - 6} y={line.c - 10} width={Math.min(textWidth(text, '600 15px sans-serif') + 12, wide(p) - 12)} height="22" rx="5" />
          <text class="b" class:bad={p.how === 'gives'} x={p.tx} y={line.c + 5} font-size="15">{text}</text>
        {/if}
        {#if p.how === 'waits' && since !== null && p.x1 + 120 < f.x.v0}
          <text class="m" x={p.x1 + 12} y={line.c + 5}>{t('gmembersTab.since', { time: when(since, now) })}</text>
        {/if}
      {:else if crossed(p)}
        {#if p.plate}<rect class="number" x={p.tx - 8.5} y={p.ty - 12.5} width="17" height="16" rx="3" />{/if}
        <text x={p.tx} y={p.ty} font-size="12" text-anchor="middle">{p.row.partition}</text>
      {/if}
      </g>
    {/each}
    {#if over && line.x1 - over.from > 90}
      <path class="hook" d="M{over.from + 1} {y - 9}H{over.mid - 27}M{over.mid + 27} {y - 9}H{line.x1 - 2}M{line.x1 - 2} {y - 13}v8" />
      <text class="b" x={over.mid} y={y - 4.5} text-anchor="middle">{over.text}</text>
    {/if}
  </g>
{/if}

<style>
  .paper {
    fill: var(--surface);
  }
  .crest {
    fill: var(--series-2);
  }
  .edge {
    fill: none;
    stroke: color-mix(in srgb, var(--series-2) 75%, transparent);
  }
  .edge.late {
    stroke: var(--bad);
  }
  .edge.gives {
    stroke: var(--bad);
  }
  .edge.waits {
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .edge.on {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
  .off {
    opacity: 0.25;
  }
  .over {
    pointer-events: none;
  }
  .plate {
    fill: var(--surface);
    opacity: 0.94;
  }
  .number {
    fill: color-mix(in srgb, var(--series-2) 30%, var(--surface));
  }
  .hook {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.5;
  }
</style>
