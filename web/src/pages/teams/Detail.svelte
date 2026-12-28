<script lang="ts">
  // The right column of the drawing: the team, the topic or the consumer group chosen.
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { TeamOwnership, Teams } from '../../lib/api/flow';
  import { channelLabel } from '../../lib/alerts';
  import { bytes } from '../../lib/format';
  import { count, DASH, per, span } from '../../lib/groupSay';
  import { andBytes } from '../../lib/volume';
  import { t, tn } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { NOBODY, type Lu } from './address';
  import { giveSet } from './attach';
  import { readers } from './readers';
  import { topicsAll } from '../../lib/technical';

  let {
    lu,
    data,
    before,
    cluster,
    at,
    base,
    keep,
    here,
    past,
  }: {
    lu: Lu;
    data: Teams;
    before: Teams | null;
    cluster: string;
    at: number | undefined;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    here: (extra: Record<string, string | undefined>) => string;
    past: boolean;
  } = $props();

  type Row = { label: string; value: string; before?: string; tone?: 'warn' | 'bad'; title?: string; testid?: string; whole?: boolean };
  const of = (d: Teams, name: string) => (name === NOBODY ? d.none : d.items?.find((o) => o.name === name));
  const own = $derived<TeamOwnership | undefined>(lu.kind === 'team' ? of(data, lu.name) : undefined);
  const topic = $derived(lu.kind === 'topic' ? data.topics?.find((x) => x.name === lu.name) : undefined);
  const group = $derived(lu.kind === 'group' ? data.groups?.find((x) => x.name === lu.name) : undefined);
  const nobody = $derived(lu.kind === 'team' && lu.name === NOBODY);

  const size = (v: number | undefined): Row[] => (past ? [] : [{ label: t('eq.d.holds'), value: v === undefined ? DASH : bytes(v) }]);
  const written = (v: number | undefined) => (v === undefined ? DASH : t('eq.draw.rate', { rate: per(v) }));
  const teamLink = (team: string | undefined) => team ?? t('eq.d.noTeam');

  const teamRows = $derived.by<Row[]>(() => {
    const o = own;
    if (!o) return [];
    const old = before ? of(before, lu.name)?.rate : undefined;
    const total = data.summary?.rate;
    const notes = [
      old === undefined ? '' : t('eq.d.yesterday', { before: per(old) }),
      o.rate === undefined || !total ? '' : t('eq.d.part', { part: Math.round((o.rate / total) * 100) }),
    ].filter(Boolean);
    const few = (l: string[]) => (l.length > 2 ? tn('eq.top.teams', l.length, { n: count(l.length) }) : l.join(', '));
    return [
      { label: t('eq.d.topics'), value: count(topicsAll(o.topics, o.technical, tn, count).n), title: topicsAll(o.topics, o.technical, tn, count).tip, testid: 'team-sheet-topics' },
      { label: t('eq.d.groups'), value: count(o.groups), testid: 'team-sheet-groups' },
      { label: t('eq.d.accounts'), value: data.principals === 'ok' ? count(o.principals) : DASH, testid: 'team-sheet-principals' },
      ...size(o.bytes),
      { label: t('eq.d.written'), value: written(o.rate), before: old === undefined || o.rate === undefined ? undefined : per(old), title: notes.join(' ') || undefined, testid: 'team-sheet-rate', whole: true },
      ...(o.read_by?.length ? [{ label: t('eq.d.readBy'), value: few(o.read_by), title: o.read_by.join(', ') }] : []),
      ...(o.reads_from?.length ? [{ label: t('eq.d.readsFrom'), value: few(o.reads_from), title: o.reads_from.join(', ') }] : []),
      o.channels?.length
        ? { label: t('eq.d.told'), value: o.channels.map(channelLabel).join(', '), testid: 'team-channels' }
        : { label: t('eq.d.told'), value: t(nobody ? 'eq.d.nobodyTold' : 'eq.d.noChannel'), tone: 'warn' as const, testid: 'team-channels' },
    ];
  });

  const objectRows = $derived.by<Row[]>(() => {
    const o = topic ?? group;
    if (!o) return [];
    const team: Row = { label: t('eq.d.team'), value: teamLink(o.team), tone: o.team ? undefined : 'warn', testid: 'team-object-team' };
    if (topic) return [team, ...size(topic.bytes), { label: t('eq.d.written'), value: written(topic.rate), title: topic.rate && topic.mean_size !== undefined ? andBytes(written(topic.rate), topic.rate, topic.mean_size) : undefined, testid: 'team-object-rate' }, { label: t('eq.d.partitions'), value: count(topic.partitions) }];
    const g = group!;
    const lag = g.stopped && !g.members ? t('eq.draw.stopped') : g.late && g.age_s !== undefined ? span(g.age_s) : g.age_s === undefined || g.lag_unknown ? DASH : t('eq.d.upToDate');
    return [
      team,
      { label: t('eq.d.members'), value: g.members === undefined ? DASH : count(g.members) },
      { label: t('eq.d.lag'), value: lag, tone: g.late ? 'bad' : undefined },
      { label: t('eq.d.rate'), value: written(g.rate) },
    ];
  });

  const MOST = 8;
  /** The other side: who reads the topic, or what the consumer group reads, with its team. */
  const others = $derived(topic ? readers(data, 'topic', topic.name) : group ? readers(data, 'group', group.name) : []);

  /** The one way the box does not have: the team of the object, chosen on this screen. */
  const links = $derived.by(() => {
    const team = (topic ?? group)?.team;
    return team ? [{ name: team, icon: 'team' as const, href: here({ lu: `team:${team}` }) }] : [];
  });

  /** What « give a team » is about: what nobody owns starts with the object of the advice. */
  const orphan = $derived(nobody ? data.none.first : (topic && !topic.team) || (group && !group.team) ? { kind: lu.kind, name: lu.name } : undefined);
  const actions = $derived([
    ...(own ? [{ text: t(nobody ? 'teams.sheet.filterNone' : 'teams.sheet.filter'), testid: 'team-sheet-filter', onclick: () => router.go(here({ team: lu.name, lu: `team:${lu.name}` })) }] : []),
    ...(orphan
      ? [{ text: t('eq.d.give'), testid: 'team-give', shut: past ? t('eq.d.pastShut') : session.info?.super ? undefined : t('eq.d.adminOnly'), onclick: () => router.set(giveSet({ kind: orphan.kind as 'topic' | 'group', name: orphan.name }), false) }]
      : []),
  ]);
