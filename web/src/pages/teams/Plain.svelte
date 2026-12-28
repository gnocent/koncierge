<script lang="ts">
  // No team at all: what exists, who is told (nobody), and the one gesture.
  import { MediaQuery } from 'svelte/reactivity';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { Teams } from '../../lib/api/flow';
  import { bytes } from '../../lib/format';
  import { count, DASH, per } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { topicsAll } from '../../lib/technical';

  let { data }: { data: Teams } = $props();

  // A phone stacks the three boxes, and says the sentence above them: a line of a drawing does not wrap.
  const small = new MediaQuery('max-width: 700px');

  const settings = href('/settings', { section: 'teams' });
  const summary = $derived(data.summary!);
  const late = $derived(data.groups?.filter((g) => g.late).length ?? 0);
  const apps = $derived(summary.topics);
  const topics = $derived(tn('eq.top.topics', apps, { n: count(apps) }));
  const groups = $derived(tn('eq.top.groups', summary.groups, { n: count(summary.groups) }));
  const written = $derived.by(() => {
    const rate = t('eq.draw.rate', { rate: summary.rate === undefined ? DASH : per(summary.rate) });
    return summary.bytes === undefined ? rate : `${bytes(summary.bytes)}, ${rate}`;
  });
  const boxes = $derived<{ picto: Picto; title: string; line: string; kind: string }[]>([
    { picto: 'team', title: t('eq.plain.noTeam'), line: t('eq.draw.toldShort.nobody'), kind: 'none' },
    { picto: 'queue', title: topics, line: written, kind: 'topics' },
    // A lag that is not read is not « none late ».
    { picto: 'people', title: groups, line: late ? t('eq.plain.late', { n: count(late) }) : t(data.none.lag_unknown ? 'eq.top.lagUnknown' : 'eq.plain.noneLate'), kind: 'groups' },
  ]);

  function create(e: MouseEvent) {
    e.preventDefault();
    router.go(settings);
  }
</script>

{#snippet button(W: number, foot: number)}
  {#if session.info?.super}
    <a href={settings} onclick={create} data-testid="teams-create">
      <rect class="go" x={W / 2 - 100} y={foot} width="200" height="36" rx="9" />
      <text class="b on" x={W / 2} y={foot + 22.5} text-anchor="middle">{t('eq.plain.create')}</text>
    </a>
  {:else}
    <g role="button" aria-disabled="true" data-testid="teams-create">
      <rect class="shut" x={W / 2 - 100} y={foot} width="200" height="36" rx="9" />
      <text class="b m" x={W / 2} y={foot + 22.5} text-anchor="middle">{t('eq.plain.create')}</text>
      <text class="m" x={W / 2} y={foot + 56} text-anchor="middle">{t('eq.d.adminOnly')}</text>
    </g>
  {/if}
{/snippet}

<DrawDefs />
<div class="plain" data-testid="teams-plain">
  {#if small.current}<p class="say">{t('eq.plain.say', { topics, groups })}</p>{/if}
  <DrawBox label={t('eq.draw.label')} minW={small.current ? 0 : 720} minH={small.current ? 440 : 320}>
    {#snippet children(W, H)}
      {@const stack = small.current}
      {@const c = stack ? 280 : H / 2}
      {@const w = stack ? Math.min(264, W - 24) : Math.min(264, W * 0.26)}
      {@const gap = (W * 0.9 - 3 * w) / 2}
      {@const x = [0, 1, 2].map((i) => (stack ? (W - w) / 2 : W * 0.05 + i * (w + gap)))}
      {@const y = [0, 1, 2].map((i) => (stack ? 56 + i * 112 : c))}
      {#if stack}
        <path class="nobody" d="M{W / 2} {y[0] + 48}V{y[1] - 48}M{W / 2} {y[1] + 48}V{y[2] - 48}" />
      {:else}
        <text class="b say" x={W / 2} y={c - 120} text-anchor="middle">{t('eq.plain.say', { topics, groups })}</text>
        <path class="nobody" d="M{x[0] + w} {c}H{x[1]}" />
        <DrawFlow points={[{ x: x[1] + w, y: c, w: 14 }, { x: x[2], y: c, w: 14 }]} tint="read" strong />
      {/if}
      {#each boxes as b, i (b.kind)}
        <rect class="box {b.kind}" x={x[i]} y={y[i] - 48} width={w} height="96" rx="10" />
        <DrawPicto name={b.picto} x={x[i] + 14} y={y[i] - 15} size={30} />
        <text class="b" x={x[i] + 54} y={y[i] - 3}>{b.title}</text>
        <text class="m" x={x[i] + 54} y={y[i] + 15}>{b.line}</text>
      {/each}
      {@render button(W, stack ? 344 : c + 92)}
    {/snippet}
  </DrawBox>
</div>

<style>
  .plain {
    display: flex;
    flex-direction: column;
    flex: 1 1 0;
    height: 100%;
    min-height: 320px;
  }
  .say {
    font-size: var(--t3);
  }
  p.say {
    margin: var(--s2) var(--s2) 0;
    font-weight: 600;
    text-align: center;
  }
  .nobody {
    fill: none;
    stroke: var(--muted);
    stroke-width: 2;
    stroke-dasharray: 6 5;
  }
  .box {
    fill: var(--surface);
    stroke-width: 1.5;
  }
  .none {
    stroke: var(--muted);
    stroke-dasharray: 6 5;
  }
  .topics {
    stroke: var(--series-1);
  }
  .groups {
    stroke: var(--series-2);
  }
  .go {
    fill: var(--accent);
  }
  .on {
    fill: var(--surface);
  }
  .shut {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
</style>
