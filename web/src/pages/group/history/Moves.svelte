<script lang="ts">
  // Band 1, the rebalances: the ribbon is the group at work, each rebalance cuts it for as long as it lasted; up who comes, down who leaves.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { arrows } from '../../../lib/arrows';
  import { duration, timeOfDay } from '../../../lib/format';
  import { about, count, hour, list, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import { REST, type HistoryFrame, type Mark } from './frame';

  // `changed`: the changes that are only counted are chosen.
  let { frame: f, chosen = null, changed = false, onmove, onchanges }: { frame: HistoryFrame; chosen?: string | null; changed?: boolean; onmove: (id: string) => void; onchanges: () => void } = $props();

  const band = $derived(f.bands.move!);
  const c = $derived(band.y + band.h / 2);
  const moves = $derived(f.facts.story.moves);
  const spans = $derived(moves.filter((m) => m.exact));
  /** The rebalances that count: a branch that speaks of them opens only when there is one. */
  const worked = $derived(f.facts.story.turns > 0);
  const total = $derived(f.facts.story.stoppedMs / 1000);
  const period = $derived(about(f.model.now - f.facts.since));
  const more = $derived(f.facts.story.atLeast);
  const stop = $derived(f.facts.stop);
  const floor = $derived(f.facts.story.stoppedAtLeast);
  /** A duration as it is written: a bound is a minimum, an unmeasured one is not written. */
  const lasting = (x: { durationMs?: number; durationBound?: boolean }) => (x.durationMs === undefined ? null : x.durationBound ? t('ghistoryTab.top.atLeast', { n: duration(x.durationMs) }) : duration(x.durationMs));
  const partitions = $derived(tn('ghistoryTab.moves.partitions', f.whole.total.partitions));

  const sub = $derived.by(() => {
    if (f.facts.changes && !moves.length) return t('ghistoryTab.moves.epoch');
    if (spans.length === 1) return t('ghistoryTab.moves.in', { h: period });
    if (spans.length) return t(f.moves.some((m) => m.exact && m.w > 4) ? 'ghistoryTab.moves.wide' : 'ghistoryTab.moves.lines');
    if (moves.length) return t('ghistoryTab.moves.byMember');
    if (f.none) return t('ghistoryTab.moves.in', { h: period });
    return t('ghistoryTab.moves.share', { p: partitions, m: tn('ghistoryTab.moves.members', f.whole.members.length) });
  });

  const value = $derived.by((): { v: string; sub: string; warn?: boolean } => {
    const only = f.facts.changes;
    if (only) return { v: tn('ghistoryTab.moves.changes', only.count, { count: count(only.count) }), sub: only.last === null ? t('ghistoryTab.moves.inHour') : t('ghistoryTab.moves.inHourLast', { time: hour(only.last) }), warn: only.over };
    const one = worked && spans.length === 1 && moves.length === 1 ? spans[0] : null;
    if (one) {
      const d = lasting(one);
      const key = `${one.left.length ? 'ghistoryTab.moves.oneOut' : 'ghistoryTab.moves.oneIn'}${d === null ? 'Bare' : ''}` as 'ghistoryTab.moves.oneOut';
      return { v: t('ghistoryTab.moves.oneAt', { time: hour(one.at) }), sub: tn(key, one.left.length || one.joined.length, { d: d ?? '' }) };
    }
    if (worked && spans.length) {
      // « Each » only when every duration is written alike; else the longest, and how many in all.
      const written = spans.map(lasting);
      const same = written.every((w) => w !== null && w === written[0]);
      const longest = spans.filter((x) => x.durationMs !== undefined).sort((a, b) => b.durationMs! - a.durationMs!)[0];
      const d = same ? written[0]! : '';
      const most = longest ? t(longest.durationBound ? 'ghistoryTab.moves.longestAtLeast' : 'ghistoryTab.moves.longest', { d: duration(longest.durationMs!) }) : '';
      const totalSaid = floor ? t('ghistoryTab.top.atLeast', { n: span(total) }) : span(total);
      return {
        v: more ? t('ghistoryTab.moves.orMore', { n: count(f.facts.story.turns) }) : t('ghistoryTab.moves.many', { n: count(f.facts.story.turns), h: period }),
        sub: stop === 'none' ? t('ghistoryTab.moves.noFullStop') : more || stop === 'unknown' ? (same ? t('ghistoryTab.moves.eachIn', { h: period, d }) : longest ? t('ghistoryTab.moves.eachInMost', { h: period, d: most }) : t('ghistoryTab.moves.in', { h: period })) : same ? t('ghistoryTab.moves.each', { d, total: totalSaid }) : longest ? t('ghistoryTab.moves.eachMost', { total: totalSaid, d: most }) : t('ghistoryTab.moves.in', { h: period }),
        warn: stop === 'all' && total > (f.model.now - f.facts.since) * 0.05,
      };
    }
    const seen = (key: 'ghistoryTab.moves.changes' | 'ghistoryTab.moves.joins') => (more ? t('ghistoryTab.moves.orMore', { n: count(moves.length) }) : tn(key, moves.length, { count: count(moves.length) }));
    if (moves.some((m) => m.left.length)) return { v: seen('ghistoryTab.moves.changes'), sub: t('ghistoryTab.moves.seen') };
    if (moves.length) return { v: seen('ghistoryTab.moves.joins'), sub: t('ghistoryTab.moves.noStop') };
    return {
      v: t('ghistoryTab.moves.none'),
      sub: f.none ? t('ghistoryTab.moves.nobody') : f.model.cut ? t('ghistoryTab.moves.since', { time: hour(f.since) }) : t('ghistoryTab.moves.in', { h: period }),
    };
  });

  const counted = $derived(f.facts.changes ? `${tn('ghistoryTab.top.changes', f.facts.changes.count, { count: count(f.facts.changes.count) })}\n${t('ghistoryTab.moves.unnamedTip')}` : '');
  const clock = (m: Mark) => (m.move.vague ? t('ghistoryTab.moves.around', { time: timeOfDay(m.move.at * 1000) }) : timeOfDay(m.move.at * 1000, true));
  function said(m: Mark): string {
    const { joined, left } = m.move;
    const names = m.out ? left : joined;
    const who = names.length > 3 || !names.length ? tn('ghistoryTab.moves.who', names.length) : list(names);
    const after = m.members ?? f.whole.members.length;
    const members = tn('ghistoryTab.moves.members', after);
    const what =
      m.out && !after
        ? tn('ghistoryTab.moves.allOut', names.length, { who, p: partitions })
        : tn(m.out ? 'ghistoryTab.moves.out' : 'ghistoryTab.moves.back', names.length, { who, p: partitions, m: members });
    return [
      t('ghistoryTab.moves.tip', { time: clock(m), what }),
      m.generation === null ? '' : t('ghistoryTab.moves.generation', { v: m.previous === null ? String(m.generation) : `${m.previous} → ${m.generation}` }),
      m.exact ? (m.move.durationMs === undefined ? '' : t(m.move.durationBound ? 'ghistoryTab.moves.lastedAtLeast' : 'ghistoryTab.moves.lasted', { d: duration(m.move.durationMs) })) : t('ghistoryTab.moves.unseen'),
    ].filter(Boolean).join('\n');
  }
</script>

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="gh-rest" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="rest-low" /><stop offset="1" class="rest-high" /></linearGradient>
    <linearGradient id="gh-come" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="come-low" /><stop offset="1" class="come-high" /></linearGradient>
    <linearGradient id="gh-go" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="go-high" /><stop offset="1" class="go-low" /></linearGradient>
    <linearGradient id="gh-seen" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="seen-low" /><stop offset="1" class="seen-high" /></linearGradient>
  </defs>
</svg>

<svg class="picto" x={f.cols.t} y={c - 12} width="24" height="24" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.balance}</svg>
<text class="b" x={f.cols.t + 34} y={c - 2} font-size="15">{t('ghistoryTab.moves.title')}</text>
<text class="m" x={f.cols.t + 34} y={c + 15}>{f.share ? t('ghistoryTab.moves.shared') : f.model.manual && !f.none ? t('ghistoryTab.moves.unshared') : f.filtered ? t('ghistoryTab.wholeGroup') : sub}</text>
<text class="b" class:warn={value.warn} x={f.cols.v} y={c - 1} font-size="18" data-testid="group-ribbon-count">{value.v}</text>
<text class="m" x={f.cols.v} y={c + 17} data-testid={f.moves.length ? undefined : 'group-ribbon-none'}>{value.sub}</text>

