<script lang="ts">
  // The distribution of a topic, at the head of its tab of partitions: one figure of unevenness by axis (the heaviest partition over the median,
  // or the busiest broker or rack over its fair share), the bars of the axis chosen, what the figure means and what it does not, the share of the
  // leaders on their preferred replica, the partitions that break the rule of the racks. The verdict on the number of partitions follows it.
  // All of it is read from the collection; at a past date, only the placement and the sizes.
  import { untrack } from 'svelte';
  import { api, type DistAxis, type DistAxisKey, type Distribution } from '../lib/api';
  import { AXES, brokenIds, byPartition, emptiness, leaderShare, ordered, uneven, unmeasured, worst } from '../lib/distribution';
  import { bytes, dateTime, num, rate, times } from '../lib/format';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { errorText } from '../lib/actions';
  import { Poll } from '../lib/poll.svelte';
  import { tip } from '../lib/tip';
  import DistributionBars from './DistributionBars.svelte';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  import StatePill from './frame/StatePill.svelte';
  import PartitioningVerdict from './PartitioningVerdict.svelte';

  let {
    cluster,
    topic,
    at,
    partitionHref,
    brokerHref,
    placementHref,
    operator,
    onelect,
    onrebalance,
    onprepare,
    rate: producedNow,
    lag: lagNow,
  }: {
    cluster: string;
    topic: string;
    at: number | undefined;
    /** The curves of a partition. */
    partitionHref: (id: string) => string;
    brokerHref: (id: string) => string;
    placementHref: string;
    /** The person may prepare gestures here, and the cluster is open to them. */
    operator: boolean;
    onelect: () => void;
    onrebalance: () => void;
    onprepare: (kind: 'partitions' | 'copy' | 'delete', partitions: number) => void;
    /** What the topic receives now (msg/s) and what its groups have yet to read: the follow-up of a switch. */
    rate?: number;
    lag?: number;
  } = $props();

  const poll = new Poll();
  let dist = $state.raw<Distribution | null>(null);
  let failed = $state('');
  let chosen = $state<DistAxisKey | null>(null);

  $effect(() => {
    const [c, n, d] = [cluster, topic, at];
    untrack(() => {
      poll.start(async (signal) => {
        try {
          const r = await api.distribution(c, n, d, signal);
          if (signal.aborted) return;
          dist = r;
          failed = '';
        } catch (e) {
          if (signal.aborted) throw e;
          failed = errorText(e);
          dist = null;
        }
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const axes = $derived(dist ? ordered(dist) : []);
  const key = $derived(chosen && axes.some((a) => a.key === chosen) ? chosen : dist ? worst(dist) : 'size');
  const axis = $derived(axes.find((a) => a.key === key));
  const empty = $derived(dist ? emptiness(dist) : null);
  const past = $derived(at !== undefined);

  const skewOf = (a: DistAxis) => (a.skew === undefined ? '—' : times(a.skew));
  const title = (k: DistAxisKey) => t(`dist.axis.${k}` as Key);
  const extra = (a: DistAxis) => {
    if (a.key === 'leaders_by_broker' && a.top !== undefined && a.skew !== undefined) return t('dist.extra.leaders', { n: num(a.values.find((v) => v.id === a.top)?.value ?? 0), top: a.top });
    if (a.key === 'replicas_by_rack' && dist && brokenIds(dist).length) return t('dist.extra.broken', { n: brokenIds(dist).length });
    return '';
  };

  // The phrase: size first, then every other axis that is uneven.
  function sentence(d: Distribution): string {
    const size = d.axes.find((a) => a.key === 'size');
    const head = !size || size.skew === undefined ? '' : uneven(size) ? t('dist.say.sizeBad', { skew: times(size.skew), top: size.top ?? '' }) : t('dist.say.sizeOk', { skew: times(size.skew) });
    const rest = ordered(d)
      .filter((a) => a.key !== 'size' && uneven(a))
      .map((a) => {
        if (a.key === 'leaders_by_broker') return t('dist.say.leaders', { share: leaderShare(a), top: a.top ?? '' });
        if (a.key === 'replicas_by_broker') return t('dist.say.replicasBroker', { skew: times(a.skew), top: a.top ?? '' });
        if (a.key === 'replicas_by_rack') return t('dist.say.replicasRack', { skew: times(a.skew), top: a.top ?? '' });
        return t('dist.say.part', { what: t(`dist.short.${a.key}` as Key), skew: times(a.skew), top: a.top ?? '' });
      });
    const broken = brokenIds(d).length;
    if (broken) rest.push(tn('dist.say.rule', broken));
    const words = new Intl.ListFormat(document.documentElement.lang || undefined, { type: 'conjunction' }).format(rest);
    if (!rest.length) return head ? t('dist.say.even', { head }) : t('dist.say.none');
    if (!head) return `${words}.`;
    return t(size && uneven(size) ? 'dist.say.andRest' : 'dist.say.butRest', { head, rest: words });
  }

  const medianSay = (a: DistAxis) => {
    switch (a.key) {
      case 'size':
        return bytes(a.reference);
      case 'produced_bytes':
        return `${bytes(a.reference)}/s`;
      case 'produced':
      case 'read':
        return t('flow.rate', { n: rate(a.reference) });
      default:
        return num(Math.round(a.reference));
    }
  };
  const href = (a: DistAxis, id: string) => (byPartition(a) ? partitionHref(id) : a.key === 'replicas_by_rack' ? null : brokerHref(id));
  // The three axes of the placement are drawn side by side, each with its bars and its median; the others stay as figures under them.
  const TRIO: DistAxisKey[] = ['size', 'replicas_by_broker', 'replicas_by_rack'];
  const trio = $derived(axes.filter((a) => TRIO.includes(a.key)));
  const others = $derived(axes.filter((a) => !TRIO.includes(a.key)));
  const MINI = 24;
  const mini = (a: DistAxis) => {
    const top = Math.max(1e-9, a.reference, ...a.values.map((v) => v.value));
    return { bars: a.values.slice(0, MINI).map((v) => ({ id: v.id, h: Math.max(4, (v.value / top) * 100) })), line: (a.reference / top) * 100 };
  };
  // The state of the whole: the worst level of the axes that were measured.
  const overall = $derived(axes.some((a) => a.level === 'red') ? 'bad' : axes.some((a) => a.level === 'orange') ? 'warn' : 'ok');
  const missing = $derived(axes.length > 0 && axes.every((a) => a.level === 'none' && a.note === 'unmeasured'));
</script>

<section class="panel dist" aria-label={t('dist.title')} data-testid="topic-distribution">
  <div class="hd">
    <b><Icon name="topology" size={14} /> {t('dist.title')}</b>
    <Info text={t('dist.help')} />
    <span class="spacer"></span>
    {#if dist && !missing && empty === null}<StatePill niveau={overall} texte={t(`donnees.dist.state.${overall}` as Key)} testid="dist-state" />{/if}
    {#if dist}<span class="muted small" data-testid="dist-when">{past ? t('dist.past.when', { date: dateTime(at) }) : t('dist.when')}</span>{/if}
  </div>

  {#if failed}
    <p class="muted" role="alert" data-testid="dist-error">{t('dist.error', { msg: failed })}</p>
  {:else if !dist}
    <p class="muted small" data-testid="dist-wait">{t('common.loading')}</p>
  {:else if empty === 'single'}
    <p class="say" data-testid="dist-empty">{t('dist.empty.single')}</p>
  {:else}
    {#if past}
      <p class="say" data-testid="dist-say">{t('dist.past', { date: dateTime(at), say: sentence(dist) })}</p>
      <p class="muted small" data-testid="dist-live-only">{t('dist.past.liveOnly')}</p>
    {:else if empty === 'none'}
      <p class="say" data-testid="dist-empty">{t('dist.empty.none')} {sentence(dist)}</p>
    {:else}
      <p class="say" data-testid="dist-say">{sentence(dist)}</p>
    {/if}
    {#if missing}<p class="muted small" data-testid="dist-missing">{t('dist.missing')}</p>{/if}

    {#snippet card(a: DistAxis, drawn: boolean)}
      {@const off = unmeasured(a) || a.skew === undefined}
      {@const m = drawn && !off ? mini(a) : null}
      <button
        type="button"
        class={a.level}
        class:off
        class:drawn
        aria-pressed={key === a.key}
        disabled={a.values.length === 0 && off}
        onclick={() => (chosen = a.key)}
        data-testid={`dist-axis-${a.key}`}
        data-level={a.level}
        use:tip={off ? t(`dist.note.${a.note ?? 'unmeasured'}` as Key, { axis: title(a.key) }) : undefined}
      >
        <small>{title(a.key)}</small>
        <b>{off ? '—' : skewOf(a)}{#if extra(a)} · {extra(a)}{/if}</b>
        {#if m}
          <span class="mini" aria-hidden="true" data-testid={`dist-mini-${a.key}`}>
            {#each m.bars as b (b.id)}<i style:height={`${b.h}%`}></i>{/each}
            <u style:bottom={`${m.line}%`}></u>
          </span>
        {/if}
      </button>
    {/snippet}
    <div class="axes trio" role="group" aria-label={t('dist.axes')}>
      {#each trio as a (a.key)}{@render card(a, true)}{/each}
    </div>
    {#if others.length}
      <div class="axes rest" role="group" aria-label={t('dist.axes')}>
        {#each others as a (a.key)}{@render card(a, false)}{/each}
      </div>
    {/if}

    {#if axis && axis.values.length}
      <div class="bars">
        {#if axis.reference_kind === 'fair_share'}<p class="small muted lead" data-testid="dist-fair">{t('dist.fair', { n: num(Math.round(axis.reference * 10) / 10) })}</p>{/if}
        <DistributionBars {axis} {dist} {href} />
      </div>
      <p class="line" data-testid="dist-explain">
        {#if axis.note === 'one_carries_all'}
          {t('dist.note.one_carries_all')}
        {:else if axis.note === 'nothing_to_spread'}
          {t('dist.note.nothing_to_spread', { axis: title(axis.key) })}
        {:else if axis.reference_kind === 'median'}
          {t('dist.median', { median: medianSay(axis) })}
          {#if axis.top !== undefined && axis.skew !== undefined && uneven(axis)}
            <b>{t('dist.heaviest', { top: axis.top, skew: num(Math.round(axis.skew * 10) / 10) })}</b> {t(`dist.why.${axis.key}` as Key)}
            <a class="xl" href={partitionHref(axis.top)} data-testid="dist-go-curves">{t('dist.go.curves', { p: axis.top })} ↗</a>
          {/if}
        {:else if axis.top !== undefined && uneven(axis) && axis.key !== 'replicas_by_rack'}
          {t('dist.busiest', { top: axis.top })} <a class="xl" href={brokerHref(axis.top)} data-testid="dist-go-broker">{t('dist.go.broker', { id: axis.top })} ↗</a>
        {/if}
      </p>
    {/if}

    {#if axis?.key === 'replicas_by_rack' && dist.rule_broken?.length}
      <p class="line" data-testid="dist-rule">
        {t('dist.rule', { parts: dist.rule_broken.map((b) => b.partition).join(', ') })}
        <a class="xl" href={placementHref} data-testid="dist-go-placement">{t('dist.go.placement')} ↗</a>
      </p>
    {/if}

    {#if dist.preferred && dist.preferred.of > 0}
      <p class="line" data-testid="dist-preferred">
        <Icon name="user" size={13} />
        {t('dist.preferred', { led: num(dist.preferred.led), of: num(dist.preferred.of), pct: Math.round((dist.preferred.led / dist.preferred.of) * 100) })}
        {#if dist.preferred.away_count > 0 && operator}
          <button class="act sm" type="button" onclick={onelect} data-testid="dist-elect"><Icon name="user" size={13} /> {t('dist.elect')}</button>
        {/if}
      </p>
    {/if}
    {#if dist.concentrated || dist.rule_broken?.length}
      <p class="line" data-testid="dist-rebalance">
        {#if dist.concentrated}{t('dist.concentrated')}{/if}
        {#if operator}<button class="act sm" type="button" onclick={onrebalance} data-testid="dist-rebalance-action"><Icon name="move" size={13} /> {t('dist.rebalance')}</button>{/if}
      </p>
    {/if}
  {/if}
</section>

{#if dist && !past}<PartitioningVerdict verdict={dist.partitioning} {operator} {onprepare} rate={producedNow} lag={lagNow} />{/if}

<style>
  .dist {
    margin-bottom: var(--s3);
  }
  .hd {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  .say {
    margin: var(--s1) 0 var(--s2);
    font-size: var(--t2);
  }
  .axes {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .trio {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    margin-bottom: var(--s2);
  }
  .rest {
    margin-top: var(--s2);
  }
  .axes button {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    text-align: left;
    cursor: pointer;
  }
  .axes button small {
    color: var(--muted);
  }
  .axes button.orange b {
    color: var(--warn-ink);
  }
  .axes button.red b {
    color: var(--bad-ink);
  }
  .axes button.off {
    opacity: 0.6;
  }
  .axes button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .mini {
    position: relative;
    display: flex;
    align-items: flex-end;
    gap: var(--s1);
    align-self: stretch;
    height: 3rem;
    margin-top: var(--s1);
  }
  .mini i {
    flex: 1 1 0;
    max-width: 1.75rem;
    min-width: 2px;
    border-radius: var(--r1) var(--r1) 0 0;
    background: var(--accent-2);
  }
  .mini u {
    position: absolute;
    left: 0;
    right: 0;
    border-top: 1px dashed var(--text);
    text-decoration: none;
  }
  .axes button.orange .mini i {
    background: var(--warn);
  }
  .axes button.red .mini i {
    background: var(--bad);
  }
  .bars {
    margin-top: var(--s2);
  }
  .lead {
    margin: 0 0 var(--s1);
  }
  .line {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
</style>
