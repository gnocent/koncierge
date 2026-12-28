<script lang="ts">
  // Organisation › Teams: whose are these topics and these consumer groups?
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import { health } from '../../lib/health.svelte';
  import { count } from '../../lib/groupSay';
  import { dateTime } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { Poll } from '../../lib/poll.svelte';
  import { href, router } from '../../lib/router.svelte';
  import { again } from '../../lib/again.svelte';
  import { menuOuvert } from '../../lib/menu';
  import { escapes, teamsUndo, teamsZoom } from '../../lib/zoomOn';
  import { luParam, NOBODY, readAddress, translate, type Lu } from './address';
  import Attach from './Attach.svelte';
  import { giveSet } from './attach';
  import Bands from './Bands.svelte';
  import Detail from './Detail.svelte';
  import { FOOT, searched, shape } from './bands';
  import Objects from './Objects.svelte';
  import Plain from './Plain.svelte';
  import Table from './Table.svelte';
  import { TeamsData } from './data.svelte';
  import Tiles from './Tiles.svelte';
  import { advice, choose, staleSince, topline, type Words } from './top';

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
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // An address of the screen this one replaces is rewritten once, on arrival.
  untrack(() => {
    const old = translate(router.query);
    if (!old) return;
    if ('security' in old) router.go(href(`${base}/security`, { tab: old.security.tab, team: old.security.team }), true);
    else router.set(old.set);
  });

  const reads = new TeamsData();
  $effect(() => {
    const [c, d] = [cluster, at];
    return untrack(() => reads.start(c, d, register));
  });
  const data = $derived(reads.data);
  // The names of the teams of the menu and of the editor of notes come from the list of the clusters.
  const saved = () => {
    reads.poll.reload();
    void clusters.load();
  };
  const teams = $derived(data?.items ?? []);
  const summary = $derived(data?.summary);
  const address = $derived(readAddress(router.query));
  const words: Words = { t: (k, v) => t(k as Key, v), tn: (k, n, v) => tn(k as Parameters<typeof tn>[0], n, v) };
  // The last reading stays when the cluster no longer answers, and is said old.
  const stale = $derived(staleSince(data?.at, reads.poll.status === 'failed', at === undefined ? (health.data?.clusters.find((c) => c.id === cluster)?.cells ?? []) : []));
  // The team of `team=`, when it is one: its bands are the drawing.
  const opened_ = $derived(address.axis === 'team' && (address.teams[0] === NOBODY || teams.some((o) => o.name === address.teams[0])) ? address.teams[0] : undefined);
  const lu = $derived(summary ? choose(address.lu ?? (opened_ ? { kind: 'team', name: opened_ } : null), summary, teams) : null);

  const here = (extra: Record<string, string | undefined>) => keep(`${base}/org`, { tab: 'teams', ...extra });
  // No team at all: one sentence and one gesture, without figures or choices.
  const bare = $derived(!!summary && !teams.length);
  let inner = $state(1440);
  const top = $derived(data && summary ? topline({ summary, none: data.none, teams, groups: data.groups, before: reads.before?.summary, stale, past: at !== undefined, words, narrow: inner <= 1280 }) : null);
  const items = $derived.by(() => {
    const links: Record<string, string> = { teams: here({ as: 'table' }), late: here({ as: 'table' }), lent: here({}), principals: keep(`${base}/security`), rate: here({ by: 'object' }) };
    return (top?.items ?? []).map((it) => ({ ...it, href: links[it.id] }));
  });

  // « Que faire ? »: the one thing to do, then what else is worth saying.
  const etat = $derived.by<Etat | undefined>(() => {
    if (!data || !summary || !top) return reads.poll.status === 'nodata' ? { niveau: 'mute', texte: t('teams.etat.noData'), conseils: [{ texte: t('teams.etat.noDataAdvice'), texteTestid: 'teams-advice-no-data' }] } : undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    const names: string[] = [];
    const first = advice({ summary, none: data.none, teams, groups: data.groups, stale, words, names, past: at !== undefined, open: teams.find((o) => o.name === opened_) });
    if (first) {
      if (stale !== undefined) conseils.push({ texte: first, gras: names, texteTestid: 'teams-advice-mute', bulle: t('teams.etat.muteAdvice', { time: dateTime(data.at, true) }) });
      else if (summary.none && teams.length && !teams.find((o) => o.name === opened_)?.worst) conseils.push({ texte: first, gras: names, texteTestid: 'teams-advice-none', suite: seeNobody });
      else conseils.push({ texte: first, gras: names, texteTestid: 'teams-advice-calm' });
    }
    const silent = teams.filter((o) => !o.channels?.length).map((o) => o.name);
    if (silent.length) conseils.push({ texte: t('teams.etat.noChannelAdvice', { list: silent.join(', ') }), texteTestid: 'teams-advice-no-channel', gras: silent, suite: address.view === 'table' && address.axis === 'team' ? undefined : seeTable });
    if (data.principals !== 'ok') conseils.push({ texte: t('org.teams.principalsState', { state: data.principals }), texteTestid: 'teams-advice-principals' });
    return { ...top.etat, conseils };
  });

  // --- the drawing ----------------------------------------------------------------------------
  let q = $state('');
  const all = $derived({ teams: teams.map((o) => o.name), topics: data?.topics ?? [], groups: data?.groups ?? [] });
  const found = $derived(searched(all, q));
  let room = $state(0);
  // The legend is at the foot of the card, not in the drawing.
  const drawn = $derived(data?.topics && room ? shape(found, room + FOOT - 2, address.teams[0]) : null);
  const height = $derived(drawn?.form === 'bands' ? { ...drawn, height: drawn.height - FOOT + 2 } : null);
  const nothing = $derived(!!q.trim() && !found.teams.length && !found.topics.length && !found.groups.length);

  // A click chooses; a second one on a team of the drawing shows it alone.
  const zoom = again({ narrow: teamsZoom, widen: teamsUndo });
  const pick = (to: Lu) => zoom.pick(luParam(to)!);
  const opens = (team: string) => zoom.opens(`team:${team}`);
  const rest = (team: string, type: 'topic' | 'group') => router.set({ by: 'object', as: null, team, type }, false);

  const onDrawing = $derived(address.axis === 'team' && address.view === 'draw');
  const axes = $derived([
    { value: 'team', text: t('eq.draw.byTeam'), tag: summary ? count(teams.length) : undefined },
    { value: 'object', text: t('eq.draw.byObject'), tag: summary ? count(summary.topics + summary.groups) : undefined },
  ]);
  const views = $derived([
    ...(address.axis === 'team' ? [{ forme: 'drawing' as const, id: 'draw', testid: 'teams-view-drawing' }] : []),
    { forme: 'table' as const, id: 'table', testid: 'teams-view-table' },
  ]);

  // By object the column shows an object: the one chosen, else the one of the advice.
  const picked = $derived(address.lu && address.lu.kind !== 'team' ? address.lu : null);
  const shownLu = $derived<Lu | null>(address.axis === 'object' ? (picked ?? (data?.none.first ? data.none.first : data?.topics?.[0] ? { kind: 'topic', name: data.topics[0].name } : null)) : lu);

  const legend = $derived(
    onDrawing && data && drawn?.form === 'bands'
      ? [
          { signe: written, texte: t('eq.draw.key.written') },
          { signe: kept, texte: t('eq.draw.key.kept') },
          { signe: same, texte: t('eq.draw.key.same') },
          { signe: other, texte: t('eq.draw.key.other') },
          ...(data.groups?.some((g) => g.late) ? [{ signe: behind, texte: t('eq.draw.key.late') }] : []),
          ...(data.reads_unknown ? [] : [{ signe: unread, texte: t('eq.draw.key.unread') }]),
        ]
      : undefined,
  );

  /** The form that gives a team closes first, then the choice, then the team opened. */
  function key(e: KeyboardEvent) {
    if (!address.give) zoom.escape(e);
    else if (escapes(e) && !menuOuvert()) router.set(giveSet(null), false);
  }
  // A click on the body of a band chooses its team: it is not a click in the empty.
  const outside = (e: Event) => {
    if (!(e.target as Element).closest('.band')) zoom.outside(e);
  };
