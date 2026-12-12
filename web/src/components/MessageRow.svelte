<script lang="ts">
  // One message: a line, and unfolded its key, value, headers and sizes. All of
  // it is shown as text: a message is untrusted content.
  import type { MaskedField, Message } from '../lib/api';
  import { bytes, dateTime, num, utc } from '../lib/format';
  import { t } from '../lib/i18n';
  import { markedTokens, oneLine } from '../lib/json';
  import { ageOf, columns, gridOf, originOf } from '../lib/messages/columns.svelte';
  import { tip } from '../lib/tip';
  import Icon from './Icon.svelte';
  import MessageDetail from './messages/MessageDetail.svelte';

  let { message: m, next, open, ontoggle, withPartition = false, heads = [], originLink, readAt, latest, hit = false, current = false, cluster = '', topic = '', rawOff = false, selected = false, onpick }: { message: Message; next?: string; open: boolean; ontoggle: () => void; /** When the page was read: the ages are counted from it. */ readAt?: number; /** The highest version of each subject seen in the reading: a lower one is an old schema. */ latest?: Map<string, number>; /** The search in the page holds this message, and this one is where it stands. */ hit?: boolean; current?: boolean; /** Where it is read from, for the copy and the bytes. */ cluster?: string; topic?: string; rawOff?: boolean; /** The line is in the selection that « Exporter » takes; none of the callbacks means no selection (the other views). */ selected?: boolean; onpick?: (on: boolean) => void; /** A reading of every partition: the line says which one the message is of. */ withPartition?: boolean; /** The headers that the person took as columns. */ heads?: string[]; /** Where the name of an origin leads, when it is a group that reads the topic or a team. */ originLink?: (who: string) => { href: string; why: string } | undefined } = $props();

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
  // The marks of the line: what the masking hid in the value, what could not be read, a schema that a later version of the reading replaces.
  const maskedValue = $derived((m.masked ?? []).some((f) => f.path === 'value' || f.path.startsWith('value.')));
  const unreadable = $derived(!!m.value.undecoded || !!m.invalid_json);
  const oldSchema = $derived(!!m.value.schema?.subject && m.value.schema.version !== undefined && m.value.schema.version < (latest?.get(m.value.schema.subject) ?? 0));
  // A key cut in the middle keeps its two ends and says its length; the unfolded message has it whole.
  const KEY_MAX = 40;
  const keyChars = $derived([...m.key.text]);
  const keyCut = $derived(keyChars.length > KEY_MAX);
  const keyShort = $derived(keyCut ? `${keyChars.slice(0, 24).join('')}…${keyChars.slice(-12).join('')}` : m.key.text);
  // The origin and the headers taken as columns: a header that the masking hid shows the mask alone, with no link.
  const hidden = (name: string) => marks.has(`headers.${name}`);
  const origin = $derived(originOf(m.headers));
  const originLinked = $derived(origin && !hidden(origin.header) ? originLink?.(origin.value) : undefined);
  // The column of the origin in the grid of the line (1-based): the link sits there, above the empty cell of the button.
  const originCol = $derived(2 + (withPartition ? 1 : 0) + (columns.date ? 1 : 0) + (columns.age ? 1 : 0) + 1 + (columns.size ? 1 : 0) + (columns.schema ? 1 : 0));
  const tipOf = (f: MaskedField, all = false) => t(all ? 'masking.tipWhole' : 'masking.tip', { method: f.method, rule: f.rule, category: f.category });
</script>

