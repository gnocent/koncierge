<script lang="ts">
  // One band: the team and what it holds, its topics with the space they take, its consumer groups with what they read or how late.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { TeamOwnership } from '../../lib/api/flow';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { count, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { NOBODY, type Lu } from './address';
  import type { Band } from './bands';
  import type { Columns } from './columns';

  let {
    band,
    own,
    X,
    high,
    fat,
    lu,
    past,
    onpick,
    onrest,
    zoomed,
  }: {
    band: Band;
    own: TeamOwnership;
    X: Columns;
    /** The height of an object. */
    high: number;
    /** The largest topic of the cluster, bytes. */
    fat: number;
    lu: Lu | null;
    past: boolean;
    onpick: (lu: Lu) => void;
    onrest: (team: string, type: 'topic' | 'group') => void;
    /** Chosen, and a second click shows this team alone. */
    zoomed: boolean;
  } = $props();

  const FONT = '13px sans-serif';
  const BOLD = '600 13px sans-serif';
  const HEAD = $derived(X.narrow ? '600 13px sans-serif' : '600 15px sans-serif');
  const nobody = $derived(!band.team);
  const name = $derived(band.team || t('eq.draw.nobody'));
  const mid = $derived(band.y + band.h / 2);
  const three = $derived(band.h >= 70);
  const first = $derived(mid - (three ? 13 : 3));
  const late = $derived(own.late && own.age_s !== undefined ? span(own.age_s) : '');
  const mute = $derived(!nobody && !own.channels?.length);
  const holds = $derived.by(() => {
    if (!own.topics) return t('eq.draw.noTopic');
    const rate = per(own.rate);
    return own.bytes === undefined ? t('eq.draw.rate', { rate }) : t('eq.draw.holds', { size: bytes(own.bytes), rate });
  });
  const by = $derived(!own.channels?.length ? 'none' : own.channels.length > 1 ? 'both' : own.channels[0]);
  const told = $derived(
    X.narrow ? t(`eq.draw.toldShort.${nobody ? 'nobody' : by}`) : nobody ? t('eq.draw.toldNobody') : mute ? t('eq.draw.noChannel') : t(`eq.draw.told.${by as 'webhook' | 'mail' | 'both'}`),
  );
  const chosen = (kind: Lu['kind'], n: string) => lu?.kind === kind && lu.name === n;
  const lateOf = (g: Band['groups']['shown'][number]) => (g.stopped && !g.members ? t('eq.draw.stopped') : span(g.age_s));
</script>

{#snippet object(kind: 'topic' | 'group', n: string, y: number, x0: number, x1: number, right: string, bad: boolean, fill: number, bubble: string)}
  <DrawPick label={bubble} pressed={chosen(kind, n)} onpick={() => onpick({ kind, name: n })} data-testid="team-{kind}">
    <g use:tip={bubble}>
      <rect class="object {kind}" class:bad x={x0} y={y - high / 2} width={x1 - x0} height={high} rx="6" />
      {#if fill > 0}<rect x={x0 + 1} y={y - high / 2 + 1} width={fill} height={high - 2} rx="5" fill={tint('kept', 'chip')} />{/if}
      <rect class="edge {kind}" class:bad class:chosen={chosen(kind, n)} x={x0} y={y - high / 2} width={x1 - x0} height={high} rx="6" />
      <text class="b" x={x0 + 10} y={y + 4.5}>{fitMiddle(n, x1 - x0 - 28 - textWidth(right, bad ? BOLD : FONT), BOLD)}</text>
      <text class:b={bad} class:bad x={x1 - 9} y={y + 4.5} text-anchor="end">{right}</text>
    </g>
  </DrawPick>
{/snippet}

<DrawPick label={name} pressed={chosen('team', band.team || NOBODY)} zoom={zoomed ? { x: 16, y: band.y + 3, name } : undefined} onpick={() => onpick({ kind: 'team', name: band.team || NOBODY })} data-testid="team-band">
  <g use:tip={zoomed ? '' : name}>
    <rect class="hit" x="15" y={band.y + 1} width={X.a1 - 15} height={band.h - 2} />
    <DrawPicto name={nobody ? 'caution' : 'team'} x={24} y={mid - 11} size={22} />
    <text class="b" x="55" y={first} font-size={X.narrow ? 13 : 15}>{fitMiddle(name, X.a1 - 62 - (late ? textWidth(late, BOLD) + 6 : 0), HEAD)}</text>
    {#if late}<text class="b bad" x={X.a1 - 2} y={first} text-anchor="end">{late}</text>{/if}
    <text x="55" y={first + 18}>{holds}</text>
    {#if three}
      <text class={mute || nobody ? 'warn' : 'm'} x="55" y={first + 36}>{fitMiddle(told, X.a1 - 62, FONT)}</text>
    {:else if mute}
      <g><title>{told}</title><DrawPicto name="bell-off" x={X.a1 - 18} y={first + 6} size={15} /></g>
    {/if}
  </g>
</DrawPick>

{#each band.topics.shown as o, i (o.name)}
  {@const size = o.bytes === undefined ? (past ? '' : '–') : bytes(o.bytes)}
  {@render object('topic', o.name, band.topics.ys[i], X.t0, X.t1, size, false, o.bytes ? Math.max(3, (X.t1 - X.t0 - 2) * Math.sqrt(o.bytes / fat)) : 0, `${o.name}, ${name}`)}
{/each}
{#each band.groups.shown as g, i (g.name)}
  {@const right = g.late ? lateOf(g) : t('eq.draw.rate', { rate: per(g.rate) })}
  {@render object('group', g.name, band.groups.ys[i], X.g0, X.g1, right, !!g.late, 0, g.late ? `${g.name}, ${name}, ${t('eq.draw.lateFor', { age: span(g.age_s) })}` : `${g.name}, ${name}`)}
{/each}

{#if band.topics.rest.length}
  <DrawPick label={tn('eq.draw.moreTopics', band.topics.rest.length, { n: count(band.topics.rest.length) })} pressed={false} onpick={() => onrest(band.team || NOBODY, 'topic')} data-testid="team-more-topics">
    <text class="m more" x={X.t0 + 10} y={band.topics.ys[band.topics.shown.length] + 4.5}>{tn('eq.draw.moreTopics', band.topics.rest.length, { n: count(band.topics.rest.length) })}</text>
  </DrawPick>
{/if}
{#if band.groups.rest.length}
  <DrawPick label={tn('eq.draw.moreGroups', band.groups.rest.length, { n: count(band.groups.rest.length) })} pressed={false} onpick={() => onrest(band.team || NOBODY, 'group')} data-testid="team-more-groups">
    <text class="m more" x={X.g0 + 10} y={band.groups.ys[band.groups.shown.length] + 4.5}>{tn('eq.draw.moreGroups', band.groups.rest.length, { n: count(band.groups.rest.length) })}</text>
  </DrawPick>
{/if}

<style>
  .hit {
    fill: transparent;
  }
  .object {
    fill: var(--surface);
  }
  .object.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .edge {
    fill: none;
  }
  .edge.topic {
    stroke: var(--kept);
  }
  .edge.group {
    stroke: var(--series-2);
  }
  .edge.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .edge.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .more {
    cursor: pointer;
  }
</style>
