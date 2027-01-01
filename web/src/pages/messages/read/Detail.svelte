<script lang="ts">
  // The chosen message, in the column at the right: its fields, one of them clicked offers to filter on it, then its key, its hour, its
  // producer and headers, and what one does with it. A value hidden by the masking is never written elsewhere than as it is shown.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Undecodable from '../../../components/messages/Undecodable.svelte';
  import ValueSearch from '../../../components/messages/ValueSearch.svelte';
  import Bytes from './Bytes.svelte';
  import { messagesApi, type Message, type ShownSchema } from '../../../lib/api/messages';
  import { ageOf, originOf } from '../../../lib/messages/columns.svelte';
  import { occurrences } from '../../../lib/messages/find';
  import { copyText } from '../../../lib/clipboard';
  import { bytes, dateTime, num, timeOfDay, utc } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { untrack } from 'svelte';
  import { readAround, restate, type Address } from '../../../lib/messages/address';
  import { fault, fromParams, LIMITS, newBlock, toParams } from '../../../lib/messages/where';
  import { clusters } from '../../../lib/clusters.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import { tip } from '../../../lib/tip';
  import { base64Of, hexOf, lossyText } from '../../../lib/messages/bytes';
  import { blockFrom } from '../../../lib/messages/fromValue';
  import { undecodedWords } from '../../../lib/undecoded';
  import { copiable, firstFilterable, found, fieldsOf, headerBytes, binaryHeader, wholeText, type Field } from './detail';
  import type { Facts } from './facts';
  import { blindOf, idOf } from './rows';

  let { cluster, topic, message: m, facts, addr, rawMasked, readers }: {
    cluster: string;
    topic: string;
    message: Message;
    facts: Facts;
    addr: Address;
    /** A rule aims at the topic for this account: the bytes are withheld. */
    rawMasked: boolean;
    /** The consumer groups that read the topic: an origin that names one leads to it. */
    readers: string[];
  } = $props();

  let query = $state('');
  let picked = $state('');
  let bytesOpen = $state(false);
  let copied = $state('');
  let copying = $state(false);
  $effect(() => {
    void idOf(m);
    picked = untrack(() => firstFilterable(fields));
    copied = '';
    copying = false;
    // An address that asks for the RAW view opens the section.
    bytesOpen = untrack(() => router.query.get('view') === 'raw');
    headerView = {};
    vquery = '';
  });

  type HeaderView = 'hex' | 'text' | 'base64';
  let headerView = $state<Record<string, HeaderView>>({});
  const headerShown = (k: string, b: Uint8Array): string => ((headerView[k] ?? 'hex') === 'hex' ? hexOf(b) : headerView[k] === 'text' ? lossyText(b) : base64Of(b));

  let vquery = $state('');
  let vat = $state(0);
  const vfound = $derived(occurrences(m.value.text, vquery));
  const vlines = $derived(vfound.map((i) => m.value.text.slice(0, i).split('\n').length));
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
  let found_ = $state<HTMLElement>();
  $effect(() => {
    void vquery;
    vat = 0;
  });
  $effect(() => {
    void [vat, vfound];
    found_?.querySelector('mark.cur')?.scrollIntoView({ block: 'nearest' });
  });
  const age = $derived(ageOf(m.timestamp, (void idOf(m), Date.now())));
  const origin = $derived(originOf(m.headers));
  const originLink = $derived.by(() => {
    if (!origin || masked(`headers.${origin.header}`)) return undefined;
    if (readers.includes(origin.value)) return { to: href(`/c/${enc(cluster)}/g/${enc(origin.value)}`), why: t('messages.col.originGroup') };
    if (clusters.byId(cluster)?.teams?.includes(origin.value)) return { to: href(`/c/${enc(cluster)}/org`, { tab: 'topics', team: origin.value }), why: t('messages.col.originTeam') };
  });
  const schemaLabel = (s: ShownSchema) => [t(`schemas.type.${s.type}`), ...(s.subject ? [s.version ? `${s.subject} v${s.version}` : s.subject] : []), t('messages.schema.id', { id: s.id })].join(' · ');
  const zip = $derived(m.meta ? (m.meta.compression === 'none' ? t('messages.detail.noZip') : t('messages.detail.zip', { c: m.meta.compression })) : '');
  const sizes = $derived([t('messages.detail.sizesIs', { key: m.key_null ? '—' : bytes(m.key.size), value: m.value_null ? '—' : bytes(m.value.size), headers: bytes(headerBytes(m)) }), zip, m.meta?.timestamp_type ? t(`messages.detail.ts.${m.meta.timestamp_type}`) : ''].filter(Boolean).join(' · '));

  const fields = $derived(fieldsOf(m, facts));
  const shown = $derived(found(fields, query));
  const blind = $derived(blindOf(m));
  const headers = $derived(Object.entries(m.headers ?? {}));
  const masked = (path: string) => m.masked?.find((f) => f.path === path);
  // What the rules are after in a value hidden whole, and how a field is hidden.
  const targets = $derived([...new Set((masked('value')?.targets ?? []).map((x) => x.path))].join(', '));
  const fieldTip = (f: Field) => {
    const how = masked(`value.${f.name}`);
    return how?.method ? t('masking.tip', { method: how.method, rule: f.rule!, category: f.category! }) : t('mread.list.maskedBy', { rule: f.rule!, category: f.category! });
  };
  const bytesOff = $derived(rawMasked || !!m.masked?.length);
  const clock = (ms: number) => `${timeOfDay(ms, true)},${String(Math.floor(ms) % 1000).padStart(3, '0')}`;
  const offWhy = (f: Field) => (f.off === 'masked' ? t('mread.detail.maskedOff') : f.off === 'cut' ? t('messages.pick.cut') : f.off ? t('mread.detail.longOff') : '');

  // Nothing is read: the sentence takes the filter and « Lire » reads it.
  function filter(f: Field, op: 'eq' | 'ne') {
    if (f.off || f.bare) return;
    add({ ...newBlock('field'), op, name: f.name, value: f.text });
  }
  function add(block: ReturnType<typeof newBlock>) {
    const blocks = fromParams(addr);
    if (blocks.and.length >= LIMITS.and || fault(block)) return;
    blocks.and.push(block);
    const p = toParams(blocks);
    restate(addr, { key: p.key || null, value: p.value || null, header: p.header || null, field: p.field || null, decoded: p.decoded || null, where: p.where || null, offset: null, around: null });
  }
  // The key and a header filter too; a hidden one gives nothing, nor a cut key (its text is not the message).
  const keyPick = $derived(!m.key_null && !!m.key.format && !!m.key.text && !m.key.truncated && !masked('key'));
  const noValue = $derived(m.value_null || !m.value.format || m.value.reason === 'undecodable');
  const rawHref = (part: 'key' | 'value' | 'header', name = '') => messagesApi.rawUrl(cluster, topic, m.partition, m.offset, part, name);
  const linkOff = $derived(!session.info?.authenticated || session.info.mode === 'none');
  const link = () => `${location.origin}${href(`/c/${enc(cluster)}/t/${enc(topic)}`, { tab: 'messages', partition: m.partition, around: m.offset })}`;
  // Offered where writing is open; the address names the message, which the writing screen reads.
  const produces = $derived(clusters.operates(cluster) && !!clusters.byId(cluster)?.actions_produce);
  function toggleBytes() {
    bytesOpen = !bytesOpen;
    if (!bytesOpen && router.query.get('view') === 'raw') router.set({ view: null });
  }
  // The gestures stay at the bottom: the section opened is brought above them.
  const reveal = (node: HTMLElement) => node.scrollIntoView({ block: 'nearest' });
  async function copy(what: 'value' | 'link' | 'all') {
    if (await copyText(what === 'link' ? link() : what === 'all' ? wholeText(cluster, topic, m) : m.value.text)) copied = what;
  }
