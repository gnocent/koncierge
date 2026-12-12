<script lang="ts">
  // The workers of a Connect cluster (figure 7a), as the last readings kept them: never a reading of Connect to draw the panel.
  // Each worker has its tasks as a stacked bar; one that seems unusable says why, as observed. Every state is a phrase: Connect silent,
  // no worker known, group not tied or ambiguous, leader unknown, /health absent or silent, rebalances not read, tasks waiting.
  import { untrack } from 'svelte';
  import { Poll } from '../../lib/poll.svelte';
  import { api, type ConnectHealthCluster, type ConnectRisk, type ConnectWorkerOut } from '../../lib/api';
  import { middleCut, taskSegments, tone } from '../../lib/connect';
  import { dateTime, duration, num, timeOfDay } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import ConnectInventory from './ConnectInventory.svelte';
  import ConnectLogLevels from './ConnectLogLevels.svelte';

  let { cluster, connect, canAct = false, link, onclose }: { cluster: string; connect: string; canAct?: boolean; link: (connector: string) => string; onclose: () => void } = $props();
  let opened = $state('');

  let data = $state.raw<ConnectHealthCluster | null>(null);
  let risks = $state.raw<ConnectRisk[]>([]);
  // False when the topology is not read: an empty list of risks is then "not judged", not "none" (the field of the server, not a guess).
  let judged = $state(true);
  // Read at the opening and every 30 s: the last reading stays on screen when one fails (the error shows only while there is none).
  const poll = new Poll();
  const failure = $derived(!data && poll.status === 'failed' ? poll.message : '');
  // The panel is read for one (cluster, Connect) pair, never reused for another (the page keys it): `read` is set when an answer came.
  let read = $state(false);
  $effect(() => {
    const [c, cn] = [cluster, connect];
    untrack(() =>
      poll.start(async (signal) => {
        const all = await api.connectHealth(c, signal);
        if (signal.aborted) return;
        data = all.clusters.find((x) => x.name === cn) ?? null;
        risks = (all.risks ?? []).filter((r) => r.connect === cn);
        judged = all.risks_judged !== false;
        read = true;
      }, true, 30_000),
    );
    return () => poll.stop();
  });

  const total = (w: ConnectWorkerOut) => Object.values(w.tasks).reduce((s, n) => s + n, 0);
  const wait = (since: number) => duration(Math.max(0, Date.now() - since));
</script>

