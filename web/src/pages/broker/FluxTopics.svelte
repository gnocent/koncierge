<script lang="ts">
  // The ribbon written of a broker, opened on the topics it leads: one branch per topic (five at most), then the others together, each as thick as its
  // rate. The same drawing as the machines of a consumer group, on the side of the written rate. A branch is a link to the topic in the replicas of the broker.
  import { topicBranches, type TopicBranch } from '../../lib/brokerFil';
  import { bytes } from '../../lib/format';
  import { keep } from '../../lib/links';
  import { enc } from '../../lib/router.svelte';
  import { t, tn } from '../../lib/i18n';

  let { cluster, broker, topics, total = 0, others = 0, height = 140, top = 0, bottom = 0 }: {
    cluster: string; broker: number;
    /** The topics the broker leads with their rate in bytes per second, as the api gives them; null when not read. */
    topics: { topic: string; rate: number }[] | null | undefined;
    /** The rate of all the topics led, and the count of those the api left out of its list. */
    total?: number; others?: number;
    /** Height of the Flux lane (the one given to LaneFlux). */
    height?: number;
    /** Height (px) above which, and below `height - bottom`, no name is placed: the values of the moment are there. */
    top?: number; bottom?: number;
  } = $props();
  // The middle of the ribbon written in LaneFlux: above its axis (height / 2) by the gutter (GUT = 13), then half the ribbon (half = height / 2 - TOP - GUT, TOP = 5).
  const trunkY = $derived(height / 2 - 13 - (height / 2 - 5 - 13) / 2);

  const TRUNK = 26, END = 30, PAD = 6, LAB = 16;
  const branches = $derived<TopicBranch[]>(topicBranches(topics, total, others));
  const sum = $derived(branches.reduce((n, b) => n + b.rate, 0));
  // Each branch in its own unit: one topic often carries nearly all, and the unit of the largest (or of the lane) writes the others « < 0,01 MiB/s ».
  const fmt = (n: number) => `${bytes(n)}/s`;
  const start = $derived(Math.max(PAD, top));
  const slot = $derived(branches.length ? (height - Math.max(PAD, bottom) - start) / branches.length : 0);
  let w = $state(0);
  const width = $derived(w || 232);
  const f = (n: number) => Math.round(n * 100) / 100;
  const shapes = $derived.by(() => {
    let acc = trunkY - TRUNK / 2;
    return branches.map((b, i) => {
      const t0 = (b.rate / sum) * TRUNK;
      const t1 = Math.min(Math.max(t0, 1.5), Math.max(slot - 2, 2));
      const a0 = acc, a1 = acc + t0;
      acc = a1;
      const cy = start + slot * (i + 0.5);
      const b0 = cy - t1 / 2, b1 = cy + t1 / 2;
      const mx = END / 2;
      const crest = `M0 ${f(a0)}C${mx} ${f(a0)} ${mx} ${f(b0)} ${END} ${f(b0)}`;
      const bottomPath = `L${END} ${f(b1)}C${mx} ${f(b1)} ${mx} ${f(a1)} 0 ${f(a1)}Z`;
      return { crest, fill: `${crest}${bottomPath}`, cy };
    });
  });
  const label = (b: TopicBranch) => (b.others ? tn('phys.broker.fil.topics.others', b.count) : b.topic);
  const hint = (b: TopicBranch) => `${label(b)} · ${fmt(b.rate)}`;
  const to = (b: TopicBranch) => keep(`/c/${enc(cluster)}/b/${broker}`, { tab: 'replicas', rep: b.topic });
</script>

{#if branches.length && sum > 0}
  <div class="split" data-testid="broker-fil-flux-topics" bind:clientWidth={w} style:height="{height}px" role="group" aria-label={t('phys.broker.fil.topics.label')}>
    <svg {width} {height}>
      <defs>
        <linearGradient id="fil-topics-g" gradientUnits="userSpaceOnUse" x1="0" x2={END} y1="0" y2="0">
          <stop offset="0" style="stop-color: var(--series-1); stop-opacity: 0.8" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--series-1) 35%, transparent)" />
        </linearGradient>
      </defs>
      {#each branches as b, i (b.others ? '__others' : b.topic)}
        {#if b.others}
          <g><path class="fill" d={shapes[i].fill} fill="url(#fil-topics-g)" /><path class="crest" d={shapes[i].crest} /><title>{hint(b)}</title></g>
        {:else}
          <a href={to(b)} tabindex="-1" aria-hidden="true"><path class="fill" d={shapes[i].fill} fill="url(#fil-topics-g)" /><path class="crest" d={shapes[i].crest} /><title>{hint(b)}</title></a>
        {/if}
      {/each}
    </svg>
    {#each branches as b, i (b.others ? '__others' : b.topic)}
      {#if b.others}
        <div class="lab" style:top="{f(shapes[i].cy - LAB / 2)}px" style:left="{END + 4}px" title={hint(b)} data-testid="broker-fil-flux-topics-rest">
          <span class="name">{label(b)}</span><span class="rate">{fmt(b.rate)}</span>
        </div>
      {:else}
        <a class="lab" href={to(b)} style:top="{f(shapes[i].cy - LAB / 2)}px" style:left="{END + 4}px" title={hint(b)} data-testid="broker-fil-flux-topic" data-topic={b.topic}>
          <span class="name">{b.topic}</span><span class="rate">{fmt(b.rate)}</span>
        </a>
      {/if}
    {/each}
  </div>
{/if}

<style>
  .split { position: relative; width: 100%; }
  svg { display: block; position: absolute; inset: 0; overflow: visible; }
  .fill { stroke: none; }
  .crest { fill: none; stroke: var(--series-1); stroke-width: 1; }
  .lab { position: absolute; right: 0; height: 16px; display: flex; gap: var(--s1); align-items: center; line-height: 16px; font-size: var(--t1); min-width: 0; color: inherit; text-decoration: none; }
  a.lab:hover .name { text-decoration: underline; }
  .name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 0 1 auto; }
  .rate { flex: none; white-space: nowrap; color: var(--muted); font-variant-numeric: tabular-nums; }
</style>
