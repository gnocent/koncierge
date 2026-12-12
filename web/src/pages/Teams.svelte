<script lang="ts">
  // The teams of the organization: what each one owns on the cluster. The notes have their own page.
  import type { Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { untrack } from 'svelte';
  import TeamSheet from '../components/organisation/TeamSheet.svelte';
  import TeamObjectSheet from '../components/organisation/TeamObjectSheet.svelte';
  import TeamPortfolios from '../components/organisation/TeamPortfolios.svelte';
  import TeamObjects from '../components/organisation/TeamObjects.svelte';
  import Sankey3 from '../components/organisation/Sankey3.svelte';
  import { api, type Teams } from '../lib/api';
  import { num, dateTime } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { teamPortfolios } from '../lib/teamPortfolios';
  import { teamsFigures, type TeamsTrend } from '../lib/teamsFigures';
  import { teamsFlowDraw } from '../lib/teamsFlow';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  type TeamsView = 'flow' | 'portfolios' | 'objects';
  /** The view with no `as` in the address; the other two are set by it. `team` and `open` stay when the view changes. */
  const OFFICE: TeamsView = 'flow';
  const as = $derived(router.query.get('as'));
  const mode = $derived<TeamsView>(as === 'portfolios' || as === 'objects' ? as : OFFICE);
  const viewItems = $derived([
    { id: 'flow', titre: t('teams.view.flow'), picto: 'flow' as const, testid: 'teams-view-flow', bulle: t('teams.view.flow.bulle') },
    { id: 'portfolios', titre: t('teams.view.portfolios'), picto: 'team' as const, testid: 'teams-view-portfolios', bulle: t('teams.view.portfolios.bulle') },
    { id: 'objects', titre: t('teams.view.objects'), picto: 'configuration' as const, testid: 'teams-view-objects', bulle: t('teams.view.objects.bulle') },
  ]);
  const showView = (id: string) => router.set({ as: id === OFFICE ? null : id }, false);

  // The band and the drawings read the teams (the Objects read the inventory themselves). The band's arrows come from a second reading,
  // a day before the date of the first answer (`at` of the answer, the page's own instant): a date with no capture answers `no_data`, and
  // the figures then have no arrow.
  const DAY = 86_400_000;
  const poll = new Poll();
  let data = $state.raw<Teams | null>(null);
  let before = $state.raw<Teams | null>(null);
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await api.teams(c, d, signal);
        if (signal.aborted) return;
        data = r;
        let b: Teams | null = null;
        try {
          b = await api.teams(c, r.at - DAY, signal);
        } catch {
          b = null;
        }
        if (!signal.aborted) before = b;
      }, d === undefined);
    });
    return () => poll.stop();
  });
  // The team the address keeps (`-`: what no team owns): the drawing is narrowed to it.
  const team = $derived(router.query.get('team') ?? undefined);
  // The filter: one team at a time, the identifiers of the lists (`org-team-all`, `org-team-<name>`, `org-team-none`).
  const configured = $derived(clusters.byId(cluster)?.teams ?? []);
  const teamChoices = $derived<Choice<string>[]>([{ value: '', key: 'all', text: t('team.all') }, ...configured.map((name) => ({ value: name, text: name })), { value: '-', key: 'none', text: t('team.none') }]);
  const say = (k: string, p?: Record<string, string | number>) => t(k as Key, Object.fromEntries(Object.entries(p ?? {}).map(([a, b]) => [a, typeof b === 'number' ? num(b) : b])));
  const draw = $derived(data ? teamsFlowDraw(data, say, team) : null);
  const portfolios = $derived(data ? teamPortfolios(data, team) : null);

  // The band: the six figures of what the teams own, each leads to its view, its filtered list or Security. A silent source (a reading that
  // failed after one that did not) takes the level off the figures.
  const figures = $derived(data ? teamsFigures(data, before) : null);
  const here = (extra: Record<string, string | undefined>) => keep(`${base}/org`, { tab: 'teams', ...extra });
  const band = $derived.by<Indicateur[]>(() => {
    const f = figures;
    if (!f) return [];
    const mute = poll.status === 'failed';
    const lvl = (n: Indicateur['niveau']): Indicateur['niveau'] => (mute ? 'mute' : n);
    const trend = (v: TeamsTrend | undefined) => (mute ? undefined : v);
    return [
      {
        id: 'teams',
        valeur: num(f.teams.count),
        libelle: f.teams.withoutChannel ? tn('teams.ind.teamsNoChannel', f.teams.withoutChannel) : t('teams.ind.teams'),
        niveau: lvl(f.teams.withoutChannel ? 'warn' : undefined),
        bulle: t('teams.ind.tip.teams'),
        href: here({ as: 'portfolios' }),
        testid: 'teams-ind-teams',
      },
      {
        id: 'topics',
        valeur: num(f.topics.attached),
        libelle: t('teams.ind.topics', { total: num(f.topics.total) }),
        tendance: trend(f.topics.trend),
        niveau: lvl(f.topics.attached < f.topics.total ? undefined : 'ok'),
        bulle: t('teams.ind.tip.topics'),
        href: keep(`${base}/org`, { tab: 'topics' }),
        testid: 'teams-ind-topics',
      },
      {
        id: 'groups',
        valeur: num(f.groups.attached),
        libelle: t('teams.ind.groups', { total: num(f.groups.total) }),
        tendance: trend(f.groups.trend),
        niveau: lvl(f.groups.attached < f.groups.total ? undefined : 'ok'),
        bulle: t('teams.ind.tip.groups'),
        href: keep(`${base}/org`, { tab: 'groups' }),
        testid: 'teams-ind-groups',
      },
      {
        id: 'principals',
        valeur: num(f.principals.attached),
        libelle: t('teams.ind.principals', { total: num(f.principals.total) }),
        niveau: lvl(f.principals.attached < f.principals.total ? undefined : 'ok'),
        bulle: t('teams.ind.tip.principals'),
        href: keep(`${base}/security`),
        testid: 'teams-ind-principals',
      },
      {
        id: 'none',
        valeur: num(f.none.count),
        libelle: t('teams.ind.none'),
        tendance: trend(f.none.trend),
        niveau: lvl(f.none.count ? 'warn' : 'ok'),
        bulle: t('teams.ind.tip.none', { topics: num(f.none.topics), groups: num(f.none.groups) }),
        href: here({ team: '-' }),
        testid: 'teams-ind-none',
      },
      {
        id: 'rate',
        valeur: f.rate === null ? '—' : num(f.rate),
        libelle: t(f.rate === null ? 'teams.ind.noRate' : 'teams.ind.rate'),
        niveau: lvl(f.rate === null ? 'mute' : undefined),
        bulle: t('teams.ind.tip.rate'),
        href: here({}),
        testid: 'teams-ind-rate',
      },
    ];
  });

  // The state and what to do: a silent source, what no team owns, a team nobody is told about, ACLs that cannot be read.
  const etat = $derived.by<Etat | undefined>(() => {
    const f = figures;
    if (!f || !data) return poll.status === 'nodata' ? { niveau: 'mute', texte: t('teams.etat.noData'), conseils: [{ texte: t('teams.etat.noDataAdvice'), texteTestid: 'teams-advice-no-data' }] } : undefined;
    const names = (data.items ?? []).filter((o) => !o.channels?.length).map((o) => o.name);
    const conseils: NonNullable<Etat['conseils']> = [];
    const mute = poll.status === 'failed';
    if (mute) conseils.push({ texte: t('teams.etat.muteAdvice', { time: dateTime(data.at, true) }), texteTestid: 'teams-advice-mute' });
    if (f.none.count) conseils.push({ texte: t('teams.etat.noneAdvice', { topics: num(f.none.topics), groups: num(f.none.groups) }), texteTestid: 'teams-advice-none', href: here({ team: '-' }), lien: t('teams.etat.noneLink'), testid: 'teams-advice-none-link' });
    if (names.length) conseils.push({ texte: t('teams.etat.noChannelAdvice', { list: names.join(', ') }), texteTestid: 'teams-advice-no-channel', href: here({ as: 'portfolios' }), lien: t('teams.etat.noChannelLink'), testid: 'teams-advice-no-channel-link' });
    if (data.principals !== 'ok') conseils.push({ texte: t('org.teams.principalsState', { state: data.principals }), texteTestid: 'teams-advice-principals' });
    if (!conseils.length) conseils.push({ texte: t('teams.etat.calm'), texteTestid: 'teams-advice-calm' });
    if (mute) return { niveau: 'mute', texte: t('teams.etat.mute', { time: dateTime(data.at, true) }), conseils };
    if (f.none.count) return { niveau: 'warn', texte: t('teams.etat.none', { n: num(f.none.count) }), conseils };
    if (names.length) return { niveau: 'warn', texte: t('teams.etat.noChannel'), conseils };
    return { niveau: data.principals === 'ok' ? 'ok' : 'warn', texte: data.principals === 'ok' ? t('teams.etat.ok') : t('teams.etat.principals'), conseils };
  });

  // A node opens what it is in the address (`open`: `team:<name>`, `t:<topic>`, `g:<group>`), the one opened is the one drawn picked; the
  // nodes of the others lead to the Objects, where they are. A ribbon is only picked, not kept in the address.
  const open = $derived(router.query.get('open'));
  let ribbon = $state<string | null>(null);
  const openedNode = $derived(open === null ? null : open.startsWith('team:') ? `e:${open.slice(5)}` : open.startsWith('t:') || open.startsWith('g:') ? open : null);
  const picked = $derived(draw && openedNode !== null && draw.cols.some((c) => c.some((n) => n.id === openedNode)) ? openedNode : ribbon);
  // A row of the portfolios opens the sheet of its team, the same `open` as a node of the flow; clicked again, it closes.
  const openedTeam = $derived(open?.startsWith('team:') ? open.slice(5) : null);
  const pickTeam = (name: string) => router.set({ open: openedTeam === name ? null : `team:${name}` }, false);
  // The sheet at the right: a team, or a topic or a group of the flow. A row of the Objects opens a topic or a group as a node of the flow does.
  const own = $derived(data && openedTeam !== null ? [...(data.items ?? []), data.none].find((o) => o.name === openedTeam) ?? null : null);
  const totals = $derived.by(() => {
    const all = data ? [...(data.items ?? []), data.none] : [];
    return { topics: all.reduce((s, o) => s + o.topics, 0), groups: all.reduce((s, o) => s + o.groups, 0), principals: all.reduce((s, o) => s + o.principals, 0) };
  });
  const objectOpen = $derived(open !== null && (open.startsWith('t:') || open.startsWith('g:')) ? { kind: open[0] === 't' ? ('topic' as const) : ('group' as const), name: open.slice(2) } : null);
  const sheetOpen = $derived(!!data && (mode === 'objects' ? objectOpen !== null : own !== null || objectOpen !== null));
  const closeSheet = () => {
    ribbon = null;
    router.set({ open: null }, false);
  };
  const teamKey = (name: string) => name || '-';
  function pick(id: string | null) {
    if (id !== null && (id.startsWith('ta:') || id.startsWith('ga:'))) return router.set({ as: 'objects', type: id.startsWith('ta:') ? 'topic' : 'group', team: teamKey(id.slice(3)), open: null }, false);
    if (id !== null && draw?.links.some((l) => l.id === id)) {
      ribbon = id;
      if (open !== null) router.set({ open: null }, false);
      return;
    }
    ribbon = null;
    router.set({ open: id === null ? null : id.startsWith('e:') ? `team:${id.slice(2)}` : id }, false);
  }
