<script lang="ts">
  // Under each broker on the page of its rack: the topics it leads the most.
  import { untrack } from 'svelte';
  import { api } from '../../../lib/api';
  import type { PlaceTopics } from '../../../lib/api/home';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { count } from '../../../lib/groupSay';
  import { tnk } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { Box } from '../board/plan';

  let { cluster, base, at, keep, rack, boxes, colour }: { cluster: string; base: string; at: number | undefined; keep: (path: string) => string; rack: string; boxes: (Box & { id: number })[]; colour: string } = $props();

  let answer = $state.raw<PlaceTopics | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, r, d] = [cluster, rack, at];
    answer = null;
    return untrack(() => {
      poll.start(async (s) => void (answer = await api.placeTopics(c, { scope: 'rack', name: r, by: 'led', top: 3, at: d }, s)), d === undefined);
      return () => poll.stop();
    });
  });
  // One scale for the place: 3 leaders are not drawn as long as 16 under the next broker.
  const most = $derived(Math.max(1, ...(answer?.brokers.filter((b) => boxes.some((x) => x.id === b.id)).flatMap((b) => b.topics.map((x) => x.led)) ?? [])));
</script>

{#each boxes as box (box.id)}
  {@const b = answer?.brokers.find((x) => x.id === box.id)}
  {#if b}
    <g data-testid={`board-topics-${box.id}`}>
      <text class="b" x={box.x + 8} y={box.y + 14}>{tnk('pb.floor.topics', b.topics_total, { n: count(b.topics_total) })}</text>
      <text class="m" x={box.x + box.w - 8} y={box.y + 14} text-anchor="end">{tnk('pb.floor.lead', Math.max(0, ...b.topics.map((x) => x.led)))}</text>
      {#each b.topics as x, i (x.name)}
        {@const y = box.y + 32 + i * 24}
        <a href={keep(`${base}/t/${enc(x.name)}`)} use:tip={x.name}>
          <text x={box.x + 8} {y}>{fitMiddle(x.name, box.w - 24 - textWidth(count(x.led), '13px sans-serif'), '13px sans-serif')}</text>
          <text class="m" x={box.x + box.w - 8} {y} text-anchor="end">{count(x.led)}</text>
          <rect class="bed" x={box.x + 8} y={y + 4} width={box.w - 16} height="4" rx="2" />
          <rect class="led" fill={colour} x={box.x + 8} y={y + 4} width={((box.w - 16) * x.led) / most} height="4" rx="2" />
        </a>
      {/each}
      {#if b.topics_total > b.topics.length}
        <text class="m" x={box.x + 8} y={box.y + 32 + b.topics.length * 24}>{tnk('pb.place.more', b.topics_total - b.topics.length, { n: count(b.topics_total - b.topics.length) })}</text>
      {/if}
    </g>
  {/if}
{/each}

<style>
  text {
    font-size: var(--t2);
    fill: var(--text);
  }
  .b {
    font-weight: 600;
  }
  .m {
    fill: var(--muted);
  }
  .bed {
    fill: var(--border);
  }
  .led {
    opacity: 0.75;
  }
</style>
