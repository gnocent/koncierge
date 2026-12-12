<script lang="ts">
  // The zone « Par broker » of a job: for each broker, what it still has to send (as the leader of the partitions that arrive elsewhere)
  // and to receive, and the places it holds now out of the moves at once that the job allows. Everything is read from the last capture
  // by the server: nothing is asked of the cluster, and the date of the reading is said.
  import Info from '../Info.svelte';
  import Icon from '../Icon.svelte';
  import { api, type MoveBrokerLoad, type MoveJob, type MoveProgress } from '../../lib/api';
  import { bytes, dateTime, shortTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { barPercent, loadScale, perBrokerOf, slotsFull } from '../../lib/moves';

  let { cluster, job, progress, silent, brokerHref }: { cluster: string; job: MoveJob; progress: MoveProgress; silent?: number; brokerHref: (id: number) => string } = $props();

  const loads = $derived<MoveBrokerLoad[]>(progress.brokers ?? []);
  const per = $derived(perBrokerOf(job));
  const scale = $derived(loadScale(loads));
  const receiving = $derived(loads.filter((l) => l.receive_bytes > 0 || l.receiving > 0).length);
  const waiting = $derived((job.counts.pending ?? 0) + (job.counts.moving ?? 0));
  const slots = (used: number) => Array.from({ length: per }, (_, i) => i < used);

  // The rack of each broker is read once: it only names the line.
  let racks = $state.raw<Record<number, string>>({});
  $effect(() => {
    const c = cluster;
    const ctrl = new AbortController();
    api
      .map(c, undefined, ctrl.signal)
      .then((m) => {
        const by: Record<number, string> = {};
        for (const r of m.racks) for (const mc of r.machines) for (const b of mc.brokers) by[b.id] = r.name;
        racks = by;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
</script>

<div class="byb" data-testid="move-brokers">
  <div class="row head">
    <b><Icon name="broker" size={16} /> {t('move.brokers.title')}</b>
    {#if loads.length}
      <span class="muted small" data-testid="move-brokers-summary">{t('move.brokers.summary', { n: loads.length, r: receiving, time: progress.capture_at ? shortTime(progress.capture_at) : '—' })}</span>
      <Info text={t('move.brokers.help')} />
    {/if}
  </div>
  {#if silent !== undefined}
    <p class="muted small" data-testid="move-brokers-stale">{t('move.brokers.stale', { time: dateTime(silent) })}</p>
  {/if}
  {#if !loads.length}
    <p class="muted small" data-testid="move-brokers-idle">
      {#if job.state === 'paused'}{t('move.brokers.idlePaused', { n: waiting, time: shortTime(job.updated) })}{:else}{t('move.brokers.idle', { n: waiting })}{/if}
    </p>
  {:else}
    <ol class="pb">
      <li class="hd"><span>{t('col.brokers')}</span><span class="r">{t('move.brokers.send')}</span><span>{t('move.brokers.receive')}</span><span>{t('move.brokers.slots')}</span></li>
      {#each loads as l (l.broker)}
        <li data-testid="move-broker" data-broker={l.broker}>
          <a class="bk" href={brokerHref(l.broker)} title={t('move.brokers.goTo', { id: l.broker })}>{l.broker}{#if racks[l.broker]} <small>{racks[l.broker]}</small>{/if} ↗</a>
          <span class="sd" data-testid="move-broker-send">{#if l.send_bytes > 0}<span>{bytes(l.send_bytes)}</span><i style:width={`${barPercent(l.send_bytes, scale.send)}%`}></i>{/if}</span>
          <span class="rv" data-testid="move-broker-receive">{#if l.receive_bytes > 0}<i style:width={`${barPercent(l.receive_bytes, scale.receive)}%`}></i><span>{bytes(l.receive_bytes)}</span>{/if}</span>
          <span class="slots">
            {#if l.receiving > 0 || slotsFull(l.receiving, per)}
              <span class="s in" role="img" aria-label={t('move.brokers.slotsIn', { used: l.receiving, n: per })} data-testid="move-broker-in">
                {#each slots(l.receiving) as on, i (i)}<b class:on></b>{/each}
              </span>
            {/if}
            {#if l.giving > 0}
              <span class="s out" role="img" aria-label={t('move.brokers.slotsOut', { used: l.giving, n: per })} data-testid="move-broker-out">
                {#each slots(l.giving) as on, i (i)}<b class:on></b>{/each}
              </span>
            {/if}
            {#if slotsFull(l.receiving, per) || slotsFull(l.giving, per)}<span class="full" data-testid="move-broker-full">{t('move.brokers.full')}</span>{/if}
          </span>
        </li>
      {/each}
    </ol>
    <div class="key muted small">
      <span><i class="k send"></i>{t('move.brokers.send')}</span>
      <span><i class="k recv"></i>{t('move.brokers.receive')}</span>
      <span>{t('move.brokers.keySlots', { n: per })}</span>
    </div>
    {#if progress.send_unknown_bytes}
      <p class="muted small" data-testid="move-brokers-unknown">{t('move.brokers.sendUnknown', { size: bytes(progress.send_unknown_bytes) })}</p>
    {/if}
  {/if}
</div>

<style>
  .byb {
    margin: var(--s1) 0 var(--s2);
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  .pb {
    list-style: none;
    margin: var(--s1) 0 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .pb li {
    display: grid;
    grid-template-columns: 6.2rem minmax(0, 1fr) minmax(0, 1fr) 9.5rem;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .pb li.hd {
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 600;
  }
  .r {
    text-align: right;
  }
  .bk {
    display: flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
  }
  .bk small {
    color: var(--muted);
  }
  .sd,
  .rv {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .sd {
    justify-content: flex-end;
    border-right: 1.5px solid var(--border-strong, var(--border));
    padding-right: var(--s1);
  }
  .sd i,
  .rv i {
    display: block;
    height: 11px;
    border-radius: var(--r1);
  }
  .sd i,
  .k.send {
    background: var(--accent-2);
  }
  .rv i,
  .k.recv {
    background: var(--role-moving);
  }
  .sd span,
  .rv span {
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .slots {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .s {
    display: inline-flex;
    gap: var(--s1);
    align-items: center;
  }
  .s b {
    display: inline-block;
    width: 7px;
    height: 9px;
    border-radius: var(--r1);
    box-shadow: inset 0 0 0 1px var(--border-strong, var(--border));
  }
  .s.in b.on {
    background: var(--role-moving);
    box-shadow: none;
  }
  .s.out b.on {
    background: var(--role-out);
    box-shadow: none;
  }
  .full {
    color: var(--warn-ink);
    font-weight: 700;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-top: var(--s1);
  }
  .k {
    display: inline-block;
    width: 1.1rem;
    height: 6px;
    margin-right: var(--s1);
    border-radius: var(--r1);
    vertical-align: middle;
  }
  @media (max-width: 760px) {
    .pb li {
      grid-template-columns: 5rem minmax(0, 1fr) minmax(0, 1fr);
    }
    .pb li .slots {
      grid-column: 1 / -1;
    }
  }
</style>
