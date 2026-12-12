<script lang="ts">
  // One message written by hand, from the tab of the messages. The preview and
  // the journal keep its key, its size and its fingerprint, never its contents.
  // No partition picked, the key picks it. On a cluster with a Schema Registry, the value
  // and the key can be encoded by a schema: what is typed is then JSON.
  import { parsePairs } from '../lib/actions';
  import type { ActionBody, ProducedSchema } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { t } from '../lib/i18n';
  import { enc, href } from '../lib/router.svelte';
  import ActionPanel from './ActionPanel.svelte';
  import PartitionPicker from './PartitionPicker.svelte';
  import ProduceSchema from './ProduceSchema.svelte';

  let { cluster, topic, partitions, onclose }: { cluster: string; topic: string; partitions: number[]; onclose: () => void } = $props();

  let partition = $state<number | null>(null);
  let key = $state('');
  let value = $state('');
  let headers = $state('');
  // What the schemas say: encoded, and the schema once its choice is whole.
  let byValue = $state<{ on: boolean; schema: ProducedSchema | null }>({ on: false, schema: null });
  let byKey = $state<{ on: boolean; schema: ProducedSchema | null }>({ on: false, schema: null });
  const registry = $derived(!!clusters.byId(cluster)?.schema_registry);

  const pairs = $derived(parsePairs(headers));
  const request = $derived.by((): ActionBody | null => {
    if (pairs === null || (byValue.on && !byValue.schema) || (byKey.on && !byKey.schema)) return null;
    return {
      kind: 'message.produce',
      topic,
      value,
      ...(key ? { key } : {}),
      ...(partition === null ? {} : { partition }),
      ...(byValue.schema ? { value_schema: byValue.schema } : {}),
      ...(byKey.schema ? { key_schema: byKey.schema } : {}),
      ...(Object.keys(pairs).length ? { headers: pairs } : {}),
    };
  });
</script>

<ActionPanel {cluster} title={t('action.title.produce', { topic })} {request} label={t('action.confirm.produce')} {onclose}>
  <p class="muted small" data-testid="produce-form-note">
    {t('produce.form.batchNote')} <a href={href(`/c/${enc(cluster)}/messages`, { mode: 'produce', topic })} data-testid="produce-form-batch">{t('produce.form.batchLink')}</a>
  </p>
  <PartitionPicker
    ids={partitions}
    picked={partition === null ? [] : [partition]}
    onchange={(p) => (partition = p[0] ?? null)}
    title={partition === null ? t('action.produce.byKey') : t('action.produce.partition', { id: partition })}
    single
    name="produce-partition"
  />
  {#if registry}
    <ProduceSchema {cluster} {topic} role="value" onchange={(on, schema) => (byValue = { on, schema })} />
    <ProduceSchema {cluster} {topic} role="key" onchange={(on, schema) => (byKey = { on, schema })} />
  {/if}
  <label class="grow">{t(byKey.on ? 'produce.jsonKey' : 'messages.key')}<input type="text" autocomplete="off" spellcheck="false" bind:value={key} data-testid="produce-key" /></label>
  <label class="wide">{t(byValue.on ? 'produce.jsonValue' : 'messages.value')}<textarea rows="3" spellcheck="false" bind:value data-testid="produce-value"></textarea></label>
  <label class="wide">{t('action.produce.headers')}<textarea rows="1" spellcheck="false" placeholder="trace-id=abc" bind:value={headers} aria-invalid={pairs === null} data-testid="produce-headers"></textarea></label>
</ActionPanel>
