<script lang="ts">
  // One application of the list, drawn: its steps (boxes) and its stores (barrels), the machines present and those of before, the state it
  // keeps (a bar at the scale of the largest of the list) and its lag. What the list does not know is said, never counted as zero.
  import type { StreamItem } from '../lib/api';
  import { streamsStateTone } from '../lib/groupState';
  import { stateWord } from '../lib/groupStateText';
  import { bytes, dateTime, num, shortDate } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { whyText } from '../lib/streamsWhy';
  import { barrelFill, instanceCount, lagPath, lagTone, membersKnown, structureUnknown, silhouettes } from '../lib/streams';
  import { tip } from '../lib/tip';
  import CurveIcon from './CurveIcon.svelte';

  let { a, href, most, old = false }: { a: StreamItem; href: string; most: number; old?: boolean } = $props();

  const ins = $derived(a.instances);
  const before = $derived(ins?.before);
  // The instances are the machines of the last pass; `members` counts the threads of the group.
  const present = $derived(instanceCount(a) ?? 0);
  const absent = $derived(before && (before.state === 'dropped' || before.state === 'absent') ? Math.max(0, before.count - present) : 0);
  const sil = $derived(silhouettes(present, absent));
  // Stopped: machines known, none present, some before. The sentence says what matters first; the edge of the card takes its tone.
  const stopped = $derived(!old && !!ins?.known && present === 0 && before?.state === 'absent' && before.count > 0);
  // Stopped with no count of before to say: its own sentence; the date of the stop is said when it is known.
  const stoppedBare = $derived(!old && !!ins?.known && present === 0 && a.members === 0 && !stopped);
  const dropped = $derived(!old && !!ins?.known && before?.state === 'dropped' && before.count > 0);
  const kind = $derived(a.checks?.find((c) => ['one_copy', 'not_compacted', 'repart_stuck'].includes(c.check))?.check);
  // The pass judges the rise of the lag (a.lag_rising: null when it did not judge every step); "Rien à signaler" only when it judged everything.
  const rising = $derived(a.lag_rising === true);
  const tone = $derived(stopped || stoppedBare || before?.red ? 'bad' : a.checks?.length || rising ? 'warn' : '');
  const judged = $derived(!old && !!ins?.known && before?.state === 'stable' && Array.isArray(a.checks) && a.checks.length === 0 && a.anomalies.length === 0 && a.lag_rising === false && tone === '' && lagTone(a.lag, membersKnown(a), a.lag_known) === '');
  const say = $derived(
    stopped
      ? before?.drop_from
        ? t('streams.card.say.stoppedSince', { b: before?.count ?? 0, at: shortDate(before.drop_from) })
        : t('streams.card.say.stopped', { b: before?.count ?? 0 })
      : stoppedBare
        ? t('streams.card.say.stoppedBare')
        : kind && rising
        ? t(`streams.card.say.${kind}` as never).replace(/\.$/, '') + t('streams.card.say.risingAnd')
        : kind
          ? t(`streams.card.say.${kind}` as never)
          : dropped
            ? tn('streams.card.say.dropped', present, { b: before?.count ?? 0, at: before?.drop_from ? dateTime(before.drop_from) : '' }).trim() + (rising ? t('streams.card.say.risingSemi') : '.')
            : rising
            ? t('streams.card.say.rising')
            : judged
              ? t('streams.card.say.none')
              : '',
  );
  // The barrels of a card are at one scale: the largest store the pass knows fills its barrel.
  const sizes = $derived(a.store_sizes ?? []);
  const biggest = $derived(Math.max(0, ...sizes.map((s) => s.bytes ?? 0)));
  const fillOf = (i: number) => (sizes[i] ? barrelFill(sizes[i].bytes, biggest) : undefined);
  const steps = $derived(Math.min(a.subtopologies, 3));
  const barrels = $derived(Math.min(a.stores, 4));
  const curve = $derived(a.lag_known ? lagPath(a.lag_hour, 90, 22) : '');
  const fill = $derived(a.kept_total != null && most > 0 ? Math.max(2, Math.round((a.kept_total / most) * 100)) : 0);
</script>

