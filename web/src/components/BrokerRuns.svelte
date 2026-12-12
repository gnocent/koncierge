<script lang="ts">
  // The life of a broker: how it left and came back over 15 days, how many times in the last 24 hours, since when it runs.
  // Read from the history; nothing is asked of the cluster.
  import { untrack } from 'svelte';
  import { api, type BrokerRuns, type RunLine } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { leftOf, marksIn, noneSpan, pendingDeparture, runningIn, startedShown } from '../lib/brokerRuns';
  import { dateTime, duration, shortDate, timeOfDay } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Icon from './Icon.svelte';

  let { cluster, id, at, silentSince, lost = false }: { cluster: string; id: number; at: number | undefined; /** The broker is set aside by the collection since then (ms). */ silentSince?: number; /** The page knows the broker lost now. */ lost?: boolean } = $props();

  const DAY = 24 * 3_600_000;
  const KEPT = 15 * DAY;
  /** Lines shown: the latest departures, the rest is counted. */
  const SHOWN = 5;

  // The red of the count is the threshold of the shipped rule `broker_restarts` (« more than n in 24 h »), as set in the settings of the server.
  // 3 is its default, kept while the rules are not read.
  let limit = $state(3);
  $effect(() => {
    const c = cluster;
    const ctrl = new AbortController();
    api.rulesView(c, undefined, ctrl.signal).then(
      (v) => {
        const r = v.thresholds.find((x) => x.name === 'broker_restarts');
        if (r) limit = r.value;
      },
      () => {},
    );
    return () => ctrl.abort();
  });

  const poll = new Poll();
  let runs = $state.raw<BrokerRuns | null>(null);
  /** The last reading failed and nothing of this broker and date is held. */
  const failed = $derived(poll.status === 'failed' && !runs);

  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      // Another cluster, broker or date: the figures of the previous one are not kept.
      runs = null;
      poll.start(async (signal) => {
        const r = await api.brokerRuns(c, b, d, signal);
        if (!signal.aborted) runs = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const end = $derived(runs?.at ?? at ?? Date.now());
  const items = $derived(runs?.items ?? []);
  const read = $derived(runs?.state === 'live');
  const pending = $derived(pendingDeparture(items, lost));
  const span = $derived(noneSpan(end, KEPT, clusters.byId(cluster)?.history_from));
  const lines = $derived(items.slice(0, SHOWN));
  // The bar of the last 24 hours: the green is the time it ran, a mark is a departure.
  const from = $derived(end - DAY);
  const pos = (ms: number) => Math.min(100, Math.max(0, ((ms - from) / DAY) * 100));
  const runningBars = $derived(runningIn(items, from, end, read).map((g) => ({ left: pos(g.from), width: pos(g.to) - pos(g.from) })));
  const marks = $derived(marksIn(items, from, end).map((l) => ({ left: pos(leftOf(l) ?? 0), how: l.how ?? 'unknown' })));

  const howOf = (l: RunLine) => l.how ?? 'unknown';
  const noteOf = (l: RunLine) => (howOf(l) === 'abrupt' ? t('runs.note.abrupt') : howOf(l) === 'clean' ? (l.how_by === 'fetch' ? t('runs.note.fetch') : '') : t('runs.note.unknown'));
  const when = (l: RunLine) => {
    if (!l.left_at && l.back_at) return t('runs.backOnly', { at: dateTime(l.back_at) });
    const a = l.left_at ? dateTime(l.left_at) : '—';
    return l.back_at ? `${a} → ${l.left_at && shortDate(l.left_at) === shortDate(l.back_at) ? timeOfDay(l.back_at) : dateTime(l.back_at)}` : a;
  };
  const friseHref = $derived(href(`/c/${enc(cluster)}/events`, { subject: id, win: '24h', at: router.query.get('at') }));
  const rulesHref = $derived(href(`/c/${enc(cluster)}/alerts`, { view: 'rules' }));
</script>

{#if !runs && failed}
  <section class="panel zone" data-testid="broker-runs-failed" aria-label={t('runs.title')} data-anchor="runs">
    <header><h2><Icon name="events" size={16} /> {t('runs.title')}</h2></header>
    <p class="muted">{t('common.error', { msg: poll.message })}</p>
  </section>
{:else if runs}
  <section class="panel zone" data-testid="broker-runs" data-state={runs.state} aria-label={t('runs.title')} data-anchor="runs">
    <header>
      <h2><Icon name="events" size={16} /> {t('runs.title')}</h2>
      {#if read && runs.restarts_24h !== undefined}
        <span class="badge" class:tone-bad={runs.restarts_24h > limit} data-testid="runs-count">{runs.at_least ? tn('runs.atLeast', runs.restarts_24h) : tn('runs.count', runs.restarts_24h)}</span>
      {/if}
      {#if startedShown(runs.started_at, pending) && runs.started_at}<span class="muted small" data-testid="runs-started">{t('runs.started', { at: timeOfDay(runs.started_at), d: duration(Math.max(0, end - runs.started_at)) })}</span>{/if}
      <span class="spacer"></span>
      <a data-go class="act sm" href={friseHref} data-testid="runs-frise"><Icon name="events" size={14} /> {t('runs.frise')} ↗</a>
      <a data-go class="act sm" href={rulesHref} data-testid="runs-rule"><CurveIcon name="bell" size={14} /> {t('runs.rule')} ↗</a>
    </header>

    {#if !read}
      <div class="banner" data-testid="runs-unread"><Icon name="lock" size={16} /> {runs.state === 'failing' ? t('runs.failing') : t('runs.unread')} <a href={href('/settings')}>{t('runs.settings')} ↗</a></div>
    {:else if runs.at_least}
      <p class="muted small" data-testid="runs-incomplete">{runs.gap_from && runs.gap_to ? t('runs.incompleteAt', { from: timeOfDay(runs.gap_from), to: timeOfDay(runs.gap_to) }) : t('runs.incomplete')}</p>
    {/if}

    {#if silentSince}<p class="muted" data-testid="runs-silent">{t('runs.silent', { at: timeOfDay(silentSince) })}</p>{/if}

    {#if items.length === 0}
      <p class="muted" data-testid="runs-none"><Icon name="check" size={14} /> {!read ? t('runs.noneSeen') : span.full ? t('runs.none') : t('runs.noneSince', { date: shortDate(span.since) })}</p>
    {:else}
      {#if marks.length || runningBars.length}
        <div class="life" role="img" aria-label={read && runs.restarts_24h !== undefined ? tn('runs.aria', runs.restarts_24h) : t('runs.ariaUnread')} data-testid="runs-life">
          {#each runningBars as b, i (i)}<i style:left="{b.left}%" style:width="{b.width}%"></i>{/each}
          {#each marks as m, i (i)}<u class={m.how} style:left="{m.left}%"></u>{/each}
        </div>
        <div class="ax"><span>{dateTime(from)}</span><span>{at === undefined ? t('common.now') : dateTime(end)}</span></div>
        <div class="legend"><span class="ok">{t('runs.how.clean')}</span><span class="bad">{t('runs.how.abrupt')}</span><span class="dash">{t('runs.how.unknown')}</span></div>
      {/if}
      {#if pending?.away}
        <p class="away" data-testid="runs-away">{t('runs.away', { at: timeOfDay(pending.line.left_at ?? 0), d: duration(Math.max(0, end - (pending.line.left_at ?? 0))) })} {t('runs.notCounted')}</p>
      {:else if pending}
        <p class="away" data-testid="runs-back-unknown">{t('runs.backUnknown', { at: timeOfDay(pending.line.left_at ?? 0) })} {t('runs.notCounted')}</p>
      {/if}
      {#each lines as l, i (i)}
        <div class="evr" data-testid="runs-line" data-how={howOf(l)}>
          <span class="mono">{when(l)}</span>
          <span><b>{t(`runs.how.${howOf(l)}` as 'runs.how.clean')}</b>{#if howOf(l) === 'clean' && l.how_by === 'fetch'} <small class="muted">{t('runs.deduced')}</small>{/if}{#if !l.left_at} <small class="muted">· {t('runs.noDeparture')}</small>{/if}</span>
          <span class="muted">{#if l.down_ms}{t('runs.absent', { d: duration(l.down_ms) })}{#if noteOf(l)}{' · '}{/if}{/if}{noteOf(l)}</span>
        </div>
      {/each}
      <p class="muted small more" data-testid="runs-more">{tn('runs.shown', lines.length, { total: items.length })} {t('runs.footnote')}</p>
    {/if}
  </section>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin: var(--s2) 0;
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .life {
    position: relative;
    height: 30px;
    background: var(--well, var(--border));
    border-radius: var(--r1);
    margin: var(--s1) 0;
    overflow: hidden;
  }
  .life i {
    position: absolute;
    top: 0;
    bottom: 0;
    background: color-mix(in srgb, var(--ok) 45%, transparent);
  }
  .life u {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 0;
    border-left: 2px dashed var(--muted);
  }
  .life u.abrupt {
    border-left: 3px solid var(--bad);
  }
  .life u.clean {
    border-left: 3px solid var(--ok);
  }
  .ax {
    display: flex;
    justify-content: space-between;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-top: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend span {
    border-left: 3px solid var(--muted);
    padding-left: var(--s1);
  }
  .legend .ok {
    border-color: var(--ok);
  }
  .legend .bad {
    border-color: var(--bad);
  }
  .legend .dash {
    border-left-style: dashed;
  }
  .evr {
    display: grid;
    grid-template-columns: 11rem 13rem minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--border);
  }
  @media (max-width: 640px) {
    .evr {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .away {
    margin: var(--s1) 0;
    font-weight: 600;
  }
  .more {
    margin: var(--s1) 0 0;
  }
</style>
