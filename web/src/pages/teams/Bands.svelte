<script lang="ts">
  // The drawing of the teams: a band each, and the ribbons from what is written to what reads it. A ribbon that leaves its band is a
  // team that depends on another.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import type { TeamGroupFact, TeamOwnership, TeamTopicFact } from '../../lib/api/flow';
  import { t } from '../../lib/i18n';
  import { timeOfDay } from '../../lib/format';
  import { per } from '../../lib/groupSay';
  import { andBytes } from '../../lib/volume';
  import { NOBODY, type Lu } from './address';
  import BandRows from './Band.svelte';
  import { columns } from './columns';
  import type { Shape } from './bands';

  let {
    shape,
    teams,
    none,
    topics,
    groups,
    lu,
    past,
    stale,
    onpick,
    onrest,
    opens,
    blind = false,
  }: {
    shape: Extract<Shape, { form: 'bands' }>;
    teams: TeamOwnership[];
    none: TeamOwnership;
    /** All of the cluster: who reads what does not depend on what is drawn. */
    topics: TeamTopicFact[];
    groups: TeamGroupFact[];
    lu: Lu | null;
    past: boolean;
    /** The time of the last reading, s, when the cluster no longer answers. */
    stale?: number;
    onpick: (lu: Lu) => void;
    onrest: (team: string, type: 'topic' | 'group') => void;
    opens: (team: string) => boolean;
    /** Some consumer group is not read: no topic is said to be read by nobody. */
    blind?: boolean;
  } = $props();

  const facts = $derived(new Map(teams.map((o) => [o.name, o])));
  const owner = $derived(new Map(topics.map((x) => [x.name, x.team ?? ''])));
  const means = $derived(new Map(topics.map((x) => [x.name, x.mean_size])));
  const readTopics = $derived(new Set(groups.flatMap((g) => g.reads.map((r) => r.topic))));
  const most = $derived(Math.max(1, ...topics.map((x) => x.rate ?? 0)));
  const fat = $derived(Math.max(1, ...topics.map((x) => x.bytes ?? 0)));
  const high = $derived(Math.min(30, shape.unit - 4.5));
  const thick = (rate: number | undefined, least: number) => Math.max(least, (high - 4) * Math.sqrt((rate ?? 0) / most));

  /** The line of each object drawn; those of a rest stand on its line. */
  const lines = $derived.by(() => {
    const at = { topic: new Map<string, number>(), group: new Map<string, number>() };
    for (const b of shape.bands) {
      b.topics.shown.forEach((o, i) => at.topic.set(o.name, b.topics.ys[i]));
      b.topics.rest.forEach((o) => at.topic.set(o.name, b.topics.ys[b.topics.shown.length]));
      b.groups.shown.forEach((o, i) => at.group.set(o.name, b.groups.ys[i]));
      b.groups.rest.forEach((o) => at.group.set(o.name, b.groups.ys[b.groups.shown.length]));
    }
    return at;
  });

  /** One ribbon per pair of lines; those that leave their band or are late lie on the others. */
  const reads = $derived.by(() => {
    const seen = new Map<string, { a: number; b: number; far: boolean; late: boolean; rate?: number; on: boolean; bubble: string }>();
    for (const g of groups)
      for (const r of g.reads) {
        const a = lines.topic.get(r.topic), b = lines.group.get(g.name);
        if (a === undefined || b === undefined) continue;
        const k = `${a}|${b}`, far = owner.get(r.topic) !== (g.team ?? ''), on = (lu?.kind === 'group' && lu.name === g.name) || (lu?.kind === 'topic' && lu.name === r.topic);
        if (!seen.has(k) || g.late) seen.set(k, { a, b, far, late: !!g.late, rate: r.rate, on, bubble: t(r.rate === undefined ? 'eq.draw.reads' : 'eq.draw.readsAt', { group: g.name, topic: r.topic, v: andBytes(t('eq.draw.rate', { rate: per(r.rate) }), r.rate, means.get(r.topic)) }) });
      }
    return [...seen.values()].sort((x, y) => Number(x.far || x.late || x.on) - Number(y.far || y.late || y.on));
  });
  const fact = (team: string) => (team ? facts.get(team) : none);
</script>

<DrawBox label={t('eq.draw.label')} h={shape.height} minW={880}>
  {#snippet children(W)}
    {@const X = columns(W)}
    <text class="m" x="24" y="25">{t('eq.draw.team')}</text>
    <text class="m" x={X.t0} y="25">{t('eq.draw.topics')}</text>
    {#if stale === undefined}
      <text class="m" x={X.g0} y="25">{t(X.narrow ? 'eq.draw.groupsShort' : 'eq.draw.groups')}</text>
    {/if}

    {#each shape.bands as b (b.team)}
      {@const chosen = lu?.kind === 'team' && lu.name === (b.team || '-')}
      <!-- The whole band picks its team; the keyboard goes by the name of the team, drawn over it. -->
      <rect class="band" class:nobody={!b.team} class:chosen x="14" y={b.y} width={W - 28} height={b.h} rx="10" role="presentation" onclick={() => onpick({ kind: 'team', name: b.team || NOBODY })} />
    {/each}

    {#each shape.bands as b (b.team)}
      {#each b.topics.shown as o, i (o.name)}
        {@const cy = b.topics.ys[i]}
        {#if o.rate}
          <DrawFlow points={[{ x: X.a1 + 6, y: b.y + b.h / 2 + (cy - b.y - b.h / 2) * 0.55, w: thick(o.rate, 1.5) }, { x: X.t0, y: cy, w: thick(o.rate, 1.5) }]} tint="produced" strong bubble={andBytes(t('eq.draw.written', { rate: per(o.rate) }), o.rate, o.mean_size)} />
        {/if}
        {#if !blind && !readTopics.has(o.name)}<path class="unread" d="M{X.t1 + 1} {cy}h20m0 -5v10" />{/if}
      {/each}
    {/each}
    {#each reads as r (`${r.a}|${r.b}`)}
      <DrawFlow points={[{ x: X.t1, y: r.a, w: thick(r.rate, 2) }, { x: X.g0, y: r.b, w: thick(r.rate, 2) }]} tint={r.late ? 'bad' : 'read'} strong={r.far || r.late} on={r.on} bubble={r.bubble} />
    {/each}

    {#each shape.bands as b (b.team)}
      {@const own = fact(b.team)}
      {#if own}<BandRows band={b} {own} {X} {high} {fat} {lu} {past} {onpick} {onrest} zoomed={opens(b.team || NOBODY)} />{/if}
    {/each}

    {#if stale !== undefined}
      <rect class="veil" x={X.g0 - 194} y="7" width="316" height="26" rx="7" />
      <text class="b warn" x={X.g0 - 36} y="24.5" text-anchor="middle">{t('eq.draw.veil', { time: timeOfDay(stale * 1000) })}</text>
    {/if}
  {/snippet}
</DrawBox>

<style>
  .band {
    fill: color-mix(in srgb, var(--muted) 6%, var(--surface));
    stroke: var(--border-strong);
    cursor: pointer;
  }
  .nobody {
    fill: color-mix(in srgb, var(--warn) 7%, var(--surface));
    stroke: var(--warn);
    stroke-dasharray: 6 4;
  }
  .chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .unread {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.5;
  }
  .veil {
    fill: url(#gd-missing);
    stroke: var(--border-strong);
  }
</style>
