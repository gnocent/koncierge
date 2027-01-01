<script lang="ts">
  // What the deletion of a group is, in the preview and in the journal: the card of the group, what Kafka would do alone, and the three things an
  // application of the group meets when it starts again with no position (counted by Koncierge on the partitions the group holds; its
  // auto.offset.reset is something Kafka does not say). Deleting erases the positions, never a message.
  import type { GroupDeleteView, OffsetChange } from '../lib/api';
  import { duration, num, dateTime } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';

  let { view, changes, total, past = false }: { view: GroupDeleteView; changes?: OffsetChange[] | null; total?: number; past?: boolean } = $props();

  const lag = $derived(view.latest_messages);
  const scale = $derived(Math.max(1, view.earliest_messages, view.latest_messages));
  const width = (n: number) => `${Math.max(2, Math.round((Math.sqrt(n) / Math.sqrt(scale)) * 100))}%`;
  const erased = $derived(total ?? changes?.length ?? view.positions);
  // Kafka erases the positions of a group that stays empty offsets.retention.minutes; from when is not known exactly, so the date is an estimate.
  const retention = $derived(view.offsets_retention_minutes ? duration(view.offsets_retention_minutes * 60_000) : '');
  const expires = $derived(view.expires_at !== undefined ? view.expires_at - Date.now() : undefined);
</script>

<section class="delete" data-testid="group-delete-preview" data-positions={view.positions}>
  <div class="card" data-testid="group-delete-card">
    <b>{t('action.groupDelete.card')}</b>
    <span class="badge" data-testid="group-delete-state">{view.state ? tk(`group.state.${view.state}`, {}, view.state) : '—'}</span>
    <span class="muted">{t('action.groupDelete.members')}</span>
    {#if view.last_commit !== undefined}<span class="muted" data-testid="group-delete-last">{t('action.groupDelete.lastCommit', { at: dateTime(view.last_commit, true) })}</span>{/if}
    <ul>
      {#each view.topics as x (x.topic)}
        <li data-testid="group-delete-topic" data-topic={x.topic}><span class="mono">{x.topic}</span>&nbsp;: {tn('unit.partitions', x.partitions)}</li>
      {/each}
    </ul>
  </div>

  {#if retention}
    <p class="banner info small" data-testid="group-delete-retention" data-minutes={view.offsets_retention_minutes}>
      {#if expires !== undefined}
        {expires > 0 ? t('action.groupDelete.retention.in', { in: duration(expires), setting: retention }) : t('action.groupDelete.retention.past', { setting: retention })}
      {:else}
        {t('action.groupDelete.retention.setting', { setting: retention })}
      {/if}
      {t('action.groupDelete.retention.help')}
    </p>
  {/if}

  <div class="warn" data-testid="group-delete-warning">
    <b>{t('action.groupDelete.warn')}</b>
    <p class="muted">{t('action.groupDelete.warn.text', { n: num(view.positions) })}</p>
  </div>

  <div class="bars" data-testid="group-delete-issues">
    <p class="muted small">{t('action.groupDelete.issues.help')}</p>
    <div class="row" data-testid="group-delete-earliest" data-messages={view.earliest_messages}>
      <span class="what"><code>earliest</code> {t('action.groupDelete.earliest')}</span>
      <span class="bar"><i class="back" style:width={width(view.earliest_messages)}></i></span>
      <span class="mono num">{tn('action.moves.replayed', view.earliest_messages)}</span>
    </div>
    <div class="row" data-testid="group-delete-latest" data-messages={lag}>
      <span class="what"><code>latest</code> {t('action.groupDelete.latest')}</span>
      <span class="bar"><i class="fwd" style:width={width(lag)}></i></span>
      <span class="mono num">{tn('action.moves.skipped', lag)}</span>
    </div>
    <div class="row" data-testid="group-delete-none" data-partitions={view.none_partitions}>
      <span class="what"><code>none</code> {t('action.groupDelete.none')}</span>
      <span class="bar"></span>
      <span class="mono num">{t('action.groupDelete.none.say', { n: num(view.none_partitions) })}</span>
    </div>
  </div>

  <p class="sum" data-testid="group-delete-sum">
    {#if !past}<span class="muted">{t('action.groupDelete.nothing')}</span> · {/if}<strong>{tn('action.groupDelete.erased', erased)}</strong> · {t('action.groupDelete.group')} · {t('action.groupDelete.noMessage')}
  </p>
</section>

<style>
  .delete {
    flex: 1 1 100%;
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .card {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    align-items: baseline;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .card ul {
    flex: 1 1 100%;
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .warn {
    padding: var(--s2) var(--s2);
    border-left: 4px solid var(--warn);
    background: color-mix(in srgb, var(--warn) 8%, transparent);
    border-radius: var(--r1);
  }
  .warn p {
    margin: var(--s1) 0 0;
  }
  .bars {
    display: grid;
    gap: var(--s1);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(12rem, 1.2fr) minmax(6rem, 1fr) minmax(8rem, auto);
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .bar {
    display: block;
    height: 0.7rem;
    background: var(--layer);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
  }
  .bar .back {
    background: var(--series-1);
  }
  .bar .fwd {
    background: var(--warn);
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .sum {
    margin: 0;
    font-size: var(--t2);
  }
</style>
