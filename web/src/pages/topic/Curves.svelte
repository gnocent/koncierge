<script lang="ts">
  // The curves of a topic (Activité, view curves): its profile, its rate and size curves and the heat of its partitions, or the
  // curve of one partition. Nothing is read here but the curves themselves: the page gives the topic, the date, the window, the
  // marks and the partition chosen, and takes back the partition a click chooses.
  import Curve from '../../components/Curve.svelte';
  import MarksPick from '../../components/MarksPick.svelte';
  import PartitionHeat from '../../components/PartitionHeat.svelte';
  import TopicProfile from '../../components/TopicProfile.svelte';
  import { ruleLines } from '../../lib/clusterRules.svelte';
  import { rateWords } from '../../lib/flow';
  import { bytes } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { MarksRead } from '../../lib/marksRead.svelte';
  import { enc, router } from '../../lib/router.svelte';
  import type { TopicDetail } from '../../lib/api';
  import type { parseMarksScope } from '../../lib/marks';

  let {
    cluster,
    base,
    name,
    at,
    win,
    keep,
    topic,
    partition,
    marksScope,
    markRead,
    choose,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    win: string | null;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    topic: TopicDetail;
    partition: number | undefined;
    marksScope: ReturnType<typeof parseMarksScope>;
    markRead: MarksRead;
    choose: (id: number | null) => void;
  } = $props();

  const s = $derived(topic.summary);
</script>

{#if partition === undefined}
  <section class="panel zone curves" aria-label={t('topic.tab.curves')} data-testid="topic-curves">
    <div class="wide"><MarksPick scope={marksScope} read={markRead} /></div>
    <Curve {cluster} kind="topic_end" key={name} title={t('topic.rate')} {at} {win} format={rateWords} msgBytes={s.mean_size} icon="messages" over="slice" rules={ruleLines(cluster, { kind: 'topic_end', object: name })} />
    <Curve {cluster} kind="topic_bytes" key={name} title={t('curve.size')} {at} {win} format={bytes} icon="cylinder" rules={ruleLines(cluster, { kind: 'topic_bytes', object: name })} />
    <div class="wide"><PartitionHeat {cluster} topic={name} size={s.mean_size} {at} {win} href={(id) => keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'curves', partition: String(id) })} /></div>
  </section>
  <!-- The profile is under the curves: the curves start at the same place as the other views of the pane. -->
  <!-- The profile is a panel of its own, with its title: this wrapper only names the block. -->
  <div data-testid="topic-profile-block">
    <TopicProfile {cluster} {name} {at} {win} retention={topic.retention} meanSize={s.mean_size} />
  </div>
{:else}
  <section class="panel zone curves one" aria-label={t('topic.tab.curves')} data-testid="topic-curves">
    <div class="wide"><MarksPick scope={marksScope} read={markRead} /></div>
    {#key partition}
      <Curve {cluster} kind="end" key={`${name}/${partition}`} title={t('pcurves.one', { p: partition })} {at} {win} format={rateWords} msgBytes={s.mean_size} icon="messages" />
    {/key}
    <div class="aside">
      <p class="muted">{t('pcurves.sizeTopic')}</p>
      <button onclick={() => choose(null)} data-testid="curves-all">{t('pcurves.back')}</button>
    </div>
  </section>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s2) var(--s2);
    min-width: 0;
  }
  /* A curve is as wide as its comparison blocks need to stand on one line (about 33 rem, the root being 14 px): as many columns as fit, all of one width. */
  .curves {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(33rem, 1fr));
    gap: var(--s3);
  }
  /* The drawing of the curve alone: a pictogram of a mark, in the same box, keeps its size. */
  .curves :global(.plot > svg) {
    height: 7rem;
  }
  /* The shared curves, marks and heat write smaller than 12 px: not here. */
  .curves :global(:is([data-testid='marks'], .curve, .curve figcaption) :is(span, b, a, i, button)),
  .curves :global([data-testid='partition-heat'] :is(.axis span, .r > b, .r > b a, .v, .v i, .readout, .legend, .legend figcaption, li)),
  .curves :global([data-testid='partition-heat-said']) {
    font-size: var(--t1);
  }
  /* A row of the heat holds its 12 px name. */
  .curves :global([data-testid='partition-heat'] .hm) {
    --rh: 12px !important;
  }
  /* One curve of a partition: wide, the note beside it narrow. */
  .curves.one {
    grid-template-columns: minmax(0, 1fr) minmax(12rem, 18rem);
  }
  .wide {
    grid-column: 1 / -1;
    min-width: 0;
  }
  .aside {
    display: grid;
    align-content: start;
    justify-items: start;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .aside p {
    margin: 0;
  }
  @media (max-width: 800px) {
    .curves,
    .curves.one {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
