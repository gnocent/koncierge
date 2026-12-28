<script lang="ts">
  // The block « Bilan » of a job that is over (v34, RE-9): what the preview planned face to what happened, as bars (duration, bytes,
  // partitions, elections, speed per receiver; a gap of 10 % or more is marked), then the summary of v33 as it is, and the failures by reason.
  import Info from '../Info.svelte';
  import MoveFailures from './MoveFailures.svelte';
  import MoveSummary from './MoveSummary.svelte';
  import { throttle } from '../../lib/actions';
  import type { MoveJob, MoveSummary as Summary } from '../../lib/api';
  import { bytes, duration, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';

  let {
    job,
    summary,
    canAct,
    onnext,
    failures,
    picked,
    pick,
  }: {
    job: MoveJob;
    summary: Summary | undefined;
    canAct: boolean;
    onnext: () => void;
    failures: { error: string; n: number }[];
    picked: string | undefined;
    pick: (error: string | undefined) => void;
  } = $props();

  const GAP = 0.1;
  interface Bar {
    id: string;
    planned: number;
    real: number;
    text: (n: number) => string;
  }
  const sum = (o: Partial<Record<string, number>> | undefined) => Object.values(o ?? {}).reduce((a: number, n) => a + (n ?? 0), 0);
  const bars = $derived.by(() => {
    const out: Bar[] = [];
    if (!summary) return out;
    const est = job.estimate_high_s ?? job.estimate_low_s;
    if (est && summary.running_ms > 0) out.push({ id: 'duration', planned: est * 1000, real: summary.running_ms, text: (n) => duration(n) });
    const plannedBytes = sum(job.bytes);
    if (plannedBytes > 0) out.push({ id: 'bytes', planned: plannedBytes, real: job.bytes.done ?? 0, text: bytes });
    const plannedParts = sum(job.counts);
    if (plannedParts > 0) out.push({ id: 'partitions', planned: plannedParts, real: job.counts.done ?? 0, text: (n) => num(n) });
    const el = (job.elections?.done ?? 0) + (job.elections?.failed ?? 0);
    if (el > 0) out.push({ id: 'elections', planned: el, real: job.elections?.done ?? 0, text: (n) => num(n) });
    if (summary.rate_per_receiver && job.rate > 0) out.push({ id: 'rate', planned: job.rate, real: summary.rate_per_receiver, text: (n) => throttle(n) });
    return out;
  });
  const gap = (b: Bar) => Math.abs(b.real - b.planned) / b.planned >= GAP;
  const scale = (b: Bar) => Math.max(b.planned, b.real, 1);
</script>

<section class="bilan" data-testid="move-bilan" aria-label={t('phys.moves.bilan.title' as Key)}>
  <header>
    <h3>{t('phys.moves.bilan.title' as Key)}</h3>
    <Info text={t('phys.moves.bilan.help' as Key)} />
  </header>
  {#if !summary}
    <!-- the job is not over: only its failures are here -->
  {:else if bars.length}
    <ul class="bars">
      {#each bars as b (b.id)}
        <li data-testid={`move-bilan-${b.id}`} data-gap={gap(b)}>
          <span class="l">{t(`phys.moves.bilan.${b.id}` as Key)}</span>
          <span class="track" aria-hidden="true">
            <i class="plan" style:width={`${(b.planned / scale(b)) * 100}%`}></i>
            <i class="real" style:width={`${(b.real / scale(b)) * 100}%`}></i>
          </span>
          <span class="v">{b.text(b.real)} / {b.text(b.planned)}{#if gap(b)} <b class="warn" data-testid={`move-bilan-${b.id}-gap`} title={t('phys.moves.bilan.gap' as Key)}>≠</b>{/if}</span>
        </li>
      {/each}
    </ul>
    {#if !summary.rate_per_receiver}<p class="muted small" data-testid="move-bilan-rate-none">{t('phys.moves.bilan.norate' as Key)}</p>{/if}
    <p class="leg muted small"><span><i class="sw plan"></i>{t('phys.moves.bilan.planned' as Key)}</span> <span><i class="sw real"></i>{t('phys.moves.bilan.real' as Key)}</span></p>
  {:else}
    <p class="muted" data-testid="move-bilan-none">{t('phys.moves.bilan.none' as Key)}</p>
  {/if}
  {#if summary}<MoveSummary {job} {summary} {canAct} {onnext} />{/if}
  {#if failures.length}
    <MoveFailures {failures} total={job.counts.failed ?? 0} {picked} {pick} />
  {/if}
</section>

<style>
  .bilan {
    margin: 0 0 var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .bars {
    list-style: none;
    margin: 0 0 var(--s2);
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .bars li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t2);
    min-width: 0;
  }
  /* The column is narrow: the bar takes a line of its own, under its name and figures. */
  .track {
    grid-row: 2;
    grid-column: 1 / -1;
    position: relative;
    height: 10px;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .track i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
  }
  i.plan {
    background: repeating-linear-gradient(135deg, var(--accent-soft, var(--layer)) 0 4px, transparent 4px 8px);
    box-shadow: inset 0 0 0 1px var(--accent, var(--border));
  }
  i.real {
    height: 5px;
    top: 2.5px;
    bottom: auto;
    background: var(--accent, var(--role-moving));
  }
  li[data-gap='true'] i.real {
    background: var(--warn);
  }
  .v {
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .warn {
    color: var(--warn-ink, var(--warn));
  }
  .leg {
    display: flex;
    gap: var(--s4);
    flex-wrap: wrap;
    margin: 0 0 var(--s2);
  }
  .sw {
    display: inline-block;
    width: 14px;
    height: 8px;
    margin-right: var(--s1);
    border-radius: var(--r1);
    vertical-align: middle;
  }
  .sw.plan {
    background: repeating-linear-gradient(135deg, var(--accent-soft, var(--layer)) 0 4px, transparent 4px 8px);
    box-shadow: inset 0 0 0 1px var(--accent, var(--border));
  }
  .sw.real {
    background: var(--accent, var(--role-moving));
  }
  .small {
    font-size: var(--t1);
  }
</style>
