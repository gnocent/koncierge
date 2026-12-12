<script lang="ts">
  // What others left on the cluster: reassignments under way and throttles of replication that no job of Koncierge accounts for.
  // Read from the collection, never from the cluster; each side carries the date of its reading. Rows and brokers are ticked
  // (everything at the start) for the gestures of the next steps; a reader sees the panel without boxes. Nothing outside: no panel.
  import { untrack } from 'svelte';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import OutsideAction from './OutsideAction.svelte';
  import { closed } from '../../lib/actions';
  import { api, type ActionBody, type Outside } from '../../lib/api';
  import { bytes, duration, num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import { LIVE_MS, Poll } from '../../lib/poll.svelte';
  import { href } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';

  let { cluster, activeJob, activeHref, seed }: { cluster: string; activeJob?: number; activeHref?: string; seed?: { kind: string; body: ActionBody } } = $props();

  const STALE_MS = 5 * 60_000;
  const poll = new Poll();
  let data = $state.raw<Outside | null>(null);
  let now = $state(Date.now());

  $effect(() => {
    const c = cluster;
    untrack(() =>
      poll.start(async (signal) => {
        const o = await api.outside(c, false, signal);
        if (signal.aborted) return;
        data = o;
        now = Date.now();
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });

  // What is unticked; everything else is chosen, so that a new reading does not lose the choice.
  let held = $state({ cancel: false, unthrottle: false });
  let off = $state.raw<Set<string>>(new Set());
  const flip = (key: string) => {
    const next = new Set(off);
    if (!next.delete(key)) next.add(key);
    off = next;
  };
  const on = (key: string) => !off.has(key);

  const lock = $derived(closed(cluster, undefined));
  const moves = $derived(data?.moves ?? []);
  const topics = $derived(data?.topics ?? []);
  const brokers = $derived(data?.brokers ?? []);
  const anyMove = $derived(!!data && (data.move_partitions > 0 || (data.moves_unread ?? false)));
  const anyThrottle = $derived(topics.length > 0 || brokers.length > 0);
  const chosenParts = $derived(moves.filter((m) => on(`m:${m.topic}`)).reduce((n, m) => n + m.partitions, 0));
  const chosenBrokers = $derived(brokers.filter((b) => on(`b:${b.id}`)).length);
  const chosenTopics = $derived(topics.filter((x) => on(`t:${x.topic}`)).length);
  const silent = $derived(data && now - data.moves_at > STALE_MS ? data.moves_at : undefined);
  const rateOf = (b: { leader?: number; follower?: number }) => bytes(Math.max(b.leader ?? 0, b.follower ?? 0));
  // What the panel shows: the gestures write these objects only.
  const shown = $derived(new Set([...moves.map((m) => `m:${m.topic}`), ...topics.map((x) => `t:${x.topic}`), ...brokers.map((b) => `b:${b.id}`)]));
  const hiddenTopics = $derived(Math.max(0, (data?.move_topics ?? 0) - moves.length));
  const hiddenThrottled = $derived(Math.max(0, (data?.throttle_topics ?? 0) - topics.length));
</script>

{#if (data && (anyMove || anyThrottle || held.cancel || held.unthrottle)) || poll.status === 'failed' || seed}
  <section class="panel zone outside" data-testid="moves-outside" aria-label={t('outside.title')}>
    <header>
      <h2>{t('outside.title')}</h2>
      {#if data}
        <span class="pill" data-testid="outside-summary">{[anyMove ? tn('outside.moving', data.move_partitions) : '', anyThrottle ? t('outside.throttled', { brokers: tn('outside.brokers', data.brokers_total ?? brokers.length), topics: tn('outside.topics', data.throttle_topics) }) : ''].filter(Boolean).join(' · ')}</span>
        <span class="muted small" data-testid="outside-at">{t('outside.readAt', { time: timeOfDay(data.moves_at) })}</span>
      {/if}
      <Info text={t('outside.help')} />
    </header>

    {#if poll.status === 'failed'}
      <div class="co warn" role="alert" data-testid="outside-failed">
        <Icon name="losses" size={16} />
        <div><b>{t('outside.failed')}</b> {poll.message}{#if data} {t('outside.failedOld', { time: timeOfDay(data.moves_at) })}{/if}</div>
      </div>
    {/if}
    {#if silent}
      <div class="co warn" role="status" data-testid="outside-silent">
        <Icon name="losses" size={16} />
        <div><b>{t('outside.silent', { age: duration(now - silent) })}</b> {t('outside.silentState', { time: timeOfDay(silent) })}</div>
      </div>
    {/if}
    {#if activeJob !== undefined}
      <div class="co info" role="status" data-testid="outside-waits">
        <Icon name="info" size={16} />
        <div><b>{t('outside.waits', { id: activeJob })}</b> <a href={activeHref}>{t('outside.job', { id: activeJob })} ↗</a></div>
      </div>
    {/if}
    {#if lock === 'reader'}
      <p class="muted small" data-testid="outside-reader"><Icon name="lock" size={14} /> {t('outside.reader')}</p>
    {:else if lock === 'readonly'}
      <p class="muted small" data-testid="outside-closed"><Icon name="lock" size={14} /> {t('outside.closed')}</p>
    {/if}

    {#if data}
    <div class="sides">
      {#if anyMove}
        <div data-testid="outside-moves">
          <b><Icon name="move" size={16} /> {t('outside.moves')}</b>
          {#if data.moves_unread}
            <p class="muted small" data-testid="outside-unread">{t('outside.unread')}</p>
          {:else}
            <ol class="ob">
              {#each moves as m (m.topic)}
                <li data-testid="outside-move" data-topic={m.topic}>
                  {#if lock === null}<input type="checkbox" checked={on(`m:${m.topic}`)} onchange={() => flip(`m:${m.topic}`)} aria-label={m.topic} />{/if}
                  <a class="nm" href={href(`/c/${cluster}/t/${m.topic}`)} use:tip={m.topic}>{middle(m.topic, 40)} ↗</a>
                  <span class="v">{tn('outside.partitions', m.partitions)}</span>
                </li>
              {/each}
            </ol>
            {#if hiddenTopics > 0}<p class="muted small" data-testid="outside-more">{t('outside.more', { topics: tn('outside.topics', hiddenTopics), partitions: tn('outside.partitions', data.move_partitions) })}</p>{/if}
            {#if lock === null}<p class="muted small" data-testid="outside-chosen-moves">{tn('outside.chosenParts', chosenParts, { total: num(moves.reduce((n, m) => n + m.partitions, 0)) })}</p>{/if}
          {/if}
        </div>
      {/if}
      {#if anyThrottle}
        <div data-testid="outside-throttles">
          <b><Icon name="losses" size={16} /> {t('outside.throttles')}</b>
          <span class="muted small">{t('outside.configsAt', { time: timeOfDay(data.throttle_at ?? data.moves_at) })}</span>
          {#if brokers.length}
            <div class="bn">
              {#each brokers as b (b.id)}
                <span class="b1" data-testid="outside-broker" data-broker={b.id}>
                  {#if lock === null}<input type="checkbox" checked={on(`b:${b.id}`)} onchange={() => flip(`b:${b.id}`)} aria-label={t('outside.brokerLabel', { id: b.id })} />{/if}
                  <a href={href(`/c/${cluster}/b/${b.id}`)}><b>{b.id}</b> ↗</a>
                  <span class="muted">{rateOf(b)}/s</span>
                </span>
              {/each}
            </div>
          {/if}
          {#if topics.length}
            <ol class="ob">
              {#each topics as x (x.topic)}
                <li data-testid="outside-topic" data-topic={x.topic}>
                  {#if lock === null}<input type="checkbox" checked={on(`t:${x.topic}`)} onchange={() => flip(`t:${x.topic}`)} aria-label={x.topic} />{/if}
                  <a class="nm" href={href(`/c/${cluster}/t/${x.topic}`)} use:tip={x.topic}>{middle(x.topic, 40)} ↗</a>
                  <span class="v">
                    {#if x.star}{t('outside.star', { n: num(x.replicas) })}{:else}{t('outside.replicas', { n: num(x.replicas) })}{/if}
                  </span>
                  {#if x.job}<span class="left muted small" data-testid="outside-left">{t('outside.left', { id: x.job })} <a href={href(`/c/${cluster}/moves`, { job: x.job })}>{t('outside.job', { id: x.job })} ↗</a></span>{/if}
                </li>
              {/each}
            </ol>
            {#if hiddenThrottled > 0}<p class="muted small" data-testid="outside-more-throttled">{t('outside.moreThrottled', { topics: tn('outside.topics', hiddenThrottled) })}</p>{/if}
          {/if}
          {#if data.brokers_truncated}<p class="muted small" data-testid="outside-more-brokers">{t('outside.moreBrokers', { n: num(data.brokers_total ?? brokers.length) })}</p>{/if}
          {#if lock === null}<p class="muted small" data-testid="outside-chosen-throttles">{t('outside.chosenThrottles', { brokers: tn('outside.brokers', chosenBrokers), topics: tn('outside.topics', chosenTopics) })}</p>{/if}
        </div>
      {/if}
    </div>
    {/if}
    {#if lock === null && ((anyMove && !data?.moves_unread) || held.cancel || seed?.kind === 'placement.cancel')}<OutsideAction which="cancel" seed={seed?.kind === 'placement.cancel' ? seed.body : undefined} {cluster} {off} {shown} chosen={chosenParts} waits={activeJob !== undefined} onkeep={(v) => (held.cancel = v)} />{/if}
    {#if lock === null && (anyThrottle || held.unthrottle || seed?.kind === 'placement.unthrottle')}<OutsideAction which="unthrottle" seed={seed?.kind === 'placement.unthrottle' ? seed.body : undefined} {cluster} {off} {shown} chosen={chosenBrokers + chosenTopics} waits={activeJob !== undefined} onkeep={(v) => (held.unthrottle = v)} />{/if}
  </section>
{/if}

<style>
  .outside {
    margin-bottom: var(--s2);
  }
  .outside header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .outside h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .pill {
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--layer);
    font-size: var(--t1);
  }
  .sides {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(20rem, 1fr));
    gap: var(--s4);
    margin-top: var(--s2);
  }
  .ob {
    list-style: none;
    margin: var(--s1) 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .ob li {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .ob li:not(:has(input)) {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .left {
    grid-column: 1 / -1;
  }
  .v {
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .nm {
    overflow-wrap: anywhere;
  }
  .bn {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s1) 0;
  }
  .b1 {
    display: inline-flex;
    gap: var(--s1);
    align-items: center;
    font-size: var(--t1);
  }
  .co {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    margin: var(--s2) 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--tile-border);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
</style>
