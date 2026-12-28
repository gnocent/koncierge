<script module lang="ts">
  import type { Draft } from '../../../lib/produce';
  import type { Values } from './fields';
  import type { Needs } from './paste';

  /** A message of the form: `values` are what is typed in the lines of a schema, `value` the JSON they write. */
  /** `asText`: its value does not fit the lines and is typed as a text; `needs`: what the message it was copied from was encoded with. */
  export type Typed = Draft & { values: Values; spread?: boolean; asText?: boolean; needs?: Needs };
  export const blank = (id: number): Typed => ({ id, key: '', value: '', headers: '', values: {}, open: true });
</script>

<script lang="ts">
  // The messages as typed: one card, the key, then the value (the lines of its schema, or a text), then the headers. A cause stands under
  // what is refused. A tick means that the server has checked what is shown (`checked`), never that anything left.
  import type { Snippet } from 'svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import { bytes, num } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { MAX_MESSAGES, fault, typedBytes, type Side } from '../../../lib/produce';
  import { jsonOf, type Field } from './fields';
  import { keptAsText } from './paste';

  let {
    drafts = $bindable(),
    current = $bindable(0),
    fields,
    value,
    key,
    causes = {},
    checked = false,
    busy = false,
    bar,
    onpaste,
    onanchor,
    dropped = 0,
    ondrop,
  }: {
    drafts: Typed[];
    current?: number;
    /** Null: the value is written as a text. */
    fields: Field[] | null;
    value: Side;
    key: Side;
    /** By message, then by path: `key`, `value`, `headers`, the path of a field, or `''` for the whole message. */
    causes?: Record<number, Record<string, string>>;
    checked?: boolean;
    busy?: boolean;
    /** What stands at the left of the buttons: the steps. */
    bar?: Snippet;
    onpaste?: () => void;
    /** From the top of this component: the middle of the line of the key, where the way to the partition starts, and the top of the card. */
    onanchor?: (y: number, top: number) => void;
    /** The messages refused, which `ondrop` removes while others are left. */
    dropped?: number;
    ondrop?: () => void;
  } = $props();

  /** Beyond this many messages, one square each instead of a box. */
  const TABS = 5;

  const at = $derived(Math.min(current, drafts.length - 1));
  const d = $derived(drafts[at]);
  const many = $derived(drafts.length > 1);
  const full = $derived(drafts.length >= MAX_MESSAGES);

  const touched = (m: Typed) => !!(m.key || m.value || m.headers);
  // What can be told before any preview; an untouched message is not at fault yet.
  function local(m: Typed): Record<string, string> {
    const f = touched(m) ? fault(m, value, key) : null;
    if (!f) return {};
    if (f.code === 'headers') return { headers: t('produce.fault.headers') };
    if (f.code === 'empty') return { '': t('produce.fault.empty') };
    if (f.code === 'key_json') return { key: t('produce.fault.key_json', { detail: f.detail }) };
    // The lines of a schema write their own JSON: the server says what they lack.
    if (fields && !m.asText) return {};
    return { value: f.detail ? t('produce.fault.value_json', { detail: f.detail }) : t('produce.fault.value_empty') };
  }
  const all = $derived(drafts.map((m, i) => ({ ...local(m), ...causes[i] })));
  const refusals = $derived(all.map((c) => Object.keys(c).length));
  const why = $derived(all[at] ?? {});
  const lines = $derived(d.asText ? null : fields);
  const kept = $derived(fields && d.asText ? keptAsText(fields, d.value) : null);

  const nextId = () => Math.max(0, ...drafts.map((m) => m.id)) + 1;
  function add() {
    if (full) return;
    drafts = [...drafts, blank(nextId())];
    current = drafts.length - 1;
  }
  function duplicate() {
    if (full) return;
    const copy = { ...d, id: nextId(), values: { ...d.values } };
    drafts = [...drafts.slice(0, at + 1), copy, ...drafts.slice(at + 1)];
    current = at + 1;
  }
  function remove() {
    if (!many) return;
    drafts = drafts.filter((_, i) => i !== at);
    current = Math.max(0, Math.min(at, drafts.length - 1));
  }

  const patch = (p: Partial<Typed>) => (drafts = drafts.map((m, i) => (i === at ? { ...m, ...p } : m)));
  function type(f: Field, typed: string | null | undefined) {
    const values = { ...d.values, [f.path]: typed };
    patch({ values, value: jsonOf(fields ?? [], values) });
  }

  const typeName = (f: Field) => {
    const name = f.type === 'string' ? t('mprod.type.text') : f.type.startsWith('timestamp') ? 'date' : f.type;
    return f.nullable ? t('mprod.type.orEmpty', { type: name }) : name;
  };
  const hint = (f: Field) =>
    d.values[f.path] === null ? 'null' : f.fallback !== undefined ? t('mprod.form.default', { v: f.fallback }) : t(`mprod.hint.${f.kind === 'integer' || f.kind === 'number' || f.kind === 'boolean' || f.kind === 'json' ? f.kind : 'text'}` as Key);
  const filled = (f: Field) => d.values[f.path] !== undefined && d.values[f.path] !== '';

  let root = $state<HTMLElement>();
  let height = $state(0);
  let scrolled = $state(0);
  $effect(() => {
    void [height, scrolled, drafts.length, at];
    const keyLine = root?.querySelector('[data-testid="produce-line-key"]');
    if (!root || !keyLine) return;
    const line = keyLine.getBoundingClientRect();
    const from = root.getBoundingClientRect().top;
    onanchor?.(line.top + line.height / 2 - from, (root.querySelector('[data-testid="produce-card"]')?.getBoundingClientRect().top ?? from) - from);
  });
