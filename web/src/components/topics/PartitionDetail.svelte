<script lang="ts">
  // A partition of a topic, in the column (D3 c4): every fact the table of the partitions gives (leader and followers with their role,
  // start and end of the log, size, rate, readers, producers, open transaction, last write, ELR) and the ways out: the messages (from
  // the first, from the last), the broker that leads it, its history. Nothing is read here: the page gives the partition, the series
  // it holds and the ways (`href`s), as for the grid.
  import Spark from '../Spark.svelte';
  import { elrSay } from '../../lib/elr';
  import { rateWords } from '../../lib/flow';
  import { bytes, num, utc } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { partitionWriteFull } from '../../lib/lastWrite';
  import { roleOf } from '../../lib/topics/placement';
  import type { PartitionInfo } from '../../lib/api';
  import { tip } from '../../lib/tip';

  type Cells = { from: number; step: number; cells: (number | null)[] };

  let {
    p,
    minIsr,
    live,
    now,
    clock,
    rate,
    size,
    readers,
    messagesHref,
    startHref,
    endHref,
    brokerHref,
    leaderHref,
    historyHref,
    onclose,
  }: {
    p: PartitionInfo;
    minIsr: number;
    /** Producers and last write are read now: a past date does not have them. */
    live: boolean;
    /** The date of the reading (not the clock of the browser) and the clock of the topic's timestamps. */
    now: number;
    clock?: string;
    /** The produced rate in msg/s, current, and its series over the period. */
    rate?: { now: number | undefined; series: Cells | null; max: number };
    size?: Cells | null;
    readers?: { series: Cells | null; max: number } | null;
    messagesHref: string;
    /** The first and the last message, waiting for « Lire »: null for an empty partition or one without leader. */
    startHref: string | null;
    endHref: string | null;
    brokerHref: (broker: number) => string;
    /** The broker that leads it, framed on this partition; null without leader. */
    leaderHref: string | null;
    historyHref: string;
    onclose?: () => void;
  } = $props();

  const lastKnown = (c: (number | null)[] | undefined) => c?.filter((v): v is number => v !== null).at(-1);
  const say = $derived(elrSay(p, minIsr));
  const empty = $derived(p.start !== undefined && p.start === p.end);
  const roleWord = (b: number) => t(`topic.legend.${roleOf(p, b) === 'out_of_isr' ? 'out' : roleOf(p, b)}` as Key);
  const readNow = $derived(lastKnown(readers?.series?.cells));
</script>

