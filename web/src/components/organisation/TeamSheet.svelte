<script lang="ts">
  // The sheet of a team, in the column of the right of Teams (EQ-1): what it owns as gauges over the whole, its first names, the rate it writes
  // with its part of the cluster, its channels, the notices that matter (no channel, no team) and the ways to its other views.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import type { TeamOwnership } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let {
    own,
    totals,
    rateTotal,
    links,
    filtered,
    onfilter,
    onclose,
  }: {
    own: TeamOwnership;
    /** What the whole cluster holds, to set a team against. */
    totals: { topics: number; groups: number; principals: number };
    /** What the whole cluster writes, msg/s; null when the rates are not known. */
    rateTotal: number | null;
    links: { topics: string; groups: string; security: string; notes: string; channels: string };
    filtered: boolean;
    onfilter: () => void;
    onclose: () => void;
  } = $props();

  const none = $derived(own.name === '');
  const rows = $derived([
    { id: 'topics', n: own.topics, total: totals.topics, names: own.topic_names ?? [] },
    { id: 'groups', n: own.groups, total: totals.groups, names: own.group_names ?? [] },
    { id: 'principals', n: own.principals, total: totals.principals, names: own.principal_names ?? [] },
  ] as const);
  const part = $derived(own.rate !== undefined && rateTotal ? `${Math.round((own.rate / rateTotal) * 100)} %` : '');

  // The filter stays on the screen of Teams (« In this screen », a checkbox entry); the other views leave it (« Open »).
  const ici = $derived<Entree[]>([{ key: 'filter', picto: 'filter', label: none ? t('teams.sheet.filterNone') : t('teams.sheet.filter'), onclick: onfilter, pressed: filtered, testid: 'team-sheet-filter' }]);
  const ouvrir = $derived<Entree[]>([
    { key: 'topics', picto: 'streams', label: t('teams.sheet.topicsLink'), href: links.topics, testid: 'team-topics-link' },
    { key: 'groups', picto: 'people', label: t('teams.sheet.groupsLink'), href: links.groups, testid: 'team-groups-link' },
    { key: 'security', picto: 'shield', label: t('teams.sheet.security'), href: links.security, testid: 'team-security-link' },
    ...(none
      ? []
      : [
          { key: 'notes', picto: 'note' as const, label: t('teams.sheet.notes'), href: links.notes, testid: 'team-notes-link' },
          { key: 'channels', picto: 'bell' as const, label: t('teams.sheet.alerts'), href: links.channels, testid: 'team-channels-link' },
        ]),
  ]);
</script>

<div data-testid="team-sheet" data-team={own.name}>
  <div class="line">
    <b class="kind">{none ? t('teams.sheet.none') : t('teams.sheet.team')}</b>
    <button type="button" class="close" onclick={onclose} data-testid="team-sheet-close">{t('teams.sheet.close')}</button>
  </div>
  {#if !none}<b class="name" data-testid="team-sheet-name">{own.name}</b>{/if}
  {#if none}
    {#if own.topics + own.groups + own.principals > 0}<p class="note" data-testid="team-sheet-none-note">{t('teams.sheet.noTeam')}</p>{/if}
  {:else if !own.channels?.length}
    <p class="note" data-testid="team-sheet-no-channel">{t('teams.sheet.noChannel')}</p>
  {/if}
  <dl class="kv">
    {#each rows as r (r.id)}
      <dt>{t(`teams.sheet.${r.id}`)}</dt>
      <dd data-testid="team-sheet-{r.id}" data-count={r.n}>
        <span class="gauge"><span class="bar"><i style:width="{r.n > 0 && r.total > 0 ? Math.max(3, (r.n / r.total) * 100) : 0}%"></i></span><b>{num(r.n)}</b><span class="muted small">{t('teams.sheet.of', { total: num(r.total) })}</span></span>
        {#each r.names as name (name)}<span class="mono name-line">{name}</span>{/each}
        {#if r.n > r.names.length}<span class="muted small">{t('teams.sheet.more', { n: num(r.n - r.names.length) })}</span>{/if}
      </dd>
    {/each}
    <dt>{t('teams.sheet.rate')}</dt>
    <dd data-testid="team-sheet-rate">
      {#if own.rate === undefined}<span class="muted">{t('teams.sheet.noRate')}</span>{:else}{t('teams.sheet.rateIs', { n: num(own.rate), part: part || '—' })}{/if}
    </dd>
    {#if !none}
      <dt>{t('teams.sheet.channels')}</dt>
      <dd data-testid="team-sheet-channels">{#if own.channels?.length}{own.channels.join(' · ')}{:else}<span class="muted">{t('teams.sheet.noChannels')}</span>{/if}</dd>
    {/if}
  </dl>
  <div class="go"><ObjectMenu {ici} {ouvrir} cle={`team:${own.name}`} titre={`${none ? t('teams.sheet.none') : own.name} · ${t('teams.sheet.team')}`} testid="team-sheet-menu" /></div>
</div>

<style>
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .kind {
    font-size: var(--t3);
  }
  .close {
    margin-left: auto;
  }
  .name {
    display: block;
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
  .note {
    margin: var(--s2) 0;
    padding: var(--s2);
    border-left: 3px solid var(--warn);
    font-size: var(--t1);
  }
  .kv {
    display: grid;
    grid-template-columns: 1fr;
    gap: var(--s1);
    margin: var(--s2) 0;
  }
  .kv dt {
    color: var(--muted);
    font-size: var(--t1);
    margin-top: var(--s2);
  }
  .kv dd {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin: 0;
    min-width: 0;
  }
  .gauge {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .bar {
    flex: 1;
    min-width: 40px;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .name-line {
    overflow-wrap: anywhere;
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