</script>

{#if own}
  <div data-testid="team-sheet" data-team={own.name}>
    <ObjectDetail icon={nobody ? 'caution' : 'team'} title={own.name || t('eq.draw.nobody')} titleTestid="team-sheet-name" rows={teamRows} {links} {actions}>
      {#snippet around()}
        <Around {cluster} target={{ kind: 'team', name: lu.name }} {keep} {at} testids={{ listTestid: 'team-topics-link', groupsTestid: 'team-groups-link', accessTestid: 'team-security-link', notesTestid: 'team-notes-link', alertsTestid: 'team-channels-link' }} />
      {/snippet}
      {#snippet below()}
        {#if own.worst}
          <p class="worst"><b>{own.worst.group}</b><br /><span class="bad">{t(own.worst.stopped ? 'eq.d.worstStopped' : 'eq.d.worstLate', { age: span(own.worst.age_s) })}</span></p>
        {/if}
      {/snippet}
    </ObjectDetail>
  </div>
{:else if topic || group}
  <div data-testid="team-object-sheet" data-kind={lu.kind} data-object={lu.name}>
    <ObjectDetail icon={topic ? 'queue' : 'people'} title={lu.name} titleTestid="team-object-name" rows={objectRows} {links} {actions}>
      {#snippet around()}
        <Around {cluster} target={{ kind: topic ? 'topic' : 'group', name: lu.name }} {keep} {at} testids={topic ? { selfTestid: 'team-object-link-first', listTestid: 'team-object-link-second', accessTestid: 'team-object-link-third' } : { selfTestid: 'team-object-link-first', lagTestid: 'team-object-link-second', flowTestid: 'team-object-link-third' }} />
      {/snippet}
      {#snippet below()}
        {#if others.length}
          <p><b>{t(topic ? 'eq.d.readers' : 'eq.d.reads')}</b></p>
          <dl>
            {#each others.slice(0, MOST) as o (o.name)}
              <dt title={o.name}>{o.name}</dt>
              <dd class:warn={!o.team}>{o.team ?? t('eq.d.nobodyTold')}{#if o.rate !== undefined}<span class="rate"> · {t('eq.draw.rate', { rate: per(o.rate) })}</span>{/if}</dd>
            {/each}
          </dl>
          {#if others.length > MOST}<p>{tn('eq.d.others', others.length - MOST, { n: count(others.length - MOST) })}</p>{/if}
        {:else}
          <p>{t(data.reads_unknown ? (topic ? 'eq.d.readersUnknown' : 'eq.d.readUnknown') : topic ? 'eq.d.noReader' : 'eq.d.noRead')}</p>
        {/if}
      {/snippet}
    </ObjectDetail>
  </div>
{:else}
  <p data-testid="team-object-gone">{t('teams.sheet.gone')}</p>
{/if}

<style>
  p {
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
  .worst .bad {
    color: var(--bad-ink);
  }
  dl {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0;
  }
  dt {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
  }
  dd .rate {
    color: var(--muted);
  }
  dd.warn {
    color: var(--warn-ink);
  }
</style>
