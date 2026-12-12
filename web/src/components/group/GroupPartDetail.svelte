<script lang="ts">
  // v34 C3a.19, C3a.21: the sheet of a partition chosen in the grid of its topic, in the column on the right: its facts (position, end, lag, lag
  // in time, holder, last commit), each with its label, a value not read said « non lu », never a zero made up; its menu (« Ouvrir »: its other
  // views). Presentation only: it draws what the page already holds (a fact it does not hold is not shown).
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import MemberFacts from './MemberFacts.svelte';
  import type { GroupMember, MemberTimeouts, Position } from '../../lib/api';
  import { duration, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let {
    topic,
    row,
    seconds,
    arrival,
    member,
    leader = false,
    timeouts,
    ago,
    crossingHref,
    topicHref,
    membersHref,
    onclose,
  }: {
    topic: string;
    row: Position;
    /** The lag of the partition in time, null when no rate is measured. */
    seconds: number | null;
    /** What arrives on a partition that reads nothing yet lags (msg/s), when known: told instead of the read rate. */
    arrival?: number;
    member: GroupMember | undefined;
    leader?: boolean;
    timeouts?: MemberTimeouts;
    ago: (ms: number) => string;
    crossingHref: string;
    topicHref: string;
    membersHref: string;
    onclose: () => void;
  } = $props();

  const unread = $derived(t('group.pg.unread'));
  const figure = (n: number | undefined) => (n === undefined ? unread : num(n));
  const partition = $derived(row.partition);
  // As on the map: a partition that reads nothing yet lags, with a rate to measure it by, is blocked; without a rate it is « sans débit ».
  const blocked = $derived((row.rate ?? 0) <= 0 && (row.lag ?? 0) > 0 && seconds !== null);
  const noRate = $derived(seconds === null && row.lag !== 0);
  const ouvrir = $derived<Entree[]>([
    { key: 'crossing', picto: 'flow', label: t('group.go.crossing'), href: crossingHref, testid: 'group-part-sheet-crossing' },
    { key: 'topic', picto: 'cylinder', label: t('group.go.topic'), href: topicHref, testid: 'group-part-sheet-topic-link' },
    { key: 'members', picto: 'people', label: t('group.pg.goMembers'), href: membersHref, testid: 'group-part-sheet-members' },
  ]);
</script>

<div class="fiche" role="dialog" aria-label={`${topic} · ${t('group.commits.partition')} ${partition}`} data-testid="group-part-sheet" data-topic={topic} data-partition={partition}>
  <div class="tete">
    <b class="titre" data-testid="group-part-sheet-title">{t('group.pg.title', { p: num(partition) })}</b>
    {#if blocked}<span class="chip bad" data-testid="group-part-sheet-chip">{t('group.pg.chipBlocked')}</span>{:else if noRate}<span class="chip" data-testid="group-part-sheet-chip">{t('group.pg.chipNoRate')}</span>{/if}
    <button type="button" class="x" aria-label={t('group.skd.close')} onclick={onclose} data-testid="group-part-sheet-close">×</button>
  </div>
  <dl class="faits">
    <dt>{t('miniflow.topic')}</dt>
    <dd data-testid="group-part-sheet-topic">{topic}</dd>
    <dt>{t('group.commits.partition')}</dt>
    <dd data-testid="group-part-sheet-partition">{num(partition)}</dd>
    <dt>{t('group.col.position')}</dt>
    <dd data-testid="group-part-sheet-position">{figure(row.commit)}</dd>
    <dt>{t('group.pg.end')}</dt>
    <dd data-testid="group-part-sheet-end">{figure(row.end)}</dd>
    <dt>{t('group.col.lag')}</dt>
    <dd data-testid="group-part-sheet-lag">{row.lag === undefined ? t('group.pg.lagUnknown') : tn('flow.lag', row.lag)}</dd>
    <dt>{t('group.col.time')}</dt>
    <dd data-testid="group-part-sheet-time">{seconds === null ? unread : duration(seconds * 1000)}</dd>
    {#if blocked && !arrival}
      <dt>{t('group.pg.arrival')}</dt>
      <dd data-testid="group-part-sheet-rate">{t('group.map.arrivalUnknown')}</dd>
    {:else if (row.rate ?? 0) > 0 || arrival}
      <dt>{(row.rate ?? 0) > 0 ? t('group.pg.rate') : t('group.pg.arrival')}</dt>
      <dd data-testid="group-part-sheet-rate">{num(Math.round(((row.rate ?? 0) > 0 ? row.rate! : arrival!) * 10) / 10)} msg/s</dd>
    {/if}
    <dt>{t('group.col.member')}</dt>
    <dd data-testid="group-part-sheet-holder">
      {#if member}
        {member.client_id}
        <span class="muted" data-testid="group-part-sheet-member">{member.id}</span>
        <MemberFacts {member} {leader} {timeouts} />
      {:else if row.member}
        {row.member}
      {:else}
        {t('group.pg.noReader')}
      {/if}
    </dd>
    {#if member}
      <dt>{t('group.pg.machine')}</dt>
      <dd data-testid="group-part-sheet-machine">{member.client_host ? member.client_host.replace(/^\//, '') : unread}</dd>
    {/if}
    <dt>{t('group.col.lastCommit')}</dt>
    <dd data-testid="group-part-sheet-commit">{row.last_advance === undefined ? unread : ago(row.last_advance)}</dd>
  </dl>
  <div class="go"><ObjectMenu {ouvrir} cle={`tp:${topic}:${partition}`} titre={t('group.pg.title', { p: num(partition) })} testid="group-part-sheet-menu" /></div>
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
    overflow-wrap: anywhere;
  }
  .chip {
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .chip.bad {
    border-color: var(--bad);
    color: var(--bad);
    font-weight: 600;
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
  .faits {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  .muted {
    color: var(--muted);
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
</style>
