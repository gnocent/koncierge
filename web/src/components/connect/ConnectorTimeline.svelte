<script lang="ts">
  // The frise of a connector over the period of the band of dates: a line for the connector and one for each of its tasks with
  // its worker, coloured by state; above them the gestures and the changes (a person who acted through Koncierge, a change that no
  // gesture of Koncierge explains, a relapse, a configuration, a worker that changed). What is not known is hatched, never filled in
  // with the state before: before the oldest event of the journal, before the first complete reading (only the failures were kept),
  // while Connect did not answer, and what a period too busy left out. The curve of the lag of the sink, or the rate of the
  // source, comes under it on the same stretch of time (the slot).
  import type { Snippet } from 'svelte';
  import { tip } from '../../lib/tip';
  import { dateTime, shortDate, shortTime } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { isState, place, stateWord, type Lane, type Mark } from '../../lib/connectHistory';
  import ConnectGlyph from './ConnectGlyph.svelte';

  let {
    lanes,
    marks,
    from,
    to,
    observed,
    observedSay,
    curve,
    onmark,
  }: {
    lanes: Lane[];
    marks: Mark[];
    from: number;
    to: number;
    /** A date that the frise marks with a dashed line: the first complete reading, the first reading. */
    observed?: number;
    observedSay?: string;
    curve?: Snippet;
    onmark?: (line: string) => void;
  } = $props();

  const HOUR = 3_600_000;
  const STEPS = [HOUR, 3 * HOUR, 6 * HOUR, 12 * HOUR, 24 * HOUR, 48 * HOUR];
  /** The graduations of the axis: about seven, on whole hours (of the zone shown, when its offset is whole). */
  const ticks = $derived.by(() => {
    const step = STEPS.find((s) => (to - from) / s <= 8) ?? STEPS[STEPS.length - 1];
    const out: { at: number; label: string; day: boolean }[] = [];
    for (let at = Math.ceil(from / step) * step; at < to; at += step) {
      const day = step >= 24 * HOUR || shortTime(at) === '00:00';
      out.push({ at, label: day ? shortDate(at) : shortTime(at), day });
    }
    return out;
  });

  const say = (s: Lane['segs'][number]): string => {
    const span = `${dateTime(s.from)} → ${dateTime(s.to)}`;
    switch (s.cls) {
      case 'unknown':
        return `${t('connect.seg.unknown')} · ${span}`;
      case 'partial-ok':
        return `${t('connect.seg.partialOk')} · ${span}`;
      case 'partial-bad':
        return `${t('connect.seg.partialBad')} · ${span}`;
      case 'gap':
        return `${s.reason === 'not_read' ? t('connect.seg.notRead') : `${t('connect.seg.gap')}${s.reason ? ` (${t(`connect.gapWhy.${s.reason}` as Key)})` : ''}`} · ${span}`;
      case 'notloaded':
        return `${t('connect.seg.notLoaded')} · ${span}`;
      default:
        return `${stateWord(s.cls)}${s.worker ? ` · ${s.worker}` : ''} · ${span}`;
    }
  };

  const present = $derived(new Set(lanes.flatMap((l) => l.segs.map((s) => s.cls))));
  const legend = $derived(
    ['RUNNING', 'FAILED', 'PAUSED', 'UNASSIGNED', 'STOPPED', 'RESTARTING'].filter((s) => present.has(s)),
  );
  const unknowns = $derived(['unknown', 'partial-ok', 'partial-bad', 'gap', 'notloaded'].filter((s) => present.has(s)));
  /** Every stretch where nothing was known is a time that Koncierge was not reading: the legend does not say that Connect did not answer. */
  const onlyNotRead = $derived(lanes.every((l) => l.segs.every((s) => s.cls !== 'gap' || s.reason === 'not_read')));
  const unknownWord = $derived<Record<string, Key>>({
    unknown: 'connect.seg.unknown',
    'partial-ok': 'connect.seg.partialOk',
    'partial-bad': 'connect.seg.partialBad',
    gap: onlyNotRead ? 'connect.seg.notRead' : 'connect.seg.gap',
    notloaded: 'connect.seg.notLoaded',
  });
  const icons = $derived([...new Set(marks.map((m) => m.icon))]);
</script>

