<script lang="ts">
  // The unfolded message: its value, its key, its headers, and for each its size, its schema and a copy. All of it is shown as text: a message is
  // untrusted content.
  import type { MaskedField, Message, ShownSchema, ShownValue } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { messagesApi } from '../../lib/api/messages';
  import { bytes, dateTime, num, utc } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { jsonTokens, markedTokens } from '../../lib/json';
  import { tip } from '../../lib/tip';
  import { undecodedWords } from '../../lib/undecoded';
  import { base64Of, fromBase64, hexOf, isText, lossyText } from '../../lib/messages/bytes';
  import Icon from '../Icon.svelte';
  import { occurrences } from '../../lib/messages/find';
  import { askFilterBlock, blockFrom, scalarFields } from '../../lib/messages/fromValue';
  import { tick } from 'svelte';
  import Undecodable from './Undecodable.svelte';
  import ValueSearch from './ValueSearch.svelte';

  let { message: m, cluster = '', topic = '', rawOff = false }: { message: Message; cluster?: string; topic?: string; /** A rule hides this topic for the account: the bytes before the masking are not given. */ rawOff?: boolean } = $props();

  const headers = $derived(Object.entries(m.headers ?? {}));
  let copied = $state('');

  // The fields that the masking hid, by path. The server sends the text already masked: the
  // paths only say which parts to mark, and the tooltip says by which rule.
  const marks = $derived(new Map((m.masked ?? []).map((f) => [f.path, f])));
  const valueMarks = $derived(new Set([...marks.keys()].filter((p) => p.startsWith('value.'))));
  const whole = $derived(marks.get('value'));
  const undecodable = $derived(m.value.reason === 'undecodable');
  // "a rule aims at value.customer.email": the fields the rules are after, when the server says them.
  const undecodedText = $derived.by(() => {
    const paths = [...new Set((whole?.targets ?? []).map((x) => x.path))];
    return paths.length ? t('masking.undecoded', { paths: paths.join(', ') }) : t('masking.undecodedAny');
  });
  const tipOf = (f: MaskedField, all = false) => t(all ? 'masking.tipWhole' : 'masking.tip', { method: f.method, rule: f.rule, category: f.category });

  // "Avro · orders-value v2 · id 3": the type, then where the registry says the schema is, then its identifier.
  function schemaLabel(s: ShownSchema): string {
    const parts: string[] = [t(`schemas.type.${s.type}`)];
    if (s.subject) parts.push(s.version ? `${s.subject} v${s.version}` : s.subject);
    parts.push(t('messages.schema.id', { id: s.id }));
    return parts.join(' · ');
  }

  // « Copier le message »: where it is, its headers, its key and its value, as the screen has them (masked where a rule hides them), as JSON.
  const headerBytes = $derived(headers.reduce((n, [k, v]) => n + new TextEncoder().encode(k + v).length, 0));
  function wholeText(): string {
    let value: unknown = m.value.text;
    if (m.value.format === 'json' && !m.value.truncated) {
      try {
        value = JSON.parse(m.value.text);
      } catch {
        /* shown as text */
      }
    }
    return JSON.stringify({ cluster, topic, partition: m.partition, offset: m.offset, timestamp: new Date(m.timestamp).toISOString(), headers: m.headers ?? {}, key: m.key_null ? null : m.key.text, value: m.value_null ? null : value }, null, 2);
  }
  const copiedWhole = $derived(t('messages.detail.copiedAll', { headers: num(headers.length), size: bytes(m.value.size) }));
  // « Lien vers ce message »: the address that reads around its offset, and nothing of the message itself (no key, no value, no filter). It opens
  // for a person who is signed in to Koncierge: with no account (the server has no authentication) the link would lead nowhere that a reader could use.
  const link = $derived(`${location.origin}${href(`/c/${enc(cluster)}/t/${enc(topic)}`, { tab: 'messages', partition: m.partition, around: m.offset })}`);
  const linkOff = $derived(!session.info?.authenticated || session.info.mode === 'none');
  // A header that is not text (a hash, a counter) is shown in hexadecimal, and can be read as text or base64: the bytes come from the RAW view, which a masking
  // rule on the topic closes (the text of the header is then the one that is shown).
  type HeaderView = 'hex' | 'text' | 'base64';
  let headerView = $state<Record<string, HeaderView>>({});
  const rawHeader = (k: string): Uint8Array | undefined => {
    const r = m.raw?.headers?.[k];
    return r && !r.truncated ? fromBase64(r.base64) : undefined;
  };
  const headerShown = (k: string, b: Uint8Array): string => ((headerView[k] ?? 'hex') === 'hex' ? hexOf(b) : headerView[k] === 'text' ? lossyText(b) : base64Of(b));
  // The search in the value: where the text is, as the value is shown; the one the person stands on is scrolled to.
  let vquery = $state('');
  let vat = $state(0);
  const vfound = $derived(occurrences(m.value.text, vquery));
  const vlines = $derived(vfound.map((i) => m.value.text.slice(0, i).split('\n').length));
  let bodyEl = $state<HTMLElement>();
  async function vjump() {
    await tick();
    bodyEl?.querySelector('mark.cur')?.scrollIntoView({ block: 'nearest' });
  }
  $effect(() => {
    void vquery;
    vat = 0;
    if (vfound.length) void vjump();
  });
  function vstep(by: 1 | -1) {
    if (!vfound.length) return;
    vat = (vat + by + vfound.length) % vfound.length;
    void vjump();
  }
  // The value cut into what is before, in and after each occurrence: marks, and no colour (a search shows the text, not the JSON).
  const vparts = $derived.by(() => {
    const out: { text: string; hit?: number }[] = [];
    let from = 0;
    vfound.forEach((i, k) => {
      out.push({ text: m.value.text.slice(from, i) }, { text: m.value.text.slice(i, i + vquery.length), hit: k });
      from = i + vquery.length;
    });
    out.push({ text: m.value.text.slice(from) });
    return out;
  });
  // « Filtrer sur »: the key, the headers and the scalar fields of a JSON value, each with the block it would write. A hidden value gives none
  // (the masking), nor a cut one (the text is not the message).
  type Pick = { id: string; label: string; text: string; value?: string; on: 'key' | 'field' | 'header'; name: string; off?: string };
  const maskedUnder = (path: string) => [...marks.keys()].some((k) => k === path || k.startsWith(`${path}.`) || path.startsWith(`${k}.`));
  const picks = $derived.by<Pick[]>(() => {
    const out: Pick[] = [];
    if (!m.key_null && m.key.format && m.key.text) {
      const off = marks.has('key') ? t('messages.pick.masked') : m.key.truncated ? t('messages.pick.cut') : undefined;
      out.push({ id: 'key', label: t('messages.key'), text: m.key.text, on: 'key', name: '', off });
    }
    if (m.value.format === 'json' && !m.value_null && !undecodable && !whole) {
      if (m.value.truncated) out.push({ id: 'value', label: t('messages.value'), text: '', on: 'field', name: '', off: t('messages.pick.cut') });
      else
        for (const f of scalarFields(m.value.text))
          out.push({ id: `f:${f.path}`, label: f.path, text: f.quoted ? JSON.stringify(f.text) : f.text, value: f.text, on: 'field', name: f.path, off: maskedUnder(`value.${f.path}`) ? t('messages.pick.masked') : undefined });
    }
    for (const [k, v] of headers) if (v) out.push({ id: `h:${k}`, label: k, text: v, on: 'header', name: k, off: marks.has(`headers.${k}`) ? t('messages.pick.masked') : undefined });
    return out;
  });
  let picksSaid = $state('');
  function pickBlock(p: Pick, op: 'eq' | 'ne') {
    const value = p.id === 'key' ? m.key.text : p.on === 'header' ? (m.headers?.[p.name] ?? '') : (p.value ?? '');
    picksSaid = askFilterBlock(blockFrom(p.on, p.name, value, op)) ? t('messages.pick.said') : t('messages.pick.full');
  }
  const meta = $derived(m.meta);
  const rawLink = (part: 'key' | 'value' | 'header', name = '') => messagesApi.rawUrl(cluster, topic, m.partition, m.offset, part, name);
  const keyChars = $derived([...m.key.text].length);

  async function copy(what: string, text: string) {
    if (!(await copyText(text))) return;
    copied = what;
    setTimeout(() => (copied = ''), 1500);
  }
