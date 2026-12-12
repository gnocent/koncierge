<script lang="ts">
  // What the header of a member says beyond its name and its address (v31, lot B3): the crown when it is the leader of its group, the rack it
  // declares (client.rack) and its delays. A long delay is underlined, with a pictogram and a bubble that says what it costs.
  import type { GroupMember, MemberTimeouts } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { timeoutFigures } from '../../lib/topology';
  import { rebalanceTip, rebalanceWords, sessionTip, sessionWords } from '../../lib/topologyText';
  import CurveIcon from '../CurveIcon.svelte';

  let { member, leader = false, timeouts }: { member: GroupMember; leader?: boolean; timeouts?: MemberTimeouts } = $props();

  const delays = $derived(timeoutFigures(timeouts));
</script>

{#if leader}<span class="lead" data-testid="group-member-leader" use:tip={t('group.roles.leader.tip')}><CurveIcon name="crown" size={14} testid="group-member-crown" /> {t('group.roles.leader')}</span>{/if}
{#if member.rack}<span class="badge" data-testid="group-member-rack" data-rack={member.rack}>{t('group.roles.rack', { rack: member.rack })}</span>{/if}
{#if delays?.session !== undefined}
  <span class="delay" class:high={delays.sessionHigh} data-testid="group-member-session" data-high={delays.sessionHigh ? 'true' : 'false'} use:tip={sessionTip(delays.session, delays.sessionHigh)}
    >{sessionWords(delays.session)}{#if delays.sessionHigh} <CurveIcon name="caution" size={12} testid="group-member-caution" />{/if}</span
  >
{/if}
{#if delays?.rebalance !== undefined}
  <span class="delay" class:high={delays.rebalanceHigh} data-testid="group-member-rebalance" data-high={delays.rebalanceHigh ? 'true' : 'false'} use:tip={rebalanceTip(delays.rebalance, delays.rebalanceHigh)}
    >{rebalanceWords(delays.rebalance)}{#if delays.rebalanceHigh} <CurveIcon name="caution" size={12} testid="group-member-caution" />{/if}</span
  >
{/if}

<style>
  .lead {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--warn-ink);
  }
  .delay {
    font-size: var(--t1);
    color: var(--muted);
  }
  .delay.high {
    color: var(--warn-ink);
    text-decoration: underline dotted;
    text-underline-offset: 2px;
    font-weight: 600;
  }
</style>
