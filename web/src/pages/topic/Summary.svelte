<script lang="ts">
  // The Activité pane of a topic: the thread (band of five tiles, line of identity, lanes) and its shortcuts. Nothing is kept here: the
  // page gives the topic, the date and what it read (the flow with its series, the usual of the hour, the size, the timeline).
  import CriticalMark from '../../components/CriticalMark.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import TeamBadge from '../../components/TeamBadge.svelte';
  import StatePill from '../../components/frame/StatePill.svelte';
  import TopicFil from './Fil.svelte';
  import type { CurvePoint, Flow, TopicDetail, TopicTimeline } from '../../lib/api';
  import type { RateWindow } from '../../lib/flow';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { oneCopy } from '../../lib/retentionEffective';

  let {
    topic,
    cluster,
    base,
    name,
    at,
    editable,
    keep,
    producedOver,
    flow,
    usualPts,
    sizePts,
    sizeBusy,
    sizeError,
    onSizeRetry,
    reader,
    timeline,
    alerts,
    mute,
    oncritical,
  }: {
    topic: TopicDetail;
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    editable: boolean;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    producedOver: RateWindow;
    /** The flow of the topic (`api.flow` with `topic` and its series), null while unknown or when it failed. */
    flow: Flow | null;
    /** The usual produced rate by hour (msg/s) for the thread; empty when not read. */
    usualPts: CurvePoint[];
    /** The size of a copy of the topic over the window of the thread (`topic_bytes`), whether it is being read, and why it failed. */
    sizePts: CurvePoint[];
    sizeBusy: boolean;
    sizeError: string | undefined;
    onSizeRetry: () => void;
    /** The reader (group) the thread follows, from the address; null when not named. */
    reader: string | null;
    /** The partitions on the axis of time of the band; null while it is read. */
    timeline: TopicTimeline | null;
    /** The alerts under way that name the topic; undefined while unknown. */
    alerts: number | undefined;
    /** Set when the source is silent (the poll failed with a reading in hand): the time of the reading the page shows. */
    mute?: { since: string };
    oncritical: (critical: boolean) => void;
  } = $props();

  const s = $derived(topic.summary);
  const oneCopyBytes = $derived(oneCopy(topic.retention, s.bytes, s.replication));
  // The produced rate added up by column, from the partitions on the axis of time (a value under zero is a partition not read at that point;
  // a point no partition read is absent), and its direction: the second half of the period against the first, a gap under a tenth is « stable ».
  const total = $derived.by<(number | null)[]>(() => {
    const items = timeline?.items ?? [];
    const step = timeline?.step ?? 0;
    const n = Math.max(0, ...items.map((i) => i.produced.length));
    if (!n || !step) return [];
    return Array.from({ length: n }, (_, k) => {
      const seen = items.map((i) => i.produced[k]).filter((v): v is number => v !== undefined && v >= 0);
      return seen.length ? seen.reduce((a, b) => a + b, 0) / step : null;
    });
  });
  const trend = $derived.by<'up' | 'down' | 'flat' | undefined>(() => {
    if (total.length < 4) return undefined;
    const h = Math.floor(total.length / 2);
    const mean = (xs: (number | null)[]) => {
      const v = xs.filter((x): x is number => x !== null);
      return v.length ? v.reduce((a, b) => a + b, 0) / v.length : undefined;
    };
    const [a, b] = [mean(total.slice(0, h)), mean(total.slice(total.length - h))];
    if (a === undefined || b === undefined) return undefined;
    return Math.abs(b - a) <= Math.max(a, b) * 0.1 ? 'flat' : b > a ? 'up' : 'down';
  });
</script>

{#snippet bar()}
<div class="shortcuts inrow" data-testid="topic-shortcuts">
  {#if s.team}<TeamBadge team={s.team} href={keep(`${base}/org`, { tab: 'topics', team: s.team })} testid="topic-team" go />{/if}
  <CriticalMark {cluster} kind="topic" {name} critical={s.critical === true} {editable} onchanged={oncritical} />
  <span class="spacer"></span>
  <a data-go class="act" href={keep(`${base}/flow`, { topic: s.name })} data-testid="topic-flow"><CurveIcon name="flow" size={16} testid="topic-flow-picto" /> {t('donnees.topic.go.flow')} ↗</a>
  <a data-go class="act" href={keep(base)} data-testid="topic-brokers"><CurveIcon name="overview" size={16} testid="topic-brokers-picto" /> {t('donnees.topic.go.brokers')} ↗</a>
  {#if alerts !== undefined}<a data-go class="act" href={keep(`${base}/alerts`)} data-testid="topic-alerts"><CurveIcon name="bell" size={16} testid="topic-alerts-picto" /> {t('donnees.topic.go.alerts', { n: num(alerts) })} ↗</a>{/if}
</div>
{/snippet}

{#if mute}
  <p class="mute" data-testid="topic-mute-note"><StatePill niveau="mute" texte={t('donnees.topics.state.mute')} testid="topic-mute-pill" /> {t('topic.advice.mute', { since: mute.since })}</p>
{/if}

  <TopicFil {cluster} {flow} {name} {reader} {at} {usualPts} {timeline} {topic} {oneCopyBytes} {base} {keep} {producedOver} mute={!!mute} {trend} {total} {sizePts} {sizeBusy} {sizeError} {onSizeRetry} >
    {#snippet tools()}{@render bar()}{/snippet}
  </TopicFil>

<style>
  .shortcuts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  .spacer {
    flex: 1;
  }
  /* The tools stand on the row of the line of identity, to its right. */
  .shortcuts.inrow {
    flex: 0 1 auto;
    margin-bottom: 0;
  }
  .inrow .spacer {
    display: none;
  }
  .mute {
    margin: 0 0 var(--s3);
    font-size: var(--t2);
  }
</style>
