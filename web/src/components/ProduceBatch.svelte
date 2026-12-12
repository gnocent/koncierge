<script lang="ts">
  // A gesture of 1 to 100 messages written by hand, in the mode Produire of the screen Messages. The format of the key and of the
  // value and the partition are one choice for the whole gesture; the key, the value and the headers are each message's.
  // The counter says the bounds (100 messages, 1 MiB); the preview that follows is the server's, and nothing is written before it.
  import { untrack } from 'svelte';
  import { api, type ActionNote, type ActionPlan, type ActionResult, type ProducedOutcome, type ProducedPreview } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { bytes, num } from '../lib/format';
  import { noteBody } from '../lib/actions';
  import { t, tn, type Key } from '../lib/i18n';
  import { MAX_BYTES, MAX_MESSAGES, fault, outcomeOf, produceBody, typedBytes, type Draft, type Side } from '../lib/produce';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import PartitionPicker from './PartitionPicker.svelte';
  import ProduceResult from './ProduceResult.svelte';
  import ProduceSide from './ProduceSide.svelte';
  import ProduceSteps from './ProduceSteps.svelte';

  let { cluster, topic, onclose }: { cluster: string; topic: string; onclose: () => void } = $props();

  let serial = 0;
  const blank = (): Draft => ({ id: serial++, key: '', value: '', headers: '', open: true });
  let drafts = $state<Draft[]>([blank()]);
  let value = $state.raw<Side>({ format: 'text', schema: null });
  let key = $state.raw<Side>({ format: 'text', schema: null });
  let chosen = $state(false);
  let partition = $state<number | null>(null);
  let ids = $state.raw<number[]>([]);
  const registry = $derived(!!clusters.byId(cluster)?.schema_registry);

  // The partitions of the topic, for the choice of one.
  $effect(() => {
    const [c, n] = [cluster, topic];
    const ctrl = new AbortController();
    untrack(() =>
      api
        .topicLog(c, n, undefined, ctrl.signal)
        .then((r) => {
          if (!ctrl.signal.aborted) ids = r.partitions.map((p) => p.partition);
        })
        .catch(() => {}),
    );
    return () => ctrl.abort();
  });

  const encoded = (s: Side) => s.format === 'avro' || s.format === 'jsonschema';
  const count = $derived(drafts.length);
  const size = $derived(drafts.reduce((n, d) => n + typedBytes(d), 0));
  const full = $derived(count >= MAX_MESSAGES);
  const over = $derived(size > MAX_BYTES);
  // What each message says is wrong before any preview, and the first of them in the words of the form.
  const faults = $derived(drafts.map((d) => fault(d, value, key)));
  const firstFault = $derived(faults.findIndex((f) => f !== null));
  const problem = $derived.by(() => {
    if (over) return t('produce.over.bytes', { bytes: bytes(MAX_BYTES) });
    if (chosen && partition === null) return t('produce.pick.partition');
    if (encoded(value) && !value.schema) return t('produce.pick.schema', { side: t('messages.value') });
    if (encoded(key) && !key.schema) return t('produce.pick.schema', { side: t('messages.key') });
    if (firstFault >= 0) return t('produce.fix', { n: firstFault + 1 });
    return '';
  });
  // The preview that is shown, and what it says of each message.
  let plan = $state.raw<ActionPlan | null>(null);
  const notesOf = (i: number): { side: 'blocker' | 'warning'; n: ActionNote }[] => [
    ...(plan?.blockers ?? []).filter((n) => n.index === i).map((n) => ({ side: 'blocker' as const, n })),
    ...(plan?.warnings ?? []).filter((n) => n.index === i).map((n) => ({ side: 'warning' as const, n })),
  ];
  // What the gesture gave once written, with the messages and the preview it was written from.
  let outcome = $state.raw<{ result: ProducedOutcome; sent: Draft[]; plan: ProducedPreview; replayed?: boolean } | null>(null);
  // A new gesture makes the panel forget the last preview, so that the same text asks for its own.
  let fresh = $state(0);
  // The form asks for nothing while a result is shown: the preview of the gesture that is written cannot be confirmed again.
  const request = $derived(problem || outcome ? null : produceBody(topic, drafts, chosen ? partition : null, value, key));

  function done(result?: ActionResult, shown?: ActionPlan, replayed?: boolean) {
    // The batch form always sends a list, which the server answers with the outcome of a gesture (the single answer of
    // one message does not come: produce_one_in_a_list_test.go); anything else has nothing to show.
    const r = outcomeOf(result);
    if (!r) return;
    outcome = { result: r, sent: $state.snapshot(drafts), plan: shown?.after as ProducedPreview, replayed };
  }
  /** The form again, with the messages that Kafka refused: never the uncertain ones, which it may have written. */
  function retry() {
    if (!outcome) return;
    const states = new Map(outcome.result.messages.map((m) => [m.index, m.state]));
    const again = outcome.sent.filter((_, i) => states.get(i) === 'refused');
    drafts = again.length ? again.map((d) => ({ ...d, id: serial++, open: true })) : [blank()];
    outcome = null;
    fresh++;
  }
  function renew() {
    drafts = [blank()];
    outcome = null;
    fresh++;
  }

  const faultText = (f: NonNullable<(typeof faults)[number]>) =>
    f.code === 'headers' || f.code === 'empty' ? t(`produce.fault.${f.code}` as Key) : f.code === 'value_json' && !f.detail ? t('produce.fault.value_empty') : t(`produce.fault.${f.code}` as Key, { detail: f.detail });

  const add = () => {
    if (!full) drafts = [...drafts, blank()];
  };
  const duplicate = (i: number) => {
    if (full) return;
    drafts = [...drafts.slice(0, i + 1), { ...drafts[i], id: serial++ }, ...drafts.slice(i + 1)];
  };
  const remove = (i: number) => {
    if (count > 1) drafts = drafts.filter((_, j) => j !== i);
  };

  const where = $derived<Choice<string>[]>([
    { value: 'auto', text: t('action.produce.auto') },
    { value: 'chosen', text: t('produce.partition.chosen') },
  ]);
  function takeWhere(v: string) {
    chosen = v === 'chosen';
    if (!chosen) partition = null;
  }
