<script lang="ts">
  // v34 C3a.25: the sheet of a member chosen in the members of a group, in the column on the right: its client, its address, the partitions it
  // holds (by topic) and its facts (leader, rack, delays), its menu (« Dans cet écran »: the removal of a static member, whose preview opens in the page; « Ouvrir »: its machine). Presentation only: it draws what the page already holds.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import Icon from '../Icon.svelte';
  import MemberFacts from './MemberFacts.svelte';
  import MemberHolders from './MemberHolders.svelte';
  import MemberTarget from './MemberTarget.svelte';
  import type { MemberTargetModel } from '../../lib/groupTarget';
  import type { GroupHolders } from '../../lib/api';
  import type { MemberHold } from '../../lib/groupClients';
  import { tip } from '../../lib/tip';
  import type { GroupMember, MemberTimeouts } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let {
    member,
    held,
    lag,
    leader = false,
    timeouts,
    machineHref,
    removeHref,
    onclose,
    target,
    epoch,
    nameOf = (id: string) => id,
    holders,
    holdersBy = [],
    isNew = false,
    newSince,
    stuck = 0,
  }: {
    member: GroupMember;
    /** The partitions it holds, by topic. */
    held: [string, number[]][];
    /** Its lag in words, as the header of the member says it. */
    lag: string;
    leader?: boolean;
    timeouts?: MemberTimeouts;
    machineHref: string;
    /** Where the removal of this static member opens (members, with its preview): a link, the page decides whether it is offered. */
    removeHref?: string;
    onclose: () => void;
    /** Consumer protocol: what it holds against its target (its model), the epoch of the group and the name of another member. */
    target?: MemberTargetModel;
    epoch?: number;
    nameOf?: (id: string) => string;
    /** « Held since » (undefined while not asked, null when the reading failed) and its reading by member. */
    holders?: GroupHolders | null;
    holdersBy?: MemberHold[];
    /** A member new since the last reading of the clients, with the date of that reading. */
    isNew?: boolean;
    newSince?: string;
    /** The partitions of the member that no longer advance. */
    stuck?: number;
  } = $props();

  const count = $derived(held.reduce((n, [, ps]) => n + ps.length, 0));
  // The removal opens its preview on the same screen: « Dans cet écran ». The machine is another tab: « Ouvrir ».
  const ici = $derived<Entree[]>(removeHref ? [{ key: 'remove', picto: 'gesture', label: t('group.md.remove'), href: removeHref, testid: 'group-member-remove-link' }] : []);
  const ouvrir = $derived<Entree[]>([{ key: 'machine', picto: 'machine', label: t('group.md.machine'), href: machineHref, testid: 'group-member-sheet-machine', pictoTestid: 'group-member-sheet-machine-icon' }]);
</script>

<div class="fiche" role="dialog" aria-label={t('group.md.title', { id: member.client_id })} data-testid="group-member-sheet" data-member={member.id}>
  <div class="tete">
    {#if target}<span class="token" aria-label={t('group.target.token', { n: target.token })} data-testid="group-target-token">{target.token}</span>{/if}
    <b class="titre" title={member.client_id} data-testid="group-member-sheet-title">{t('group.md.title', { id: member.client_id })}</b>
    <button type="button" class="x" aria-label={t('group.skd.close')} onclick={onclose} data-testid="group-member-sheet-close">×</button>
  </div>
  <dl class="faits">
    <dt>{t('group.md.client')}</dt>
    <dd data-testid="group-member-sheet-client">{member.client_id}</dd>
    <dt>{t('group.md.host')}</dt>
    <dd data-testid="group-member-sheet-host">{member.client_host.replace(/^\//, '')}</dd>
    <dt>{t('group.md.held')}</dt>
    <dd data-testid="group-member-sheet-count">{tn('unit.partitions', count)}</dd>
    <dt>{t('group.md.lag')}</dt>
    <dd data-testid="group-member-sheet-lag">{lag}</dd>
    <dt>{t('group.col.member')}</dt>
    <dd data-testid="group-member-sheet-facts"><MemberFacts {member} {leader} {timeouts} /></dd>
  </dl>
  {#if member.instance_id || isNew || stuck}
    <p class="badges">
      {#if member.instance_id}<span class="badge" data-testid="group-member-static" data-instance={member.instance_id}>{t('action.memberRemove.static.badge', { instance: member.instance_id })}</span>{/if}
      {#if isNew}<span class="badge" data-testid="group-member-new" use:tip={t('group.clients.newMember.tip', { since: newSince ?? '' })}>{t('group.clients.newMember')}</span>{/if}
      {#if member.instance_id && removeHref}<a class="act small" href={removeHref} data-testid="group-member-remove" data-instance={member.instance_id}><Icon name="trash" size={13} /> {t('action.memberRemove')}</a>{/if}
      {#if stuck}<span class="badge warn" data-testid="group-member-stuck">{tn('group.noAdvance', stuck)}</span>{/if}
    </p>
  {/if}
  {#if target && epoch !== undefined}<MemberTarget m={target} {epoch} {nameOf} />{/if}
  <MemberHolders {holders} by={holdersBy} id={member.id} instance={member.instance_id} />
  <ul class="parts" data-testid="group-member-sheet-parts">
    {#each held as [topic, ps] (topic)}
      <li data-topic={topic}><b>{topic}</b> <span class="muted">{tn('unit.partitions', ps.length)} : {ps.map((p) => num(p)).join(', ')}</span></li>
    {:else}
      <li class="muted">{t('group.md.none')}</li>
    {/each}
  </ul>
  <div class="go"><ObjectMenu {ici} {ouvrir} cle={`m:${member.id}`} titre={t('group.md.title', { id: member.client_id })} testid="group-member-sheet-menu" /></div>
</div>

<style>
  .fiche {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .tete {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .titre {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .x {
    padding: 0 var(--s1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t3);
    line-height: 1;
  }
  .token {
    display: inline-grid;
    place-items: center;
    min-width: 1.6em;
    height: 1.6em;
    border-radius: 50%;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
    background: linear-gradient(135deg, var(--accent-soft), color-mix(in srgb, var(--accent) 22%, var(--surface)));
    border: 1px solid var(--accent-ring);
  }
  .badges {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0;
  }
  .badge.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .faits {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  dt,
  .muted {
    color: var(--muted);
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .parts {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
</style>
