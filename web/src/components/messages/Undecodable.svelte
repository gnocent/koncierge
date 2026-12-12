<script lang="ts">
  // What a person needs to understand a value that cannot be read: JSON that is not (where it stops being JSON, and a few lines around), an
  // identifier of schema that the registry does not know. The value itself is shown by the message below, as text or in hexadecimal.
  import type { Message } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';

  // `ctx` is the context of the registry the reading followed (none for the default one): the identifier is then said unknown in it, with how many
  // messages of the page stay undecoded (`n`), and the way out is another context.
  let { m, ctx = '', n = 1 }: { m: Message; ctx?: string; n?: number } = $props();

  const fault = $derived(m.invalid_json);
  // The value as shown holds the lines to quote, unless a rule hid it or it was cut before the fault.
  const hidden = $derived(m.value.reason === 'undecodable' || (m.masked ?? []).some((f) => f.path === 'value' || f.path.startsWith('value.')));
  const lines = $derived(m.value.text.split('\n'));
  const excerpt = $derived.by(() => {
    if (!fault || hidden || m.value.truncated || fault.line > lines.length) return [];
    const from = Math.max(1, fault.line - 1);
    return lines.slice(from - 1, fault.line).map((text, i) => ({ n: from + i, text, bad: from + i === fault.line }));
  });
  // The registry does not have the identifier that the header names: the sentence of the server says it, the number comes from the header.
  const unknownId = $derived(m.value.undecoded_why === 'message' && /is not in the Schema Registry/.test(m.value.undecoded ?? '') ? m.schema_id : undefined);
</script>

{#if fault}
  <div class="un" data-testid="message-invalid-json">
    {#if excerpt.length}
      <pre class="lines">{#each excerpt as l (l.n)}<span class:bad={l.bad}>{String(l.n).padStart(4)}  {l.text}</span>
{/each}</pre>
    {/if}
    <p>
      <b>{t('messages.invalid.at', { line: num(fault.line), col: num(fault.column) })}{fault.char ? ` ${t('messages.invalid.char', { c: JSON.stringify(fault.char).slice(1, -1) })}` : ''}</b>.
      {t('messages.invalid.help')}
    </p>
    <p class="muted small">{t('messages.invalid.spot', { p: m.partition, o: num(m.offset), size: m.size ?? m.value.size })} {m.schema_id === undefined ? t('messages.invalid.noSchema') : ''}</p>
  </div>
{/if}

{#if unknownId !== undefined}
  <div class="un" data-testid="message-unknown-schema">
    {#if ctx}
      <p data-testid="message-unknown-in-context"><b>{t('messages.schemaContext.none', { id: num(unknownId), ctx, n: num(n) })}</b></p>
    {:else}
      <p><b>{t('messages.unknownId', { id: num(unknownId) })}</b> {t('messages.unknownIdHelp')}</p>
    {/if}
  </div>
{/if}

<style>
  .un {
    margin: var(--s1) 0;
    padding: var(--s1) var(--s2);
    border: 1px solid color-mix(in srgb, var(--warn) 55%, var(--border));
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--warn) 6%, var(--surface));
    font-size: var(--t1);
  }
  .un p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .lines {
    margin: 0;
    font-weight: 400;
    font-size: var(--t1);
    line-height: 1.45;
    font-family: var(--mono);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .lines .bad {
    background: color-mix(in srgb, var(--bad) 16%, transparent);
  }
</style>