</script>

<div class="detail" data-testid="message-detail">
  <h4><b>p{m.partition}</b> <span data-testid="message-partition">{t('mread.detail.offset', { o: num(m.offset) })}</span></h4>

  <Undecodable {m} />

  {#if blind}
    <p data-testid={blind.hidden ? 'message-masked-undecoded' : 'message-undecoded'} use:tip={blind.hidden ? '' : (m.value.undecoded ?? '')}>{blind.hidden ? t('mread.list.maskedWhole') : t('mread.list.why', { why: undecodedWords(m.value) })}</p>
    {#if blind.hidden && targets}<p class="muted" data-testid="message-masked-why">{t('masking.undecoded', { paths: targets })}</p>{/if}
  {:else if m.value_null}
    <p class="muted">{t('mread.list.tombstone')}</p>
  {:else if fields.length}
    {#if fields.length > 12}
      <input type="search" bind:value={query} placeholder={tn('mread.detail.search', fields.length)} aria-label={tn('mread.detail.search', fields.length)} />
    {/if}
    <ul class="fields" data-testid="message-json">
      {#each shown as f (f.name)}
        <li class:on={picked === f.name}>
          <button type="button" class="field" aria-expanded={picked === f.name} disabled={f.bare} onclick={() => (picked = picked === f.name ? '' : f.name)}>
            <span class="name">{f.name}</span>
            {#if f.kind === 'absent'}
              <b class="absent">{t('mread.list.absent')}</b>
            {:else if f.kind === 'masked'}
              <b data-testid="masked-field" use:tip={fieldTip(f)}><svg width="13" height="13" aria-hidden="true"><DrawPicto name="lock" x={0} y={0} size={13} /></svg> {f.text}</b>
            {:else}
              <b title={f.text}>{f.text}</b>
            {/if}
          </button>
          {#if picked === f.name && !f.bare}
            <p class="picks">
              <button type="button" class="btn" disabled={!!f.off} use:tip={offWhy(f)} onclick={() => filter(f, 'eq')}>{t('mread.detail.filterOn')}</button>
              <button type="button" class="btn" disabled={!!f.off} use:tip={offWhy(f)} onclick={() => filter(f, 'ne')}>{t('mread.detail.exclude')}</button>
              {#if f.off}<span class="muted">{offWhy(f)}</span>{/if}
            </p>
          {/if}
        </li>
      {/each}
    </ul>
  {:else}
    <pre data-testid="message-text">{m.value.text}</pre>
  {/if}
  {#if m.value.format === 'binary'}<p class="broken" data-testid="message-binary">{t('messages.binary')}</p>{/if}
  {#if m.key.format === 'binary'}<p class="broken" data-testid="message-binary">{t('messages.key')}&nbsp;: {t('messages.binary')}</p>{/if}
  {#if m.key.undecoded}<p class="broken" use:tip={m.key.undecoded}>{t('messages.key')}&nbsp;: {t('messages.undecoded', { reason: undecodedWords(m.key) })}</p>{/if}
  {#if m.value.unindented}<p class="muted" data-testid="message-unindented">{t('messages.unindented')}</p>{/if}
  {#if m.value.text && !blind && !m.value_null}
    <ValueSearch bind:query={vquery} count={vfound.length} at={vat} lines={vlines} truncated={!!m.value.truncated} size={bytes(m.value.size)} onstep={(by) => vfound.length && (vat = (vat + by + vfound.length) % vfound.length)} />
    {#if vquery && vfound.length}
      <pre bind:this={found_} data-testid="message-value-found">{#each vparts as p, i (i)}{#if p.hit !== undefined}<mark class:cur={p.hit === vat}>{p.text}</mark>{:else}{p.text}{/if}{/each}</pre>
    {/if}
  {/if}
  {#if m.value.truncated}<p class="muted" data-testid="message-truncated">{t('mread.detail.cut', { size: bytes(m.value.size) })}</p>{/if}

  <dl>
    <dt>{t('mread.list.key')}</dt>
    {#if m.key_null}
      <dd data-testid="message-key-null">—</dd>
    {:else}
      <dd title={m.key.text} data-testid={masked('key') ? 'masked-field' : undefined}>{#if masked('key')}<svg width="13" height="13" aria-hidden="true"><DrawPicto name="lock" x={0} y={0} size={13} /></svg> {/if}{m.key.text}</dd>
      {#if m.key.format}
        <dd class="sizes" data-testid="key-chars">{t(`messages.format.${m.key.format}` as Key)} · {t('messages.detail.keyChars', { n: num([...m.key.text].length), size: num(m.key.size) })}</dd>
      {/if}
      {#if keyPick}
        <dt></dt>
        <dd><button type="button" class="link" onclick={() => add(blockFrom('key', '', m.key.text, 'eq'))} data-testid="pick-key">{t('mread.detail.filterOn')}</button></dd>
      {/if}
    {/if}
    <dt>{t('mread.detail.at')}</dt>
    <dd title={`${dateTime(m.timestamp, true)} · ${utc(m.timestamp)}`}>{clock(m.timestamp)}</dd>
    <dt>{t('messages.col.age')}</dt>
    <dd data-testid="message-age">{age}</dd>
    {#if m.value.schema || m.schema_id !== undefined}
      {@const label = m.value.schema ? schemaLabel(m.value.schema) : `#${m.schema_id}`}
      <dt>{t('messages.detail.schema')}</dt>
      <dd data-testid="message-schema" title={label}>{label}</dd>
    {/if}
    {#if m.key.schema}
      <dt>{t('messages.detail.schema')} ({t('messages.key')})</dt>
      <dd title={schemaLabel(m.key.schema)}>{schemaLabel(m.key.schema)}</dd>
    {/if}
    {#if origin}
      <dt>{t('messages.col.origin')}</dt>
      <dd data-testid="message-origin" title={origin.value}>
        {#if masked(`headers.${origin.header}`)}<span data-testid="message-origin-masked">{t('messages.col.originMasked')}</span>
        {:else if originLink}<a href={originLink.to} use:tip={originLink.why} data-testid="message-origin-link">{origin.value} ↗</a>
        {:else}{origin.value}{/if}
      </dd>
    {/if}
    {#if m.meta?.producer_id !== undefined}
      <dt>{t('mread.detail.producer')}</dt>
      <dd data-testid="meta-producer">{t('mread.detail.epoch', { id: m.meta.producer_id, epoch: m.meta.producer_epoch ?? 0 })}</dd>
    {/if}
    {#if m.meta?.leader_epoch !== undefined}
      <dt>{t('messages.detail.leader')}</dt>
      <dd data-testid="meta-leader">{m.meta.leader_epoch}</dd>
    {/if}
    <dt>{t('mread.list.size')}</dt>
    <dd data-testid="message-size">{m.size === undefined ? '—' : bytes(m.size)}</dd>
    <dd class="sizes" data-testid="meta-sizes">{sizes}</dd>
    <dt>{t('mread.detail.headers')}</dt>
    <dd>{headers.length ? num(headers.length) : t('mread.detail.none')}</dd>
  </dl>
  {#if headers.length}
    <ul class="heads" data-testid="message-headers">
      {#each headers as [k, v] (k)}
        {@const b = masked(`headers.${k}`) ? undefined : binaryHeader(m, k)}
        {@const rule = masked(`headers.${k}`)}
        <li>
          <b>{k}</b>
          {#if b}
            <span data-testid={`header-bytes-${k}`}><code>{headerShown(k, b)}</code> <span class="muted">{t('messages.detail.notText')} · {bytes(b.length)}</span></span>
            <span class="views" role="group" aria-label={t('messages.detail.notText')}>
              {#each ['hex', 'text', 'base64'] as const as view (view)}
                <button type="button" class="link" aria-pressed={(headerView[k] ?? 'hex') === view} onclick={() => (headerView[k] = view)} data-testid={`header-${k}-${view}`}>{t(`messages.detail.hv.${view}` as Key)}</button>
              {/each}
            </span>
          {:else}
            <span data-testid={rule ? 'masked-field' : undefined}>{#if rule}<svg width="13" height="13" aria-hidden="true" use:tip={t('mread.list.maskedBy', { rule: rule.rule, category: rule.category })}><DrawPicto name="lock" x={0} y={0} size={13} /></svg> {/if}{v}</span>
          {/if}
          <span class="views">
            {#if v && !rule}
              <button type="button" class="link" onclick={() => add(blockFrom('header', k, v, 'eq'))} data-testid={`pick-h:${k}`}>{t('mread.detail.filterOn')}</button>
              <button type="button" class="link" onclick={() => add(blockFrom('header', k, v, 'ne'))} data-testid={`pick-ne-h:${k}`}>{t('mread.detail.exclude')}</button>
            {/if}
            {#if !bytesOff}<a class="link" href={rawHref('header', k)} download data-testid={`raw-download-header-${k}`}>{t('messages.detail.rawHeader')}</a>{/if}
          </span>
        </li>
      {/each}
    </ul>
  {/if}

  {#if bytesOpen && !bytesOff}
    <section use:reveal>
      {#key idOf(m)}<Bytes {m} />{/key}
      <p class="acts">
        {#if !m.value_null}<a href={rawHref('value')} download data-testid="raw-download">{t('messages.detail.raw')}</a>{/if}
        {#if !m.key_null}<a href={rawHref('key')} download data-testid="raw-download-key">{t('messages.detail.rawKey')}</a>{/if}
      </p>
    </section>
  {/if}

  <div class="gestures">
  {#if copying}
    <p class="acts menu">
      <button type="button" class="link" onclick={() => copy('all')} data-testid="copy-message">{t('messages.detail.copyAll')}</button>
      <button type="button" class="link" disabled={noValue} use:tip={noValue ? t(m.value_null ? 'messages.detail.rawNone' : 'messages.detail.copyValueOff') : ''} onclick={() => copy('value')} data-testid="copy-value-only">{t('mread.detail.copy')}</button>
    </p>
  {/if}
  <p class="acts">
    <button type="button" class="link" aria-expanded={copying} onclick={() => (copying = !copying)} data-testid="copy-menu">{t('messages.copy')} ▾</button>
    <button type="button" class="link" disabled={linkOff} use:tip={linkOff ? t('messages.detail.linkOff') : ''} onclick={() => copy('link')} data-testid="copy-link">{t('mread.detail.link')}</button>
    <button type="button" class="link" onclick={() => readAround(m.partition, m.offset)}>{t('mread.detail.around')}</button>
    <button type="button" class="link" aria-expanded={bytesOpen} disabled={bytesOff} use:tip={bytesOff ? t('messages.detail.rawOff') : ''} onclick={toggleBytes}>{t('mread.detail.bytes')}</button>
    {#if produces}
      {#if copiable(m)}
        <a class="link" href={href(`/c/${enc(cluster)}/messages`, { topic, mode: 'produce', copy: `${m.partition}-${m.offset}` })} data-testid="message-produce-like">{t('mread.detail.produceLike')}</a>
      {:else}
        <button type="button" class="link" disabled use:tip={t('mread.detail.produceOff')} data-testid="message-produce-like">{t('mread.detail.produceLike')}</button>
      {/if}
    {/if}
  </p>
  </div>
  {#if linkOff}<p class="muted" data-testid="link-off">{t('messages.detail.linkOff')}</p>{/if}
  {#if copied === 'all'}
    <p class="muted" role="status" data-testid="copied-message">{t('messages.detail.copiedAll', { headers: num(headers.length), size: bytes(m.value.size) })}</p>
  {:else if copied}<p class="muted" role="status">{t('mread.detail.copied')}</p>{/if}
</div>

<style>
  .detail {
    font-size: var(--t2);
  }
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  h4 span,
  .muted {
    color: var(--muted);
    font-weight: 400;
  }
  h4 span {
    font-size: var(--t2);
  }
  input {
    width: 100%;
    margin-bottom: var(--s2);
  }
  .fields {
    overflow: hidden;
    margin: 0 0 var(--s3);
    padding: 0;
    list-style: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .fields li + li {
    border-top: 1px solid var(--border);
  }
  .fields li.on {
    background: var(--accent-soft);
  }
  .field {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    width: 100%;
    margin: 0;
    padding: var(--s1) var(--s2);
    border: 0;
    background: none;
    color: var(--text);
    font-family: inherit;
    font-size: var(--t2);
    text-align: left;
    cursor: pointer;
  }
  .field:disabled {
    cursor: default;
  }
  .name {
    flex: none;
    max-width: 60%;
    overflow: hidden;
    color: var(--muted);
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .field b {
    min-width: 0;
    overflow: hidden;
    font-weight: 600;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .field b svg,
  dd svg {
    vertical-align: -2px;
  }
  .absent,
  .broken {
    color: var(--warn-ink);
  }
  .picks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: 0;
    padding: 0 var(--s2) var(--s2);
  }
  pre {
    max-height: 40vh;
    overflow: auto;
    margin: 0 0 var(--s3);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--t1);
  }
  .heads {
    margin: 0 0 var(--s3);
    padding: 0;
    list-style: none;
  }
  .heads li {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-bottom: var(--s2);
    overflow-wrap: anywhere;
  }
  .views {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .link[aria-pressed='true'] {
    text-decoration: underline;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0 0 var(--s3);
  }
  dt {
    max-width: 12ch;
    color: var(--muted);
  }
  dd {
    margin: 0;
    overflow: hidden;
    text-align: right;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  /* Across both columns: in the narrow one it took five lines and pushed « Taille » under the gestures. */
  dd.sizes {
    grid-column: 1 / -1;
    color: var(--muted);
    white-space: normal;
  }
  mark {
    background: color-mix(in srgb, var(--warn) 35%, transparent);
    color: inherit;
  }
  mark.cur {
    outline: 1px solid var(--accent);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
  }
  /* The gestures stay at the bottom of the place where the message scrolls. */
  .gestures {
    position: sticky;
    bottom: 0;
    padding-top: var(--s2);
    background: var(--bg);
  }
  section {
    margin-bottom: var(--s3);
    scroll-margin-bottom: 5rem;
  }
  .gestures .acts {
    margin: 0;
  }
  .gestures .acts.menu {
    flex-direction: column;
    align-items: flex-start;
    padding: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .link {
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 600;
    cursor: pointer;
  }
  .link:disabled {
    color: var(--muted);
    font-weight: 400;
    cursor: default;
  }
</style>
