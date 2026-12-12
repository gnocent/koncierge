<script lang="ts">
  import { session } from '../../lib/session.svelte';
  // The two roles that a group has and that are easily confused (v31, lot B3): the coordinator, a broker (cluster side: it holds the group and
  // receives its commits), and the leader, a member (client machines side: it computes the assignment of the partitions at each rebalance,
  // classic protocol only). Nothing here is guessed: a leader that is not known says why.
  import type { GroupRoles } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { brokerHref, leaderView, topologyHref } from '../../lib/topology';
  import { assignWords, coordinatorWords, leaderNote, leaderWho } from '../../lib/topologyText';
  import CurveIcon from '../CurveIcon.svelte';
  import Info from '../Info.svelte';

  let {
    roles,
    base,
    keep,
    assignor,
  }: {
    roles: GroupRoles;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The assignor of the group, said when the broker computes the assignment (consumer protocol). */
    assignor?: string;
  } = $props();

  const co = $derived(roles.coordinator);
  const leader = $derived(leaderView(roles));
  const note = $derived(leaderNote(leader, assignor));
  const slow = $derived(leader.kind === 'member' && leader.leader.assign_slow === true);
</script>

<div class="roles" data-testid="group-roles">
  <div class="role" data-testid="group-role-coordinator" data-broker={co.id} data-unreachable={co.unreachable ? 'true' : 'false'}>
    <span class="l"><CurveIcon name="coordinator" size={16} testid="group-role-icon" /> {t('group.roles.coordinator')} <Info text={t('group.roles.coordinator.tip')} /></span>
    {#if co.unreachable}
      <b class="bad" data-testid="group-coordinator-unreachable">{t('group.roles.unreachable', { id: co.id })}</b>
      <small>{t('group.roles.unreachable.tip', { id: co.id })}</small>
    {:else}
      <b data-testid="group-coordinator-name">{coordinatorWords(co)} <a href={brokerHref(keep, base, co.id)} aria-label={t('group.roles.broker', { id: co.id })} data-testid="group-coordinator-link">↗</a></b>
      <small>{tn('group.roles.coordinates', co.coordinated)} <a href={topologyHref(keep, base, { side: 'brokers', pick: String(co.id) })} data-testid="group-coordinator-topology"><CurveIcon name="rack" size={12} testid="group-role-icon" /> {t('group.roles.topologyLink')} ↗</a></small>
    {/if}
  </div>
  {#if leader.kind !== 'hidden'}
    <div class="role" data-testid="group-role-leader" data-kind={leader.kind}>
      <span class="l"><CurveIcon name="crown" size={16} testid="group-role-icon" /> {t('group.roles.leader')} <Info text={t('group.roles.leader.tip')} /></span>
      {#if leader.kind === 'member'}
        <b data-testid="group-leader-name">{leaderWho(leader.leader)}
          {#if leader.leader.host}<a href={topologyHref(keep, base, { pick: leader.leader.host })} aria-label={t('group.roles.box.machine', { host: leader.leader.host })} data-testid="group-leader-link">↗</a>{/if}</b
        >
        {#if note}<small data-testid="group-leader-note" class:slow>{#if slow && leader.leader.assign_ms !== undefined}<span class="u" use:tip={t('group.roles.assignSlow.tip')} data-testid="group-assign-slow">{assignWords(leader.leader.assign_ms)}</span> · {/if}{note}</small>{/if}
      {:else if leader.kind === 'consumer'}
        <b data-testid="group-leader-none">{t('group.roles.leader.noneWord')}</b>
        <small data-testid="group-leader-note">{note}</small>
      {:else}
        <b data-testid="group-leader-unknown">{t('group.roles.leader.unknown')}</b>
        <small data-testid="group-leader-note">{note}{#if leader.reason === 'no_stream' && session.info?.super} <a href="/koncierge/rights" data-testid="group-leader-rights">{t('group.roles.rights')} ↗</a>{/if}</small>
      {/if}
    </div>
  {/if}
</div>

<style>
  .roles {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s1) 0;
  }
  .role {
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
    padding: var(--s2) var(--s2);
    min-width: 15rem;
    max-width: 30rem;
    font-size: var(--t1);
    display: grid;
    gap: var(--s1);
  }
  .l {
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  b {
    font-family: var(--mono);
    font-weight: 600;
  }
  b.bad {
    color: var(--bad-ink);
  }
  small {
    display: block;
    color: var(--muted);
    font-size: var(--t1);
    margin-top: var(--s1);
  }
  .u {
    text-decoration: underline dotted;
    text-underline-offset: 2px;
    color: var(--warn-ink);
    font-weight: 600;
  }
</style>
