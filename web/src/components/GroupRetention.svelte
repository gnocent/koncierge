<script lang="ts">
  // The « Rétention » view of a group: for each partition it commits, where the retention of the log stands against
  // its position, and when it will catch it if nothing changes. A summary first (what is already lost, what is
  // caught within the horizon, the first deadline, the retention of the topics), a legend, then one small chart per
  // partition, the most threatened first, each with a badge and a sentence. The server judges (zones, dates, rates);
  // the dates are told in the local time of the browser and counted from the date of the answer, not from the clock.
  import type { GroupRetention, RetentionPartition } from '../lib/api';
  import { dateTime, duration, num, rate, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { projected, statusOf, topicWords, type RetentionStatus } from '../lib/retention';
  import { router } from '../lib/router.svelte';
  import RetentionCorridor from './RetentionCorridor.svelte';
  import { windowMs } from './TimeBand.svelte';

  let {
    data,
    all,
    onall,
  }: {
    /** Undefined while it is read, null when it could not be. */
    data: GroupRetention | null | undefined;
    /** Every partition is asked for, not the most threatened. */
    all: boolean;
    onall: (all: boolean) => void;
  } = $props();

  // What the server gives when every partition is asked for (retentionAllMax): past it the most threatened ones are what is looked at.
  const ALL_MAX = 240;
  // A group that reads many topics shows one block a topic, the most threatened first: the first of them are open, the others folded.
  const OPEN_TOPICS = 10;

  const zones = $derived(data?.summary.zones ?? { overrun: 0, danger: 0, risk: 0 });
  const soon = $derived(zones.danger + zones.risk);
  const hours = $derived(data ? Math.round(data.horizon / 3600) : 6);
  const multi = $derived((data?.topics.length ?? 0) > 1);
  const next = $derived(data?.summary.next);
  const compacted = $derived((data?.topics ?? []).filter((x) => x.compacted));
  // A partition of a compacted topic has no chart, unless the retention has caught it (a zone says so): a fact is never hidden.
  const shown = $derived((data?.items ?? []).filter((p) => p.no_projection !== 'compacted' || p.zone));
  // The partitions of the compacted topics are not in the count of those that can be asked for.
  const drawable = $derived((data?.total ?? 0) - compacted.reduce((n, x) => n + x.partitions, 0));
  const canAll = $derived(!!data && drawable > 12);
  const resumed = $derived(data?.summary.resumed ?? 0);
  // The dates that have come, which no reading has said the catch of yet.
  const due = $derived(shown.filter((p) => statusOf(p, data?.at ?? 0) === 'due').length);
  // The partitions caught, by number (those given: the most threatened come first, all of the caught ones are there up to twelve).
  const caughtParts = $derived.by(() => {
    // The server names the partitions it caught, whatever it gives of them; else the ones given.
    const named = data?.summary.overrun_parts ?? shown.filter((p) => p.zone === 'overrun');
    const names = named.map((p) => (multi ? `${p.topic}/${p.partition}` : String(p.partition)));
    return { list: names, more: zones.overrun - names.length };
  });
  // Calm only when something was projected: a group none of whose partitions could be is told nothing.
  const anyProjected = $derived((data?.items ?? []).some(projected));
  const tone = $derived(zones.overrun ? 'bad' : soon || due || resumed ? 'warn' : anyProjected || !data?.live ? 'calm' : 'none');
  // The retention of the topics of the partitions shown, three at most.
  const retained = $derived.by(() => {
    const names = [...new Set(shown.map((p) => p.topic))];
    const words = names.flatMap((n) => {
      const tp = data?.topics.find((x) => x.topic === n);
      return tp && !tp.compacted ? [topicWords(tp)].filter(Boolean) : [];
    });
    return { words: words.slice(0, 3), more: words.length - 3 };
  });

  // A block for each topic of the group (the server lists them all): the ones with a partition shown first, the most threatened first (the server sorts
  // the partitions by threat), then the others by name; a topic that has no partition shown says how many it has.
  const blocks = $derived.by(() => {
    const by = new Map<string, RetentionPartition[]>();
    for (const p of shown) by.set(p.topic, [...(by.get(p.topic) ?? []), p]);
    const counts = new Map((data?.topics ?? []).map((x) => [x.topic, x.partitions]));
    const others = (data?.topics ?? []).filter((x) => !by.has(x.topic) && !x.compacted).sort((a, b) => a.topic.localeCompare(b.topic));
    return [...[...by].map(([topic, items]) => ({ topic, items, partitions: counts.get(topic) ?? items.length })), ...others.map((x) => ({ topic: x.topic, items: [] as RetentionPartition[], partitions: x.partitions }))];
  });

  const firstWords = $derived(
    data && next
      ? t(multi ? 'retention.sum.firstOf' : 'retention.sum.first', { topic: next.topic, p: next.partition, at: timeOfDay(next.at), in: duration(next.at - data.at) })
      : '',
  );

  const BADGES: Record<RetentionStatus, string> = {
    overrun: 'bad',
    resumed: 'bad',
    danger: 'bad',
    risk: 'warn',
    beyond: 'warn',
    due: 'warn',
    safe: 'ok',
    compacted: 'unk',
    short: 'unk',
    segments: 'unk',
    past: 'unk',
    unknown: 'unk',
  };
  // By age, the earliest date is "from", and the latest all there is when no earliest one is known (or it has passed).
  const earliest = (p: RetentionPartition, at: number): boolean => p.method !== 'age' || (p.eta !== undefined && p.eta > at);
  function badge(p: RetentionPartition, st: RetentionStatus): string {
    const at = data?.at ?? 0;
    switch (st) {
      case 'danger':
      case 'risk': {
        const when = timeOfDay(p.overrun_at ?? 0);
        const words = p.method === 'age' ? t(p.eta !== undefined && p.eta === p.overrun_at ? 'retention.badge.from' : 'retention.badge.latest', { at: when }) : t('retention.badge.at', { at: when });
        // The danger of the hour is also said in words: the badge of a risk is the same, in another colour.
        return st === 'danger' ? words + t('retention.badge.hour') : words;
      }
      case 'beyond':
        return earliest(p, at) ? t('retention.badge.beyond', { h: hours }) : t('retention.badge.latest', { at: timeOfDay(p.eta_late ?? 0) });
      case 'resumed':
        return t('retention.badge.resumed', { at: timeOfDay(p.overrun_seen_at ?? 0) });
      default:
        return t(`retention.badge.${st}` as Key);
    }
  }

  // The sentence under a chart. Counted from the date of the answer.
  function said(p: RetentionPartition, st: RetentionStatus): string {
    if (!data) return '';
    const rates = { purge: rate(p.purge_rate), read: rate(p.read_rate), write: rate(p.write_rate) };
    switch (st) {
      case 'overrun': {
        const lost = tn('retention.lost', p.lost ?? 0);
        const d = duration(data.at - (p.overrun_at ?? data.at));
        return t(p.overrun_open ? 'retention.say.overrunOpen' : 'retention.say.overrun', { d, lost });
      }
      case 'resumed':
        return t('retention.say.resumed', { at: timeOfDay(p.overrun_seen_at ?? 0), lost: tn('retention.lost', p.lost ?? 0) });
      case 'danger':
      case 'risk':
      case 'beyond':
        if (p.method === 'age') {
          const to = timeOfDay(p.eta_late ?? 0);
          return p.eta !== undefined && p.eta > data.at ? t('retention.say.between', { from: timeOfDay(p.eta), to, ...rates }) : t('retention.say.latest', { to, ...rates });
        }
        return t(st === 'beyond' ? 'retention.say.beyond' : 'retention.say.soon', { d: duration((st === 'beyond' ? (p.eta ?? data.at) : (p.overrun_at ?? data.at)) - data.at), ...rates });
      case 'due':
        return t('retention.say.due');
      case 'safe':
        return t(p.method === 'age' ? 'retention.say.safeAge' : p.purge_rate !== undefined ? 'retention.say.safeRates' : 'retention.say.safe', rates);
      case 'short':
        return t('retention.say.short', { d: duration(p.history_ms ?? 0) });
      case 'segments':
        return t('retention.say.segments');
      case 'past':
        return t('retention.say.past');
      default:
        return t('retention.say.unknown');
    }
  }
</script>

<section class="zone" aria-label={t('group.view.retention')} data-testid="group-retention">
  {#if data === undefined}
    <p class="muted none" data-testid="retention-loading">{t('common.loading')}</p>
  {:else if data === null}
    <p class="muted none" data-testid="retention-failed">{t('retention.unavailable')}</p>
  {:else if data.total === 0 && data.topics.length === 0}
    <p class="muted none" data-testid="retention-empty">{t('retention.none')}</p>
  {:else}
    {@const frise = windowMs(router.query.get('win'))}
    {@const own = data.to - data.from}
    <p class="muted small" data-testid="retention-window" data-follows={own === frise} data-live={data.live}>
      {t(own === frise ? 'retention.window.same' : 'retention.window.other', { d: duration(own), to: dateTime(data.to), f: duration(frise) })}
      {#if !data.live}<span data-testid="retention-past">{t('retention.say.past')}</span>{/if}
    </p>
    <div class="banner {tone}" data-testid="retention-summary" data-tone={tone}>
      {#if zones.overrun || soon}
        {#if zones.overrun}
          <b data-testid="retention-overrun">{tn('retention.sum.overrun', zones.overrun)}</b>
          {#if data.summary.lost}({tn('retention.lost', data.summary.lost)}){/if}{#if soon},{:else}.{/if}
        {/if}
        {#if soon}
          <b data-testid="retention-soon">{tn('retention.sum.caught', soon, { h: hours })}</b>{#if firstWords}{firstWords}{/if}.
        {/if}
      {:else if !resumed && !due}
        {data.live ? t(anyProjected ? 'retention.sum.calm' : 'retention.sum.noProjection', { h: hours }) : t('retention.sum.past')}
      {/if}
      {#if resumed}
        <span data-testid="retention-resumed">{tn('retention.sum.resumed', resumed, { lost: tn('retention.lost', data.summary.resumed_lost ?? 0) })}.</span>
      {/if}
      {#if due}
        <span data-testid="retention-due">{tn('retention.sum.due', due)}.</span>
      {/if}
      {#if caughtParts.list.length}
        <span class="topics" data-testid="retention-overrun-parts">
          {t('retention.sum.parts', { parts: caughtParts.list.join(', ') + (caughtParts.more > 0 ? ' ' + tn('retention.sum.partsMore', caughtParts.more) : '') })}
        </span>
      {/if}
      {#if retained.words.length}
        <span class="topics" data-testid="retention-topics">
          {retained.words.join(' ') + (retained.more > 0 ? ' ' + tn('retention.sum.more', retained.more) : '')}
        </span>
      {/if}
    </div>

    <p class="muted small help">{t('retention.help')}</p>
    <div class="legend" data-testid="retention-legend">
      <span><i class="sw band"></i>{t('retention.legend.band')}</span>
      <span><i class="sw low"></i>{t('retention.legend.low')}</span>
      <span><i class="sw read"></i>{t('retention.legend.read')}</span>
      <span><i class="sw dash"></i>{t('retention.legend.proj')}</span>
      <span><i class="sw fut"></i>{t('retention.legend.future')}</span>
      <span><i class="sw zy"></i>{t('retention.legend.risk', { h: hours })}</span>
      <span><i class="sw zo"></i>{t('retention.legend.danger')}</span>
      <span><i class="sw zr"></i>{t('retention.legend.overrun')}</span>
    </div>

    {#snippet card(p: RetentionPartition)}
      {@const st = statusOf(p, data!.at)}
      <figure class="pc" data-testid="retention-partition" data-topic={p.topic} data-partition={p.partition} data-status={st}>
        <figcaption>
          <span class="who"><b>{t('crumbs.partition', { id: p.partition })}</b>{#if multi}<span class="muted small topic" title={p.topic}>{p.topic}</span>{/if}</span>
          <span class="badge tone-{BADGES[st]}" data-testid="retention-badge">{badge(p, st)}</span>
        </figcaption>
        <RetentionCorridor item={p} from={data!.from} to={data!.to} horizon={data!.horizon} step={data!.step} />
        <p class="small say" data-testid="retention-say">{said(p, st)}</p>
      </figure>
    {/snippet}

    {#if multi}
      <div data-testid="retention-grid">
        {#each blocks as b, i (b.topic)}
          {@const worst = b.items.length ? statusOf(b.items[0], data.at) : undefined}
          <details class="block" open={i < OPEN_TOPICS} data-testid="retention-topic" data-topic={b.topic} data-shown={b.items.length}>
            <summary>
              <b>{b.topic}</b> <span class="muted small">{tn('unit.partitions', b.partitions)}</span>
              {#if worst}<span class="badge tone-{BADGES[worst]}">{badge(b.items[0], worst)}</span>{/if}
            </summary>
            {#if b.items.length}
              <div class="grid">
                {#each b.items as p (`${p.topic}/${p.partition}`)}{@render card(p)}{/each}
              </div>
            {:else}
              <p class="muted small" data-testid="retention-topic-none">{t('retention.block.none')}</p>
            {/if}
          </details>
        {/each}
      </div>
    {:else}
      <div class="grid" data-testid="retention-grid">
        {#each shown as p (`${p.topic}/${p.partition}`)}{@render card(p)}{/each}
      </div>
    {/if}

    {#each compacted as tp (tp.topic)}
      <p class="muted small" data-testid="retention-compacted">{t('retention.compacted', { topic: tp.topic })}</p>
    {/each}

    {#if canAll}
      <p><button onclick={() => onall(!all)} data-testid="retention-all">{all ? t('retention.fewer', { n: Math.min(12, drawable) }) : t('retention.all', { n: Math.min(drawable, ALL_MAX) })}</button></p>
    {/if}
    {#if drawable > (all ? ALL_MAX : 12) && drawable > shown.length && (all || !canAll)}
      <p class="muted small" data-testid="retention-top">{t('retention.top', { n: shown.length, total: num(drawable) })}</p>
    {/if}
  {/if}
</section>

<style>
  .banner {
    margin: 0 0 var(--s2);
  }
  .banner.bad {
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    background: color-mix(in srgb, var(--bad) 9%, var(--surface));
  }
  .banner.none {
    background: var(--surface);
  }
  .banner.calm {
    border-color: var(--accent-ring);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .topics {
    display: block;
    margin-top: var(--s1);
    color: var(--muted);
    font-size: var(--t1);
  }
  .none {
    text-align: center;
    padding: var(--s4) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .help {
    margin: 0 0 var(--s1);
  }
  .legend {
    margin: var(--s1) 0 var(--s2);
    font-size: var(--t1);
  }
  .sw.band {
    background: color-mix(in srgb, var(--series-4) 22%, transparent);
    border: 1px solid var(--series-4);
  }
  .sw.low {
    height: 2px;
    background: var(--bad);
    vertical-align: middle;
  }
  .sw.read {
    height: 3px;
    background: var(--text);
    vertical-align: middle;
  }
  .sw.dash {
    height: 0;
    border-top: 2px dashed var(--muted);
    border-radius: 0;
    vertical-align: middle;
  }
  .sw.fut {
    background: var(--layer);
    border: 1px solid var(--border);
  }
  .sw.zy {
    background: color-mix(in srgb, #e8c51a 26%, transparent);
  }
  .sw.zo {
    background: color-mix(in srgb, var(--warn) 34%, transparent);
  }
  .sw.zr {
    background: color-mix(in srgb, var(--bad) 22%, transparent);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(19rem, 1fr));
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  .block {
    margin-bottom: var(--s2);
  }
  .block > summary {
    cursor: pointer;
    padding: var(--s1) 0;
    font-size: var(--t1);
  }
  .pc {
    margin: 0;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
    padding: var(--s2) var(--s2);
  }
  .pc figcaption {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    align-items: center;
    justify-content: space-between;
    font-size: var(--t1);
  }
  .who {
    min-width: 0;
  }
  /* A long badge (« dépassement vers 06:22 · dans moins d’1 h ») goes under the name, which never breaks. */
  .who b {
    white-space: nowrap;
  }
  .topic {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .say {
    margin: var(--s1) 0 0;
  }
</style>
