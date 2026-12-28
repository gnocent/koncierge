<script lang="ts">
  // The crowd: a tile per team, a square per object. A click chooses a team, a second one opens its bands and those around it.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { TeamOwnership } from '../../lib/api/flow';
  import { textWidth } from '../../lib/fitText';
  import { bytes } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { count, list, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { NOBODY } from './address';
  import type { Objects } from './bands';
  import { tiles, upToDate, type Tile } from './tiles';

  let { objects, teams, none, chosen, onpick, opens }: { objects: Objects; teams: TeamOwnership[]; none: TeamOwnership; chosen?: string; onpick: (team: string) => void; /** Whether a second click on this team shows it alone. */ opens: (team: string) => boolean } = $props();

  type Pill = 'nobody' | 'late' | 'mute' | 'ok';
  let lit = $state<Pill | null>(null);

  const facts = $derived(new Map(teams.map((o) => [o.name, o])));
  const is: Record<Pill, (team: string) => boolean> = {
    nobody: (n) => !n,
    late: (n) => !!(n ? facts.get(n) : none)?.late,
    mute: (n) => !!n && !facts.get(n)?.channels?.length,
    ok: (n) => !!n && upToDate(facts.get(n)),
  };
  const pills = $derived(
    (['nobody', 'late', 'mute', 'ok'] as const).map((id) => ({
      id,
      text: t(`eq.tiles.${id}`),
      n: id === 'nobody' ? none.topics + none.groups : teams.filter((o) => is[id](o.name)).length,
    })),
  );

  const BOLD = '600 13px sans-serif';
  const name = (team: string) => team || t('eq.draw.nobody');
  /** A short name keeps its beginning: it says more than its two ends. */
  function start(s: string, w: number): string {
    if (textWidth(s, BOLD) <= w) return s;
    let k = s.length - 1;
    while (k > 1 && textWidth(`${s.slice(0, k)}…`, BOLD) > w) k--;
    return `${s.slice(0, k).trim()}…`;
  }
  function said(q: Tile): string {
    const size = (q.team ? facts.get(q.team) : none)?.bytes;
    return [
      name(q.team),
      list([tn('eq.top.topics', q.topics, { n: count(q.topics) }), tn('eq.top.groups', q.groups, { n: count(q.groups) })]),
      size === undefined ? '' : bytes(size),
      q.age === undefined ? '' : t('eq.draw.lateFor', { age: span(q.age) }),
    ]
      .filter(Boolean)
      .join(', ');
  }
</script>

<DrawBox label={t('eq.draw.label')} minW={880}>
  {#snippet children(W, H)}
    {@const laid = tiles(objects, 12, 36, W - 24, H - 38)}
    <text class="m" x="14" y="25">{tn('eq.tiles.head', objects.teams.length, { n: count(objects.teams.length) })}</text>
    {#each laid.tiles as q (q.team)}
      {@const bubble = said(q)}
      {@const num = count(q.topics + q.groups)}
      {@const fit = q.age === undefined && textWidth(name(q.team), BOLD) + textWidth(num, BOLD) + 24 < q.w}
      <g opacity={lit && !is[lit](q.team) ? 0.25 : 1}>
        <DrawPick label={bubble} pressed={chosen === (q.team || NOBODY)} zoom={opens(q.team || NOBODY) ? { x: q.x, y: q.y, name: name(q.team) } : undefined} onpick={() => onpick(q.team || NOBODY)} data-testid="team-tile">
          <g use:tip={opens(q.team || NOBODY) ? '' : bubble}>
            <rect class="tile" class:nobody={!q.team} class:late={q.age !== undefined} class:chosen={chosen === (q.team || NOBODY)} x={q.x} y={q.y} width={q.w} height={q.h} rx="8" />
            {#if q.w >= 34 && q.h >= 22}
              <text class="b" x={q.x + 7} y={q.y + 17}>{start(name(q.team), q.w - 13 - (fit ? textWidth(num, BOLD) + 10 : 0))}</text>
              {#if q.age !== undefined && q.h >= 40}<text class="b bad" x={q.x + 7} y={q.y + 34}>{span(q.age)}</text>{:else if fit}<text class="m" x={q.x + q.w - 7} y={q.y + 17} text-anchor="end">{num}</text>{/if}
            {/if}
            {#each q.squares as s, i (`${s.kind}:${s.name}`)}
              <rect
                class="square {s.kind}"
                x={q.sx + (i % q.cols) * (laid.z + 2)}
                y={q.sy + Math.floor(i / q.cols) * (laid.z + 2)}
                width={laid.z}
                height={laid.z}
                rx={laid.z / 4}
                fill={s.kind === 'late' ? undefined : tint(s.kind === 'group' ? 'read' : 'kept', 'chip')}
              />
            {/each}
          </g>
        </DrawPick>
      </g>
    {/each}
  {/snippet}
</DrawBox>

<div class="foot">
  <div class="pills">
    {#each pills as p (p.id)}
      <button type="button" aria-pressed={lit === p.id} onclick={() => (lit = lit === p.id ? null : p.id)} data-testid="teams-pill-{p.id}">{p.text} <b>{count(p.n)}</b></button>
    {/each}
  </div>
  <div class="key">
    <span><i class="topic"></i>{t('eq.tiles.topic')}</span>
    <span><i class="group"></i>{t('eq.tiles.group')}</span>
    <span><i class="late"></i>{t('eq.tiles.keyLate')}</span>
    <span>{t('eq.tiles.surface')}</span>
  </div>
</div>

<style>
  .tile {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .tile.late {
    fill: color-mix(in srgb, var(--bad) 5%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .tile.nobody {
    fill: color-mix(in srgb, var(--warn) 7%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
    stroke-dasharray: 6 4;
  }
  .tile.chosen {
    stroke: var(--accent);
    stroke-width: 2;
    stroke-dasharray: none;
  }
  .square {
    stroke-width: 0.9;
  }
  .square.topic {
    stroke: var(--kept);
  }
  .square.group {
    stroke: var(--series-2);
  }
  .square.late {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.8;
  }
  .foot {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    font-size: var(--t2);
  }
  .pills,
  .key {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .pills button {
    height: 24px;
    padding: 0 var(--s2);
  }
  .pills button[aria-pressed='true'] {
    border-color: var(--accent);
  }
  .key {
    gap: var(--s3);
    color: var(--muted);
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  i {
    width: 11px;
    height: 11px;
    border: 1px solid var(--kept);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--kept) 25%, var(--surface));
  }
  i.group {
    border-color: var(--series-2);
    background: color-mix(in srgb, var(--series-2) 25%, var(--surface));
  }
  i.late {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
</style>