</script>

{#if outcome}
  <ProduceResult {cluster} {topic} outcome={outcome.result} plan={outcome.plan} replayed={outcome.replayed} onretry={retry} onnew={renew} />
{/if}
<div data-testid="produce-batch" hidden={!!outcome}>
  <ActionPanel {cluster} title={t('produce.title', { topic })} {request} label={tn('produce.confirm', count)} help={t('produce.help')} onclose={() => outcome || onclose()} onplan={(p) => (plan = p)} ondone={done} notify={false} {fresh}>
    <ProduceSteps at={plan ? 'preview' : 'input'} />
    <div class="grid">
      <div class="side">
        <Blocks label={t('produce.partition.title')} choices={where} value={chosen ? 'chosen' : 'auto'} onchange={takeWhere} name="produce-partition-mode" />
        {#if chosen}
          <PartitionPicker {ids} picked={partition === null ? [] : [partition]} onchange={(p) => (partition = p[0] ?? null)} title={partition === null ? t('action.produce.byKey') : t('action.produce.partition', { id: partition })} single name="produce-partition" />
        {:else}
          <p class="muted small" data-testid="produce-partition-auto">{t('produce.partition.autoHelp')}</p>
        {/if}
      </div>
      <ProduceSide {cluster} {topic} role="value" {registry} onchange={(s) => (value = s)} />
      <ProduceSide {cluster} {topic} role="key" {registry} onchange={(s) => (key = s)} />
    </div>

    <div class="count" data-testid="produce-count">
      <b>{t('produce.messages')}</b>
      <span class="counter" class:bad={over || full} data-testid="produce-counter">
        <b data-testid="produce-counter-messages">{num(count)}</b> {t('produce.counter.of', { max: MAX_MESSAGES })} · <b data-testid="produce-counter-bytes">{bytes(size)}</b> {t('produce.counter.of', { max: bytes(MAX_BYTES) })}
      </span>
    </div>

    <div class="list">
      {#each drafts as d, i (d.id)}
        {@const f = faults[i]}
        {@const notes = notesOf(i)}
        <div class="mcard" class:err={!!f || notes.some((x) => x.side === 'blocker')} data-testid={`produce-msg-${i}`}>
          <div class="mhead">
            <b>{t('produce.message.n', { n: i + 1 })}</b>
            {#if d.key}<span class="mono key">{d.key}</span>{/if}
            <span class="muted small" data-testid={`produce-msg-${i}-size`}>{bytes(typedBytes(d))}</span>
            {#if f}<span class="bad small" data-testid={`produce-msg-${i}-fault`}>{faultText(f)}</span>{/if}
            <span class="spacer"></span>
            <button type="button" class="copy" onclick={() => (d.open = !d.open)} aria-expanded={d.open} data-testid={`produce-msg-${i}-toggle`}>{t(d.open ? 'produce.fold' : 'produce.unfold')}</button>
            <button type="button" class="copy" disabled={full} onclick={() => duplicate(i)} data-testid={`produce-msg-${i}-duplicate`}>{t('produce.duplicate')}</button>
            <button type="button" class="copy" disabled={count === 1} onclick={() => remove(i)} data-testid={`produce-msg-${i}-remove`}>{t('produce.remove')}</button>
          </div>
          {#each notes as x (x.n.code + x.n.detail)}
            <p class="note small" class:blocker={x.side === 'blocker'} data-testid={`produce-msg-${i}-${x.side}-${x.n.code}`}>{noteBody(x.side, x.n, { cluster })}</p>
          {/each}
          {#if d.open}
            <div class="mbody">
              <label class="grow">{t(key.format === 'text' ? 'messages.key' : 'produce.jsonKey')}<input type="text" autocomplete="off" spellcheck="false" bind:value={d.key} data-testid={`produce-msg-${i}-key`} /></label>
              <label class="grow">{t('action.produce.headers')}<textarea rows="1" spellcheck="false" placeholder="trace-id=abc" bind:value={d.headers} aria-invalid={f?.code === 'headers'} data-testid={`produce-msg-${i}-headers`}></textarea></label>
              <label class="wide">{t(value.format === 'text' ? 'messages.value' : 'produce.jsonValue')}<textarea rows="3" spellcheck="false" bind:value={d.value} aria-invalid={f?.code === 'value_json'} data-testid={`produce-msg-${i}-value`}></textarea></label>
            </div>
          {/if}
        </div>
      {/each}
    </div>

    <div class="add">
      <button type="button" disabled={full} onclick={add} data-testid="produce-add">{t('produce.add')}</button>
      <span class="muted small">{t('produce.bounds', { n: MAX_MESSAGES, bytes: bytes(MAX_BYTES) })}</span>
      {#if full}<span class="bad small" data-testid="produce-full">{t('produce.over.messages')}</span>{/if}
    </div>
    {#if problem}<p class="bad small problem" data-testid="produce-problem">{problem}</p>{/if}
  </ActionPanel>
</div>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr));
    gap: var(--s2) var(--s3);
    flex: 1 1 100%;
    align-items: start;
    min-width: 0;
  }
  .side {
    display: grid;
    gap: var(--s1);
    align-content: start;
    min-width: 0;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .small {
    margin: 0;
    font-size: var(--t1);
  }
  .count {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: var(--s2);
    flex: 1 1 100%;
  }
  .counter {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .counter b {
    color: var(--text);
  }
  .counter.bad b {
    color: var(--bad-ink);
  }
  .list {
    display: grid;
    gap: var(--s2);
    flex: 1 1 100%;
    min-width: 0;
  }
  .mcard {
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
    overflow: hidden;
  }
  .mcard.err {
    border-color: color-mix(in srgb, var(--bad) 55%, var(--border));
  }
  .mhead {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    padding: var(--s1) var(--s2);
    background: var(--layer);
    font-size: var(--t1);
  }
  .mcard.err .mhead {
    background: color-mix(in srgb, var(--bad) 9%, var(--layer));
  }
  .key {
    max-width: 16rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .spacer {
    flex: 1;
  }
  .copy {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .note {
    margin: 0;
    padding: var(--s1) var(--s2);
    border-top: 1px solid var(--border);
    color: var(--warn-ink);
    overflow-wrap: anywhere;
  }
  .note.blocker {
    color: var(--bad-ink);
    background: color-mix(in srgb, var(--bad) 7%, transparent);
  }
  .mbody {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    padding: var(--s2) var(--s2);
    border-top: 1px solid var(--border);
  }
  .mbody textarea {
    font-family: var(--mono);
    resize: vertical;
  }
  .add {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    flex: 1 1 100%;
  }
  .bad {
    color: var(--bad-ink);
  }
  .problem {
    flex: 1 1 100%;
    margin: 0;
  }
</style>