{#if f.none}
  <line class="empty" x1={f.cols.a} x2={f.cols.b} y1={c} y2={c} />
{/if}
{#each f.rest as s, j (j)}
  <rect x={s.x} y={c - REST} width={s.w} height={2 * REST} rx={s.w > 12 ? 4 : 0} fill="url(#gh-rest)" />
{/each}
<g role="group" aria-label={t('ghistoryTab.moves.title')} use:arrows={f.moves}>
  {#if f.changes}
    <DrawPick label={counted} pressed={changed} onpick={onchanges} data-testid="group-ribbon-changes">
      <g use:tip={counted}>
        <rect class="hit" x={f.changes.x - 2} y={band.y} width={f.changes.w + 4} height={band.h} />
        <rect class="unsure" class:on={changed} x={f.changes.x + 0.5} y={band.y + 4} width={f.changes.w - 1} height={band.h - 8} rx="3" fill="url(#gh-seen)" />
      </g>
    </DrawPick>
  {/if}
  {#each f.moves as m, i (i)}
    <DrawPick label={said(m)} pressed={chosen === m.id} onpick={() => onmove(m.id)}>
      <g use:tip={said(m)}>
        <!-- Wider than the mark, so that a thin one can be pointed at. -->
        <rect class="hit" x={m.x - 2} y={m.y} width={m.w + 4} height={m.h} />
        <rect class:on={chosen === m.id} x={m.x + 0.3} y={m.y} width={m.w - 0.6} height={m.h} rx="1.5" fill={`url(#${m.out ? 'gh-go' : m.exact ? 'gh-come' : 'gh-seen'})`} />
      </g>
    </DrawPick>
  {/each}
</g>
{#if f.moves.length}
  <text class="m" x={f.cols.n + 92} y={c - band.h / 2 + 15} text-anchor="end">{t('ghistoryTab.moves.arrivals')}</text>
  <text class="m" x={f.cols.n + 92} y={c + band.h / 2 - 6} text-anchor="end">{t('ghistoryTab.moves.departures')}</text>
{/if}
{#if !f.gone?.ribbons.length}
  {#each f.bursts as b, i (i)}
    {@const y = band.y + 15}
    <text class="b halo" x={b.x} {y}>{hour(b.at)}</text>
    {#if b.next && b.next.x1 - b.next.x0 >= 80}
      {@const mid = (b.next.x0 + b.next.x1) / 2}
      <path class="arrow" d={`M${b.next.x0} ${y - 4}H${mid - 30}M${mid + 30} ${y - 4}H${b.next.x1}M${b.next.x1 - 5} ${y - 8}l5 4l-5 4`} />
      <text class="m halo" x={mid} {y} text-anchor="middle">{span(b.next.gap)}</text>
    {/if}
  {/each}
{/if}

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .rest-low {
    stop-color: color-mix(in srgb, var(--muted) 18%, var(--surface));
  }
  .rest-high {
    stop-color: color-mix(in srgb, var(--muted) 42%, var(--surface));
  }
  .come-low {
    stop-color: color-mix(in srgb, var(--warn) 50%, var(--surface));
  }
  .come-high {
    stop-color: var(--warn);
  }
  .go-high {
    stop-color: var(--bad);
  }
  .go-low {
    stop-color: color-mix(in srgb, var(--bad) 55%, var(--surface));
  }
  .seen-low {
    stop-color: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .seen-high {
    stop-color: var(--muted);
  }
  .empty {
    stroke: var(--border-strong);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .unsure {
    fill-opacity: 0.35;
    stroke: var(--muted);
    stroke-width: 1.2;
    stroke-dasharray: 3 3;
  }
  .on {
    stroke: var(--accent);
    stroke-dasharray: none;
    stroke-width: 2;
  }
  .arrow {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.4;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 5px;
  }
  text.warn {
    fill: var(--warn-ink);
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