<section class="health panel" data-testid="connect-health" aria-label={t('connect.health.title', { name: connect })}>
  <h3>
    {t('connect.health.title', { name: connect })}
    <button type="button" class="act" onclick={onclose} data-testid="connect-health-close">{t('connect.health.close')}</button>
  </h3>
  {#if failure}
    <p class="banner warn" data-testid="connect-health-error">{t('common.error', { msg: failure })}</p>
  {:else if !data && read}
    <p class="muted" data-testid="connect-health-unknown">{t('connect.health.unknown', { name: connect })}</p>
  {:else if !data}
    <p class="muted">{t('common.loading')}</p>
  {:else}
    {#if data.state === 'never_read'}
      <p class="banner warn" data-testid="connect-health-neverread">{t('connect.health.neverRead')}</p>
    {:else if data.state === 'reading'}
      <p class="muted" data-testid="connect-health-reading">{t('connect.health.reading')}</p>
    {:else if !data.reachable}
      <p class="banner warn" data-testid="connect-health-silent">{data.at ? t('connect.health.silentAt', { at: dateTime(data.at) }) : t('connect.health.silent')}</p>
    {/if}
    <ConnectLogLevels {cluster} {connect} levels={data.levels ?? []} read={data.levels_read !== false} {canAct} reachable={data.reachable} onchanged={() => poll.reload()} />
    {#if !data.workers.length}
      <p class="muted" data-testid="connect-health-empty">{t('connect.health.empty')}</p>
    {/if}
    <ul class="workers">
      {#each data.workers as w (w.id)}
        <li class="w" class:bad={!!w.suspect} data-testid="connect-worker" data-worker={w.id} data-suspect={w.suspect?.reason ?? ''}>
          <h4>
            <span class="mono">{w.id}</span>
            {#if w.leader}<span class="badge" data-testid="connect-worker-leader">{t('connect.health.leader')}</span>{/if}
            {#if w.suspect}<span class="pill warn" data-testid="connect-worker-suspect"><i></i>{t('connect.health.unusable')}</span>{/if}
            {#if w.health}<span class="muted small" data-testid="connect-worker-health" data-state={w.health}>{tk(`connect.health.state.${w.health}`, {}, w.health)}</span>{/if}
          </h4>
          <button type="button" class="tsb" class:none={!total(w)} aria-label={t('connect.health.tasksOf', { id: w.id })} aria-expanded={opened === w.id} data-testid="connect-worker-bar" onclick={() => (opened = opened === w.id ? '' : w.id)}>
            {#each taskSegments(w.tasks) as seg (seg.state)}<i class="seg {tone(seg.state)}" style="width:{seg.pct}%" title="{seg.state} {num(seg.n)}"></i>{/each}
          </button>
          <span class="muted small">
            {total(w) ? taskSegments(w.tasks).map((s) => `${num(s.n)} ${s.state}`).join(' · ') : t('connect.health.noTasks')} · {t('connect.health.connectors', { n: num(w.connectors) })}
          </span>
          {#if opened === w.id}
            {#if !w.held?.length}
              <p class="muted small" data-testid="connect-worker-held-none">{t('connect.health.heldNone')}</p>
            {:else}
              <ul class="held" data-testid="connect-worker-held">
                {#each w.held as h (h.name)}
                  <li>
                    <a class="mono" href={link(h.name)} title={h.name} data-testid="connect-worker-held-link">{middleCut(h.name)}<span class="go" aria-hidden="true">↗</span></a>
                    {#if h.tasks}<span class="muted small">{taskSegments(h.tasks).map((s) => `${num(s.n)} ${s.state}`).join(' · ')}</span>{/if}
                    <span class="muted small" data-testid="connect-worker-held-kind" data-instance={!!h.instance}>{h.instance ? t('connect.health.heldInstance') : t('connect.health.heldTasksOnly')}</span>
                  </li>
                {/each}
                {#if w.held_more}<li class="muted small" data-testid="connect-worker-held-more">{t('connect.health.heldMore', { n: num(w.held_more) })}</li>{/if}
              </ul>
            {/if}
          {/if}
          {#if w.suspect}
            <p class="small" data-testid="connect-worker-reason">
              {t(`connect.health.reason.${w.suspect.reason}` as Key, { n: w.suspect.tasks ?? 0 })}
              <span class="muted">{t('connect.health.since', { at: dateTime(w.suspect.since) })}</span>
              {#if w.suspect.cause}<br />{t('connect.health.cause', { cause: tk(`connect.cause.${w.suspect.cause}`, {}, w.suspect.cause) })}{/if}
            </p>
          {/if}
        </li>
      {/each}
    </ul>
    <div class="facts small">
      {#if data.group_ambiguous}
        <p data-testid="connect-health-ambiguous">{t('connect.health.ambiguous')}</p>
      {:else if !data.group}
        <p class="muted" data-testid="connect-health-nogroup">{t('connect.health.noGroup')}</p>
      {:else if !data.group.leader}
        <p class="muted" data-testid="connect-health-leader-unknown">{t('connect.health.leaderUnknown')}</p>
      {/if}
      {#if data.group?.assign_error}<p data-testid="connect-health-assign">{t('connect.health.assignError', { code: data.group.assign_error })}</p>{/if}
      {#if data.unassigned_tasks > 0}
        <p data-testid="connect-health-unassigned" data-blocked={data.blocked}>
          <b>{tn('connect.health.unassigned', data.unassigned_tasks)}</b>
          {#if data.unassigned_since}
            {#if data.blocked}
              {t('connect.health.blocked', { since: wait(data.unassigned_since), delay: duration(data.delay_ms) })}
            {:else}
              {t(data.at_least ? 'connect.health.waitNormalAtLeast' : 'connect.health.waitNormal', { since: wait(data.unassigned_since), delay: duration(data.delay_ms) })}
            {/if}
          {/if}
        </p>
      {/if}
      {#if data.rebalances}
        <p class:muted={!data.rebalances.read} data-testid="connect-health-rebalances" data-read={data.rebalances.read}>
          {#if !data.rebalances.read}
            {t('connect.health.rebalancesUnread')}
          {:else if data.rebalances.n_24h === 0}
            {t('connect.health.rebalancesNone')}
          {:else}
            {t('connect.health.rebalances', { n: num(data.rebalances.n_24h), at: data.rebalances.last ? timeOfDay(data.rebalances.last) : '' })}
          {/if}
        </p>
      {/if}
      <h5>{t('connect.health.addresses')}</h5>
      {#if !data.addresses.length}
        <p class="muted" data-testid="connect-health-noaddress">{t('connect.health.noAddress')}</p>
      {:else}
        <ul class="addr">
          {#each data.addresses as a (a.url)}
            <li><span class="mono">{a.url}</span> <span class="muted">{tk(`connect.health.state.${a.state}`, {}, a.state)} · {timeOfDay(a.at)}</span></li>
          {/each}
        </ul>
      {/if}
    </div>
    <ConnectInventory {cluster} {connect} internal={data.internal_topics ?? null} {risks} {judged} {link} />
  {/if}
</section>

<style>
  .health {
    margin: var(--s2) 0;
    padding: var(--s2) var(--s3);
  }
  h3 {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s1);
  }
  h4 {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  h5 {
    margin: var(--s2) 0 var(--s1);
  }
  .held {
    list-style: none;
    margin: var(--s1) 0;
    padding: 0 0 0 var(--s2);
  }
  button.tsb {
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .workers,
  .addr {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .w {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid transparent;
  }
  .w.bad {
    border-color: var(--warn);
  }
  .small {
    font-size: var(--t1);
  }
  p {
    margin: var(--s1) 0;
  }
  .tsb {
    display: flex;
    gap: 0;
    width: 100%;
    max-width: 24rem;
    height: 10px;
    margin-bottom: var(--s1);
  }
  .tsb.none {
    background: var(--role-follower);
    opacity: 0.45;
    border-radius: var(--r1);
  }
  .seg {
    display: block;
    height: 10px;
    min-width: 3px;
    border-radius: var(--r1);
    background: var(--role-follower);
  }
  .seg.ok {
    background: var(--ok);
  }
  .seg.bad {
    background: var(--bad);
  }
  .seg.warn {
    background: var(--warn);
  }
  .seg.idle {
    background: var(--series-4);
  }
</style>