</script>

{#snippet mark(text: string, f: MaskedField | undefined, kind = '')}
  {#if f && kind === 'string' && text.length > 1 && text.startsWith('"') && text.endsWith('"')}<span class={kind}>"<span class="mk" use:tip={tipOf(f)} data-testid="masked-field">{text.slice(1, -1)}</span>"</span>
  {:else if f}<span class={`mk ${kind}`} use:tip={tipOf(f)} data-testid="masked-field">{text}</span>
  {:else}<span class={kind}>{text}</span>{/if}
{/snippet}

<!-- The bytes of the key, or of a header, as Kafka gave them: the same route as the value's, with part=key or part=header. Off, it says why. -->
{#snippet rawPart(part: 'key' | 'header', name: string, label: string, id: string)}
  {#if rawOff || !cluster}
    <span class="host" use:tip={rawOff ? t('messages.detail.rawOff') : t('messages.detail.noSource')}><button type="button" class="copy" disabled data-testid={id}>{label}</button></span>
  {:else}
    <a class="copy raw" href={rawLink(part, name)} download data-testid={id}>{label}</a>
  {/if}
{/snippet}

{#snippet content(label: string, v: ShownValue, id: string)}
  <section class="part">
    <header>
      <h4>{label}</h4>
      <span class="muted small">{v.format ? `${t(`messages.format.${v.format}`)} · ` : ''}{bytes(v.size)}</span>
      {#if id === 'key' && v.format && keyChars > 0}<span class="muted small" data-testid="key-chars">{t('messages.detail.keyChars', { n: num(keyChars), size: num(v.size) })}</span>{/if}
      {#if v.schema}
        <span class="schema" data-testid="message-schema" use:tip={t('messages.schema.help', { type: t(`schemas.type.${v.schema.type}`) })}>{schemaLabel(v.schema)}</span>
      {/if}
      {#if id === 'key' && v.format && !m.key_null}{@render rawPart('key', '', t('messages.detail.rawKey'), 'raw-download-key')}{/if}
      {#if v.format && !(id === 'value' && undecodable)}
        <button class="copy" onclick={() => copy(id, v.text)} data-testid={`copy-${id}`}><Icon name={copied === id ? 'check' : 'copy'} size={13} /> {copied === id ? t('messages.copied') : t('messages.copy')}</button>
      {/if}
    </header>
    {#if v.undecoded}
      <p class="note" use:tip={v.undecoded} data-testid="message-undecoded">{t('messages.undecoded', { reason: undecodedWords(v) })}</p>
    {:else if v.format === 'binary'}
      <p class="note" data-testid="message-binary">{t('messages.binary')}</p>
    {/if}
    {#if id === 'value' && v.format && !undecodable}
      <ValueSearch bind:query={vquery} count={vfound.length} at={vat} lines={vlines} truncated={!!v.truncated} size={bytes(v.size)} onstep={vstep} />
    {/if}
    {#if v.unindented}<p class="note" data-testid="message-unindented">{t('messages.unindented')}</p>{/if}
    {#if v.truncated}<p class="note" data-testid="message-truncated">{t('messages.truncated', { size: bytes(v.size) })}</p>{/if}
    {#if !v.format}
      <p class="muted small empty">{t('messages.none')}</p>
    {:else if id === 'value' && undecodable}
      <span class="mk block" use:tip={whole ? tipOf(whole, true) : ''} data-testid="message-masked-undecoded">{undecodedText}</span>
    {:else if id === 'value' && whole}
      <pre class="body" data-testid="message-text">{@render mark(v.text, whole)}</pre>
    {:else if id === 'key' && marks.has('key')}
      <pre class="body">{@render mark(v.text, marks.get('key'))}</pre>
    {:else if id === 'value' && vquery && vfound.length}
      <pre class="body" bind:this={bodyEl} data-testid="message-value-found">{#each vparts as p, i (i)}{#if p.hit !== undefined}<mark class:cur={p.hit === vat}>{p.text}</mark>{:else}{p.text}{/if}{/each}</pre>
    {:else if v.format === 'json' && id === 'value' && valueMarks.size}
      <pre class="body" data-testid="message-json">{#each markedTokens(v.text, valueMarks) as tk, i (i)}{@render mark(tk.text, tk.masked ? marks.get(tk.masked) : undefined, tk.kind)}{/each}</pre>
    {:else if v.format === 'json'}
      <pre class="body" data-testid="message-json">{#each jsonTokens(v.text) as tk, i (i)}<span class={tk.kind}>{tk.text}</span>{/each}</pre>
    {:else}
      <pre class="body">{v.text}</pre>
    {/if}
  </section>
{/snippet}

<div class="detail" data-testid="message-detail">
  <Undecodable {m} />
  <div class="bar">
    <button type="button" class="copy" onclick={() => copy('all', wholeText())} data-testid="copy-message"><Icon name={copied === 'all' ? 'check' : 'copy'} size={13} /> {t('messages.detail.copyAll')}</button>
    {#if !m.value.format || undecodable}
      <span class="host" use:tip={m.value_null ? t('messages.detail.rawNone') : t('messages.detail.copyValueOff')}><button type="button" class="copy" disabled data-testid="copy-value-only">{t('messages.detail.copyValue')}</button></span>
    {:else}
      <button type="button" class="copy" onclick={() => copy('value', m.value.text)} data-testid="copy-value-only">{t('messages.detail.copyValue')}</button>
    {/if}
    {#if rawOff || !cluster}
      <span class="host" use:tip={rawOff ? t('messages.detail.rawOff') : t('messages.detail.noSource')}><button type="button" class="copy" disabled data-testid="raw-download">{t('messages.detail.raw')}</button></span>
    {:else}
      <a class="copy raw" href={rawLink('value')} download data-testid="raw-download" use:tip={m.value_null ? t('messages.detail.rawNone') : ''}>{t('messages.detail.raw')}</a>
    {/if}
    {#if linkOff}
      <span class="host" use:tip={t('messages.detail.linkOff')}><button type="button" class="copy" disabled data-testid="copy-link">{t('messages.detail.link')}</button></span>
    {:else if !cluster}
      <span class="host" use:tip={t('messages.detail.noSource')}><button type="button" class="copy" disabled data-testid="copy-link">{t('messages.detail.link')}</button></span>
    {:else}
      <button type="button" class="copy" onclick={() => copy('link', link)} data-testid="copy-link"><Icon name={copied === 'link' ? 'check' : 'copy'} size={13} /> {copied === 'link' ? t('messages.copied') : t('messages.detail.link')}</button>
    {/if}
    {#if linkOff}<span class="muted small" data-testid="link-off">{t('messages.detail.linkOff')}</span>{/if}
    {#if copied === 'all'}<span class="muted small" role="status" data-testid="copied-message">{copiedWhole}</span>{/if}
  </div>
  <section class="meta" data-testid="message-meta">
    <h4>{t('messages.detail.meta')}</h4>
    <dl>
      {#if cluster}<dt>{t('messages.detail.cluster')}</dt><dd data-testid="meta-cluster">{cluster}</dd>{/if}
      <dt>{t('messages.detail.spot')}</dt><dd data-testid="meta-spot">{topic ? `${topic} · ` : ''}{m.partition} · {num(m.offset)}</dd>
      <dt>{t('messages.detail.written')}</dt><dd data-testid="meta-written" use:tip={utc(m.timestamp)}>{dateTime(m.timestamp, true)}{meta?.timestamp_type ? ` (${t(`messages.detail.ts.${meta.timestamp_type}` as Key)})` : ''}</dd>
      <dt>{t('messages.detail.sizes')}</dt><dd data-testid="meta-sizes">{t('messages.detail.sizesIs', { key: m.key_null ? '—' : bytes(m.key.size), value: m.value_null ? '—' : bytes(m.value.size), headers: bytes(headerBytes) })}{meta ? ` · ${meta.compression === 'none' ? t('messages.detail.noZip') : t('messages.detail.zip', { c: meta.compression })}` : ''}</dd>
      {#if m.value.schema}<dt>{t('messages.detail.schema')}</dt><dd data-testid="meta-schema">{schemaLabel(m.value.schema)}</dd>{:else if m.schema_id !== undefined}<dt>{t('messages.detail.schema')}</dt><dd data-testid="meta-schema">#{m.schema_id}</dd>{/if}
      <dt>{t('messages.key')}</dt><dd data-testid="meta-key">{m.key_null ? t('messages.keyNull') : `${m.key.format ? t(`messages.format.${m.key.format}`) : ''}`}</dd>
      {#if meta}
        <dt>{t('messages.detail.producer')}</dt><dd data-testid="meta-producer">{meta.producer_id !== undefined ? t('messages.detail.producerIs', { id: num(meta.producer_id), epoch: meta.producer_epoch ?? 0 }) : t('messages.detail.producerNone')}</dd>
        {#if meta.leader_epoch !== undefined}<dt>{t('messages.detail.leader')}</dt><dd data-testid="meta-leader">{meta.leader_epoch}</dd>{/if}
      {/if}
    </dl>
  </section>
  <div class="parts">
    {@render content(t('messages.value'), m.value, 'value')}
    {@render content(t('messages.key'), m.key, 'key')}
  </div>
  {#if picks.length}
    <section class="part picks" data-testid="message-picks">
      <h4>{t('messages.pick.title')}</h4>
      {#each picks as p (p.id)}
        <p class="pick">
          <span class="mono lab">{p.label}{p.text ? ' : ' : ''}<span class="val">{p.text}</span></span>
          {#if p.off}
            <span class="host" use:tip={p.off}><button type="button" class="copy" disabled data-testid={`pick-${p.id}`}>{t('messages.pick.filter')}</button></span>
            <span class="muted small">{p.off}</span>
          {:else}
            <button type="button" class="copy" onclick={() => pickBlock(p, 'eq')} data-testid={`pick-${p.id}`}>{t('messages.pick.filter')}</button>
            {#if p.on !== 'key'}<button type="button" class="copy" onclick={() => pickBlock(p, 'ne')} data-testid={`pick-ne-${p.id}`}>{t('messages.pick.exclude')}</button>{/if}
          {/if}
        </p>
      {/each}
      <p class="muted small" role="status" data-testid="message-picks-said">{picksSaid || t('messages.pick.hint')}</p>
    </section>
  {/if}
  {#if headers.length}
    <section class="part">
      <h4>{t('messages.headers')}</h4>
      <dl data-testid="message-headers">
        {#each headers as [k, v] (k)}
          <dt>{k}</dt>
          {@const bytes = rawHeader(k)}
          {#if bytes && !isText(bytes)}
            <dd data-testid={`header-bytes-${k}`}>
              <span class="mono">{headerShown(k, bytes)}</span>
              <span class="muted small">{t('messages.detail.notText')}</span>
              <span class="views" role="group" aria-label={t('messages.detail.notText')}>
                {#each ['hex', 'text', 'base64'] as const as view (view)}
                  <button type="button" class="view" aria-pressed={(headerView[k] ?? 'hex') === view} onclick={() => (headerView[k] = view)} data-testid={`header-${k}-${view}`}>{t(`messages.detail.hv.${view}` as Key)}</button>
                {/each}
              </span>
              {@render rawPart('header', k, t('messages.detail.rawHeader'), `raw-download-header-${k}`)}
            </dd>
          {:else}
            <dd>{@render mark(v, marks.get(`headers.${k}`))} {@render rawPart('header', k, t('messages.detail.rawHeader'), `raw-download-header-${k}`)}</dd>
          {/if}
        {/each}
      </dl>
    </section>
  {/if}
</div>

<style>
  .pick {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1);
    margin: var(--s1) 0;
  }
  .pick .lab {
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    margin: var(--s1) 0 var(--s1);
  }
  a.raw {
    text-decoration: none;
    color: inherit;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    padding: 0 var(--s1);
  }
  .host {
    display: inline-flex;
  }
  .meta {
    margin-bottom: var(--s2);
  }
  .meta h4 {
    margin: 0 0 var(--s1);
  }
  mark {
    background: color-mix(in srgb, var(--warn) 35%, transparent);
    color: inherit;
  }
  mark.cur {
    background: color-mix(in srgb, var(--accent) 45%, transparent);
    outline: 1px solid var(--accent);
  }
  .views {
    display: inline-flex;
    gap: var(--s1);
    margin-left: var(--s1);
  }
  .view {
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .view[aria-pressed='true'] {
    border-color: var(--accent);
    color: var(--accent);
  }
  .detail {
    padding: var(--s1) var(--s2) var(--s2) var(--s5);
  }
  .parts {
    display: grid;
    grid-template-columns: minmax(0, 3fr) minmax(0, 1fr);
    gap: var(--s3);
  }
  .part header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  h4 {
    margin: 0;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .small {
    font-size: var(--t1);
  }
  .schema {
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--layer);
    box-shadow: inset 0 0 0 1px var(--tile-border);
    font-weight: 600;
    font-size: var(--t1);
    font-family: var(--mono);
    white-space: nowrap;
  }
  .copy {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .empty {
    margin: 0;
  }
  .body {
    margin: 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--well);
    font-weight: 400;
    font-size: var(--t1);
    line-height: 1.45;
    font-family: var(--mono);
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 420px;
    overflow: auto;
  }
  /* A masked field: hatched, dashed, with its rule in the tooltip. */
  .mk {
    display: inline-block;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px dashed color-mix(in srgb, var(--accent) 55%, var(--border-strong));
    color: color-mix(in srgb, var(--accent) 62%, var(--text));
    cursor: help;
    background-image: repeating-linear-gradient(135deg, color-mix(in srgb, var(--accent) 16%, transparent) 0 4px, transparent 4px 8px);
  }
  .mk.block {
    display: block;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-family: var(--font);
  }
  .body .key {
    color: var(--accent);
    font-size: inherit;
    overflow: visible;
    white-space: inherit;
  }
  .body .string {
    color: var(--ok-ink);
  }
  .body .number {
    color: var(--warn-ink);
  }
  .body .word {
    color: var(--bad-ink);
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 0 var(--s3);
    margin: 0;
    font-weight: 400;
    font-size: var(--t1);
    font-family: var(--mono);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    word-break: break-word;
  }
</style>
