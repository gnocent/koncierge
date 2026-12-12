<script lang="ts">
  // What the removal of a static member is: the member, the partitions it frees, the members that stay, and the session timeout it declared when
  // it joined (a fact: Kafka publishes no last heartbeat, so there is no countdown and no "absent since"; what is told is since when its
  // partitions no longer advance, when the stream of commits saw it). The group rebalances; no position and no message is touched.
  import { compactRanges } from '../lib/actions';
  import type { MemberRemoveView } from '../lib/api';
  import { dateTime, duration } from '../lib/format';
  import { t, tn } from '../lib/i18n';

  let { view, past = false }: { view: MemberRemoveView; past?: boolean } = $props();
</script>

<section class="remove" data-testid="member-remove-preview" data-instance={view.member.instance_id} data-partitions={view.member.partitions}>
  <div class="card" data-testid="member-remove-card">
    <b class="mono">{view.member.client_id || view.member.id}</b>
    <span class="badge">{t('action.memberRemove.static')}</span>
    <span class="muted">{t('action.memberRemove.instance')} <span class="mono" data-testid="member-remove-instance">{view.member.instance_id}</span></span>
    <span class="muted mono">{view.member.client_host.replace(/^\//, '')}</span>
    <ul>
      {#each view.member.parts as p (p.topic)}
        <li data-testid="member-remove-part" data-topic={p.topic}>{t('group.assigned', { topic: p.topic, partitions: compactRanges(p.partitions) })}</li>
      {:else}
        <li class="muted">{t('group.noPartition')}</li>
      {/each}
    </ul>
    {#if view.session_timeout_ms !== undefined}
      <p class="muted small" data-testid="member-remove-session">{t('action.memberRemove.session', { d: duration(view.session_timeout_ms) })} {t('action.memberRemove.session.help')}</p>
    {:else}
      <p class="muted small" data-testid="member-remove-session-none">{t('action.memberRemove.session.none')}</p>
    {/if}
    {#if view.stalled_since !== undefined}
      <p class="small" data-testid="member-remove-stalled" data-since={view.stalled_since}>
        {past ? t('action.memberRemove.stalled.past', { at: dateTime(view.stalled_since, true) }) : t('action.memberRemove.stalled', { d: duration(Date.now() - view.stalled_since) })}
      </p>
    {/if}
  </div>
  <div class="stays" data-testid="member-remove-stays">
    {#if view.stays.length}
      <b>{tn('action.memberRemove.stays', view.stays.length)}</b>
      <ul>
        {#each view.stays as m (m.id)}
          <li data-testid="member-remove-stay"><span class="mono">{m.instance_id || m.id}</span> <span class="muted mono small">{m.client_host.replace(/^\//, '')}</span> · {tn('unit.partitions', m.partitions)}</li>
        {/each}
      </ul>
    {:else}
      <p data-testid="member-remove-empty">{t('action.memberRemove.last')}</p>
    {/if}
  </div>
  <p class="sum" data-testid="member-remove-sum">
    {#if !past}<span class="muted">{t('action.groupDelete.nothing')}</span> · {/if}<strong>{tn('action.memberRemove.freed', view.member.partitions)}</strong> · {t('action.memberRemove.noPosition')}
  </p>
</section>

<style>
  .remove {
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
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .card ul,
  .stays ul {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .card ul {
    flex: 1 1 100%;
  }
  .card p {
    flex: 1 1 100%;
    margin: 0;
  }
  .stays p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .sum {
    margin: 0;
    font-size: var(--t2);
  }
</style>
