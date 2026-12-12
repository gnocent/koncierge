<script lang="ts">
  // What a gesture of messages gave, as the server tells it message by message: written (partition and offset), refused (the
  // reason Kafka gave) or unknown (no answer: Kafka may have written it). All written is a success; a part written is a
  // warning, neither a success nor an error, that says what is written, what is refused and what is uncertain, and offers to go
  // on with the refused ones only: an uncertain one is never put back in the form (Kafka may have written it), the screen
  // links to the end of its partition instead, to read it there before anything is sent by hand.
  import { api, type ProducedOutcome, type ProducedPreview, type ProducedResult } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { enc, href } from '../lib/router.svelte';
  import ProduceSteps from './ProduceSteps.svelte';

  let {
    cluster,
    topic,
    outcome,
    plan,
    replayed,
    onretry,
    onnew,
  }: {
    cluster: string;
    topic: string;
    outcome: ProducedOutcome;
    /** The preview that was confirmed: the keys of the messages. */
    plan?: ProducedPreview;
    /** True when the result is the one of a first call that was read again, false when it is the one of this call; absent when the server did not say. */
    replayed?: boolean;
    /** Fills a new input with the refused messages. */
    onretry: () => void;
    onnew: () => void;
  } = $props();

  const partial = $derived(outcome.status === 'partial');
  // `2 written, 1 refused, 1 with no answer`: the three cases, the ones that are empty left out.
  const counts = $derived(
    [tn('produce.result.count.written', outcome.written), outcome.refused ? tn('produce.result.count.refused', outcome.refused) : '', outcome.unknown ? tn('produce.result.count.unknown', outcome.unknown) : ''].filter(Boolean).join(', '),
  );
  const keyOf = (r: ProducedResult) => plan?.messages.find((m) => m.index === r.index)?.key;
  const around = (r: ProducedResult) => href(`/c/${enc(cluster)}/messages`, { topic, partition: r.partition, around: r.offset });
  // An uncertain message has no offset: its partition is read around its end, as the log shows it now (the start of the
  // reading when the log cannot be asked: the link is then still there).
  let ends = $state<Record<number, number>>({});
  $effect(() => {
    if (!outcome.unknown) return;
    const ctrl = new AbortController();
    api
      .topicLog(cluster, topic, undefined, ctrl.signal)
      .then((l) => {
        if (!ctrl.signal.aborted) ends = Object.fromEntries(l.partitions.filter((p) => p.end !== undefined).map((p) => [p.partition, p.end as number]));
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const check = (r: ProducedResult) => {
    const end = r.partition === undefined ? undefined : ends[r.partition];
    return href(`/c/${enc(cluster)}/messages`, { topic, partition: r.partition, around: end === undefined ? undefined : Math.max(0, end - 1) });
  };
  // A partial gesture says first what is wrong; the messages that are written follow, folded.
  const wrong = $derived(outcome.messages.filter((r) => r.state !== 'written'));
  const done = $derived(outcome.messages.filter((r) => r.state === 'written'));
  const shown = $derived(partial ? wrong : outcome.messages);
</script>

<section class="panel result" aria-label={t('produce.result.title')} data-testid="produce-result" data-status={outcome.status}>
  <ProduceSteps at="write" />
  {#if replayed !== undefined}<p class="muted small" data-testid="produce-result-which">{replayed ? t('produce.result.replayed') : t('produce.result.first')}</p>{/if}
  {#if partial}
    <div class="banner warn" role="status" data-testid="produce-partial">
      <div>
        <b data-testid="produce-partial-count">{t('produce.result.partial', { counts })}</b>
        <p>{t('produce.result.partialWhy', { written: num(outcome.written) })}</p>
        {#if outcome.unknown}<p data-testid="produce-partial-unknown">{tn('produce.result.unknownWhy', outcome.unknown)}</p>{/if}
      </div>
    </div>
  {:else}
    <p class="banner ok" role="status" data-testid="produce-written">
      <b>{tn('produce.result.written', outcome.written, { topic })}</b>
      <a href={href(`/c/${enc(cluster)}/journal`)} data-testid="produce-journal">{t('produce.result.journal')}</a>
    </p>
  {/if}

  <div class="scroll">
    <table class="data dense" aria-label={t('produce.result.table')} data-testid="produce-result-table">
      <thead>
        <tr>
          <th class="num">{t('produce.preview.n')}</th>
          <th>{t('messages.key')}</th>
          <th class="num">{t('messages.partition')}</th>
          <th>{t('produce.result.state')}</th>
          <th class="num">{t('messages.offset')}</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {#each shown as r (r.index)}
          <tr data-testid={`produce-result-row-${r.index}`} data-state={r.state}>
            <td class="num">{r.index + 1}</td>
            <td class="mono">{keyOf(r) ?? '—'}</td>
            <td class="num">{r.partition ?? '—'}</td>
            <td>
              <span class={r.state === 'written' ? 'st-ok' : r.state === 'refused' ? 'st-bad' : 'st-warn'}>{t(`produce.result.state.${r.state}`)}</span>
              {#if r.state === 'unknown'}<span class="small" data-testid={`produce-result-maybe-${r.index}`}>{t('produce.result.maybe')}</span>{/if}
              {#if r.error}<span class="reason small" data-testid={`produce-result-error-${r.index}`}>{r.error}</span>{/if}
            </td>
            <td class="num mono">{r.state === 'written' ? num(r.offset) : ''}</td>
            <td>
              {#if r.state === 'written'}<a href={around(r)} data-testid={`produce-result-read-${r.index}`}>{t('produce.result.read')}</a>
              {:else if r.state === 'unknown'}<a href={check(r)} data-testid={`produce-result-check-${r.index}`}>{r.partition === undefined ? t('produce.result.checkTopic') : t('produce.result.check', { p: r.partition })}</a>{/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>

  {#if partial && done.length}
    <details data-testid="produce-result-done">
      <summary>{tn('produce.result.doneList', done.length)}</summary>
      <div class="scroll">
        <table class="data dense">
          <tbody>
            {#each done as r (r.index)}
              <tr data-testid={`produce-result-row-${r.index}`} data-state="written">
                <td class="num">{r.index + 1}</td>
                <td class="mono">{keyOf(r) ?? '—'}</td>
                <td class="num">{r.partition}</td>
                <td class="num mono">{num(r.offset)}</td>
                <td><a href={around(r)}>{t('produce.result.read')}</a></td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </details>
  {/if}

  <div class="go">
    {#if partial}
      {#if outcome.refused}
        <button type="button" class="confirm" onclick={() => onretry()} data-testid="produce-retry">{tn('produce.result.retry', outcome.refused)}</button>
        <span class="muted small">{t('produce.result.retryNote')}</span>
      {/if}
    {/if}
    <button type="button" onclick={onnew} data-testid="produce-new">{t('produce.result.new')}</button>
  </div>
</section>

<style>
  .result {
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  .banner {
    display: flex;
    gap: var(--s2);
    margin: 0;
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .banner p {
    margin: var(--s1) 0 0;
  }
  .banner.ok {
    background: color-mix(in srgb, var(--ok) 9%, var(--surface));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
  }
  .banner.warn {
    background: var(--note);
    border-color: var(--note-border);
    border-left: 4px solid var(--warn);
    color: var(--note-ink);
  }
  .scroll {
    overflow-x: auto;
    max-width: 100%;
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td,
  th {
    padding: var(--s1) var(--s2);
    border-bottom: 1px solid var(--border);
    font-size: var(--t1);
    text-align: left;
    vertical-align: top;
  }
  td.num,
  th.num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  tbody tr:last-child td {
    border-bottom: none;
  }
  .st-ok {
    color: var(--ok-ink);
  }
  .st-bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .st-warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .reason {
    display: block;
    max-width: 32rem;
    overflow-wrap: anywhere;
    color: var(--muted);
  }
  .small {
    font-size: var(--t1);
  }
  details summary {
    cursor: pointer;
    font-size: var(--t1);
    margin-bottom: var(--s1);
  }
  .go {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
  }
  .confirm {
    font-weight: 600;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
  }
</style>
