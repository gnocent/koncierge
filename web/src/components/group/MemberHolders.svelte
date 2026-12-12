<script lang="ts">
  // « Held since » of a member (v33, lot B3c, figure 8e of the mockup), folded: the oldest handover of its partitions on the line, the
  // phrase of each partition inside. A reading that failed, or a group that was not described, says "not read": never "never" nor "nothing".
  import type { GroupHolders } from '../../lib/api';
  import { holdKind, isResumed, type MemberHold } from '../../lib/groupClients';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';

  /** `holders`: undefined while it is not asked, null when the reading failed. */
  let { holders, by, id, instance }: { holders: GroupHolders | null | undefined; by: MemberHold[]; id: string; instance?: string } = $props();

  const hold = $derived(by.find((m) => (m.instance || m.member) === (instance || id)));
  const oldest = $derived(hold?.partitions.reduce((a, p) => (p.since < a.since ? p : a)));
  // The most recent handover of its partitions: said beside the oldest when it is the last rebalance (a recent delay is expected).
  const latest = $derived(hold?.partitions.reduce((a, p) => (p.since > a.since ? p : a)));
  const last = $derived(holders?.last_rebalance);
</script>

{#if holders === null}
  <p class="muted small" data-testid="group-holds-failed">{t('group.holders.failed')}</p>
{:else if holders?.unread}
  <p class="muted small" data-testid="group-holds-unread">{t('group.holders.unread')}</p>
{:else if hold && oldest}
  <details class="holds" data-testid="group-member-holds">
    <summary class="muted small" data-testid="group-member-holds-summary">{t(`group.holders.member.${holdKind(oldest)}`, { at: dateTime(hold.since) })}{#if latest && isResumed(latest, last)} · <span data-testid="group-member-resumed">{t('group.holders.member.resumed', { at: dateTime(latest.since) })}</span>{/if}</summary>
    <ul class="small">
      {#each hold.partitions as p (`${p.topic}/${p.partition}`)}
        <li data-testid="group-member-hold" data-kind={holdKind(p)}>{t(`group.holders.${holdKind(p)}`, { topic: p.topic, partition: String(p.partition), at: dateTime(p.since) })}{#if isResumed(p, last)} <span data-testid="group-hold-resumed">{t('group.holders.resumed')}</span>{/if}</li>
      {/each}
    </ul>
  </details>
{/if}

<style>
  .holds {
    margin: var(--s1) var(--s2);
  }
  .holds summary {
    cursor: pointer;
  }
  .holds ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
  }
</style>
