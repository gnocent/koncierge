<script lang="ts">
  // The detail of the object chosen in the drawing of Activity, in the right column: a machine (or a member), a topic, a partition,
  // or the family of topics of a large consumer group.
  import { closedWhy } from '../../../lib/actions';
  import type { Pin, Way } from '../../../lib/ways';
  import { topologyHref } from '../../../lib/topology';
  import { trendView } from '../../../lib/lagtrendText';
  import FamilyDetail from '../../../components/group/draw/FamilyDetail.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import Zoom from '../../../components/group/draw/Zoom.svelte';
  import type { GroupDetail } from '../../../lib/api';
  import { partitionKey, writeChoice, type Chosen } from '../../../lib/groupChoice';
  import type { DayStory } from '../../../lib/groupDay';
  import { holderLines, lateTone } from '../../../lib/groupHolder';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, hour, per, span, when } from '../../../lib/groupSay';
  import { zoomOf } from '../../../lib/groupZoom';
  import { t } from '../../../lib/i18n';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import type { TabProps } from '../tabs';
  import { andBytes } from '../../../lib/volume';
  import { topicDelay } from './detail';
  import Fall from './Fall.svelte';

  let { choice, model, story, cluster, name, base, keep, at, group, shut, inLag = false, tabbed = false, pin }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at'> & { /** Why nothing can be written; absent where no gesture is offered. */ shut?: TabProps['shut']; choice: Chosen; model: GroupModel; story: DayStory; /** Its readings by topic say the delay of a topic. */ group?: GroupDetail; /** The tab Lag is open: its link does not lead there again. */ inLag?: boolean; /** In Activity: what the tabs of the menu already lead to, the object kept, is not said again. */ tabbed?: boolean; /** What keeps an eye on the group, beside « Alerter ». */ pin?: Pin[] } = $props();

  const page = (extra: Record<string, string | undefined>) => keep(`${base}/g/${enc(name)}`, extra);
  /** To what is late in the object; from the tab Lag itself, to its table filtered on it, or nowhere. */
  function toLate(more?: string): Way | null {
    if (!inLag) return { href: page({ view: 'topics', lu: writeChoice(choice) }), more };
    const q = model.crowd ? zoomOf(choice, model) : null;
    return q === null ? null : { href: page({ view: 'topics', form: 'table', q, lu: writeChoice(choice) }), more: t('glag.go.table') };
  }
  const messages = (topic: string, extra: Record<string, string | number>) => keep(`${base}/messages`, { topic, ...Object.fromEntries(Object.entries(extra).map(([k, v]) => [k, String(v)])) });
  // Only for one who may write rules, and never at a past date.
  const alert = $derived<Way[]>(
    at === undefined && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: name }) }] : [],
  );
  const ways = (list: (Way | null | undefined)[]) => list.filter((l): l is Way => !!l);

  // A machine, or a member when the partitions are folded by member.
  const holder = $derived(choice.kind === 'host' ? model.machines.find((x) => x.host === choice.key) : choice.kind === 'member' ? model.members.find((x) => x.id === choice.key) : undefined);
  const topic = $derived(choice.kind === 'topic' ? model.topics.find((x) => x.name === choice.key) : undefined);
  const row = $derived(choice.kind === 'partition' ? model.rows.find((r) => partitionKey(r.topic, r.partition) === choice.key) : undefined);
  // Of the topic or of the partition chosen: a rate is said of them alone.
  const mean = $derived(topic?.sizes?.read?.mean ?? row?.mean);
  const rate = (v: number | null) => (v === null ? DASH : andBytes(t('gactivity.rate', { v: per(v) }), v, mean));
  const past = $derived(!!topic && topic.rows.length > 0 && topic.rows.every((r) => r.past > 0));

  // The topic the machine is the most behind on: where its messages are read.
  const worstTopic = $derived(holder ? [...holder.rows].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0))[0]?.topic : undefined);
  const holderLinks = $derived(
    holder
      ? ways([
          tabbed ? null : holder.late ? toLate() : { href: page({ view: 'members', lu: writeChoice(choice) }) },
          // A machine: its other consumer groups. A member: its machine.
          !holder.host ? null : choice.kind === 'host' ? { href: keep(`${base}/org`, { tab: 'groups', host: holder.host }) } : { href: topologyHref(keep, base, { pick: holder.host }) },
          story.mark !== null && worstTopic ? { href: messages(worstTopic, { partition: 'all', from: Math.round(story.mark * 1000) }), more: t('gactivity.go.at', { time: hour(story.mark) }) } : null,
          ...alert,
        ])
      : [],
  );

  /** The age of the oldest unread of the chosen topic and when it is caught up, as the server judges them. */
  const delayRows = $derived.by(() => {
    const d = topicDelay(topic && group?.readings?.find((r) => r.topic === topic.name));
    const age = d.age ? [{ label: t('gactivity.d.age'), value: d.age.open ? t('glag.top.over', { d: span(d.age.s) }) : span(d.age.s) }] : [];
    // The slope of this topic alone; the head of the page says that of the whole group.
    const v = trendView(group?.readings?.find((r) => r.topic === topic?.name)?.catchup, model.now * 1000);
    if (v && v.kind !== 'unmeasured' && v.kind !== 'up_to_date') age.push({ label: t('gactivity.d.slope'), value: `${v.arrow} ${v.main}`.trim() });
    if (d.catch === null) return age;
    if (d.catch === 'never') return [...age, { label: t('gactivity.d.catch'), value: t('glag.top.never'), tone: 'bad' as const }];
    if (d.catch === 'keeping') return [...age, { label: t('gactivity.d.catch'), value: t('catchup.keepingPace') }];
    const end = model.now + d.catch.in;
    const value = d.catch.in > 86_400 ? t('glag.top.untilIn', { d: span(d.catch.in) }) : t(when(end, model.now) === hour(end) ? 'glag.top.untilAt' : 'glag.top.untilTomorrow', { time: hour(end) });
    return [...age, { label: t('gactivity.d.caught'), value }];
  });

  const gaps = $derived(topic?.rows.map((r) => r.past) ?? []);
  const topicRows = $derived(
    topic
      ? [
          { label: t('gactivity.d.partitions'), value: count(topic.partitions) },
          { label: t('gactivity.d.produced'), value: rate(topic.produced) },
          ...(past
            ? [
                { label: t('gactivity.d.readOver'), value: t('gactivity.nothing'), tone: 'bad' as const },
                { label: t('gactivity.d.tooFar'), value: t('gactivity.range', { lo: count(Math.min(...gaps)), hi: count(Math.max(...gaps)) }), tone: 'bad' as const },
              ]
            : [
                { label: t('gactivity.d.read'), value: rate(topic.read) },
                { label: t('gactivity.d.lag'), value: count(topic.lag), tone: lateTone(topic) },
                ...delayRows,
              ]),
        ]
      : [],
  );
  const topicLinks = $derived(
    topic
      ? ways([
          tabbed && !past ? null : toLate(past ? t('gactivity.go.positions') : undefined),
          { href: keep(`${base}/t/${enc(topic.name)}`) },
          { href: keep(`${base}/t/${enc(topic.name)}`, { tab: 'partitions' }) },
          // The messages of the topic with the positions of the group on them.
          { href: keep(`${base}/t/${enc(topic.name)}`, { tab: 'messages', group: name }), more: t(group?.summary.state === 'Empty' ? 'gactivity.go.stopped' : 'gactivity.go.position'), testid: `group-stop-${topic.name}` },
          ...alert,
        ])
      : [],
  );
  // The one gesture offered here erases messages: it is no way out.
  const topicActions = $derived(
    topic && shut !== undefined
      ? [{ text: t('crossing.purgeToHere'), danger: true, shut: closedWhy(shut), testid: 'group-topic-purge', onclick: () => router.go(keep(`${base}/t/${enc(topic.name)}`, { purge_group: name })) }]
      : [],
  );

  const partitionRows = $derived.by(() => {
    const r = row;
    if (!r) return [];
    return [
      { label: t('gactivity.d.position'), value: count(r.commit) },
      { label: t('gactivity.d.end'), value: count(r.end) },
      ...(r.lost && r.lag !== null
        ? [
            { label: t('gactivity.d.readable'), value: count(r.lag - r.lost), tone: 'bad' as const },
            { label: t('gactivity.d.erased'), value: count(r.lost), tone: 'bad' as const },
          ]
        : [{ label: t('gactivity.d.lag'), value: count(r.lag), tone: lateTone(r) }]),
      { label: t('gactivity.d.produced'), value: rate(r.produced) },
    ];
  });
  const partitionLinks = $derived(
    row
      ? ways([
          { href: messages(row.topic, { partition: row.partition, from: 0 }), more: t('gactivity.go.start') },
          { href: keep(`${base}/t/${enc(row.topic)}`, { tab: 'partitions', partition: String(row.partition) }), more: t('brep.side.partition') },
          // Where the menu leads to its lag, only its corridor is a step further.
          inLag || tabbed ? { href: page({ view: 'topics', sub: 'retention', lu: writeChoice(choice) }), more: t('gactivity.go.retention') } : { href: page({ view: 'topics', lu: writeChoice(choice) }), more: t('gactivity.go.partitionLag') },
          ...alert,
        ])
      : [],
  );
</script>

{#if choice.kind === 'family'}
  <FamilyDetail family={choice.key} {model} links={ways([tabbed ? null : toLate(), ...alert])} {pin} />
{:else if holder}
  <ObjectDetail icon={'members' in holder ? 'host' : 'people'} title={'members' in holder ? holder.host || DASH : holder.label} rows={holderLines(holder, model, { t })} links={holderLinks} {pin}>
    {#if holder.produced && !model.past}<Fall {model} of={holder} mark={story.mark} />{/if}
    {#snippet below()}<Zoom chosen={choice} {model} rows={holder.rows} />{/snippet}
  </ObjectDetail>
{:else if topic}
  <ObjectDetail icon="messages" title={topic.name} rows={topicRows} links={topicLinks} actions={topicActions} {pin}>
    {#if past}<p class="why">{t('gactivity.d.past')}</p>{/if}
    {#snippet below()}<Zoom chosen={choice} {model} rows={topic.rows} />{/snippet}
  </ObjectDetail>
{:else if row}
  <ObjectDetail icon="messages" title={`p${row.partition}`} sub={model.topics.length > 1 ? row.topic : undefined} rows={partitionRows} links={partitionLinks} {pin} />
{/if}

<style>
  .why {
    margin: 0;
  }
</style>
