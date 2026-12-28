<script lang="ts">
  // What is really kept: in time on the left, in place on the right, a row a partition, the limits where they cut and the slowest reader.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes } from '../../../lib/format';
  import { TINTS, tint } from '../../../lib/groupDraw';
  import { count, span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { oldestOf, type SettingsFacts } from './facts';
  import type { EffectivePartition } from '../../../lib/api';
  import type { KeptFrame, KeptRow } from './kept';

  let { f, facts }: { f: KeptFrame; facts: SettingsFacts } = $props();

  const lasts = (ms: number) => span(ms / 1000);
  // The time that a partition would keep is not what it keeps: nothing deleted yet, no bar and no duration.
  const waits = $derived(new Map(facts.partitions.filter((p) => p.verdict === 'not_yet' || p.verdict === 'size_soon').map((p) => [p.partition, p])));
  const timeSaid = (r: KeptRow) => {
    const p = waits.get(r.id);
    if (p?.reached_in_ms !== undefined) return t('tset.kept.soon', { p: r.id, d: lasts(p.reached_in_ms) });
    if (p) return t('tset.kept.notYet', { p: r.id });
    return r.keptMs === null || f.principle ? '' : t('tset.kept.keeps', { p: r.id, d: lasts(r.keptMs) });
  };
  const ages = $derived(new Map(facts.partitions.map((p) => [p.partition, p])));
  const oldest = (ms: number | null | undefined) => (ms === null || ms === undefined ? '' : t('tset.kept.oldest', { d: lasts(ms) }));
  // Kafka erases whole segments: the marks bound the age, and the bubble says the bounds, not their middle.
  const oldestOfPart = (p: EffectivePartition | undefined) =>
    p?.age_min_ms === undefined || p.age_max_ms === undefined ? oldest(p ? oldestOf(p) : null) : t('tset.kept.oldestRange', { lo: lasts(p.age_min_ms), hi: lasts(p.age_max_ms) });
  // Past thirty partitions no row says its fill: the silhouette does, and names the fullest.
  const fills = $derived.by(() => {
    const sorted = facts.partitions.flatMap((p) => (p.fill === undefined ? [] : [{ p: p.partition, fill: p.fill }])).sort((a, b) => b.fill - a.fill || a.p - b.p);
    if (!sorted.length) return oldest(facts.oldestMs);
    const pct = (v: number) => count(Math.round(v * 100));
    const said = t('tset.kept.fills', { lo: pct(sorted[sorted.length - 1].fill), median: pct(sorted[sorted.length >> 1].fill), hi: pct(sorted[0].fill), list: sorted.slice(0, 5).map((x) => `p${x.p} (${pct(x.fill)} %)`).join(', ') });
    return [said, oldest(facts.oldestMs)].filter(Boolean).join('. ');
  });
  const nothing = $derived(facts.state === 'empty' ? t('tset.say.nothingKept') : facts.state === 'not_yet' ? t('tset.say.nothingYet') : '');
  const told = (r: KeptRow) =>
    [
      timeSaid(r),
      oldestOfPart(ages.get(r.id)),
      r.size === null ? t('tset.kept.unsized', { p: r.id }) : f.limitX === null ? t('tset.kept.holds', { p: r.id, size: bytes(r.size) }) : t('tset.kept.holdsOf', { p: r.id, size: bytes(r.size), max: bytes(facts.limit) }),
    ].filter(Boolean).join('. ');
  // How a compacted topic keeps its keys: not a measure.
  const KEYS = ['a', 'b', 'a', 'c', 'b', 'a', 'd', 'c', 'a'];
  const stays = (i: number) => KEYS.lastIndexOf(KEYS[i]) === i;
  const keyW = $derived(Math.min(52, (f.left.b - f.left.a - 90) / KEYS.length));
  const written = $derived(f.top + (f.end - f.top) * 0.3);
  const held = $derived(f.top + (f.end - f.top) * 0.76);

  const reader = $derived.by(() => {
    if (f.readerX === null || !facts.reader) return null;
    const room = f.left.b - f.left.a - 40;
    const after = t('tset.kept.reader', { group: '', d: lasts(facts.reader.behind_ms) });
    const name = fitMiddle(facts.reader.group, room - textWidth(after, '13px sans-serif'), '13px sans-serif');
    const words = t('tset.kept.reader', { group: name, d: lasts(facts.reader.behind_ms) });
    const w = textWidth(words, '600 13px sans-serif') + 34;
    return { x: f.readerX, words, w, left: Math.max(f.left.a, Math.min(f.readerX + 10, f.left.b - w - 6)), y: f.end - 14, bad: !!facts.eaten };
  });
  // The words of the time set stand on the side that has room for them.
  const before = $derived(f.setX !== null && f.setX - f.left.a > 200);
</script>

<DrawPicto name="messages" x={f.left.a} y={0} size={17} />
<text class="b" x={f.left.a + 25} y="13">{t('tset.kept.time')}</text>
<text class="b" x={f.right.a} y="13">{t('tset.kept.space')}</text>
<rect class="bed" x={f.left.a} y={f.top - 4} width={f.left.b - f.left.a} height={f.end - f.top + 8} rx="8" />
<rect class="bed" x={f.right.a} y={f.top - 4} width={f.right.b - f.right.a} height={f.end - f.top + 8} rx="8" />

{#if f.principle}
  <text class="m" x={f.left.a + 12} y={written + 4}>{t('tset.kept.written')}</text>
  <text class="m" x={f.left.a + 12} y={held + 4}>{t('tset.kept.kept')}</text>
  <text class="m" x={f.left.b - 10} y={f.top + 14} text-anchor="end">{t('tset.kept.principle')}</text>
  {#each KEYS as k, i (i)}
    {@const x = f.left.a + 74 + (i + 0.5) * keyW}
    <rect x={x - 15} y={written - 13} width="30" height="26" rx="6" class:gone={!stays(i)} fill={stays(i) ? tint('produced', 'chip') : 'none'} stroke={stays(i) ? TINTS.produced : undefined} />
    <text class={stays(i) ? 'b' : 'm'} {x} y={written + 4} text-anchor="middle">{k}</text>
    {#if stays(i)}
      <path d={`M${x} ${written + 13}V${held - 13}`} stroke={TINTS.produced} stroke-width="7" opacity="0.28" />
      <rect x={x - 15} y={held - 13} width="30" height="26" rx="6" fill={tint('produced', 'chip')} stroke={TINTS.produced} />
      <text class="b" {x} y={held + 4} text-anchor="middle">{k}</text>
    {/if}
  {/each}
{:else}
  {#each f.timeTicks as tick (tick.ms)}
    <path class="grid" d={`M${tick.x} ${f.top - 4}V${f.end + 4}`} />
    <text class="m" x={tick.x} y={f.end + 19} text-anchor="middle">{lasts(tick.ms)}</text>
  {/each}
  <text class="b" x={f.left.b} y={f.end + 19} text-anchor="middle">{t('tset.kept.now')}</text>
{/if}

{#each f.rows as r (r.id)}
  <g data-testid={`topic-kept-${r.id}`} use:tip={told(r)}>
    {#if f.end - f.top >= 13 * f.rows.length}<text class={r.early ? 'b warn' : ''} x={f.mid} y={r.y + 4.5} text-anchor="middle">p{r.id}</text>{/if}
    {#if r.from !== null}
      <rect x={r.from} y={r.y - r.b / 2} width={f.left.b - r.from} height={r.b} rx="3" fill={tint('produced', 'bed')} stroke={TINTS.produced} stroke-width="0.9" />
      {#if r.lost !== null}<rect x={r.lost} y={r.y - r.b / 2} width={r.from - r.lost} height={r.b} fill="url(#gd-stuck)" />{/if}
    {/if}
    {#if r.to !== null}
      <rect x={f.right.a} y={r.y - r.b / 2} width={r.to - f.right.a} height={r.b} rx="3" fill={tint(r.early ? 'warn' : 'kept', 'bed')} stroke={TINTS[r.early ? 'warn' : 'kept']} stroke-width={r.early ? 1.8 : 0.9} />
    {:else}
      <rect x={f.right.a} y={r.y - r.b / 2} width={f.right.b - f.right.a} height={r.b} rx="3" fill="url(#gd-missing)" />
    {/if}
  </g>
{/each}

{#if nothing && !f.principle}
  <text class="m" x={(f.left.a + f.left.b) / 2} y={(f.top + f.end) / 2} text-anchor="middle">{nothing}</text>
{/if}

{#if f.shape}
  <text class="m" x={f.mid} y="13" text-anchor="middle">{count(facts.partitions.length)}</text>
  {#if f.shape.time}<path d={f.shape.time} fill={tint('produced', 'bed')} stroke={TINTS.produced} />{/if}
  {#if f.shape.lost}<path d={f.shape.lost} fill="url(#gd-stuck)" />{/if}
  <g data-testid="topic-kept-shape" use:tip={fills}><path d={f.shape.size} fill={tint('kept', 'bed')} stroke={TINTS.kept} /></g>
  {#if f.shape.unsized}<path d={f.shape.unsized} fill="url(#gd-missing)" />{/if}
  {#if f.shape.early && f.limitX !== null}
    <!-- The frame of the erased early lies over the silhouette: the pointer goes through it to its bubble. -->
    <rect x={f.right.a} y={f.top} width={f.limitX - f.right.a} height={f.shape.cut - f.top} fill={tint('warn', 'bed')} stroke={TINTS.warn} stroke-width="1.6" pointer-events="none" />
    <path class="cut" d={`M${f.left.a} ${f.shape.cut}H${f.right.b}`} />
    <text class="b warn" x={f.mid} y={f.top + 12} text-anchor="middle">{count(f.shape.early)}</text>
  {/if}
  <text class="m" x={f.mid} y={(f.shape.cut + f.end) / 2 + 4} text-anchor="middle">{count(f.shape.rest)}</text>
{/if}

{#if f.setX !== null}
  <path class="limit" d={`M${f.setX} ${f.top - 12}V${f.end + 4}`} />
  <text class="b" x={before ? f.setX - 8 : f.setX + 8} y={f.top - 13} text-anchor={before ? 'end' : 'start'}>{t('tset.kept.erasedAfter', { d: lasts(facts.setMs!) })}</text>
{:else if !f.principle}
  <text class="m" x={f.left.a} y={f.top - 13}>{t(facts.state === 'unread' ? 'tset.kept.timeUnread' : 'tset.kept.noTime')}</text>
{/if}
{#if reader}
  {@const edge = reader.bad ? TINTS.bad : TINTS.read}
  <!-- Drawn over the rows: the pointer goes through to the bubble of the partition under it. -->
  <g pointer-events="none">
    <path d={`M${reader.x} ${f.top - 4}V${f.end + 4}`} stroke={edge} stroke-width="2.2" />
    <rect class="tag" x={reader.left} y={reader.y - 13} width={reader.w} height="24" rx="7" stroke={edge} stroke-width="1.6" />
    <DrawPicto name="people" x={reader.left + 7} y={reader.y - 9} size={15} />
    <text class={reader.bad ? 'b bad' : ''} data-testid="topic-kept-reader" x={reader.left + 27} y={reader.y + 3.5}>{reader.words}</text>
  </g>
{/if}
{#if f.limitX !== null}
  <path class="limit" d={`M${f.limitX} ${f.top - 12}V${f.end + 4}`} style={facts.early ? 'stroke: var(--warn)' : undefined} />
  <text class="b" class:warn={facts.early > 0} x={f.limitX - 8} y={f.top - 13} text-anchor="end">{t('tset.kept.atMost', { size: bytes(facts.limit) })}</text>
{:else}
  <text class="m" x={f.right.b} y={f.top - 13} text-anchor="end">{t(facts.state === 'unread' ? 'tset.kept.sizeUnread' : 'tset.kept.noSize')}</text>
{/if}
<text class="m" x={f.right.a} y={f.end + 19}>0</text>
{#each f.sizeTicks as tick (tick.bytes)}
  <text class="m" x={tick.x} y={f.end + 19} text-anchor="middle">{bytes(tick.bytes)}</text>
{/each}

<style>
  .bed {
    fill: var(--text);
    opacity: 0.04;
  }
  .grid {
    stroke: var(--border);
    stroke-width: 0.8;
  }
  /* It crosses the shape, whose bubble says the fill. */
  .cut {
    pointer-events: none;
    stroke: var(--border-strong);
    stroke-dasharray: 3 3;
  }
  .limit {
    stroke: var(--text);
    stroke-width: 1.8;
    pointer-events: none;
  }
  .gone {
    stroke: var(--border-strong);
    stroke-dasharray: 4 3;
  }
  .tag {
    fill: var(--surface);
  }
</style>
