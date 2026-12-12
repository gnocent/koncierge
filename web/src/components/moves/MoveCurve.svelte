<script lang="ts">
  // The curve of a job: the bytes it copied, read by the collection (a point for each reading of the sizes of the replicas),
  // the stretches during which it was paused, what follows at the speed seen with its range, the slope at the full throttle, the
  // estimate of the preview, and the instant of the last reading.
  import Info from '../Info.svelte';
  import type { MoveJob, MoveProgress } from '../../lib/api';
  import { bytes, shortTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { launchEnd, pauses } from '../../lib/moves';

  let { job, progress }: { job: MoveJob; progress: MoveProgress } = $props();

  const W = { left: 50, right: 880, top: 20, bottom: 190 };
  const samples = $derived(progress.samples);
  const eta = $derived(progress.eta);
  const total = $derived(Math.max(1, progress.to_copy));
  const last = $derived(samples[samples.length - 1]);
  const launch = $derived(launchEnd(job));
  const stops = $derived(pauses(samples));
  const t0 = $derived(Math.min(job.created, samples[0]?.at ?? job.created));
  // What the slope at the full throttle would be: every broker that receives holds its limit.
  const full = $derived(last && last.receivers > 0 && job.rate > 0 ? last.receivers * job.rate : 0);
  const fullEnd = $derived(last && full > 0 ? last.at + ((total - Math.min(total, last.copied)) / full) * 1000 : undefined);
  const t1 = $derived.by(() => {
    const ends = [last?.at ?? t0, eta?.end_high_ms ?? 0, eta?.end_ms ?? 0, launch ? launch.high || launch.low : 0].filter((n) => n > 0);
    const end = Math.max(...ends);
    return end + (end - t0) * 0.04;
  });
  const x = (ms: number) => W.left + ((ms - t0) / Math.max(1, t1 - t0)) * (W.right - W.left);
  const y = (b: number) => W.bottom - (Math.min(b, total) / total) * (W.bottom - W.top);
  const pt = (ms: number, b: number) => `${x(ms).toFixed(1)},${y(b).toFixed(1)}`;

  const line = $derived(
    samples.length ? [`${pt(t0, 0)}`, ...samples.map((s) => pt(s.at, s.copied))].join(' L') : '',
  );
  const area = $derived(samples.length ? `M${line} L${pt(last.at, 0)} L${pt(t0, 0)} Z` : '');
  const ticks = $derived.by(() => {
    const steps = [5, 15, 30, 60, 120, 360, 720, 1440].map((m) => m * 60_000);
    const step = steps.find((s) => (t1 - t0) / s <= 8) ?? steps[steps.length - 1];
    const out: number[] = [];
    for (let at = Math.ceil(t0 / step) * step; at < t1; at += step) out.push(at);
    return out;
  });
  const marks = $derived([1, 2, 3, 4].map((i) => (total / 4) * i));
</script>

{#if samples.length >= 2 && last}
  <div class="curve" data-testid="move-curve" data-pauses={stops.length} data-readings={samples.length}>
    <div class="ch">
      <b>{t('move.curve.title')}</b>
      <span class="muted">{t('move.curve.since', { time: shortTime(job.created) })}</span>
      <span class="spacer"></span>
      <Info text={t('move.curve.help')} />
    </div>
    <svg viewBox="0 0 900 218" role="img" aria-label={t('move.curve.label')}>
      <defs>
        <pattern id="hz-{job.id}" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="6" height="6" fill="color-mix(in srgb, var(--warn) 10%, transparent)" />
          <line x1="0" y1="0" x2="0" y2="6" stroke="var(--warn)" stroke-width="2" opacity=".55" />
        </pattern>
      </defs>
      <g class="gl">
        {#each marks as m (m)}<line x1={W.left} y1={y(m)} x2={W.right} y2={y(m)} />{/each}
      </g>
      <line class="ax" x1={W.left} y1={W.bottom} x2={W.right} y2={W.bottom} />
      <text x={W.left - 6} y={W.bottom + 3} text-anchor="end">0</text>
      {#each marks as m (m)}<text x={W.left - 6} y={y(m) + 3} text-anchor="end">{bytes(m)}</text>{/each}
      <g text-anchor="middle">
        {#each ticks as at (at)}<text x={x(at)} y="214">{shortTime(at)}</text>{/each}
      </g>
      <line class="tot" x1={W.left} y1={W.top} x2={W.right} y2={W.top} />
      <text x={W.left + 4} y="15" style="fill: var(--ok-ink)">{t('move.curve.total', { size: bytes(progress.to_copy) })}</text>
      {#each stops as p (p.from)}
        <rect data-testid="move-curve-pause" x={x(p.from)} y={W.top} width={Math.max(2, x(p.to) - x(p.from))} height={W.bottom - W.top} fill={`url(#hz-${job.id})`} />
        <text x={(x(p.from) + x(p.to)) / 2} y="36" text-anchor="middle" style="fill: var(--warn-ink)">{t('move.curve.pause')}</text>
      {/each}
      <path class="area" d={area} />
      <path class="done" d={`M${line}`} />
      {#if eta?.end_ms && eta.state !== 'paused'}
        {#if eta.end_low_ms && eta.end_high_ms}
          <polygon class="cone" points={`${pt(last.at, last.copied)} ${pt(eta.end_low_ms, total)} ${pt(eta.end_high_ms, total)}`} />
        {/if}
        <path class="proj" d={`M${pt(last.at, last.copied)} L${pt(eta.end_ms, total)}`} />
        {#if eta.end_low_ms && eta.end_high_ms}
          <path d={`M${x(eta.end_low_ms)},10 V16 M${x(eta.end_low_ms)},13 H${x(eta.end_high_ms)} M${x(eta.end_high_ms)},10 V16`} class="rng" />
          <text x={Math.min((x(eta.end_low_ms) + x(eta.end_high_ms)) / 2, W.right - 90)} y="8" text-anchor="middle" style="fill: var(--role-moving); font-weight: 600">{t('move.curve.end', { from: shortTime(eta.end_low_ms), to: shortTime(eta.end_high_ms) })}</text>
        {/if}
      {/if}
      {#if fullEnd !== undefined && job.state !== 'paused'}
        {@const thrX = Math.min(W.right, x(fullEnd) - 4, x(last.at) - 6)}
        <path class="thr" d={`M${pt(last.at, last.copied)} L${pt(fullEnd, total)}`} />
        <!-- Too close to the axis for a label that ends there: it starts after the line instead (an end soon after the launch). -->
        <text x={thrX < W.left + 220 ? Math.min(Math.max(x(fullEnd), x(last.at)) + 6, W.right - 220) : thrX} y="58" text-anchor={thrX < W.left + 220 ? 'start' : 'end'}>{t('move.curve.throttle', { time: shortTime(fullEnd) })}</text>
      {/if}
      <line class="now" x1={x(last.at)} y1="14" x2={x(last.at)} y2={W.bottom} />
      <circle cx={x(last.at)} cy={y(last.copied)} r="3.6" fill="var(--role-moving)" stroke="var(--panel)" stroke-width="1.4" />
      <text x={x(last.at) > W.right - 150 ? x(last.at) - 6 : x(last.at) + 5} y={y(last.copied) + 12} text-anchor={x(last.at) > W.right - 150 ? 'end' : 'start'}>{t('move.curve.now', { time: shortTime(last.at), size: bytes(last.copied) })}</text>
      {#if launch}
        <line class="lnch" x1={x(launch.low)} y1="198" x2={x(launch.high || launch.low)} y2="198" />
        <text x={(x(launch.low) + x(launch.high || launch.low)) / 2} y="184" text-anchor="middle" style="fill: var(--warn-ink)">{t('move.curve.launch')}</text>
      {/if}
    </svg>
    <div class="key">
      <span><i></i>{t('move.curve.key.copied')}</span>
      <span><i class="p"></i>{t('move.curve.key.proj')}</span>
      <span><i class="t"></i>{t('move.curve.key.thr')}</span>
      {#if stops.length}<span><i class="z"></i>{t('move.curve.key.pause')} ({shortTime(stops[0].from)} – {shortTime(stops[0].to)})</span>{/if}
      {#if launch}<span><i class="l"></i>{t('move.curve.key.launch')}</span>{/if}
    </div>
  </div>
{/if}

<style>
  .curve {
    border: 1px solid var(--tile-border);
    border-radius: var(--r2);
    background: var(--surface);
    padding: var(--s2) var(--s2) var(--s1);
    margin: 0 0 var(--s2);
  }
  .ch {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
    font-size: var(--t1);
    margin-bottom: var(--s1);
  }
  .ch b {
    font-size: var(--t1);
  }
  svg {
    display: block;
    width: 100%;
    height: auto;
  }
  text {
    font-family: var(--font);
    font-size: var(--t1);
    font-weight: normal;
    line-height: normal;
    fill: var(--muted);
  }
  .gl {
    stroke: var(--border);
    stroke-width: 1;
  }
  .ax {
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .done {
    fill: none;
    stroke: var(--role-moving);
    stroke-width: 2.2;
    stroke-linejoin: round;
  }
  .area {
    fill: color-mix(in srgb, var(--role-moving) 13%, transparent);
  }
  .proj {
    fill: none;
    stroke: var(--role-moving);
    stroke-width: 1.6;
    stroke-dasharray: 5 4;
  }
  .cone {
    fill: color-mix(in srgb, var(--role-moving) 10%, transparent);
    stroke: none;
  }
  .rng {
    stroke: var(--role-moving);
    stroke-width: 1.4;
    fill: none;
  }
  .thr {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.2;
    stroke-dasharray: 2 3;
  }
  .now {
    stroke: var(--text);
    stroke-width: 1.2;
  }
  .tot {
    stroke: var(--ok);
    stroke-width: 1.2;
    stroke-dasharray: 6 3;
  }
  .lnch {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    font-size: var(--t1);
    color: var(--muted);
    margin-top: 0;
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .key i {
    display: inline-block;
    width: 16px;
    height: 0;
    border-top: 2px solid var(--role-moving);
  }
  .key i.p {
    border-top-style: dashed;
  }
  .key i.t {
    border-top: 2px dotted var(--muted);
  }
  .key i.l {
    border-top: 3px solid var(--warn);
  }
  .key i.z {
    width: 12px;
    height: 10px;
    border: 1px solid var(--warn);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 40%, transparent) 0 2px, transparent 2px 4px);
  }
</style>
