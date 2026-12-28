<script lang="ts">
  // What a gesture of messages would write, as the preview of the server gives it: for each message the partition and how it
  // is chosen, the encoded bytes, the schema and whether the message conforms to it (with the reason when it does not), then
  // what holds for the whole gesture, then the content of the messages of a request that waits, for who may read it.
  import { noteBody } from '../lib/actions';
  import type { ActionNote, ProducedPreview, ProducedPreviewMessage, ProducedSchemaInfo } from '../lib/api';
  import { bytes, num } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { MAX_BYTES, MAX_MESSAGES } from '../lib/produce';
  import ProduceContent from './ProduceContent.svelte';

  let { cluster, after, blockers = [] }: { cluster: string; after: ProducedPreview; blockers?: ActionNote[] } = $props();

  const schemaOf = (m: ProducedPreviewMessage): string => {
    const one = (side: string, s: ProducedSchemaInfo) => `${side} ${s.subject} v${s.version} · id ${s.id}`;
    const both = !!m.value_schema && !!m.key_schema;
    return [m.value_schema && (both ? one(t('messages.value'), m.value_schema) : `${m.value_schema.subject} v${m.value_schema.version} · id ${m.value_schema.id}`), m.key_schema && (both ? one(t('messages.key'), m.key_schema) : `${t('messages.key')} ${m.key_schema.subject} v${m.key_schema.version} · id ${m.key_schema.id}`)]
      .filter(Boolean)
      .join(' ; ');
  };
  /** Why a message is refused, in words: the blockers that are about it. */
  const why = (m: ProducedPreviewMessage) => blockers.filter((n) => n.index === m.index).map((n) => noteBody('blocker', n, { cluster }));
  const whole = $derived([after.value_schema && ['value', after.value_schema], after.key_schema && ['key', after.key_schema]].filter(Boolean) as ['value' | 'key', ProducedSchemaInfo][]);
</script>

<div class="produce" data-testid="plan-produce-batch">
  <div class="scroll">
    <table class="data dense" aria-label={t('produce.preview.table')} data-testid="produce-preview-table">
      <thead>
        <tr>
          <th class="num">{t('produce.preview.n')}</th>
          <th>{t('messages.key')}</th>
          <th class="num">{t('produce.preview.partition')}</th>
          <th class="num">{t('produce.preview.bytes')}</th>
          <th>{t('produce.preview.schema')}</th>
          <th>{t('produce.preview.conformity')}</th>
        </tr>
      </thead>
      <tbody>
        {#each after.messages as m (m.index)}
          <tr data-testid={`produce-preview-row-${m.index}`} data-partition={m.partition} data-by={m.partition_by} data-conformity={m.conformity}>
            <td class="num">{m.index + 1}</td>
            <td class="mono">{m.key ?? (m.content?.key.format ? m.content.key.text : '—')}</td>
            <td class="num" data-testid={`produce-preview-partition-${m.index}`}>
              {#if m.partition_by === 'client'}
                <span class="muted">{t('produce.preview.by.client')}</span>
              {:else}
                <b>{m.partition}</b> <span class="muted small">{t(`produce.preview.by.${m.partition_by}`)}</span>
              {/if}
            </td>
            <td class="num mono" data-testid={`produce-preview-bytes-${m.index}`} title={after.sizes_rounded ? undefined : t('produce.preview.bytesTitle', { key: bytes(m.key_size ?? 0), value: bytes(m.size ?? 0), headers: bytes(m.header_size ?? 0) }) + (m.sha256 ? ` · ${t('action.produce.sha')} ${m.sha256}` : '')}>{after.sizes_rounded ? '≤ ' : ''}{bytes(m.bytes)}</td>
            <td class="mono" data-testid={`produce-preview-schema-${m.index}`}>{schemaOf(m) || t('produce.preview.noSchema')}</td>
            <td data-testid={`produce-preview-conformity-${m.index}`}>
              {#if m.conformity === 'refused'}
                <span class="bad">{t('produce.preview.refused')}</span>
                {#each why(m) as w (w)}<span class="reason small" data-testid={`produce-preview-reason-${m.index}`}>{w}</span>{/each}
              {:else if m.conformity === 'conform'}
                <span class="ok">{t('produce.preview.conform')}</span>
              {:else}
                <span class="muted">{t('produce.preview.none')}</span>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <dl class="kv">
    <dt>{t('produce.preview.total')}</dt>
    <dd data-testid="produce-preview-total">{t('produce.preview.totalIs', { bytes: (after.sizes_rounded ? '≤ ' : '') + bytes(after.bytes), max: bytes(MAX_BYTES), count: num(after.count), maxCount: MAX_MESSAGES })}</dd>
    <dt>{t('produce.preview.topic')}</dt>
    <dd data-testid="produce-preview-topic">{tn('produce.preview.partitions', after.partitions)}{after.max_message_bytes ? ` · max.message.bytes ${num(after.max_message_bytes)}` : ''}</dd>
    {#each whole as [side, s] (side)}
      <dt>{tk(`messages.${side}`)}</dt>
      <dd class="mono" data-testid={`produce-preview-${side}-schema`}>{s.subject} v{s.version} · id {s.id} · {tk(`schemas.type.${s.type}`, {}, s.type)}{s.message ? ` · ${s.message}` : ''}</dd>
    {/each}
    <dt>{t('produce.preview.header')}</dt>
    <dd data-testid="produce-preview-header"><span class="mono">{after.header}</span> <span class="chip">{t('produce.preview.addedBy')}</span> {t('produce.preview.headerValue')}</dd>
  </dl>
  {#if after.content_withheld}<p class="muted small" data-testid="produce-preview-withheld">{t('action.produce.withheld')}</p>{/if}
  {#if after.messages.some((m) => m.content)}<ProduceContent messages={after.messages} />{/if}
</div>

<style>
  .produce {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .scroll {
    overflow-x: auto;
    max-width: 100%;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel, var(--surface));
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    text-align: left;
    padding: var(--s1) var(--s2);
    border-bottom: 1px solid var(--border);
    font-size: var(--t1);
    vertical-align: top;
  }
  tbody tr:last-child td {
    border-bottom: none;
  }
  td.num,
  th.num {
    text-align: right;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .small {
    font-size: var(--t1);
  }
  .ok {
    color: var(--ok-ink);
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .reason {
    display: block;
    max-width: 30rem;
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  .kv {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  .kv dt {
    color: var(--muted);
  }
  .kv dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .chip {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-size: var(--t1);
    font-weight: 500;
  }
</style>
