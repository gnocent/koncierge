<script lang="ts">
  // How the value (or the key) of every message of a gesture is written: its text as it is, a JSON whose syntax is checked, or
  // a JSON that a schema of the registry encodes, Avro or JSON Schema, by a subject and a version picked as blocks. One choice
  // for the whole gesture, as the maquette fixes it. It says what it has through onchange: the format, and the schema once whole.
  import type { Format, Side } from '../lib/produce';
  import { t, type Key } from '../lib/i18n';
  import Blocks, { type Choice } from './Blocks.svelte';
  import ProduceSchema from './ProduceSchema.svelte';

  let {
    cluster,
    topic,
    role,
    registry,
    onchange,
  }: {
    cluster: string;
    topic: string;
    role: 'value' | 'key';
    /** The cluster declares a Schema Registry: Avro and JSON Schema are offered. */
    registry: boolean;
    onchange: (side: Side) => void;
  } = $props();

  let format = $state<Format>('text');
  let schema = $state.raw<Side['schema']>(null);
  $effect(() => onchange({ format, schema }));

  const formats = $derived<Choice<Format>[]>(
    (['text', 'json', ...(registry ? ['avro', 'jsonschema'] : [])] as Format[]).map((f) => ({ value: f, text: t(`produce.format.${f}` as Key) })),
  );
</script>

<div class="side" data-testid={`produce-${role}-side`}>
  <Blocks label={t(role === 'value' ? 'produce.format.value' : 'produce.format.key')} choices={formats} value={format} onchange={(f) => ((format = f), (schema = null))} name={`produce-${role}-format`} />
  <p class="muted small" data-testid={`produce-${role}-format-help`}>{t(`produce.format.help.${format}` as Key)}</p>
  {#if format === 'avro' || format === 'jsonschema'}
    {#key format}
      <ProduceSchema {cluster} {topic} {role} want={format === 'avro' ? 'AVRO' : 'JSON'} onchange={(_, s) => (schema = s)} />
    {/key}
  {/if}
</div>

<style>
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
</style>