</script>

{#snippet mark(bad: boolean, ok: boolean)}
  <svg class="mark" class:bad class:ok={!bad && ok} viewBox="-10 -10 20 20" width="20" height="20" aria-hidden="true">
    {#if bad}<circle r="9" /><path d="M-3.5-3.5l7 7m0-7l-7 7" />{:else if ok}<circle r="9" /><path d="M-4 0l3 3.5 5.5-6.5" />{/if}
  </svg>
{/snippet}

{#snippet line(path: string, name: string, kind: string, ok: boolean, box: Snippet, depth: number, long = false)}
  <div class="line" class:long class:refused={!!why[path]} data-testid={`produce-line-${path}`}>
    <span class={`name d${Math.min(depth, 3)}`} title={name}>{name}</span>
    <span class="type" title={kind}>{kind}</span>
    {@render box()}
    {@render mark(!!why[path], checked && ok)}
    {#if why[path]}<span class="cause" data-testid={`produce-cause-${path}`}>{why[path]}</span>{/if}
  </div>
{/snippet}

<div class="form" bind:this={root} bind:clientHeight={height}>
  <div class="bar">
    {@render bar?.()}
    <span class="gap"></span>
    {#if ondrop && many && dropped && dropped < drafts.length}<button type="button" onclick={ondrop} disabled={busy} data-testid="produce-drop-refused">{tn('mprod.form.dropRefused', dropped)}</button>{/if}
    <button type="button" onclick={add} disabled={full || busy} title={full ? tn('mprod.form.full', MAX_MESSAGES) : undefined} data-testid="produce-add">{t('mprod.form.add')}</button>
    <button type="button" onclick={duplicate} disabled={full || busy} data-testid="produce-duplicate">{t('mprod.form.duplicate')}</button>
    {#if many}<button type="button" onclick={remove} disabled={busy} data-testid="produce-remove">{t('mprod.form.remove')}</button>{/if}
    {#if onpaste}<button type="button" onclick={onpaste} disabled={busy} data-testid="produce-paste">{t('mprod.form.paste')}</button>{/if}
  </div>

  {#if many}
    <div class="pick" class:squares={drafts.length > TABS} data-testid="produce-tabs">
      {#each drafts as m, i (m.id)}
        {@const n = refusals[i]}
        <button type="button" class="tab" class:on={i === at} class:refused={n > 0} aria-pressed={i === at} title={t('mprod.form.message', { n: i + 1 })} onclick={() => (current = i)} data-testid={`produce-msg-${i}`}>
          {#if drafts.length <= TABS}
            <span><b>{t('mprod.form.message', { n: i + 1 })}</b><small>{n ? tn('mprod.form.refusals', n, { n: num(n) }) : m.key || '–'}</small></span>
            {@render mark(n > 0, checked)}
          {:else if n}×{/if}
        </button>
      {/each}
    </div>
  {/if}

  <fieldset class="card" disabled={busy} onscroll={(e) => (scrolled = e.currentTarget.scrollTop)} data-testid="produce-card">
    <header>
      <CurveIcon name="messages" size={22} />
      <b>{t('mprod.form.message', { n: at + 1 })}</b>
      <span data-testid="produce-size">{touched(d) ? bytes(typedBytes(d)) : t('mprod.top.size')}</span>
    </header>
    {#if why['']}<p class="whole" data-testid="produce-cause">{why['']}</p>{/if}

    {#snippet keyBox()}
      <input type="text" autocomplete="off" spellcheck="false" aria-label={t('messages.key')} placeholder={t('mprod.hint.key')} value={d.key} oninput={(e) => patch({ key: e.currentTarget.value })} data-testid="produce-key" />
    {/snippet}
    {@render line('key', t('messages.key'), key.format === 'text' ? t('mprod.type.text') : 'JSON', !!d.key, keyBox, 0)}

    {#if lines}
      {#each lines as f (f.path)}
        {#if f.kind === 'group'}
          <div class={`group d${Math.min(f.depth, 3)}`} class:refused={!!why[f.path]}>
            <b>{f.name}</b>
            {#if why[f.path]}<span class="cause">{why[f.path]}</span>{/if}
          </div>
        {:else}
          {#snippet box()}
            <span class="box">
              <input type="text" autocomplete="off" spellcheck="false" aria-label={f.path} list={f.options || f.kind === 'boolean' ? `produce-list-${f.path}` : undefined} placeholder={hint(f)} value={d.values[f.path] ?? ''} oninput={(e) => type(f, e.currentTarget.value === '' ? undefined : e.currentTarget.value)} aria-invalid={!!why[f.path]} data-testid={`produce-field-${f.path}`} />
              {#if f.nullable}<button type="button" class="null" aria-pressed={d.values[f.path] === null} title={t('mprod.form.null')} onclick={() => type(f, d.values[f.path] === null ? undefined : null)} data-testid={`produce-null-${f.path}`}>null</button>{/if}
              {#if f.options || f.kind === 'boolean'}<datalist id={`produce-list-${f.path}`}>{#each f.options ?? ['true', 'false'] as o (o)}<option value={o}></option>{/each}</datalist>{/if}
            </span>
          {/snippet}
          {@render line(f.path, f.name, typeName(f), filled(f) || d.values[f.path] === null, box, f.depth)}
        {/if}
      {/each}
    {:else}
      {#snippet text()}
        <textarea rows="6" spellcheck="false" aria-label={t('messages.value')} value={d.value} oninput={(e) => patch({ value: e.currentTarget.value })} aria-invalid={!!why.value} data-testid="produce-value"></textarea>
      {/snippet}
      {@render line('value', t('messages.value'), value.format === 'text' ? t('mprod.type.text') : 'JSON', !!d.value, text, 0, true)}
      {#if kept}<p class="kept" data-testid="produce-astext">{kept.kind === 'json' ? t('mprod.asText.json') : t(`mprod.asText.${kept.kind}`, { paths: kept.paths.join(', ') })}</p>{/if}
    {/if}

    {#snippet headers()}
      <textarea rows={Math.max(1, d.headers.split('\n').length)} spellcheck="false" aria-label={t('mprod.form.headers')} placeholder={t('mprod.hint.headers')} value={d.headers} oninput={(e) => patch({ headers: e.currentTarget.value })} aria-invalid={!!why.headers} data-testid="produce-headers"></textarea>
    {/snippet}
    {@render line('headers', t('mprod.form.headers'), '', !!d.headers, headers, 0, true)}
  </fieldset>
</div>

<style>
  .form {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    min-height: 0;
    height: 100%;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .gap {
    margin-left: auto;
  }
  button {
    min-height: 32px;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
  }
  button:disabled {
    opacity: 0.45;
  }
  .pick {
    display: flex;
    gap: var(--s2);
  }
  .pick.squares {
    display: grid;
    grid-template-columns: repeat(20, minmax(0, 1fr));
    gap: var(--s1);
  }
  .tab {
    display: flex;
    flex: 1;
    align-items: center;
    justify-content: space-between;
    min-width: 0;
    min-height: 44px;
    text-align: left;
  }
  .tab span {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .tab b,
  .tab small {
    font-size: var(--t1);
    display: block;
  }
  .tab small {
    color: var(--muted);
  }
  .squares .tab {
    justify-content: center;
    min-height: 20px;
    padding: 0;
    background: color-mix(in srgb, var(--series-1) 26%, var(--surface));
    border-color: var(--series-1);
  }
  .tab.refused {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
    color: var(--bad-ink);
  }
  .tab.refused small {
    color: var(--bad-ink);
  }
  .tab.on {
    border: 2px solid var(--accent);
  }
  .card {
    flex: 1;
    min-width: 0;
    min-height: 0;
    margin: 0;
    padding: 0 0 var(--s1);
    overflow: auto;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    font-size: var(--t3);
  }
  header span:last-child {
    margin-left: auto;
    color: var(--muted);
    font-size: var(--t2);
  }
  .kept {
    margin: 0;
    padding: var(--s1) var(--s3);
    color: var(--warn-ink);
    font-size: var(--t2);
  }
  .whole {
    margin: 0;
    padding: 0 var(--s3) var(--s2);
    color: var(--bad-ink);
    font-size: var(--t2);
  }
  .line {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1.9fr) 20px;
    align-items: center;
    column-gap: var(--s2);
    margin: 0 var(--s1);
    padding: var(--s1) var(--s2);
    border-top: 1px solid var(--border);
    font-size: var(--t2);
  }
  .line.refused,
  .group.refused {
    border: 1.5px solid var(--bad);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .name,
  .type {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .name {
    font-weight: 600;
  }
  .name.d1,
  .group.d1 b {
    padding-left: var(--s3);
  }
  .name.d2,
  .group.d2 b {
    padding-left: var(--s4);
  }
  .name.d3,
  .group.d3 b {
    padding-left: var(--s4);
  }
  .type {
    color: var(--muted);
    text-align: right;
  }
  .box {
    display: flex;
    gap: var(--s1);
    min-width: 0;
  }
  input,
  textarea {
    width: 100%;
    min-width: 0;
    min-height: 28px;
    font-size: var(--t2);
  }
  textarea {
    resize: vertical;
    font-family: var(--mono, monospace);
  }
  [aria-invalid='true'] {
    border-color: var(--bad);
  }
  .null {
    min-height: 28px;
    color: var(--muted);
  }
  .null[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
  }
  .long textarea {
    grid-row: 2;
    grid-column: 1 / -1;
  }
  .long .type {
    grid-column: 2 / 4;
  }
  .long .mark {
    grid-row: 1;
    grid-column: 4;
  }
  .long .cause {
    grid-column: 1 / -1;
  }
  .cause {
    grid-column: 3 / -1;
    color: var(--bad-ink);
  }
  .group {
    display: flex;
    gap: var(--s3);
    margin: 0 var(--s1);
    padding: var(--s1) var(--s2);
    border-top: 1px solid var(--border);
    font-size: var(--t2);
  }
  .mark circle {
    fill: var(--surface);
    stroke-width: 1.4;
  }
  .mark path {
    fill: none;
    stroke-width: 2;
    stroke-linecap: round;
  }
  .mark.ok {
    stroke: var(--ok);
  }
  .mark.ok circle {
    fill: color-mix(in srgb, var(--ok) 14%, var(--surface));
  }
  .mark.bad {
    stroke: var(--bad);
  }
  @media (max-width: 600px) {
    .type {
      display: none;
    }
    .line {
      grid-template-columns: minmax(0, 1fr) minmax(0, 2fr) 20px;
    }
    .cause {
      grid-column: 1 / -1;
    }
  }
</style>