<div class="fr" data-testid="connector-timeline" data-from={from} data-to={to}>
  <div class="frow ax">
    <span class="lbl"></span>
    <div class="pl">
      {#each ticks as k (k.at)}<span class="tkx" class:day={k.day} style="left:{place(k.at, from, to)}%">{k.label}</span>{/each}
    </div>
  </div>
  <div class="frow mk" data-testid="timeline-marks">
    <span class="lbl">{t('connect.lane.marks')}</span>
    <div class="pl">
      {#each marks as m (m.line)}
        {@const x = place(m.at, from, to)}
        <button type="button" class="mkr" class:red={m.red} style="left:{x}%" use:tip={m.say} aria-label={m.say} data-testid="timeline-mark" data-icon={m.icon} onclick={() => onmark?.(m.line)}>
          <ConnectGlyph name={m.icon} size={15} />
        </button>
      {/each}
    </div>
  </div>
  {#each lanes as lane (lane.id)}
    <div class="frow" data-testid="timeline-lane" data-lane={lane.id}>
      <span class="lbl">
        {lane.task === undefined ? t('connect.lane.connector') : t('connect.lane.task', { id: String(lane.task) })}
        {#if lane.worker}<span class="w" title={lane.worker}>{lane.worker}</span>{/if}
      </span>
      <div class="pl">
        {#each lane.segs as s, i (i)}
          {@const a = place(s.from, from, to)}
          <span class="seg {s.cls}" class:state={isState(s.cls)} style="left:{a}%;width:{Math.max(place(s.to, from, to) - a, 0.15)}%" use:tip={say(s)} data-testid="timeline-seg" data-cls={s.cls}></span>
        {/each}
        {#if observed && observed > from && observed < to}
          <i class="vl obs" style="left:{place(observed, from, to)}%" use:tip={observedSay} data-testid="timeline-observed"></i>
        {/if}
      </div>
    </div>
  {/each}
  {#if curve}
    <div class="frow cv" data-testid="timeline-curve">
      <span class="lbl">{t('connect.lane.curve')}</span>
      <div class="pl">{@render curve()}</div>
    </div>
  {/if}
  <div class="lg" data-testid="timeline-legend">
    {#each legend as s (s)}<span><i class="sw seg {s}"></i>{stateWord(s)}</span>{/each}
    {#each unknowns as s (s)}<span><i class="sw seg {s}"></i>{t(unknownWord[s])}</span>{/each}
    {#each icons as ic (ic)}<span><ConnectGlyph name={ic} size={13} />{t(`connect.legend.${ic}` as Key)}</span>{/each}
  </div>
</div>

<style>
  .fr {
    --lw: 12.5rem;
    position: relative;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
    padding: var(--s1) 0 var(--s1);
  }
  .frow {
    display: grid;
    grid-template-columns: var(--lw) minmax(0, 1fr);
    align-items: center;
    min-height: 26px;
  }
  .lbl {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .lbl .w {
    overflow: hidden;
    color: var(--muted);
    font-family: var(--mono); font-size: var(--t1);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pl {
    position: relative;
    height: 20px;
    margin-right: var(--s3);
  }
  .ax .pl {
    height: 18px;
    border-bottom: 1px solid var(--border-strong);
  }
  .mk .pl {
    height: 24px;
  }
  .cv .pl {
    height: auto;
    min-height: 96px;
  }
  .tkx {
    position: absolute;
    top: 2px;
    transform: translateX(-50%);
    color: var(--muted);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .tkx.day {
    color: var(--text);
    font-weight: 600;
  }
  .seg {
    position: absolute;
    top: 3px;
    min-width: 2px;
    height: 14px;
    border-radius: 0;
  }
  .seg.state {
    background: var(--c, var(--role-follower));
  }
  .seg.RUNNING {
    --c: color-mix(in srgb, var(--ok) 55%, var(--surface));
  }
  .seg.FAILED {
    --c: var(--bad);
  }
  .seg.PAUSED {
    --c: color-mix(in srgb, var(--series-4) 45%, var(--surface));
  }
  .seg.UNASSIGNED {
    --c: var(--warn);
  }
  .seg.STOPPED {
    --c: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .seg.RESTARTING {
    --c: var(--series-2);
  }
  .seg.unknown {
    border: 1px dashed color-mix(in srgb, var(--muted) 50%, transparent);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 30%, transparent) 0 3px, transparent 3px 7px);
  }
  .seg.partial-bad {
    background: repeating-linear-gradient(135deg, var(--bad) 0 3px, color-mix(in srgb, var(--bad) 25%, var(--surface)) 3px 6px);
  }
  .seg.partial-ok {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--ok) 50%, var(--surface)) 0 3px, var(--surface) 3px 6px);
  }
  .seg.gap {
    border: 1px dashed var(--warn);
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--warn) 40%, transparent) 0 3px, transparent 3px 7px);
  }
  .seg.notloaded {
    border: 1px dotted var(--accent);
    background: repeating-linear-gradient(90deg, color-mix(in srgb, var(--accent) 18%, transparent) 0 2px, transparent 2px 6px);
  }
  .vl {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 0;
  }
  .vl.obs {
    border-left: 2px dashed var(--accent);
  }
  .mkr {
    position: absolute;
    top: 2px;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    line-height: 0;
    transform: translateX(-50%);
    cursor: pointer;
  }
  .mkr.red {
    filter: drop-shadow(0 0 1px var(--bad));
  }
  .lg {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin: var(--s1) var(--s2) 0;
    color: var(--muted);
    font-size: var(--t1);
  }
  .lg span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .lg .sw {
    position: static;
    display: inline-block;
    width: 16px;
    height: 9px;
    border-radius: 999px;
    background-color: var(--c, transparent);
  }
</style>