<section class="detail" aria-label={t('donnees.detail.title', { p: p.id })} data-testid={`partition-detail-${p.id}`}>
  <header>
    <h3>{t('donnees.detail.title', { p: p.id })}</h3>
    {#if onclose}<button type="button" class="link" onclick={onclose} data-testid="partition-detail-close">{t('donnees.detail.close')}</button>{/if}
  </header>
  {#if p.leader < 0}<p class="bad" data-testid="partition-detail-noleader">{t('topic.noLeader')}</p>{/if}
  {#if p.preferred !== undefined}<p class="warn">{t('partitions.notPreferred', { b: p.preferred })}</p>{/if}
  {#if p.rule}<p class="bad" use:tip={t(`partitions.ruleTip.${p.rule}` as Key)}>{t('partitions.rule')} : {t(`partitions.ruleTip.${p.rule}` as Key)}</p>{/if}

  <dl>
    <dt>{t('donnees.detail.replicas')}</dt>
    <dd class="copies" data-testid="partition-detail-replicas">
      {#each p.replicas as b, i (b)}
        <a href={brokerHref(b)} class="copy" data-role={roleOf(p, b)} data-broker={b}><b>{b}</b> {roleWord(b)}{i === 0 ? ` · ${t('donnees.detail.preferred')}` : ''}</a>
      {/each}
    </dd>

    <dt>{t('partitions.start')}</dt>
    <dd class="mono">{#if startHref}<a href={startHref} use:tip={t('partitions.startLink', { n: num(p.start) })} data-testid={`partition-start-${p.id}`}>{num(p.start)}</a>{:else}{num(p.start)}{/if}</dd>
    <dt>{t('partitions.end')}</dt>
    <dd class="mono">
      {#if endHref}<a href={endHref} use:tip={t('partitions.endLink', { n: num((p.end ?? 1) - 1) })} data-testid={`partition-end-${p.id}`}>{num(p.end)}</a>{:else}{num(p.end)}{/if}
      {#if empty}<span class="muted" data-testid={`partition-empty-${p.id}`}>{t('partitions.empty')}</span>{/if}
    </dd>

    <dt>{t('partitions.produced')}</dt>
    <dd data-testid={`partition-rate-${p.id}`}>
      {#if rate?.series}<Spark cells={rate.series.cells} from={rate.series.from} step={rate.series.step} max={rate.max} w={120} h={24} fmt={rateWords} testid={`partition-spark-${p.id}`} />{/if}
      {rate?.now === undefined ? '—' : rateWords(rate.now)}
    </dd>
    <dt>{t('partitions.size')}</dt>
    <dd data-testid={`partition-size-${p.id}`}>
      {#if size}<Spark cells={size.cells} from={size.from} step={size.step} w={120} h={24} fmt={bytes} testid={`partition-size-spark-${p.id}`} />{/if}
      {p.size ? bytes(p.size) : '—'}
    </dd>
    <dt>{t('partitions.readers')}</dt>
    <dd data-testid={`partition-readers-${p.id}`}>
      {#if readers?.series}<Spark cells={readers.series.cells} from={readers.series.from} step={readers.series.step} max={readers.max} w={120} h={24} fmt={num} testid={`partition-readers-spark-${p.id}`} />{/if}
      {readNow === undefined ? '—' : num(readNow)}
    </dd>

    {#if p.elr !== undefined}
      <dt>{t('partitions.elr')}</dt>
      <dd data-testid={`partition-elr-${p.id}`}>
        {#if p.elr.length}<span class="mono">{p.elr.join(', ')}</span>{:else}<span class="muted">—</span>{#if p.last_known_elr?.length} <span class="muted">{t('partitions.elrLast', { b: p.last_known_elr.join(', ') })}</span>{/if}{/if}
        {#if say}<span class:bad={p.leader < 0} data-testid={`partition-say-${p.id}`}>{say.text}</span>{/if}
      </dd>
    {/if}

    {#if live}
      <dt>{t('partitions.producers')}</dt>
      <dd data-testid={`partition-producers-${p.id}`}>
        {#if p.producers === undefined}<span class="muted" use:tip={t('partitions.producersUnknownWhy')}>{t('partitions.producersUnknown')}</span>{:else}{tn('donnees.grid.producers', p.producers)}{/if}
        {#if p.open_txn_offset !== undefined}
          <span class="warn" use:tip={t('partitions.openTxnTip', { offset: num(p.open_txn_offset) })} data-testid={`partition-txn-${p.id}`}>{t('partitions.openTxn')}</span>
        {/if}
      </dd>
      <dt>{t('partitions.lastWrite')}</dt>
      <dd data-testid={`partition-lastwrite-${p.id}`} use:tip={p.last_write ? utc(p.last_write) : ''}>{partitionWriteFull(p, now, clock)}</dd>
    {/if}
  </dl>

  <nav class="ways">
    <a href={messagesHref} data-testid={`partition-messages-${p.id}`}>{t('donnees.detail.messages')}</a>
    {#if leaderHref}<a href={leaderHref} data-testid={`partition-inbroker-${p.id}`}>{t('partitions.inBroker', { b: p.leader })} ↗</a>{/if}
    <a href={historyHref} data-testid={`partition-history-${p.id}`}>{t('topic.tab.history')}</a>
  </nav>
</section>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t2);
  }
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  p {
    margin: 0;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s2) var(--s3);
    margin: 0;
    align-items: center;
  }
  dt {
    color: var(--muted);
    font-size: var(--t1);
  }
  dd {
    margin: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    min-width: 0;
    font-variant-numeric: tabular-nums;
  }
  .copies {
    gap: var(--s1) var(--s3);
  }
  .copy[data-role='leader'] {
    font-weight: 600;
  }
  .copy[data-role='out_of_isr'] {
    color: var(--bad-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink, var(--text));
  }
  .ways {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s4);
  }
</style>