{#snippet mark(text: string, f: MaskedField | undefined, kind = '')}
  {#if f && kind === 'string' && text.length > 1 && text.startsWith('"') && text.endsWith('"')}<span class={kind}>"<span class="mk" use:tip={tipOf(f)} data-testid="masked-field">{text.slice(1, -1)}</span>"</span>
  {:else if f}<span class={`mk ${kind}`} use:tip={tipOf(f)} data-testid="masked-field">{text}</span>
  {:else}<span class={kind}>{text}</span>{/if}
{/snippet}
<li class="message" class:next={!!next} class:hit class:current class:open data-testid={`message-${m.offset}`} data-partition={m.partition}>
  {#if onpick}<input type="checkbox" class="pick" checked={selected} onchange={(e) => onpick(e.currentTarget.checked)} aria-label={t('messages.sel.pick', { offset: num(m.offset) })} data-testid="message-select" />{/if}
  <!-- The row is a grid of cells; the button that unfolds the line covers all of it (subgrid) and holds every cell. The link of the origin is outside the button (a link in a button is not valid), in the same row, above the empty cell that the button keeps for it. -->
  <div class="row" class:pickable={!!onpick} class:wide={withPartition} style:--cols={gridOf(withPartition, heads.length)}>
  <button class="line" aria-expanded={open} onclick={ontoggle}>
    <span class="chev" class:down={open}><Icon name="chevron" size={12} /></span>
    {#if withPartition}<span class="partition" data-testid="message-partition">{m.partition}</span>{/if}
    <span class="offset">{m.offset}</span>
    {#if columns.date}<span class="date" use:tip={utc(m.timestamp)}>{dateTime(m.timestamp, true)}</span>{/if}
    {#if columns.age}<span class="age" use:tip={utc(m.timestamp)} data-testid="message-age">{ageOf(m.timestamp, readAt)}</span>{/if}
    <span class="key" use:tip={keyCut ? t('messages.keyLong', { n: num(keyChars.length) }) : ''}>
      {#if marks.has('key')}{@render mark(m.key.text, marks.get('key'))}
      {:else if m.key_null}<span class="null" data-testid="message-key-null">∅ {t('messages.keyNull')}</span>
      {:else}{keyShort || '—'}{#if keyCut}<span class="chars" data-testid="message-key-cut"> {t('messages.keyChars', { n: num(keyChars.length) })}</span>{/if}{/if}
    </span>
    {#if columns.size}<span class="size" data-testid="message-size">{m.size ? bytes(m.size) : '—'}</span>{/if}
    {#if columns.schema}<span class="schema-id" data-testid="message-schema-id">{m.schema_id !== undefined ? `#${m.schema_id}` : ''}</span>{/if}
    {#if columns.origin}
      {#if originLinked && origin}<span class="origin slot" aria-hidden="true"></span>
      {:else}<span class="origin" data-testid="message-origin" use:tip={origin?.value ?? ''}>
        {#if !origin}—
        {:else if hidden(origin.header)}<span class="badge" data-testid="message-origin-masked">{t('messages.col.originMasked')}</span>
        {:else}{origin.value}{/if}
      </span>{/if}
    {/if}
    {#each heads as h (h)}
      <span class="hcol" data-testid="message-col-{h}" use:tip={hidden(h) ? '' : (m.headers?.[h] ?? '')}>{#if hidden(h)}<span class="badge">{t('messages.col.originMasked')}</span>{:else}{m.headers?.[h] ?? '—'}{/if}</span>
    {/each}
    <span class="value">
      {#if oldSchema}<span class="tag" data-testid="message-mark-old" use:tip={t('messages.markOldTip')}>{t('messages.markOld')}</span>{/if}
      {#if unreadable}<span class="tag bad" data-testid="message-mark-unreadable">{t('messages.markUnreadable')}</span>{/if}
      {#if maskedValue}<span class="tag masked" data-testid="message-mark-masked">{t('messages.markMasked')}</span>{/if}
      {#if undecodable}
        <span class="mk" use:tip={whole ? tipOf(whole, true) : ''}>{undecodedText}</span>
      {:else if whole}
        {@render mark(oneLine(m.value.text), whole)}
      {:else if m.value.format === 'binary'}
        {t('messages.binaryShort')}
      {:else if m.value.format === 'json' && valueMarks.size}
        {#each markedTokens(oneLine(m.value.text), valueMarks) as tk, i (i)}{@render mark(tk.text, tk.masked ? marks.get(tk.masked) : undefined, tk.kind)}{/each}
      {:else}
        {oneLine(m.value.text)}
      {/if}
    </span>
  </button>
  {#if columns.origin && originLinked && origin}
    <span class="origin linked" style:grid-column={originCol} data-testid="message-origin" use:tip={origin.value}><a href={originLinked.href} use:tip={originLinked.why} data-testid="message-origin-link">{origin.value} ↗</a></span>
  {/if}
  </div>
  {#if next}<span class="flag" data-testid="message-next">{next}</span>{/if}
  {#if open}
    <MessageDetail message={m} {cluster} {topic} {rawOff} />
  {/if}
</li>

<style>
  .message {
    position: relative;
    border-bottom: 1px solid var(--tile-border);
  }
  .message.next {
    background: color-mix(in srgb, var(--warn) 11%, transparent);
    box-shadow: inset 3px 0 0 var(--warn);
  }
  .message.hit {
    background: color-mix(in srgb, var(--accent) 7%, transparent);
  }
  .message.current {
    box-shadow: inset 3px 0 0 var(--accent);
  }
  .pick {
    position: absolute;
    left: 0.35rem;
    top: 0.3rem;
    margin: 0;
  }
  /* The button is the line: it covers the row and takes its columns (subgrid); the link of the origin is above its empty cell. */
  .row {
    display: grid;
    grid-template-columns: var(--cols);
    gap: var(--s2);
    align-items: baseline;
    width: 100%;
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .row.pickable {
    padding-left: var(--s5);
  }
  .line {
    grid-row: 1;
    grid-column: 1 / -1;
    display: grid;
    grid-template-columns: subgrid;
    gap: inherit;
    align-items: baseline;
    width: 100%;
    margin: 0;
    padding: 0;
    border: none;
    border-radius: 0;
    background: none;
    box-shadow: none;
    text-align: left;
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
    color: inherit;
    cursor: pointer;
  }
  .line:active {
    transform: none;
  }
  .row:has(.line:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .origin.linked {
    grid-row: 1;
    pointer-events: none;
  }
  .origin.linked a {
    pointer-events: auto;
  }
  .partition {
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  /* A narrow screen drops the date, which the unfolded message has: the line must not widen the page. */
  @media (max-width: 640px) {
    .row {
      grid-template-columns: 1rem 4.5rem 6rem minmax(0, 1fr) !important;
    }
    .row.wide {
      grid-template-columns: 1rem 3rem 4.5rem 6rem minmax(0, 1fr) !important;
    }
    .date,
    .age,
    .size,
    .origin,
    .hcol,
    .schema-id,
    .slot {
      display: none;
    }
  }
  .row:hover {
    background: var(--layer);
  }
  .chev {
    display: inline-flex;
    color: var(--muted);
    transition: transform var(--fast) var(--ease);
  }
  .chev.down {
    transform: rotate(90deg);
  }
  .offset {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .size,
  .schema-id,
  .age {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    color: var(--muted);
  }
  .size {
    text-align: right;
  }
  .origin,
  .hcol {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono, monospace);
  }
  .origin a {
    color: var(--accent);
  }
  .date {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .key,
  .value {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .null,
  .chars {
    color: var(--muted);
    font-family: var(--font);
    font-size: var(--t1);
  }
  .tag {
    display: inline-block;
    margin-right: var(--s1);
    padding: 0 var(--s1);
    border-radius: 999px;
    font-weight: 600;
    font-size: var(--t1);
    line-height: normal;
    font-family: var(--font);
    color: var(--warn-ink);
    box-shadow: inset 0 0 0 1px var(--warn);
  }
  .tag.bad {
    color: var(--bad-ink);
    box-shadow: inset 0 0 0 1px var(--bad);
  }
  .tag.masked {
    color: color-mix(in srgb, var(--accent) 62%, var(--text));
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 55%, var(--border-strong));
  }
  .flag {
    position: absolute;
    right: 0.5rem;
    top: 0.12rem;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--warn-ink);
    background: var(--panel);
    box-shadow: inset 0 0 0 1px var(--warn);
    pointer-events: none;
  }
  .key.key {
    color: inherit;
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
    font-weight: 400;
    font-size: var(--t1);
    line-height: normal;
    font-family: var(--font);
  }
</style>
