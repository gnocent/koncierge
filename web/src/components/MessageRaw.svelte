<script lang="ts">
  // The RAW view of one reading: the bytes of each message as Kafka gave them, in hexadecimal and as text, beside the
  // offsets. A value that begins with the wire format of a Schema Registry (a byte 0, then a four-byte identifier of
  // the schema) has that header marked. The server cuts each part at 64 KiB; the screen draws the first bytes and
  // draws the rest on a click. All of it is text: a message is untrusted content. Nothing here reads again.
  import type { Message, RawBytes } from '../lib/api';
  import { bytes as size, dateTime, num } from '../lib/format';
  import { t } from '../lib/i18n';

  let { items, pivot }: { items: Message[]; pivot?: number } = $props();

  /** The bytes of a value that are drawn at first, and the bytes of a line. */
  const FIRST = 128;
  const LINE = 8;
  /** The header of the wire format of the registry: the magic byte and the four of the identifier. */
  const HEADER = 5;

  const decode = (r: RawBytes): Uint8Array => Uint8Array.from(atob(r.base64), (c) => c.charCodeAt(0));
  const hex = (b: Uint8Array) => [...b].map((x) => x.toString(16).padStart(2, '0')).join(' ');
  const ascii = (b: Uint8Array) => [...b].map((x) => (x >= 0x20 && x < 0x7f ? String.fromCharCode(x) : '.')).join('');
  /** The text of the bytes when they are one (printable UTF-8), so that a key is read as well as dumped. */
  function textOf(b: Uint8Array): string | null {
    try {
      const s = new TextDecoder('utf-8', { fatal: true }).decode(b);
      return /^[\x20-\x7e -￿]*$/.test(s) ? s : null;
    } catch {
      return null;
    }
  }
  const registry = (b: Uint8Array) => b.length >= HEADER && b[0] === 0;
  const schemaId = (b: Uint8Array) => ((b[1] << 24) | (b[2] << 16) | (b[3] << 8) | b[4]) >>> 0;

  /** The lines of a dump, from the first byte to `upto`. */
  function lines(b: Uint8Array, upto: number) {
    const out: { at: string; bytes: Uint8Array }[] = [];
    for (let i = 0; i < Math.min(b.length, upto); i += LINE) out.push({ at: i.toString(16).padStart(4, '0'), bytes: b.subarray(i, Math.min(i + LINE, b.length, upto)) });
    return out;
  }

  // The messages whose whole dump is drawn. An offset is only one on its partition: a reading of every partition has the same offset more than once.
  let opened = $state<Set<string>>(new Set());
  const idOf = (m: Message) => `${m.partition}:${m.offset}`;
  const open = (m: Message) => (opened = new Set(opened).add(idOf(m)));
</script>

<ol class="raws" data-testid="messages-raw">
  {#each items as m (idOf(m))}
    {@const v = m.raw?.value ? decode(m.raw.value) : null}
    {@const k = m.raw?.key ? decode(m.raw.key) : null}
    <li class="raw" class:pivot={m.offset === pivot} data-testid={`raw-${m.offset}`}>
      <h4><span class="off">{num(m.offset)}</span> <span class="muted">· p{m.partition} · {dateTime(m.timestamp, true)}</span></h4>
      {#if !m.raw}
        <p class="muted small" data-testid="raw-missing">{t('raw.missing')}</p>
      {:else}
        {#if v && m.raw.value}
          {@const upto = opened.has(idOf(m)) ? v.length : FIRST}
          <pre class="hex" data-testid="raw-value">{#each lines(v, upto) as l, i (l.at)}<span class="at">{l.at}</span>  {#if i === 0 && registry(v)}<span class="mg">{hex(l.bytes.subarray(0, 1))}</span> <span class="id">{hex(l.bytes.subarray(1, HEADER))}</span>{l.bytes.length > HEADER ? ' ' + hex(l.bytes.subarray(HEADER)) : ''}{:else}{hex(l.bytes)}{/if}{' '.repeat(Math.max(0, (LINE - l.bytes.length) * 3))}  <span class="at">{ascii(l.bytes)}</span>
{/each}</pre>
          {#if v.length > upto}
            <p class="small muted">
              {t('raw.more', { n: num(v.length - upto) })}
              <button class="link" onclick={() => open(m)} data-testid={`raw-all-${m.offset}`}>{t('raw.showAll')}</button>
            </p>
          {/if}
          {#if m.raw.value.truncated}<p class="small warn" data-testid="raw-cut">{t('raw.cut', { size: size(m.raw.value.size), shown: size(v.length) })}</p>{/if}
          {#if registry(v)}
            <div class="leg small muted" data-testid="raw-registry">
              <span><i class="mg"></i>{t('raw.magic')}</span>
              <span><i class="id"></i>{t('raw.schema', { id: schemaId(v) })}</span>
              <span>{t('raw.header', { n: HEADER })}</span>
            </div>
          {/if}
        {:else}
          <p class="muted small" data-testid="raw-tombstone">{t('raw.noValue')}</p>
        {/if}
        <dl class="kv small">
          <dt>{t('messages.key')}</dt>
          <dd class="mono" data-testid="raw-key">
            {#if k}{hex(k.subarray(0, 32))}{k.length > 32 ? ' …' : ''}{#if textOf(k) !== null}<span class="muted">{' · ' + textOf(k)}</span>{/if}{:else}<span class="muted">{t('table.noKey')}</span>{/if}
          </dd>
          {#if m.raw.headers && Object.keys(m.raw.headers).length}
            <dt>{t('messages.headers')}</dt>
            <dd class="mono" data-testid="raw-headers">
              {#each Object.entries(m.raw.headers) as [name, h] (name)}
                {@const hb = decode(h)}
                <div>{name} = {hex(hb.subarray(0, 32))}{hb.length > 32 ? ' …' : ''}{#if textOf(hb) !== null}<span class="muted">{' · ' + textOf(hb)}</span>{/if}</div>
              {/each}
            </dd>
          {/if}
        </dl>
        <p class="small muted">{t('raw.sizes', { key: size(m.raw.key?.size ?? 0), value: size(m.raw.value?.size ?? 0) })}</p>
      {/if}
    </li>
  {/each}
</ol>

<style>
  .raws {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .raw {
    padding: var(--s1) var(--s2) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    min-width: 0;
  }
  .raw.pivot {
    background: color-mix(in srgb, var(--warn) 11%, transparent);
    box-shadow: inset 3px 0 0 var(--warn);
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .off {
    font-variant-numeric: tabular-nums;
  }
  .hex {
    margin: 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--well);
    font-weight: 400;
    font-size: var(--t1);
    line-height: 1.45;
    font-family: var(--mono);
    overflow-x: auto;
    max-width: 100%;
  }
  .at {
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
    margin: var(--s1) 0;
  }
  .leg i {
    display: inline-block;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
    background: currentColor;
  }
  .leg i.mg {
    color: var(--warn-ink);
  }
  .leg i.id {
    color: var(--accent);
  }
  .small {
    font-size: var(--t1);
  }
  .warn {
    color: var(--warn-ink);
  }
  p {
    margin: var(--s1) 0;
  }
  .kv {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 0 var(--s3);
    margin: var(--s1) 0 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    word-break: break-all;
  }
  .mono {
    font-family: var(--mono);
  }
  button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
    cursor: pointer;
  }
</style>
