<script lang="ts">
  // A restart that nobody declared, seen by Koncierge: the broker left and came back. Said as « déduit » (never as someone's
  // operation), with the check that ran alone face to the state before, the election when the leaders did not come back, and what
  // happened nearby. A restart without state before, without check or whose check did not conclude is said so, never given a verdict.
  import type { Around, SeenGroup, SeenRestart } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import OperationAround from './OperationAround.svelte';
  import OperationCheck from './OperationCheck.svelte';

  let {
    group,
    around,
    reading = false,
    electable,
    onelect,
    eventsHref,
    groupHref,
    brokerHref,
    jobHref,
    operator,
  }: {
    group: SeenGroup;
    /** Absent when it could not be read: said, not left out. */
    around?: Around | undefined;
    /** The nearness is being read: not said unreadable yet. */
    reading?: boolean;
    /** The cluster is open to actions: the preferred leaders can be elected. */
    electable: boolean;
    onelect: () => void;
    eventsHref: (kind?: string) => string;
    groupHref: (name: string) => string;
    brokerHref: (id: number) => string;
    jobHref?: (id: number) => string;
    operator: boolean;
  } = $props();

  const times = (r: SeenRestart) =>
    [`${t('operation.seen.down')} ${timeOfDay(r.down)}`, r.back ? `${t('operation.seen.back')} ${timeOfDay(r.back)}` : '', r.synced ? `${t('operation.seen.synced')} ${timeOfDay(r.synced)}` : '', t('operation.seen.undeclared')]
      .filter(Boolean)
      .join(' · ');
  const how = (r: SeenRestart) => (r.how ? tk(`events.restarted.how.${r.how}`, {}, r.how) + (r.how_by ? ` · ${t('operation.seen.by', { who: r.how_by })}` : '') : '');
  const lacking = (r: SeenRestart) => (r.state === 'no_before' ? 'operation.seen.nobefore' : r.state === 'unsettled' ? 'operation.seen.unsettled' : r.state === 'journal' ? 'operation.seen.journal' : '');
  const worseLeaders = (r: SeenRestart) => r.checks?.points.some((p) => p.name === 'leaders' && p.verdict === 'worse') ?? false;
</script>

<section class="panel zone current" data-testid="operation-seen-report" data-from={group.from} aria-label={t('operation.seen.title', { brokers: [...new Set(group.restarts.map((r) => r.broker))].join(', ') })}>
  {#each group.restarts as r (`${r.broker}-${r.down}`)}
    <article class="restart" data-testid="operation-seen-restart" data-broker={r.broker} data-state={r.state}>
      <header>
        <h2>{t('operation.seen.title', { brokers: String(r.broker) })}</h2>
        <span class="pill {r.state}" data-testid="operation-seen-state">{t(r.state === 'catching_up' && r.synced ? 'opb.back.judging' : (`operation.seen.state.${r.state}` as Key))}</span>
        {#if r.deduced}<span class="pill deduced" data-testid="operation-seen-deduced">{t('operation.unitState.deduced')}</span>{/if}
        <span class="muted small" data-testid="operation-seen-times">{times(r)}</span>
      </header>
      {#if how(r)}<p class="small muted" data-testid="operation-seen-how">{how(r)}</p>{/if}
      {#if r.checks}<OperationCheck checks={r.checks} seen />{/if}
      {#if !r.checks && r.synced && !lacking(r)}<p class="small muted" data-testid="operation-seen-waiting">{t('operation.seen.waiting')}</p>{/if}
      {#if lacking(r)}<p class="small muted" data-testid="operation-seen-lacking" data-why={r.state}>{t(lacking(r) as Key)}</p>{/if}
      {#if worseLeaders(r)}
        <p class="acts">
          <button class="act" disabled={!electable} onclick={onelect} data-testid="operation-seen-elect">{t('operation.report.elect')}</button>
          <span class="muted small">{electable ? t('operation.seen.elect.s') : t('operation.report.elect.closed')}</span>
        </p>
      {/if}
    </article>
  {/each}
  {#if around}
    <OperationAround {around} of="seen" {eventsHref} {groupHref} {brokerHref} {jobHref} {operator} />
  {:else if !group.to}
    <p class="muted small" data-testid="operation-seen-around-open">{t('operation.seen.around.open')}</p>
  {:else if reading}
    <p class="muted small" data-testid="operation-seen-around-reading">{t('operation.job.around.reading')}</p>
  {:else}
    <p class="warn small" data-testid="operation-seen-around-unread">{t('operation.job.around.unread')}</p>
  {/if}
</section>

<style>
  .restart + .restart {
    margin-top: var(--s2);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  p {
    margin: var(--s1) 0 0;
  }
  .acts {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .warn {
    color: var(--warn-ink);
  }
  .pill {
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .pill.checked {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .pill.down,
  .pill.worse {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
  .pill.catching_up,
  .pill.deduced,
  .pill.unsettled,
  .pill.no_before {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
</style>