</script>

{#snippet seeNobody()}<p class="gesture"><a class="act" data-go href={here({ lu: `team:${NOBODY}` })} data-testid="teams-advice-none-link">{t('eq.draw.seeNobody')}</a></p>{/snippet}
{#snippet seeTable()}<p class="gesture"><a class="act" data-go href={here({ as: 'table' })} data-testid="teams-advice-no-channel-link">{t('eq.draw.seeTable')}</a></p>{/snippet}

<svelte:window bind:innerWidth={inner} onkeydown={key} />

{#snippet written()}<Sign kind="flow" tint="produced" />{/snippet}
{#snippet kept()}<Sign kind="chip" tint="kept" />{/snippet}
{#snippet same()}<span class="pale"><Sign kind="flow" tint="read" /></span>{/snippet}
{#snippet other()}<Sign kind="flow" tint="read" />{/snippet}
{#snippet behind()}<Sign kind="flow" tint="bad" />{/snippet}
{#snippet unread()}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><path class="stub" d="M0 6h16m0 -5v10" /></svg>{/snippet}

{#snippet attach()}
  {#if data && address.give}
    {#key `${address.give.kind}:${address.give.name}`}
      <Attach give={address.give} names={teams.map((o) => o.name)} past={at !== undefined} onset={(give) => router.set(giveSet(give), give !== null)} onsaved={saved} />
    {/key}
  {/if}
{/snippet}

{#snippet detail()}
  {#if data && shownLu}
    <Detail lu={shownLu} {data} before={reads.before} {cluster} {at} {base} {keep} {here} past={at !== undefined} />
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} aide={at === undefined ? t('pagehelp.teams') : `${t('pagehelp.teams')} ${t('eq.draw.past')}`} tient conseilsEnTete droite={data && address.give ? attach : data && shownLu && !bare ? detail : undefined}>
  {@render banners?.()}
  {#if top && !bare}
    <Indicators {items} verdict={top.verdict} testid="teams-band" />
    <ChoiceLine
      name="teams"
      question={t('eq.draw.question')}
      {axes}
      axe={address.axis}
      onaxe={(v) => router.set({ by: v === 'object' ? 'object' : null, as: null, team: null, type: null }, false)}
      vues={views}
      vue={address.view}
      onvue={(v) => router.set({ as: v === 'table' ? 'table' : null }, false)}
    />
  {/if}
  <Card testid="org" plein={!!data} legende={legend}>
    {#if !data}
      {#if reads.poll.status === 'nodata'}
        <p class="muted" data-testid="no-data">{t('panel.noData')}</p>
      {:else if reads.poll.status === 'failed'}
        <p>{t('common.error', { msg: reads.poll.message })}</p>
      {:else}
        <p class="muted loading">{t(reads.poll.status === 'waiting' ? 'panel.firstReading' : 'common.loading')}</p>
      {/if}
    {:else if bare}
      <Plain {data} />
    {:else if address.axis === 'object'}
      <Objects {cluster} {at} {register} teams={data} {words} picked={shownLu && shownLu.kind !== 'team' ? `${shownLu.kind}:${shownLu.name}` : undefined} onpick={(kind, name) => pick({ kind, name })} stale={stale !== undefined} />
    {:else if !onDrawing}
      <Table {data} {words} past={at !== undefined} stale={stale !== undefined} picked={lu?.kind === 'team' ? lu.name : undefined} onpick={(name) => pick({ kind: 'team', name })} />
    {:else}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="room" onclick={outside}>
        {#if opened_ !== undefined}
          <button type="button" class="find chip" onclick={() => router.set({ team: null, lu: null }, false)} data-testid="teams-opened">{opened_ === NOBODY ? t('eq.draw.nobody') : opened_} ✕</button>
        {:else}
          <input class="find" type="search" bind:value={q} placeholder={t('eq.draw.search')} aria-label={t('eq.draw.search')} />
        {/if}
        <div class="scroll" bind:clientHeight={room}>
          {#if nothing}
            <Empty testid="teams-nomatch" phrase={t('eq.draw.noMatch')} action={{ texte: t('eq.draw.clear'), testid: 'teams-nomatch-clear', onclick: () => (q = '') }} />
          {:else if drawn?.form === 'tiles'}
            <Tiles objects={found} {teams} none={data.none} chosen={lu?.kind === 'team' ? lu.name : undefined} onpick={(team) => pick({ kind: 'team', name: team })} {opens} />
          {:else if height}
            <Bands {opens} blind={data.reads_unknown} shape={height} {teams} none={data.none} topics={all.topics} groups={all.groups} {lu} past={at !== undefined} {stale} onpick={pick} onrest={rest} />
          {/if}
        </div>
      </div>
    {/if}
  </Card>
</Screen>

<style>
  .gesture {
    margin: var(--s1) 0 0;
  }
  .room {
    position: relative;
    display: flex;
    flex-direction: column;
    flex: 1 1 0;
    height: 100%;
    min-height: 320px;
  }
  .scroll {
    display: flex;
    flex-direction: column;
    flex: 1 1 0;
    min-height: 0;
    overflow: hidden auto;
  }
  .find {
    position: absolute;
    z-index: 1;
    top: 7px;
    right: 13px;
    width: 134px;
    height: 26px;
  }
  .chip {
    width: auto;
    padding: 0 var(--s2);
    font-size: var(--t2);
  }
  .pale {
    opacity: 0.4;
  }
  .stub {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.5;
  }
</style>