<div class="card" class:bad={tone === 'bad'} class:warn={tone === 'warn'} data-tone={tone} data-testid="stream-row" data-app={a.name} data-confidence={a.confidence} data-state={a.state}>
  <div class="head">
    <CurveIcon name="streams" size={20} />
    <a class="mono name" {href} title={a.name} data-testid="stream-open">{a.name}</a>
    {#if a.confidence === 'probable'}<span class="badge" use:tip={t('streams.conf.probable.help')} data-testid="stream-confidence">{t('streams.conf.probable').toLowerCase()}</span>
    {:else}<span class="badge ok" use:tip={t('streams.conf.certain.help')} data-testid="stream-confidence">{t('streams.conf.certain').toLowerCase()}</span>{/if}
    {#if a.anomalies.length}<span class="badge bad" use:tip={t('streams.anomaly.help')} data-testid="stream-anomaly">{t('streams.anomaly')}</span>{/if}
    <span class="pill {streamsStateTone(a.state)}"><i></i>{stateWord(a.state)}</span>
  </div>
  {#if say}<div class:bad-ink={tone === 'bad'} data-testid="stream-say">{say}</div>{/if}
  <svg class="mini" viewBox="0 0 200 40" aria-hidden="true" data-testid="stream-mini">
    {#if structureUnknown(a)}
      <rect x="2" y="6" width="40" height="28" rx="6" class="box dash" />
    {:else}
      {#each Array.from({ length: steps }, (_, i) => i) as i (i)}<rect x={2 + i * 46} y="6" width="40" height="28" rx="6" class="box" />{/each}
      {#each Array.from({ length: barrels }, (_, i) => i) as i (i)}
        {@const f = fillOf(i)}
        <path d="M{10 + i * 14},22V30A5,2 0 0 0 {20 + i * 14},30V22" class="barrel" class:unknown={f === null} data-testid="stream-mini-barrel" data-fill={f == null ? '' : f.toFixed(2)} /><ellipse cx={15 + i * 14} cy="22" rx="5" ry="2" class="barrel top" />
        {#if f}<rect x={10.5 + i * 14} y={30 - Math.max(1.5, f * 8)} width="9" height={Math.max(1.5, f * 8)} class="fillbar" />{/if}
      {/each}
    {/if}
    <text x={2 + steps * 46 + 4} y="24" class="tx">{structureUnknown(a) ? '?' : a.subtopologies > 3 ? `+ ${num(a.subtopologies - 3)}` : `≥ ${num(a.subtopologies)}`}</text>
  </svg>
  {#if a.sources.length}<span class="muted small" data-testid="stream-sources">{tn('streams.card.sources', a.sources.length)}</span>{/if}
  <div class="ln" data-testid="stream-instances-line">
    <span class="l">{t('streams.card.inst')}</span>
    {#if !ins}<span class="muted">—</span>
    {:else if !ins.known}<span class="muted" data-testid="stream-locked"><CurveIcon name="lock" size={14} /> {t('streams.card.inst.unknown', { why: whyText(ins.why) })}</span>
    {:else}
      <span class="hosts" aria-hidden="true">
        {#each Array.from({ length: sil.drawn }, (_, i) => i) as i (i)}<CurveIcon name="machine" size={16} />{/each}{#if sil.more > 0}<span class="muted small">+ {sil.more}</span>{/if}{#each Array.from({ length: sil.absentDrawn }, (_, i) => i) as i (i)}<span class="off"><CurveIcon name="machine" size={14} /></span>{/each}{#if sil.absentMore > 0}<span class="muted small" data-testid="stream-absent-more">+ {sil.absentMore}</span>{/if}
      </span>
      <span class:bad-ink={before?.red} data-testid="stream-count">{stopped ? t('streams.card.inst.stopped', { b: before?.count ?? 0 }) : before && before.state === 'dropped' ? tn('streams.card.inst.drop', present, { b: before.count }) : tn('streams.card.inst.n', present)}{#if before?.state === 'dropped' && before.drop_from} · {dateTime(before.drop_from)}{/if}</span>
    {/if}
  </div>
  <div class="ln">
    <span class="l">{t('streams.card.kept')}</span>
    {#if a.kept_total != null}<span class="bar"><i style="width:{fill}%"></i></span><span>{bytes(a.kept_total)}</span>{:else}<span class="muted" use:tip={t('streams.card.kept.unknown.help', { why: whyText(a.kept_total_why) })}>—</span>{/if}
  </div>
  <div class="ln">
    <span class="l">{t('streams.card.lag')}</span>
    {#if curve}<svg class="spark" width="90" height="22" viewBox="0 0 90 22" aria-hidden="true" data-testid="stream-curve"><path d={curve} /></svg>{/if}
    <span class="lag {lagTone(a.lag, membersKnown(a), a.lag_known)}" data-testid="stream-lag">{#if a.lag_known}{num(a.lag)}{:else}<span class="muted" use:tip={t('streams.lag.unknown.help')}>—</span>{/if}</span>
  </div>
</div>

<style>
  .card {
    display: grid;
    gap: var(--s2);
    padding: var(--s3) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .name {
    flex: 0 1 auto;
    max-width: 22rem;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mini {
    width: 100%;
    max-width: 16rem;
    height: auto;
  }
  .box {
    fill: var(--layer);
    stroke: var(--border-strong);
  }
  .dash {
    stroke-dasharray: 4 3;
  }
  .barrel {
    fill: var(--accent);
    fill-opacity: 0.55;
    stroke: var(--accent);
  }
  .barrel.unknown {
    fill: none;
    stroke-dasharray: 2 2;
  }
  .fillbar {
    fill: var(--accent);
  }
  .top {
    fill-opacity: 0.8;
  }
  .tx {
    fill: var(--text);
    font-size: var(--t1);
  }
  .ln {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .l {
    flex: none;
    width: 6.5rem;
    color: var(--muted);
  }
  .hosts {
    display: inline-flex;
    gap: var(--s1);
  }
  .off {
    opacity: 0.35;
  }
  .bar {
    flex: 1 1 0;
    height: 0.55rem;
    border-radius: 999px;
    background: var(--layer);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent);
    opacity: 0.7;
  }
  .spark {
    flex: none;
  }
  .spark path {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .lag.warn {
    color: var(--warn-ink);
  }
  .lag.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .card.bad {
    border-color: var(--bad);
  }
  .card.warn {
    border-color: var(--warn);
  }
  .bad-ink {
    color: var(--bad-ink);
  }
  .badge.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .badge.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 500;
    background: var(--layer);
    border: 1px solid var(--border);
  }
  .pill i {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--role-follower);
  }
  .pill.ok i {
    background: var(--ok);
  }
  .pill.warn i {
    background: var(--warn);
  }
  .pill.bad i {
    background: var(--bad);
  }
</style>
