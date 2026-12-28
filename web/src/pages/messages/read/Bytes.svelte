<script lang="ts">
  // The bytes of the chosen message as Kafka gave them, in hexadecimal and as text: the first ones, all of them on a click, and where the
  // server cut them (64 KiB a part). Never mounted for a value that a rule hides. All of it is text: a message is untrusted content.
  import type { Message, RawBytes } from '../../../lib/api/messages';
  import { fromBase64, hexOf } from '../../../lib/messages/bytes';
  import { bytes as size, num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { dumpOf, FIRST, HEADER, printable, schemaIdOf } from './dump';

  let { m }: { m: Message } = $props();

  // The parts that are drawn whole.
  let opened = $state<Record<string, boolean>>({});
  const value = $derived(m.raw?.value ? fromBase64(m.raw.value.base64) : null);
  const key = $derived(m.raw?.key ? fromBase64(m.raw.key.base64) : null);
  const headers = $derived(Object.entries(m.raw?.headers ?? {}).map(([name, raw]) => ({ name, raw, b: fromBase64(raw.base64) })));
  const id = $derived(value ? schemaIdOf(value) : null);
  const upto = (part: string, b: Uint8Array) => (opened[part] ? b.length : Math.min(b.length, FIRST));
</script>

{#snippet rest(part: string, raw: RawBytes, b: Uint8Array, testid: string)}
  {#if b.length > upto(part, b)}
    <p class="muted">{t('raw.more', { n: num(b.length - upto(part, b)) })} <button type="button" class="link" onclick={() => (opened[part] = true)} data-testid={testid}>{t('raw.showAll')}</button></p>
  {/if}
  {#if raw.truncated}<p class="warn" data-testid="raw-cut">{t('raw.cut', { size: size(raw.size), shown: size(b.length) })}</p>{/if}
{/snippet}

<div class="bytes" data-testid="messages-raw">
  {#if !m.raw}
    <p class="muted" data-testid="raw-missing">{t('raw.missing')}</p>
  {:else}
    <div data-testid={`raw-${m.offset}`}>
      {#if value && m.raw.value}
        <pre data-testid="raw-value">{#each dumpOf(value, upto('value', value)) as l (l.at)}<span class="line"><span class="at">{l.at}</span>  {#each l.parts as p, i (i)}<span class={p.mark}>{p.text}</span>{/each}{l.pad}  <span class="at text">{l.text}</span></span>{/each}</pre>
        {@render rest('value', m.raw.value, value, `raw-all-${m.offset}`)}
        {#if id !== null}
          <p class="leg muted" data-testid="raw-registry">
            <span><i class="mg"></i>{t('raw.magic')}</span>
            <span><i class="id"></i>{t('raw.schema', { id })}</span>
            <span>{t('raw.header', { n: HEADER })}</span>
          </p>
        {/if}
      {:else}
        <p class="muted" data-testid="raw-tombstone">{t('raw.noValue')}</p>
      {/if}
      <dl>
        <dt>{t('messages.key')}</dt>
        <dd data-testid="raw-key">
          {#if key && m.raw.key}
            {hexOf(key.subarray(0, upto('key', key)))}{#if printable(key) !== null}<span class="muted">{' · ' + printable(key)}</span>{/if}
            {@render rest('key', m.raw.key, key, 'raw-all-key')}
          {:else}<span class="muted">{t('table.noKey')}</span>{/if}
        </dd>
        {#if headers.length}
          <dt>{t('messages.headers')}</dt>
          <dd data-testid="raw-headers">
            {#each headers as h (h.name)}
              <div>{h.name} = {hexOf(h.b.subarray(0, upto(`h:${h.name}`, h.b)))}{#if printable(h.b) !== null}<span class="muted">{' · ' + printable(h.b)}</span>{/if}</div>
              {@render rest(`h:${h.name}`, h.raw, h.b, `raw-all-header-${h.name}`)}
            {/each}
          </dd>
        {/if}
      </dl>
      <p class="muted">{t('raw.sizes', { key: size(m.raw.key?.size ?? 0), value: size(m.raw.value?.size ?? 0) })}</p>
    </div>
  {/if}
</div>

<style>
  .bytes {
    font-size: var(--t1);
  }
  pre {
    max-height: 40vh;
    overflow: auto;
    margin: 0;
    padding: var(--s1);
    border-radius: var(--r2);
    background: var(--well);
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.45;
  }
  /* In a narrow column the text of a line goes whole under its bytes, rather than being cut beside them. */
  .line {
    display: block;
    white-space: pre-wrap;
  }
  .text {
    display: inline-block;
    white-space: pre;
  }
  p {
    margin: var(--s1) 0;
  }
  .at,
  .muted {
    color: var(--muted);
  }
  .mg {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .id {
    color: var(--accent);
    font-weight: 600;
  }
  .leg {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .leg i {
    display: inline-block;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
    background: currentColor;
  }
  .warn {
    color: var(--warn-ink);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
  .link {
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-family: inherit;
    font-size: inherit;
    font-weight: 600;
    cursor: pointer;
  }
</style>
