<script lang="ts">
  // The ACLs by team: the accounts of each team at the left, the topics of each team at the right, a ribbon a right between two. Grey is what
  // stays at home, violet reads, blue writes, amber what has no team or is given to any account. What the ribbons do not say goes at the right.
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import type { SecurityTeams, TeamFrom, TeamTo } from '../../../lib/api/security';
  import { fitMiddle } from '../../../lib/fitText';
  import { t, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { secPick } from '../pick';
  import { accountName } from './model';
  import { chosenTeam, layoutTeams, nearTeams, teamAddress, teamKey, type PlacedBox, type PlacedLink } from './teams';

  let { teams, w, h }: { teams: SecurityTeams; w: number; h: number } = $props();

  const drawn = $derived(layoutTeams(teams, w, h));
  const cols = $derived(drawn.cols);
  const side = $derived(cols.l1 - cols.l0);
  const chosen = $derived(chosenTeam(teams, router.query.get('open')));
  const show = secPick.pick;
  const key = (e: KeyboardEvent, to: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    show(to);
  };

  const name = (s: TeamFrom | TeamTo) => (s.kind === 'none' ? t('securityAcl.team.none') : s.kind === 'everyone' ? t('securityAcl.team.everyone') : s.name);
  const under = (s: TeamFrom | TeamTo) => ('topics' in s ? tn('securityAcl.topics', s.topics) : s.kind === 'everyone' ? t('securityAcl.team.everyoneAcl') : tn('securityAcl.team.accounts', s.accounts));
  const picto = (s: TeamFrom | TeamTo, left: boolean): Picto => (s.kind === 'team' ? 'team' : s.kind === 'everyone' ? 'people' : left ? 'person' : 'queue');
  const amber = (s: TeamFrom | TeamTo) => s.kind !== 'team';

  function bubble(l: PlacedLink): string {
    const from = teams.from![l.link.from];
    const to = teams.to![l.link.to];
    const said = l.home ? t(l.link.right === 'write' ? 'securityAcl.team.homeWrite' : 'securityAcl.team.homeRead', { team: name(from) }) : t(`securityAcl.team.${l.link.right}`, { from: name(from), to: name(to) });
    const more = l.link.accounts - l.link.who.length;
    const accounts = l.link.who.map((p) => accountName(p.principal)).join(', ') + (more > 0 ? ` ${t('securityAcl.plus', { n: more })}` : '');
    const who = from.kind === 'everyone' ? t('securityAcl.team.everyoneAcl') : [tn('securityAcl.team.accounts', l.link.accounts), accounts].filter(Boolean).join(t('al.colon'));
    return [said, tn('securityAcl.topics', l.link.topics), who].join(' · ');
  }
  // What is chosen keeps its ribbons and the boxes at their other end, the others fade. What stays at home is pale, except for the team that is
  // chosen: its own ribbon would pass for a faded one.
  const near = $derived(nearTeams(teams, chosen));
  const faded = (l: PlacedLink) => chosen !== '' && teamKey(teams.from![l.link.from]) !== chosen && teamKey(teams.to![l.link.to]) !== chosen;
</script>

<text class="m" x={cols.l0} y="24">{t('securityAcl.team.headFrom')}</text>
<text class="m" x={cols.r0} y="24">{t('securityAcl.team.headTo')}</text>

{#each drawn.links as l (`${l.link.from}:${l.link.to}:${l.link.right}`)}
  <g class:dim={faded(l)} data-testid="acl-team-link" data-right={l.link.right} data-from={teamKey(teams.from![l.link.from])} data-to={teamKey(teams.to![l.link.to])} data-topics={l.link.topics}>
    <DrawFlow points={[{ x: l.a[0], y: l.a[1], w: l.w }, { x: l.b[0], y: l.b[1], w: l.w }]} tint={l.tint} strong={!l.home || (chosen !== '' && !faded(l))} bubble={bubble(l)} />
  </g>
{/each}

{#snippet box(b: PlacedBox<TeamFrom | TeamTo>, x: number, left: boolean)}
  {@const to = teamAddress(b.side)}
  {@const zoom = secPick.opens(to)}
  <g
    class="pick"
    class:zoom
    class:pale={!b.linked || (chosen !== '' && !near[left ? 'from' : 'to'].has(b.key))}
    role="button"
    tabindex="0"
    aria-label={name(b.side)}
    aria-pressed={chosen === b.key}
    onclick={() => show(to)}
    onkeydown={(e) => key(e, to)}
    use:tip={zoom ? t('again.go', { name: name(b.side) }) : `${name(b.side)} · ${under(b.side)}`}
    data-testid="acl-team-box"
    data-team={b.key}
    data-side={left ? 'from' : 'to'}
  >
    <rect class="box" class:on={chosen === b.key} class:amber={amber(b.side)} {x} y={b.y} width={side} height={b.h} rx="8" />
    <DrawPicto name={picto(b.side, left)} x={x + 9} y={b.y + b.h / 2 - 9} size={18} />
    <text class="b" class:warn={amber(b.side)} x={x + 36} y={b.y + b.h / 2 - 1.5}>{fitMiddle(name(b.side), side - 44, '700 13px sans-serif')}</text>
    <text class="m" x={x + 36} y={b.y + b.h / 2 + 13} font-size="12">{fitMiddle(under(b.side), side - 44, '12px sans-serif')}</text>
    {#if zoom}<Loupe x={x + side} y={b.y} />{/if}
  </g>
{/snippet}

{#each drawn.from as b (b.key)}{@render box(b, cols.l0, true)}{/each}
{#each drawn.to as b (b.key)}{@render box(b, cols.r0, false)}{/each}

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.amber {
    stroke: var(--warn);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .pick {
    cursor: pointer;
  }
  .zoom {
    cursor: zoom-in;
  }
  .pale {
    opacity: 0.55;
  }
  .dim {
    opacity: 0.25;
  }
</style>
