<script lang="ts">
  // The topics: who writes, how much, and what they hold. A topic is in no rack: it is drawn in grey.
  import { zoomable } from '../zoom.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { duration, num } from '../../../lib/format';
  import type { Chosen } from '../../../lib/groupChoice';
  import { per } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { DescriptionPlan, TopicBox } from './plan';
  import type { TopicInfo } from './top';

  const zoomAt = zoomable();
  let { p, part, info, chosen, onpick }: { p: DescriptionPlan; part: 'back' | 'front'; info: Record<string, TopicInfo>; chosen: Chosen | null; onpick: (c: Chosen) => void } = $props();

  const width = $derived(p.x.t1 - p.x.t0);
  const mid = $derived((p.x.t0 + p.x.t1) / 2);
  const font = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';

  /** The name on two lines at most, cut after a dot or a hyphen; the second is cut in the middle. */
  function lines(name: string): string[] {
    const max = Math.floor((width - 16) / 7.6);
    if (name.length <= max) return [name];
    const cut = [...name.matchAll(/[.\-_]/g)].map((m) => m.index + 1).filter((i) => i <= max).at(-1) ?? max;
    return [name.slice(0, cut), fitMiddle(name.slice(cut), width - 12, `600 15px ${font()}`)];
  }

  function said(box: TopicBox) {
    const own = info[box.topic.name];
    const facts = [tn('gdescription.topic.partitions', box.topic.partitions, { count: num(box.topic.partitions) })];
    if (own?.meanSize !== undefined) facts.push(tn('gdescription.topic.size', Math.round(own.meanSize), { n: num(Math.round(own.meanSize)) }));
    if (own?.retentionMs !== undefined) facts.push(t('gdescription.topic.kept', { d: duration(own.retentionMs).replace(/ 0 h$/, '') }));
    const name = lines(box.topic.name);
    const dead = box.past && !box.topic.read;
    const big = p.topics.length > 1 ? 34 : 44;
    const room = box.body.y1 - box.body.y0;
    // In a low box the picture goes first.
    const text = name.length * 18 + 4 + facts.length * 20 + (dead ? 20 : 0);
    const pic = room >= big + 22 + text + 8;
    const top = (box.body.y0 + box.body.y1) / 2 - (text + (pic ? big + 22 : 0)) / 2;
    return { facts, name, dead, big, pic, top, first: top + (pic ? big + 22 : 14) };
  }
</script>

{#each p.topics as box (box.topic.name)}
  {@const h = box.head.y1 - box.head.y0}
  {#if part === 'back'}
    <path class="arrow" d={`M${mid - 9} ${box.head.y1}h18v6h6l-15 10l-15 -10h6z`} />
    <rect class="head" x={box.head.x0} y={box.head.y0} width={width} height={h} rx="10" />
    <rect class="body" x={box.body.x0} y={box.body.y0} width={width} height={Math.max(0, box.body.y1 - box.body.y0)} rx="10" fill="url(#gd-paper)" />
  {:else}
    {@const own = info[box.topic.name]}
    {@const s = said(box)}
    <Pic name="net-out" x={box.head.x0 + 11} y={box.head.y0 + h / 2 - 12} size={24} />
    <g data-testid="group-desc-producers">
      <text class="b" x={box.head.x0 + 45} y={box.head.y0 + h / 2 - 3}>{own?.producers === undefined ? t('gdescription.topic.producersUnknown') : tn('gdescription.topic.producers', own.producers, { count: num(own.producers) })}</text>
      <text class="m" x={box.head.x0 + 45} y={box.head.y0 + h / 2 + 15}>{t('gdescription.rate', { v: per(box.topic.produced) })}</text>
    </g>
    <DrawPick label={box.topic.name} pressed={chosen?.kind === 'topic' && chosen.key === box.topic.name} zoom={zoomAt({ kind: 'topic', key: box.topic.name }, box.body.x1 - 4, box.body.y0 + 4)} onpick={() => onpick({ kind: 'topic', key: box.topic.name })} data-testid="group-sankey-topic" data-node={box.topic.name}>
      <g use:tip={box.topic.name}>
        <rect class="hit" class:on={chosen?.kind === 'topic' && chosen.key === box.topic.name} x={box.body.x0} y={box.body.y0} width={width} height={Math.max(0, box.body.y1 - box.body.y0)} rx="10" />
        {#if s.pic}<Pic name="queue" x={mid - s.big / 2} y={s.top} size={s.big} />{/if}
        {#each s.name as line, i (i)}<text class="b" x={mid} y={s.first + i * 18} text-anchor="middle" font-size={s.name.length > 1 ? 13 : 15}>{line}</text>{/each}
        {#each s.facts as fact, i (i)}<text class="m" x={mid} y={s.first + s.name.length * 18 + 4 + i * 20} text-anchor="middle">{fact}</text>{/each}
        {#if s.dead}<text class="b bad" x={mid} y={s.first + s.name.length * 18 + 5 + s.facts.length * 20} text-anchor="middle">{t('gdescription.topic.unread')}</text>{/if}
      </g>
    </DrawPick>
  {/if}
{/each}

<style>
  .arrow {
    fill: color-mix(in srgb, var(--muted) 32%, var(--surface));
  }
  .head {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .body {
    stroke: var(--border-strong);
    stroke-width: 1.5;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
