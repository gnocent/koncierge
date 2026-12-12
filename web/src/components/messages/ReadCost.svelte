<script lang="ts">
  // What a reading would cost, told before it is made: the server answers from the collection alone (no call to the
  // cluster, nothing is read, nothing goes to the audit trail), and the figures are told as what they are, estimates.
  import { api, type ReadEstimate } from '../../lib/api';
  import { bytes, duration, num } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { MAX_LAST_PARTITIONS } from '../../lib/messages/address';

  type Ask = Parameters<typeof api.messagesEstimate>[2];
  let { cluster, name, ask, parts = 0, onkeypartition }: { cluster: string; name: string; ask: Ask | undefined; parts?: number; /** The reading goes to the partition that an exact key is on. */ onkeypartition?: (p: number) => void } = $props();

  let est = $state.raw<ReadEstimate | null>(null);
  let failure = $state('');
  const wanted = $derived(ask ? JSON.stringify(ask) : '');

  // A typed field asks again once it rests: the answer is cheap, but not worth one request a key.
  $effect(() => {
    const w = wanted;
    if (!w) {
      est = null;
      failure = '';
      return;
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      api
        .messagesEstimate(cluster, name, JSON.parse(w) as NonNullable<Ask>, ctrl.signal)
        .then((e) => {
          est = e;
          failure = '';
        })
        .catch((e) => {
          if (ctrl.signal.aborted) return;
          est = null;
          failure = (e as Error).message;
        });
    }, 250);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  });

  /** A span of activity: a few milliseconds, or seconds and more. */
  const span = (ms: number) => (ms < 1000 ? `${Math.max(1, Math.round(ms))} ms` : duration(ms));
  const e = $derived(est);
  /** The partitions read, and the brokers that lead them (the leaders that the collection knows), when it knows some. */
  const partsOn = (x: ReadEstimate) => (x.brokers > 0 ? tn('messages.cost.onBrokers', x.brokers, { parts: num(x.partitions) }) : num(x.partitions));
  // The time the messages that are read took to be written, at the rate of the topic (or of its partition).
  const covered = $derived(e && e.messages !== undefined && e.rate && e.rate > 0 ? (e.messages / e.rate) * 1000 : undefined);
  const window = $derived(ask && ask.mode === 'date' && ask.from !== undefined ? (ask.until ?? Date.now()) - ask.from : undefined);
  const NOTES: Record<NonNullable<ReadEstimate['notes']>[number], Key> = {
    approx_rate: 'messages.cost.note.approx_rate',
    mean_from_disk: 'messages.cost.note.mean_from_disk',
    holes: 'messages.cost.note.holes',
    one_per_partition: 'messages.cost.note.one_per_partition',
    no_broker_filter: 'messages.cost.note.no_broker_filter',
    rate_unknown: 'messages.cost.note.rate_unknown',
    mean_unknown: 'messages.cost.note.mean_unknown',
  };
  // An exact key (one block « clé égale à », a key read as text) is on one partition for the default partitioner: the reading could go there only, when it goes
  // to every one. The reserve is said with it, every time: a producer with a partitioner of its own, or partitions added since, put it elsewhere.
  const keyPart = $derived(e && e.key_partition !== undefined && ask && ask.partition === 'all' ? e.key_partition : undefined);
  // The clients do not all partition alike: the Java ones by murmur2, librdkafka by CRC32. When they put the key on two partitions, both are offered.
  const keyPartLib = $derived(keyPart !== undefined && e?.key_partition_crc32 !== undefined ? e.key_partition_crc32 : undefined);
  // The weight of the reading on a line: the bytes it would bring over the network, on a scale of 64 MiB (up to 1 MiB: low).
  const weight = $derived(e && !e.refusal && ask && ask.mode !== 'tail' && e.bytes !== undefined ? e.bytes : undefined);
  const level = $derived(weight === undefined ? undefined : weight < 1_048_576 ? 'low' : weight < 16_777_216 ? 'mid' : 'high');
  const share = $derived(weight === undefined ? 0 : Math.max(3, Math.min(100, (weight / 67_108_864) * 100)));
  const notes = $derived((e?.notes ?? []).filter((n) => n !== 'no_broker_filter'));
