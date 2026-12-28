<script lang="ts">
  // Band 4, the commits a minute: a low histogram, nothing where nothing was read. Without a measure, the band says why instead of a curve.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { about, count, DASH, when } from '../../../lib/groupSay';
  import { t, type Key } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import type { HistoryFrame } from './frame';
  import { commitBars, commitHoles, commitSaid } from './marks';

  /** `onpick`: the band opens the commits of each partition. */
  let { frame: f, chosen = false, onpick }: { frame: HistoryFrame; chosen?: boolean; onpick?: () => void } = $props();

  const band = $derived(f.bands.commit!);
  const c = $derived(band.y + band.h / 2);
  const base = $derived(band.y + band.h);
  const commits = $derived(f.facts.commits);
  const drawn = $derived(commitBars(commits.slices, f.x, base, band.h));
  const bars = $derived(drawn.bars.map((b) => `M${b.x} ${base}V${b.y}h${b.w}V${base}Z`).join(''));
  const crest = $derived(drawn.bars.map((b) => `M${b.x} ${b.y}h${b.w}`).join(''));
  /** When the last member left, if that is known. */
  const left = $derived(f.none && f.facts.moment?.kind === 'gone' ? f.facts.moment.at : null);
  const read = $derived(commits.slices.at(-1));
  const idle = $derived(f.none ? commitSaid(commits, left) : null);
  const since = $derived(idle?.kind === 'since' ? idle.at : null);

  const value = $derived.by((): { v: string; sub: string; bad?: boolean } => {
    if (commits.why) return { v: DASH, sub: t('ghistoryTab.commits.unmeasured') };
    if (idle?.kind === 'unknown') return { v: DASH, sub: t('ghistoryTab.commits.unmeasured') };
    if (idle)
      return {
        v: '0',
        sub: idle.kind === 'zero' ? t('ghistoryTab.commits.noneIn', { h: about(f.model.now - f.facts.since) }) : t('ghistoryTab.commits.noneSince', { time: when(idle.at, f.model.now) }),
        bad: true,
      };
    return { v: t('ghistoryTab.commits.perMin', { n: count(commits.now) }), sub: t('ghistoryTab.commits.most', { n: count(commits.most) }) };
  });
</script>

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="gh-commit" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="high" /><stop offset="1" class="low" /></linearGradient>
  </defs>
</svg>

<g use:tip={t('ghistoryTab.commits.tip')}>
  <svg class="picto" data-testid="curve-icon" data-icon="stamp" x={f.cols.t} y={c - 12} width="24" height="24" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.stamp}</svg>
  <text class="b" x={f.cols.t + 34} y={c - 2} font-size="15">{t('ghistoryTab.commits.title')}</text>
  <text class="m" x={f.cols.t + 34} y={c + 15}>{t(f.filtered ? 'ghistoryTab.wholeGroup' : 'ghistoryTab.commits.sub')}</text>
</g>
<text class="b" class:bad={value.bad} x={f.cols.v} y={c - 1} font-size="18">{value.v}</text>
<text class="m" x={f.cols.v} y={c + 17}>{value.sub}</text>

{#snippet drawing()}
  {#if commits.why}
    <rect x={f.cols.a} y={band.y} width={f.cols.b - f.cols.a} height={band.h} fill="url(#gd-missing)" opacity="0.55" />
    <foreignObject x={f.cols.a} y={band.y} width={f.cols.b - f.cols.a} height={band.h}>
      <div class="why" data-testid="group-commits-nocurve"><span>{t(commits.why as Key, { error: DASH })}</span></div>
    </foreignObject>
  {:else}
    {#each commitHoles(commits.slices) as g, i (i)}
      <rect data-testid="history-commit-hole" x={f.x(g.from)} y={band.y} width={Math.max(0, f.x(g.to) - f.x(g.from))} height={band.h} fill="url(#gd-missing)" opacity="0.55" />
    {/each}
    {#if bars}
      <path d={bars} fill="url(#gh-commit)" />
      <path class="crest" d={crest} />
    {/if}
    {#if commits.lateSince !== null && read}
      {@const from = f.x(read.to)}
      <g use:tip={t('ghistoryTab.commits.late', { time: when(commits.lateSince, f.model.now) })}>
        <rect x={from} y={band.y} width={Math.max(0, f.cols.b - from)} height={band.h} fill="url(#gd-missing)" opacity="0.55" />
      </g>
    {/if}
    {#if since !== null}
      <line class="base" x1={f.cols.a} x2={f.x(since)} y1={base} y2={base} />
      <line class="nobody" x1={f.x(since)} x2={f.cols.b} y1={base} y2={base} />
    {:else if idle?.kind === 'zero'}
      <line class="nobody" x1={f.cols.a} x2={f.cols.b} y1={c} y2={c} />
    {:else}
      <line class="base" x1={f.cols.a} x2={f.cols.b} y1={base} y2={base} />
    {/if}
  {/if}
  {#if onpick}<rect class="hit" x={f.cols.a} y={band.y} width={f.cols.b - f.cols.a} height={band.h} />{/if}
  <!-- Each slice read says its value: one that was read at 0 has no bar, one that was not read has nothing to point at. -->
  {#each commits.slices as s, i (i)}
    <rect class="hit" data-testid="history-commit-slice" data-v={s.v} x={f.x(s.from)} y={band.y} width={Math.max(0, f.x(s.to) - f.x(s.from))} height={band.h} use:tip={`${when(s.from, f.model.now)} : ${t('ghistoryTab.commits.perMin', { n: count(s.v) })}`} />
  {/each}
{/snippet}

{#if onpick}
  <DrawPick label={t('ghistoryTab.commits.pick')} pressed={chosen} {onpick}>{@render drawing()}</DrawPick>
{:else}
  {@render drawing()}
{/if}

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .high {
    stop-color: var(--series-2);
    stop-opacity: 0.16;
  }
  .low {
    stop-color: var(--series-2);
    stop-opacity: 0.5;
  }
  .crest {
    fill: none;
    stroke: var(--series-2);
    stroke-width: 1.6;
  }
  .base {
    stroke: var(--border-strong);
  }
  .nobody {
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .hit {
    fill: transparent;
  }
  .why {
    display: flex;
    height: 100%;
    align-items: center;
    justify-content: center;
    padding: 0 var(--s3);
    box-sizing: border-box;
    font-size: var(--t2);
    line-height: 1.3;
    text-align: center;
    color: var(--text);
  }
  .why span {
    background: var(--surface);
    padding: 0 var(--s2);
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
