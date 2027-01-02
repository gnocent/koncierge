<script lang="ts">
  // The team chosen in the drawing by team, at the right: its figures, the teams whose accounts reach its topics, where its own accounts go, and the
  // ways to its other screens. What the ribbons say is said again here, with the accounts; nothing is judged.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import type { SecurityTeams, TeamFrom, TeamLink, TeamTo } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { href } from '../../../lib/router.svelte';
  import type { Picto } from '../../../lib/pictos';
  import { accountName } from './model';
  import { teamColour, teamKey } from './teams';

  let { teams, chosen, base, filtered = false }: { teams: SecurityTeams; chosen: string; base: string; /** The drawing was narrowed: what it does not show is not absent. */ filtered?: boolean } = $props();

  const LINES = 6;
  const from = $derived(teams.from ?? []);
  const to = $derived(teams.to ?? []);
  const links = $derived(teams.links ?? []);
  const mineFrom = $derived(from.findIndex((s) => teamKey(s) === chosen));
  const mineTo = $derived(to.findIndex((s) => teamKey(s) === chosen));
  const side = $derived<TeamFrom | TeamTo | undefined>(from[mineFrom] ?? to[mineTo]);
  const name = (s: TeamFrom | TeamTo) => (s.kind === 'none' ? t('securityAcl.team.none') : s.kind === 'everyone' ? t('securityAcl.team.everyone') : s.name);
  const home = (l: TeamLink) => teamColour(l, from[l.from], to[l.to]) === 'plain';
  const into = $derived(links.filter((l) => l.to === mineTo && !home(l)));
  const out = $derived(links.filter((l) => l.from === mineFrom && !home(l)));
  // Where any account goes, its accounts go too: said when nothing of their own leaves. Not of its own topics: it is at home there.
  const everyone = $derived(mineFrom >= 0 && from[mineFrom].kind === 'team' ? links.filter((l) => from[l.from].kind === 'everyone' && to[l.to].kind === 'team' && l.to !== mineTo) : []);
  const star = (w: { pattern: string; name: string }) => (w.pattern === 'prefixed' ? `${w.name}*` : w.name);
  const picto: Record<string, Picto> = { team: 'team', none: 'person', everyone: 'people' };

  const rows = $derived([
    ...(mineTo >= 0 ? [{ label: t('securityAcl.teamSheet.topics'), value: num(to[mineTo].topics), testid: 'team-sheet-topics' }] : []),
    ...(mineFrom >= 0 && from[mineFrom].kind !== 'everyone' ? [{ label: t('securityAcl.teamSheet.accounts'), value: num(from[mineFrom].accounts), testid: 'team-sheet-accounts' }] : []),
  ]);
  const named = $derived(side?.kind === 'team' ? side.name : '');
  const ways = $derived([
    ...(named ? [{ href: href(`${base}/org`, { tab: 'teams', lu: `team:${named}` }), testid: 'team-sheet-teams' }] : []),
    ...(mineFrom >= 0 && side?.kind !== 'everyone' ? [{ href: href(`${base}/security`, { by: 'account', team: side?.kind === 'none' ? '-' : named }), name: t('securityAcl.teamSheet.ownAccounts'), testid: 'team-sheet-accounts-link' }] : []),
    ...(mineTo >= 0 && named ? [{ href: href(`${base}/org`, { tab: 'topics', team: named }), name: t('securityAcl.teamSheet.ownTopics'), count: to[mineTo].topics, testid: 'team-sheet-topics-link' }] : []),
  ]);
  // The colour of the ribbon, in the drawing: amber for what has no team or is given to any account.
  const tint = (l: TeamLink) => teamColour(l, from[l.from], to[l.to]);
</script>

<!-- A name stays in one piece as long as the column may hold it: it does not go to the line at its dash. -->
{#snippet whole(text: string)}<span class:one={text.length <= 24}>{text}</span>{/snippet}

<!-- `goes`: a right of the side shown, over the topics of `other`; else one of `other`, over its own. Any account, or those without a team, are no « she ». -->
{#snippet line(l: TeamLink, other: TeamFrom | TeamTo, goes: boolean)}
  <li data-testid="team-sheet-link" data-right={l.right} data-team={teamKey(other)}>
    <span class="chip"><Sign kind="chip" tint={tint(l)} /></span>
    <span><strong>{name(other)}</strong>{goes ? t('al.colon') : ' '}{t(l.right === 'write' ? (goes && named ? 'securityAcl.teamSheet.goesWrites' : 'securityAcl.teamSheet.writes') : goes && named ? 'securityAcl.teamSheet.goesReads' : 'securityAcl.teamSheet.reads')} {#if l.who[0]}{@render whole(star(l.who[0]))}{/if}{#if l.who[0] && from[l.from].kind !== 'everyone'}, {t('securityAcl.teamSheet.by', { name: '' })}{@render whole(accountName(l.who[0].principal))}{#if l.accounts > 1}{' '}{tn('securityAcl.teamSheet.others', l.accounts - 1)}{/if}{/if}</span>
  </li>
{/snippet}

{#if side}
  <div data-testid="team-sheet" data-team={chosen}>
    <ObjectDetail icon={picto[side.kind]} title={name(side)} titleTestid="team-sheet-name" {rows} links={ways}>
      {#snippet below()}
        {#if filtered}<p class="m" data-testid="team-sheet-filtered">{t('securityAcl.teamSheet.filtered')}</p>{/if}
        <!-- Any account has no topics of its own: nothing comes in. -->
        {#if mineTo >= 0}
          <h3>{t('securityAcl.teamSheet.into')}</h3>
          {#if !into.length}
            <p class="m" data-testid="team-sheet-into-none">{t('securityAcl.teamSheet.intoNone')}</p>
          {:else}
            <ul data-testid="team-sheet-into">
              {#each into.slice(0, LINES) as l (`${l.from}:${l.right}`)}{@render line(l, from[l.from], false)}{/each}
            </ul>
            {#if into.length > LINES}<p class="m">{tn('securityAcl.more', into.length - LINES)}</p>{/if}
          {/if}
        {/if}
        <h3>{t('securityAcl.teamSheet.out')}</h3>
        {#if mineFrom >= 0 && out.length}
          <ul data-testid="team-sheet-out">
            {#each out.slice(0, LINES) as l (`${l.to}:${l.right}`)}{@render line(l, to[l.to], true)}{/each}
          </ul>
          {#if out.length > LINES}<p class="m">{tn('securityAcl.more', out.length - LINES)}</p>{/if}
        {:else}
          <p class="m" data-testid="team-sheet-out-none">{t('securityAcl.teamSheet.outNone')}
            {#each everyone.slice(0, 2) as l (`${l.to}:${l.right}`)}{t(l.right === 'write' ? 'securityAcl.teamSheet.everyoneWrites' : 'securityAcl.teamSheet.everyoneReads', { team: name(to[l.to]) })}{' '}{/each}</p>
        {/if}
      {/snippet}
    </ObjectDetail>
  </div>
{/if}

<style>
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
    font-weight: 600;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    overflow-wrap: anywhere;
  }
  li {
    display: flex;
    gap: var(--s2);
    align-items: baseline;
  }
  /* The same width whatever the length of the text beside it. */
  .chip {
    flex: none;
    width: 24px;
    display: inline-flex;
  }
  .one {
    white-space: nowrap;
  }
  .m {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
</style>