</script>

{#if ask}
  <div class="cost" data-testid="messages-cost" aria-live="polite">
    <p class="head"><b>{t('messages.cost')}</b> <span class="muted small from" title={t('messages.costFrom')}>{t('messages.costFrom')}</span>
      {#if level}<span class="gauge" role="img" aria-label={t('donnees.cost.gauge')} data-testid="messages-cost-gauge" data-level={level}><i style:width={`${share}%`}></i></span><span class="small level" data-testid="messages-cost-level">{t(`donnees.cost.${level}` as Key)}</span>{/if}</p>
    {#if keyPart !== undefined}
      <div class="keypart" data-testid="messages-keypart">
        {#if keyPartLib === undefined}
          <p><b>{t('messages.keypart', { p: keyPart })}</b>
            {#if onkeypartition}<button type="button" class="act" onclick={() => onkeypartition(keyPart)} data-testid="messages-keypart-go">{t('messages.keypart.go')}</button>{/if}</p>
        {:else}
          <p><b data-testid="messages-keypart-two">{t('messages.keypart.two', { java: keyPart, lib: keyPartLib })}</b>
            {#if onkeypartition}
              <button type="button" class="act" onclick={() => onkeypartition(keyPart)} data-testid="messages-keypart-go">{t('messages.keypart.goN', { p: keyPart })}</button>
              <button type="button" class="act" onclick={() => onkeypartition(keyPartLib)} data-testid="messages-keypart-go-lib">{t('messages.keypart.goN', { p: keyPartLib })}</button>
            {/if}</p>
        {/if}
        <p class="muted small" data-testid="messages-keypart-reserve">{t('messages.keypart.reserve')}</p>
      </div>
    {/if}
    {#if failure}
      <p class="muted small" data-testid="messages-cost-error">{t('messages.cost.error', { msg: failure })}</p>
    {:else if !e}
      <p class="muted small">{t('common.loading')}</p>
    {:else if e.refusal}
      <p class="muted small" data-testid="messages-cost-refusal">{e.refusal === 'too_many_partitions' ? t('messages.lastTooMany', { max: num(MAX_LAST_PARTITIONS) }) : t('messages.cost.partitionNeeded')}</p>
    {:else if ask.mode === 'tail'}
      <dl>
        <div data-testid="messages-cost-rate">
          <dt>{t('messages.cost.rate')}</dt>
          <dd>{e.rate === undefined ? t('messages.cost.unknown') : `≈ ${num(Math.round(e.rate))}`}</dd>
        </div>
        <div data-testid="messages-cost-bytes">
          <dt>{t('messages.cost.networkPerSecond')}</dt>
          <dd>{e.rate === undefined || e.mean_size === undefined ? t('messages.cost.unknown') : `≈ ${bytes(e.rate * e.mean_size)}${t('messages.cost.perSecond')}`}</dd>
        </div>
        <div data-testid="messages-cost-time">
          <dt>{t('messages.cost.inTime', { time: duration(e.duration_ms) })}</dt>
          <dd>{e.rate === undefined || e.mean_size === undefined ? t('messages.cost.unknown') : `≈ ${bytes((e.rate * e.mean_size * e.duration_ms) / 1000)}`}</dd>
        </div>
        <div data-testid="messages-cost-parts">
          <dt>{t('messages.cost.parts')}</dt>
          <dd>{partsOn(e)}</dd>
        </div>
      </dl>
      {#if ask.partition === 'all' && parts > 1}
        <p class="muted small" data-testid="messages-cost-tailone">{t('messages.cost.tailOne', { n: num(parts) })}</p>
      {/if}
      {#if e.filtered}
        <p class="warn small" data-testid="messages-cost-nobroker">{t('messages.cost.note.no_broker_filter')}</p>
      {/if}
      {#if notes.length}
        <p class="muted small" title={notes.map((n) => t(NOTES[n])).join(' ')} data-testid="messages-cost-notes">{notes.map((n) => t(NOTES[n])).join(' ')}</p>
      {/if}
    {:else}
      <dl>
        <div data-testid="messages-cost-messages">
          <dt>{t(ask.mode === 'date' ? 'messages.cost.scanned' : 'messages.cost.read')}</dt>
          <dd>{e.messages === undefined ? t('messages.cost.unknown') : `${ask.mode === 'date' ? '≈ ' : ''}${num(e.messages)}`}</dd>
        </div>
        {#if e.kept !== undefined}
          <div data-testid="messages-cost-kept">
            <dt>{t('messages.cost.kept')}</dt>
            <dd>{t('messages.cost.atMost', { n: num(e.kept) })}</dd>
          </div>
        {/if}
        <div data-testid="messages-cost-bytes">
          <dt>{t('messages.cost.network')}</dt>
          <dd>{e.bytes === undefined ? t('messages.cost.unknown') : `≈ ${bytes(e.bytes)}`}</dd>
        </div>
        <div data-testid="messages-cost-parts">
          <dt>{t('messages.cost.parts')}</dt>
          <dd>{partsOn(e)}</dd>
        </div>
        <div data-testid="messages-cost-time">
          <dt>{t('messages.cost.time')}</dt>
          <dd>{t('messages.cost.atMost', { n: duration(e.duration_ms) })}</dd>
        </div>
        {#if covered !== undefined}
          <div data-testid="messages-cost-span">
            <dt>{t('messages.cost.span')}</dt>
            <dd>≈ {span(covered)}{window !== undefined && window > covered ? ` ${t('messages.cost.ofWindow', { window: duration(window) })}` : ''}</dd>
          </div>
        {/if}
      </dl>
      {#if e.stops_on?.length}
        <p class="muted small" data-testid="messages-cost-stops">{e.stops_on.map((s) => t(`messages.cost.stop.${s}` as Key)).join(' ')}</p>
      {/if}
      {#if e.filtered}
        <p class="warn small" data-testid="messages-cost-nobroker">{t('messages.cost.note.no_broker_filter')}</p>
      {/if}
      {#if notes.length}
        <p class="muted small" data-testid="messages-cost-notes">{notes.map((n) => t(NOTES[n])).join(' ')}</p>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .keypart {
    margin: var(--s1) 0 var(--s1);
  }
  .keypart p {
    margin: var(--s1) 0;
  }
  .keypart button {
    margin-left: var(--s2);
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .cost {    display: grid;    grid-template-columns: minmax(0, 1fr);    gap: var(--s1);    padding: var(--s1) var(--s2);    border: 1px dashed var(--border-strong);    border-radius: var(--r1);    background: var(--layer);  }
  .cost p {    margin: 0;  }
  .cost > p.small {    min-width: 0;    white-space: nowrap;    overflow: hidden;    text-overflow: ellipsis;  }
  .head {    display: flex;    flex-wrap: nowrap;    align-items: center;    gap: var(--s1) var(--s2);    font-size: var(--t1);  }
  /* The explanation holds on the line of the title: cut, whole in the bubble. */
  .head .from {
    flex: 1 1 0;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .gauge {    display: inline-block;    width: 4.5rem;    height: 0.45rem;    border-radius: var(--r1);    background: var(--border);    overflow: hidden;  }
  .gauge i {    display: block;    height: 100%;    background: var(--accent);  }
  .gauge[data-level='high'] i {    background: var(--warn-ink);  }
  .level {    font-weight: 500;  }
  dl {    display: flex;    flex-wrap: wrap;    gap: var(--s1) var(--s3);    margin: 0;  }
  dl div {    display: flex;    align-items: baseline;    gap: var(--s1);  }
  dt {    font-size: var(--t1);    color: var(--muted);  }
  dd {    margin: 0;    font-size: var(--t1);    font-variant-numeric: tabular-nums;    font-weight: 500;  }
  .small {    font-size: var(--t1);  }
  .warn {    color: var(--warn-ink);  }
</style>
