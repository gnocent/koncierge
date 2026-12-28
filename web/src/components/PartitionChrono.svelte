<script lang="ts">
  // The life of a partition over the window of the band: who led it, who stayed in its ISR, where its replicas went. A row per
  // broker that held a replica, in the colours of the replica tiles, a row of the changes above, then the same states as a list,
  // the latest first.
  import { untrack } from 'svelte';
  import { api, type PartitionState } from '../lib/api';
  import { dateTime, shortDate, shortTime } from '../lib/format';
  import { t } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { tip } from '../lib/tip';
  import { stateChanges } from '../pages/topic/past/table';
  import { windowMs } from './TimeBand.svelte';

  let {
    cluster,
    topic,
    partition,
    at,
    win,
    onpartition,
  }: {
    cluster: string;
    topic: string;
    partition: number;
    at: number | undefined;
    win: string | null;
    /** Null: leaves this one for another. */
    onpartition: (id: null) => void;
  } = $props();

  const LISTED = 200;

  const poll = new Poll();
  let states = $state.raw<PartitionState[] | null>(null);
  let range = $state.raw({ from: 0, to: 1 });

  $effect(() => {
    const [c, n, p, d, w] = [cluster, topic, partition, at, windowMs(win)];
    untrack(() => {
      states = null;
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const r = await api.partitionHistory(c, n, p, to - w, to, signal);
        if (signal.aborted) return;
        states = r;
        range = { from: to - w, to };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  type Role = 'leader' | 'follower' | 'out_of_isr' | 'adding';
  const roleOf = (s: PartitionState, b: number): Role | null =>
    !s.replicas.includes(b) ? null : b === s.leader ? 'leader' : s.isr.includes(b) ? 'follower' : s.adding?.includes(b) ? 'adding' : 'out_of_isr';

  const brokers = $derived([...new Set((states ?? []).flatMap((s) => s.replicas))].sort((a, b) => a - b));
  // The history starts at the first capture, not at the start of the window.
  const first = $derived(states?.length ? Math.max(range.from, states[0].from) : range.from);
  const x = (ms: number) => ((Math.min(Math.max(ms, first), range.to) - first) / Math.max(range.to - first, 1)) * 100;
  const label = (ms: number) => `${shortDate(ms)} ${shortTime(ms)}`;
  const newest = $derived([...(states ?? [])].reverse().slice(0, LISTED));
  const describe = (s: PartitionState, b: number) =>
    t('chrono.tip', { b, from: dateTime(s.from, true), to: s.to ? dateTime(s.to, true) : t('common.now'), isr: s.isr.join(', ') || '—' });

  const changes = $derived(stateChanges(states ?? [], { t }));
  const AXIS = [0, 0.25, 0.5, 0.75, 1];
</script>

<section class="zone" aria-label={t('topic.tab.history')} data-testid="chrono">
  <header>
    <h2>{t('chrono.title')}</h2>
    <strong class="which" data-testid="chrono-partition">{t('crumbs.partition', { id: partition })}</strong>
    <button class="other" onclick={() => onpartition(null)} data-testid="chrono-other">{t('chrono.other')}</button>
    <div class="legend">
      <span><i class="block leader"></i>{t('topic.legend.leader')}</span>
      <span><i class="block follower"></i>{t('topic.legend.follower')}</span>
      <span><i class="block out_of_isr"></i>{t('topic.legend.out')}</span>
      <span><i class="block adding"></i>{t('topic.legend.adding')}</span>
    </div>
  </header>

  {#if poll.status === 'failed' && !states}
    <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
  {:else if !states}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if !states.length}
    <p class="muted none" data-testid="chrono-empty">{t('chrono.none')}</p>
  {:else}
    <div class="rows">
      <div class="row-b">
        <span class="id muted">{t('chrono.events')}</span>
        <div class="track events" data-testid="chrono-events">
          {#each changes as c (c.at)}
            <i class="tick {c.state}" style:left="{x(c.at)}%" data-testid="chrono-event" data-state={c.state} use:tip={`${dateTime(c.at, true)}\n${c.lines.join('\n')}`}></i>
          {/each}
        </div>
      </div>
      {#each brokers as b (b)}
        <div class="row-b">
          <span class="id mono">{b}</span>
          <div class="track" data-testid={`chrono-broker-${b}`}>
            {#each states as s (s.from)}
              {@const role = roleOf(s, b)}
              {#if role}
                <i
                  class="block {role}"
                  data-role={role}
                  style:left="{x(s.from)}%"
                  style:width="{Math.max(x(s.to ?? range.to) - x(s.from), 0.15)}%"
                  use:tip={describe(s, b)}></i>
              {/if}
            {/each}
          </div>
        </div>
      {/each}
      <div class="row-b axis muted">
        <span></span>
        <div class="ends">
          {#each AXIS as f (f)}<span style:left="{f * 100}%">{label(first + f * (range.to - first))}</span>{/each}
        </div>
      </div>
    </div>
    <p class="muted note">{t('chrono.note')}</p>

    <h3 class="muted">{t('chrono.list')}</h3>
    <table class="data dense" data-testid="chrono-list">
      <thead>
        <tr>
          <th>{t('chrono.since')}</th>
          <th class="num">{t('chrono.leader')}</th>
          <th>{t('chrono.replicas')}</th>
          <th>{t('chrono.isr')}</th>
          <th>{t('chrono.moving')}</th>
        </tr>
      </thead>
      <tbody>
        {#each newest as s (s.from)}
          <tr data-testid="chrono-state">
            <td class="when">{dateTime(s.from, true)}</td>
            <td class="num">{s.leader < 0 ? t('topic.noLeader') : s.leader}</td>
            <td class="mono">{s.replicas.join(', ')}</td>
            <td class="mono">{s.isr.join(', ') || '—'}</td>
            <td class="mono">{s.adding?.length ? `+ ${s.adding.join(', ')}` : ''} {s.removing?.length ? `− ${s.removing.join(', ')}` : ''}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  h3 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .which {
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  .other {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .legend {
    display: flex;
    gap: var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .legend .block {
    position: static;
    display: inline-block;
    width: 0.8rem;
    height: 0.8rem;
  }
  .row-b {
    display: grid;
    grid-template-columns: 5.5rem minmax(0, 1fr);
    align-items: center;
    gap: var(--s1);
    margin-bottom: var(--s1);
  }
  .id {
    text-align: right;
    font-size: var(--t1);
  }
  .track {
    position: relative;
    height: 1rem;
    background: var(--layer);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .track.events {
    overflow: visible;
    background: none;
    border-bottom: 1px solid var(--border);
  }
  .block {
    position: absolute;
    top: 0;
    bottom: 0;
    border-radius: 0;
  }
  .block.leader {
    background: var(--role-leader);
  }
  .block.follower {
    background: color-mix(in srgb, var(--role-leader) 25%, var(--surface));
    box-shadow: inset 0 0 0 1px var(--role-leader);
  }
  .block.out_of_isr {
    background: var(--role-out-pattern);
  }
  .block.adding {
    background: var(--role-moving);
  }
  /* A change: a mark on its date, in the colour of what it means. */
  .tick {
    position: absolute;
    top: 0.1rem;
    bottom: 0;
    width: 3px;
    transform: translateX(-1px);
    border-radius: 0;
    background: var(--ok);
    cursor: default;
  }
  .tick.warn {
    background: var(--warn);
  }
  .tick.bad {
    background: var(--bad);
  }
  .tick.moving {
    background: var(--role-moving);
  }
  .ends {
    position: relative;
    height: 1rem;
    font-size: var(--t1);
  }
  .ends span {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .ends span:first-child {
    transform: none;
  }
  .ends span:last-child {
    transform: translateX(-100%);
  }
  .note {
    margin: var(--s1) 0 var(--s2);
    font-size: var(--t1);
  }
  table.data.dense th,
  table.data.dense td {
    font-size: var(--t2);
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .num {
    text-align: right;
  }
  .none {
    margin: 0;
  }
</style>
