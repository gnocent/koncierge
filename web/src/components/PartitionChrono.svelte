<script lang="ts">
  // The life of a partition over the window of the band: who led it, who stayed
  // in its ISR, where its replicas went. Without a partition in the path, the
  // grid to choose one, those that changed in the window ringed. With one, a
  // row per broker that held a replica, in the colours of the replica tiles, a
  // row of the changes above, then the same states as a list, the latest first.
  import { untrack } from 'svelte';
  import { api, type PartitionState } from '../lib/api';
  import { dateTime, num, shortDate, shortTime } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { tip } from '../lib/tip';
  import PartitionPicker from './PartitionPicker.svelte';
  import { windowMs } from './TimeBand.svelte';

  let {
    cluster,
    topic,
    ids,
    partition,
    at,
    win,
    onpartition,
    table = false,
  }: {
    cluster: string;
    topic: string;
    /** The partitions of the topic. */
    ids: number[];
    /** The one of the path; none, the grid. */
    partition: number | undefined;
    at: number | undefined;
    win: string | null;
    onpartition: (id: number | null) => void;
    /** The changes of the partition as a table, the latest first, instead of the tracks (Activity, view `changes`). */
    table?: boolean;
  } = $props();

  const LISTED = 200;
  // The journal of a topic in the window marks its partitions; past this many
  // changes, the first ones only.
  const MARKS = 5000;
  const CHANGES = 'leader_changed,isr_shrunk,isr_expanded,partition_offline,partition_online,replicas_changed,reassignment_started,reassignment_finished';

  const poll = new Poll();
  let states = $state.raw<PartitionState[] | null>(null);
  let marked = $state.raw<Set<number> | null>(null);
  let full = $state(false);
  let range = $state.raw({ from: 0, to: 1 });

  $effect(() => {
    const [c, n, p, d, w] = [cluster, topic, partition, at, windowMs(win)];
    untrack(() => {
      states = null;
      marked = null;
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        if (p === undefined) {
          const events = await api.events(c, to - w, to, { subject: n, types: CHANGES }, MARKS, signal);
          if (signal.aborted) return;
          marked = new Set(events.flatMap((e) => (e.subject.startsWith(`${n}/`) ? [Number(e.subject.slice(n.length + 1))] : [])));
          full = events.length >= MARKS;
          return;
        }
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

  // What changed from one state to the next, in the colour of what it means:
  // a partition offline is bad, an ISR that shrinks or a new leader is to
  // watch, a replica on its way moves, a return is good.
  type Change = { at: number; state: 'ok' | 'warn' | 'bad' | 'moving'; lines: string[] };
  const list = (ids: number[] | undefined) => (ids ?? []).join(', ');
  const changes = $derived.by(() => {
    const out: Change[] = [];
    const all = states ?? [];
    for (let i = 1; i < all.length; i++) {
      const [a, b] = [all[i - 1], all[i]];
      const lines: string[] = [];
      let state: Change['state'] = 'ok';
      const worse = (s: Change['state']) => {
        const rank = { ok: 0, moving: 1, warn: 2, bad: 3 };
        if (rank[s] > rank[state]) state = s;
      };
      if (b.leader !== a.leader) {
        if (b.leader < 0) {
          lines.push(t('chrono.ev.offline'));
          worse('bad');
        } else if (a.leader < 0) {
          lines.push(t('chrono.ev.online', { to: b.leader }));
        } else {
          lines.push(t('chrono.ev.leader', { from: a.leader, to: b.leader }));
          worse('warn');
        }
      }
      const left = a.isr.filter((r) => !b.isr.includes(r));
      const back = b.isr.filter((r) => !a.isr.includes(r));
      if (left.length) {
        lines.push(t('chrono.ev.shrink', { b: list(left) }));
        worse('warn');
      }
      if (back.length) lines.push(t('chrono.ev.expand', { b: list(back) }));
      const moving = !!b.adding?.length;
      const was = !!a.adding?.length;
      if (moving && !was) {
        lines.push(t('chrono.ev.moveStart', { add: list(b.adding), remove: list(b.removing) || '—' }));
        worse('moving');
      } else if (!moving && was) {
        lines.push(t('chrono.ev.moveEnd', { replicas: list(b.replicas) }));
      } else if (list(a.replicas) !== list(b.replicas)) {
        lines.push(t('chrono.ev.replicas', { from: list(a.replicas), to: list(b.replicas) }));
        worse('moving');
      }
      if (lines.length) out.push({ at: b.from, state, lines });
    }
    return out;
  });
  const AXIS = [0, 0.25, 0.5, 0.75, 1];
</script>

<section class="panel zone" aria-label={t('topic.tab.history')} data-testid="chrono">
  <header>
    <h2>{t('chrono.title')}</h2>
    {#if partition !== undefined}
      <strong class="which" data-testid="chrono-partition">{t('crumbs.partition', { id: partition })}</strong>
      <button class="other" onclick={() => onpartition(null)} data-testid="chrono-other">{t('chrono.other')}</button>
      <div class="legend">
        <span><i class="block leader"></i>{t('topic.legend.leader')}</span>
        <span><i class="block follower"></i>{t('topic.legend.follower')}</span>
        <span><i class="block out_of_isr"></i>{t('topic.legend.out')}</span>
        <span><i class="block adding"></i>{t('topic.legend.adding')}</span>
      </div>
    {/if}
  </header>

  {#if partition === undefined}
    <p class="muted pick" data-testid="chrono-pick">{t('chrono.pick')}</p>
    <PartitionPicker {ids} picked={[]} single title={t('chrono.grid')} marked={marked ?? undefined} markWord={t('chrono.marked')} name="chrono-grid" onchange={(l) => l.length && onpartition(l[0])} />
    {#if marked}
      <p class="muted note" data-testid="chrono-marked" data-count={marked.size}>
        {#if marked.size}<i class="ring"></i>{tn('chrono.markedCount', marked.size)}{:else}{t('chrono.unchanged')}{/if}
        {#if full}{t('chrono.markedMore', { n: num(MARKS) })}{/if}
      </p>
    {/if}
  {:else if poll.status === 'failed' && !states}
    <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
  {:else if !states}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if !states.length}
    <p class="muted none" data-testid="chrono-empty">{t('chrono.none')}</p>
  {:else if table}
    {#if !changes.length}
      <p class="muted none" data-testid="chrono-changes-none">{t('donnees.act.changes.none')}</p>
    {:else}
      <table class="data dense" data-testid="chrono-changes">
        <thead><tr><th>{t('chrono.since')}</th><th>{t('donnees.act.changes.what')}</th></tr></thead>
        <tbody>
          {#each [...changes].reverse() as c (c.at)}
            <tr data-testid="chrono-change" data-state={c.state}>
              <td class="when">{dateTime(c.at, true)}</td>
              <td>{c.lines.join(' · ')}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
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
  .pick {
    margin: 0 0 var(--s1);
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
  .ring {
    display: inline-block;
    width: 0.75rem;
    height: 0.75rem;
    margin-right: var(--s1);
    vertical-align: -0.1rem;
    border-radius: 50%;
    box-shadow: inset 0 0 0 1.5px var(--warn);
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
  th,
  td {
    font-size: var(--t1);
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
