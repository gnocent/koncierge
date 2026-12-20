<script lang="ts">
  // The line of identity of a consumer group (Activité, `fil=1`), above the band of five tiles: state, protocol, assignor, members and
  // machines, topics read, partitions, coordinator, team. Wording only: the figures come from the model (`identityOf` of `groupFilBand`).
  // A field that is not known is not written (no dash, no zero). The members lead to the pane of the members.
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { stateWord } from '../../lib/groupStateText';
  import type { Identity } from '../../lib/groupFilBand';

  let { identity, href }: { identity: Identity; href: (key: string) => string } = $props();

  const kind = $derived([identity.protocol, identity.manual ? t('group.identity.manual') : identity.assignor].filter(Boolean) as string[]);
  const membersText = $derived(
    identity.members === null
      ? ''
      : identity.machines !== null
        ? t('group.identity.membersOn', { members: tn('group.identity.members', identity.members), machines: tn('group.identity.machines', identity.machines) })
        : tn('group.identity.members', identity.members),
  );
  const co = $derived(identity.coordinator);
</script>

<div class="identity" data-testid="group-identity">
  <span class="fig">{stateWord(identity.state)}</span>
  {#each kind as k}<span class="fact">{k}</span>{/each}
  {#if identity.epoch !== undefined}<span class="fact" data-testid="group-identity-epoch">{t('group.target.epoch', { epoch: identity.epoch })}</span>{/if}
  {#if membersText}<span class="fact" data-testid="group-summary-members"><a href={href('members')}>{membersText}</a></span>{/if}
  {#if identity.topics !== null}<span class="fact">{tn('group.identity.topics', identity.topics)}</span>{/if}
  {#if identity.partitions !== null}<span class="fact">{tn('group.identity.partitions', identity.partitions)}</span>{/if}
  {#if co}
    <span class="fact" class:bad={co.unreachable}>{t('group.identity.coordinator', { id: num(co.id) })}{co.rack ? ` (${t('group.identity.rack', { rack: co.rack })})` : ''}{co.unreachable ? ` · ${t('group.identity.unreachable')}` : ''}</span>
  {/if}
  {#if identity.team}<span class="fact">{t('group.identity.team', { team: identity.team })}</span>{/if}
</div>

<style>
  /* The line wraps when the room is short; a long name breaks instead of overflowing. */
  .identity {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    font-size: var(--t2);
    color: var(--muted);
    margin-bottom: var(--s1);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .fig {
    color: var(--text);
    font-weight: 600;
  }
  .fact::before {
    content: '·';
    margin-right: var(--s2);
  }
  .fact.bad {
    color: var(--bad-ink);
  }
</style>
