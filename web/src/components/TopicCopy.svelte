<script lang="ts">
  // A new topic like this one: the name is the only thing to type. The partitions
  // are shown and cannot change; the replication factor starts at the source's
  // and moves on a scale; the settings set on the source are taken.
  import { untrack } from 'svelte';
  import { guardrails } from '../lib/actions';
  import type { ActionBody } from '../lib/api';
  import { t, tn } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import StepSlider from './StepSlider.svelte';

  let {
    cluster,
    topic,
    partitions,
    replication,
    brokers,
    initial,
    onclose,
  }: {
    cluster: string;
    topic: string;
    partitions: number;
    /** The factor of the source. */
    replication: number;
    /** The brokers that can hold a copy. */
    brokers: number;
    /** A plan of the assistant, or the proposal of the split: the name, the partitions and the factor asked. */
    initial?: ActionBody;
    onclose: () => void;
  } = $props();

  // What a name of topic takes, as the server checks it.
  const NAME = /^[a-zA-Z0-9._-]{1,249}$/;

  let name = $state(untrack(() => initial?.topic ?? ''));
  let factor = $state<number | null>(untrack(() => initial?.replication ?? replication));
  // Typed as text: the number of partitions of the copy, that of its source when it is left as it is.
  let count = $state(untrack(() => String(initial?.partitions ?? partitions)));
  const wanted = $derived(/^[1-9]\d{0,5}$/.test(count.trim()) ? Number(count.trim()) : null);

  const g = $derived(guardrails(cluster));
  const most = $derived(Math.max(replication, Math.min(Math.max(brokers, 1), Math.max(g.max_replication, 3))));
  const marks = $derived(Array.from({ length: most }, (_, i) => i + 1));
  const valid = $derived(NAME.test(name) && name !== '.' && name !== '..');
  const request = $derived.by((): ActionBody | null => {
    if (!valid || factor === null || wanted === null) return null;
    return { kind: 'topic.copy', source: topic, topic: name, ...(wanted !== partitions ? { partitions: wanted } : {}), ...(factor !== replication ? { replication: factor } : {}) };
  });
</script>

<ActionPanel {cluster} title={t('action.title.copy', { topic })} help={t('action.help.copy')} {request} label={t('action.confirm.copy')} {onclose}>
  <label class="wide">
    {t('copy.name')}
    <input type="text" autocomplete="off" spellcheck="false" placeholder={`${topic}-copy`} bind:value={name} aria-invalid={!!name && !valid} data-testid="copy-name" />
  </label>
  <label>
    {t('copy.count')}
    <input type="text" inputmode="numeric" autocomplete="off" bind:value={count} aria-invalid={wanted === null} data-testid="copy-count" />
  </label>
  <p class="fact" data-testid="copy-partitions">{tn('copy.partitions', partitions, { topic })}</p>
  {#if wanted !== null && wanted !== partitions}<p class="fact warn" data-testid="copy-differ">{t('copy.differ', { n: wanted, source: partitions })}</p>{/if}
  <StepSlider
    label={t('copy.replication')}
    {marks}
    value={factor}
    onchange={(v) => (factor = v)}
    words={(v) => tn('placement.copies', v) + (v === replication ? ` · ${t('copy.same', { topic })}` : '') + (v > g.max_replication ? ` · ${t('guard.beyond')}` : '')}
    impossible={(v) => v > brokers || (g.strict && v > g.max_replication)}
    beyond={(v) => v > g.max_replication}
    why={(v) => (v > brokers ? t('copy.tooMany', { n: brokers }) : t('guard.strict'))}
    exact={{}}
    name="copy-replication"
  />
</ActionPanel>

<style>
  .fact.warn {
    color: var(--warn-ink);
  }
  .fact {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
  }
</style>