</script>

{#snippet sheet()}
  {#if own}
    <TeamSheet
      {own}
      {totals}
      rateTotal={data ? teamPortfolios(data).total : null}
      links={{
        topics: keep(`${base}/org`, { tab: 'topics', team: teamKey(own.name) }),
        groups: keep(`${base}/org`, { tab: 'groups', team: teamKey(own.name) }),
        security: keep(`${base}/security`, { team: teamKey(own.name) }),
        notes: keep(`${base}/org`, { tab: 'notes', about: `team:${own.name}` }),
        channels: keep(`${base}/alerts`, { view: 'channels' }),
      }}
      filtered={team === teamKey(own.name)}
      onfilter={() => router.set({ team: team === teamKey(own.name) ? null : teamKey(own.name) }, false)}
      onclose={closeSheet}
    />
  {:else if objectOpen}
    {@const o = objectOpen}
    <TeamObjectSheet
      kind={o.kind}
      name={o.name}
      {cluster}
      {at}
      flow={data?.flow ?? null}
      links={o.kind === 'topic'
        ? { first: keep(`${base}/t/${enc(o.name)}`), second: keep(`${base}/t/${enc(o.name)}`, { tab: 'consumers' }), third: keep(`${base}/t/${enc(o.name)}`, { tab: 'config', view: 'access' }) }
        : { first: keep(`${base}/g/${enc(o.name)}`), second: keep(`${base}/g/${enc(o.name)}`, { view: 'topics' }), third: keep(`${base}/g/${enc(o.name)}`, { view: 'flow' }) }}
      onopen={(id) => router.set({ open: id }, false)}
      onclose={closeSheet}
    />
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('pagehelp.teams')} droite={sheetOpen ? sheet : undefined}>
{@render banners?.()}
{#if data}<Indicators items={band} testid="teams-band" />{/if}
<div class="viewbar row" data-testid="teams-viewbar">
  <ViewSwitch items={viewItems} valeur={mode} onchange={showView} />
</div>
<FilterLine groupes={[]} actifs={[]} onchange={() => {}}>
  <div class="filters" data-testid="org-team-filter">
    <Blocks label={t('team.filter')} choices={teamChoices} value={team ?? ''} onchange={(v) => router.set({ team: v || null }, false)} name="org-team" bare />
  </div>
</FilterLine>
<section class="panel zone" data-testid="org">
  {#if mode === 'objects'}
    <TeamObjects {cluster} {base} {at} {keep} {register} picked={open} onopen={(id) => router.set({ open: open === id ? null : id }, false)} />
  {:else}
    {#if data && mode === 'flow' && draw && !draw.empty}
      <Sankey3 cols={draw.cols} links={draw.links} heads={[t('teams.flow.head.teams'), t('teams.flow.head.topics'), t('teams.flow.head.groups')]} mark={t('teams.flow.noChannel')} label={t('teams.flow.label')} legend={{ allow: t('teams.flow.legend.allow'), broad: t('teams.flow.legend.broad') }} {picked} onpick={pick} />
    {:else if data && mode === 'portfolios' && portfolios && portfolios.rows.length > 0}
      <TeamPortfolios {portfolios} picked={openedTeam} onpick={pickTeam} {base} {keep} principalsState={data.principals} />
    {:else if data}
      <p class="muted none" data-testid="teams-flow-empty">{t(mode === 'flow' && data.flow_state === 'no_rates' ? 'teams.flow.noRates' : 'teams.flow.noTeams')}</p>
    {:else if poll.status === 'nodata'}
      <p class="muted" data-testid="no-data">{t('panel.noData')}</p>
    {:else if poll.status === 'failed'}
      <p>{t('common.error', { msg: poll.message })}</p>
    {:else}
      <p class="muted loading">{t(poll.status === 'waiting' ? 'panel.firstReading' : 'common.loading')}</p>
    {/if}
  {/if}
</section>
</Screen>

<style>
  .viewbar {
    margin-bottom: var(--s1);
  }
  .zone {
    padding: var(--s2) var(--s3);
    min-width: 0;
  }
</style>
