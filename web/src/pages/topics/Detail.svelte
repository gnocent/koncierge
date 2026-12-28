<script lang="ts">
  // The topic chosen on the map, in the right column: its figures and the ways to its screens. A reader that is on time is not said:
  // the lines on what is not read are those of a delay of a minute or more.
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { ShortTopicRow } from '../../lib/api';
  import { bytes } from '../../lib/format';
  import { andBytes, meanOf } from '../../lib/volume';
  import { count, DASH, per, span } from '../../lib/groupSay';
  import { t, tk, tnk } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { RED_STATES, stateKey } from '../../lib/topicState';
  import { mostOf, readersUnknown, says } from './says';

  let { row, cluster, keep, at }: { row: ShortTopicRow; cluster: string; base?: string; at: number | undefined; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const msg = (v: number | undefined) => (v === undefined ? t('tboard.tile.unmeasured') : t('tboard.top.rate', { v: per(v) }));
  const floorMsg = (v: number | undefined) => (row.rate_partial && v !== undefined ? t('tboard.atLeast', { v: msg(v) }) : msg(v));
  const rows = $derived.by(() => {
    const r = row;
    const tone = RED_STATES.includes(r.state) ? ('bad' as const) : r.state === 'under_replicated' || r.state === 'watch' ? ('warn' as const) : undefined;
    const age = r.reader?.age_s;
    const late = r.reader && age !== undefined && age >= 60;
    return [
      { label: t('tboard.detail.state'), value: t(stateKey(r.state)), tone },
      ...(late
        ? [
            { label: t('tboard.detail.oldest'), value: span(age), tone: 'bad' as const },
            { label: t('tboard.detail.unread'), value: r.reader!.lag === undefined ? DASH : count(r.reader!.lag), tone: 'bad' as const },
          ]
        : []),
      ...(r.erased
        ? [{ label: t('tboard.detail.erased'), value: t('tboard.detail.erasedUnread'), tone: 'bad' as const }]
        : r.at_risk && r.erased_in_ms !== undefined
          ? [{ label: t('tboard.detail.erased'), value: t('tboard.detail.erasedIn', { d: span(r.erased_in_ms / 1000) }), tone: 'bad' as const }]
          : []),
      { label: t('tboard.detail.size'), value: r.bytes === undefined ? DASH : `${r.size_partial ? '≥ ' : ''}${bytes(r.bytes)}` },
      { label: t('tboard.detail.produced'), value: andBytes(floorMsg(r.rate), r.rate, meanOf(r), r.rate_partial), whole: true },
      { label: t('tboard.detail.read'), value: andBytes(r.live_readers && r.read_partial && r.read !== undefined ? t('tboard.atLeast', { v: msg(r.read) }) : msg(r.live_readers ? r.read : readersUnknown(r) ? undefined : 0), r.live_readers ? r.read : undefined, meanOf(r), r.read_partial) },
      { label: t('tboard.detail.partitions'), value: count(r.partitions) },
      { label: t('tboard.detail.retention'), value: says(r, 'retention', { most: mostOf([]), words: { t: tk, tn: tnk } }).big },
      { label: t('tboard.detail.team'), value: r.team || t('tboard.detail.noTeam') },
    ];
  });
  // A rule is written by an administrator, and about what happens now.
  const links = $derived(
    at === undefined && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'topic.produced', scope: 'topic', object: row.name }), testid: 'topic-detail-alert' }] : [],
  );
</script>

<ObjectDetail icon="messages" title={row.name} {rows} {links}>
  {#snippet around()}
    <Around {cluster} target={{ kind: 'topic', name: row.name }} {keep} {at} unread={row.no_reader} testids={{ selfTestid: 'topic-detail-sheet', messagesTestid: 'topic-detail-messages', flowTestid: 'topics-flow-physical' }} />
  {/snippet}
</ObjectDetail>
