<script lang="ts">
  import { otherPartition } from './back';
  // The panel of « under which condition »: what is known of the messages on the left, the line being written on the right. It writes the
  // address as soon as a line can be read; nothing is read before « Lire ».
  import { untrack } from 'svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { MessagePage, ReadEstimate } from '../../../lib/api/messages';
  import { num } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { fault, faultSaid, fromParams, LIMITS, OPS, reop, takesValue, UNITS, type Block, type Blocks, type On, type Params, type Unit } from '../../../lib/messages/where';
  import { router } from '../../../lib/router.svelte';
  import { recalled } from '../../../lib/messages/recall';
  import { session } from '../../../lib/session.svelte';
  import { add, aim, chipsOf, drop, groupsOf, GROUPED, opWord, patchOf, put, saysSame, short, targetWord, type Chip, type Group, type Sel } from './where';

  let { cluster, topic, params, page, estimate, partitions, anyMasked, hiddenFields = [], onfault }: {
    cluster: string;
    topic: string;
    params: Params;
    page: MessagePage | null;
    estimate: ReadEstimate | null;
    partitions: number | undefined;
    /** The last reading hid something: the filter sees the masked values. */
    anyMasked: boolean;
    /** The fields of the value that a rule hides from this account: a condition on one of them is told so, found or not. */
    hiddenFields?: string[];
    /** A value of the wrong kind stops « Lire »: why, or nothing. */
    onfault?: (why: string) => void;
  } = $props();

  // A finer condition is made outside: the export of the reading opens, or it is said how to get one.
  let cold = $state(false);
  function goCold() {
    const box = document.querySelector<HTMLDetailsElement>('[data-testid="messages-export"]');
    cold = !box;
    if (!box) return;
    box.open = true;
    box.querySelector('summary')?.focus();
  }

  /** The messages the server judges at most in one reading. */
  const JUDGED = 200_000;

  let blocks = $state.raw<Blocks>(untrack(() => fromParams(params)));
  let sel = $state.raw<Sel>({ group: 'and', i: 0 });
  // The address changed from elsewhere (« Filtrer sur », « Tout retirer » of the sentence): the form takes it.
  $effect(() => {
    const p = params;
    untrack(() => {
      if (!saysSame(blocks, p)) blocks = fromParams(p);
    });
  });
  const line = $derived(blocks[sel.group][sel.i] as Block | undefined);
  const shown = $derived<Block>(line ?? { on: 'key', op: 'eq', name: '', value: '', unit: 'KiB' });

  function write(next: Blocks, at: Sel = sel) {
    blocks = next;
    sel = at;
    router.set(patchOf(next), false);
  }
  function target(on: On, name = '') {
    const r = aim(blocks, sel, on, name);
    write(r.blocks, r.sel);
  }
  function edit(change: (b: Block) => Block) {
    const r = line ? { blocks, sel } : aim(blocks, sel, 'key');
    write(put(r.blocks, r.sel, change(r.blocks[r.sel.group][r.sel.i])), r.sel);
  }
  // The up and down arrows go through the filters read before on this topic; all the way down, what was being written comes back.
  let past = -1;
  let draft: Blocks | undefined;
  function recall(e: KeyboardEvent) {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
    const list = recalled(session.info?.user ?? '', cluster, topic);
    const next = past + (e.key === 'ArrowUp' ? 1 : -1);
    if (next >= list.length || next < -1) return;
    e.preventDefault();
    if (past === -1) draft = blocks;
    past = next;
    write(next === -1 ? draft! : fromParams(list[next]), { group: 'and', i: 0 });
  }
  const more = (g: Group) => {
    const r = add(blocks, g);
    write(r.blocks, r.sel);
  };

  let search = $state('');
  let prefix = $state('');
  const chips = $derived(chipsOf(page));
  const found = $derived(search.trim() ? chips.filter((c) => c.name.toLowerCase().includes(search.trim().toLowerCase())) : chips);
  const groups = $derived(chips.length > GROUPED && !search.trim() ? groupsOf(chips) : null);
  const open = $derived(groups ? (groups.find(([g]) => g === prefix) ?? groups[0]) : null);
  const listed = $derived(open ? open[1] : found);
  // A field that the last reading did not bring is the one looked for when it is rare: what is typed is a path one can take.
  const typed = $derived(chips.length && search.trim() && !chips.some((c) => c.name === search.trim()) ? search.trim() : '');
  const unreadable = $derived((page?.items ?? []).filter((m) => m.value.reason === 'undecodable').length);
  const lines = $derived((['and', 'or'] as const).flatMap((group) => blocks[group].map((b, i) => ({ b, group, i }))));
  const aimed = $derived(lines.find((l) => l.b.on === 'field' && hiddenFields.includes(l.b.name))?.b.name);
  const wrong = $derived(line && (line.value || line.name) ? fault(line) : undefined);
  // A line being typed is left out of the address; one that holds a value of the wrong kind would be read without it.
  const stops = $derived(lines.flatMap(({ b }) => {
    const f = fault(b);
    return f && f !== 'name' && f !== 'value' ? [faultSaid(b)] : [];
  })[0] ?? '');
  $effect(() => {
    const why = stops;
    untrack(() => onfault?.(why));
    return () => untrack(() => onfault?.(''));
  });
  // Said while the reading goes to every partition: once one is chosen, there is nothing left to offer.
  const goesTo = $derived(router.query.get('partition') && router.query.get('partition') !== 'all' ? undefined : estimate?.key_partition);
  const otherLib = $derived(otherPartition(goesTo, estimate?.key_partition_crc32));
  const only = (p: number) => router.set({ partition: p, wait: 1, cursor: null }, false);
</script>

<DrawDefs />
{#snippet lock()}<svg width="14" height="14" aria-hidden="true"><DrawPicto name="lock" x={0} y={0} size={14} /></svg>{/snippet}
{#snippet chip(label: string, on: boolean, act: () => void, testid: string, c?: Chip, note?: string | number)}
  <button type="button" class="chip" aria-pressed={on} onclick={act} data-testid={testid}>
    {#if c?.masked}{@render lock()}{/if}<b>{label}</b>
    {#if c?.top !== undefined}<small>{c.top}</small>{/if}
    {#if c?.partial}<small class="warn">{t('mread.where.of', { n: num(c.partial.n), total: num(c.partial.of) })}</small>{/if}
    {#if note !== undefined}<small class="warn">{note}</small>{/if}
  </button>
{/snippet}

<div class="where">
  <div class="head">
    <label class="find"><svg width="15" height="15" aria-hidden="true"><DrawPicto name="magnifier" x={0} y={0} size={15} /></svg><input autocomplete="off" bind:value={search} placeholder={t('mread.where.search')} aria-label={t('mread.where.search')} data-testid="messages-where-search" /></label>
    {#if chips.length}<span class="muted">{t('mread.where.seen')}</span>{/if}
  </div>
  <div class="two">
    <div class="known">
      <p><b>{t('mread.where.message')}</b></p>
      <div class="chips">
        {@render chip(t('mread.where.on.key'), shown.on === 'key', () => target('key'), 'messages-where-on-key')}
        {@render chip(t('mread.where.whole'), shown.on === 'value', () => target('value'), 'messages-where-on-value')}
        {@render chip(t('mread.where.header'), shown.on === 'header', () => target('header'), 'messages-where-on-header')}
        {@render chip(t('mread.where.size'), shown.on === 'message' && shown.op !== 'undecodable', () => target('message'), 'messages-where-on-message')}
        {@render chip(t('mread.where.unreadable'), shown.on === 'message' && shown.op === 'undecodable', () => (target('message'), edit((b) => reop(b, 'undecodable'))), 'messages-where-on-unreadable', undefined, unreadable || undefined)}
        {#if !chips.length}{@render chip(t('mread.where.on.field'), shown.on === 'field', () => target('field'), 'messages-where-on-field')}{/if}
      </div>
      {#if chips.length}
        <p><b>{chips.length > GROUPED ? tn('mread.where.fieldsN', chips.length, { n: num(chips.length) }) : t('mread.where.fields')}</b> <span class="muted">{t(groups ? 'mread.where.byPrefix' : 'mread.where.common')}</span></p>
        {#if groups}
          <div class="chips">{#each groups as [g, list] (g)}{@render chip(g, open?.[0] === g, () => (prefix = g), `messages-where-group-${g}`, undefined, list.length)}{/each}</div>
        {/if}
        <div class="chips fields" data-testid="messages-where-fields">
          {#each listed as c (c.name)}{@render chip(c.name, shown.on === 'field' && shown.name === c.name, () => target('field', c.name), `messages-where-field-${c.name}`, c)}{/each}
          {#if typed}{@render chip(typed, shown.on === 'field' && shown.name === typed, () => target('field', typed), 'messages-where-typed', undefined, t('mread.where.typed'))}{/if}
        </div>
      {/if}
      {#if aimed}<p class="lockline" data-testid="masking-field-note">{@render lock()}<span><b>{aimed}</b>&nbsp;: {t('masking.fieldNote')}</span></p>
      {:else if anyMasked}<p class="lockline" data-testid="masking-where-note">{@render lock()}<span>{t('masking.filterNote')}</span></p>{/if}
    </div>

    <div class="cond" data-testid="messages-where-line">
      {#if lines.length > 1}
        <ul>
          {#each lines as l (`${l.group}-${l.i}`)}
            <li>
              <button type="button" class="pick" aria-pressed={l.group === sel.group && l.i === sel.i} onclick={() => (sel = { group: l.group, i: l.i })}>{l.group === 'or' ? t('mread.where.or') : l.i ? t('mread.where.and') : t('mread.where.where')} {short(l.b)}</button>
              <button type="button" class="pick x" aria-label={t('messages.fb.remove')} onclick={() => write(drop(blocks, l), { group: 'and', i: 0 })}>×</button>
            </li>
          {/each}
        </ul>
      {/if}
      <p class="on"><b>{t(sel.group === 'or' && line ? 'mread.where.or' : 'mread.where.where')}</b><span class="target">{targetWord(shown)}</span></p>
      {#if shown.on === 'header' || (shown.on === 'field' && !chips.length)}
        <input autocomplete="off" value={shown.name} title={shown.name} placeholder={t('mread.where.name')} aria-label={t('mread.where.name')} oninput={(e) => edit((b) => ({ ...b, name: e.currentTarget.value }))} data-testid="messages-where-name" />
      {/if}
      <div class="chips" role="group" aria-label={t('messages.fb.op')}>
        {#each OPS[shown.on] as op (op)}
          <button type="button" class="chip" aria-pressed={shown.op === op} onclick={() => edit((b) => reop(b, op))} data-testid={`messages-where-op-${op}`}>{opWord(op)}</button>
        {/each}
      </div>
      {#if takesValue(shown.op)}
        <div class="value">
          <input autocomplete="off" value={shown.value} title={shown.value} placeholder={t('mread.where.value')} aria-label={t('mread.where.value')} oninput={(e) => edit((b) => ({ ...b, value: e.currentTarget.value }))} onkeydown={recall} data-testid="messages-where-value" />
          {#if shown.op === 'size_ge'}
            {#each Object.keys(UNITS) as u (u)}<button type="button" class="chip" aria-pressed={shown.unit === u} onclick={() => edit((b) => ({ ...b, unit: u as Unit }))}>{t(`messages.fb.unit.${u}` as Key)}</button>{/each}
          {/if}
        </div>
      {/if}
      {#if wrong}<p class="bad" role="alert" data-testid="messages-where-fault">{faultSaid(shown)}</p>{/if}
      {#if goesTo !== undefined}
        <div class="tell" data-testid="messages-where-key">
          <svg width="22" height="22" aria-hidden="true"><DrawPicto name="cible" x={0} y={0} size={22} /></svg>
          {#if otherLib === undefined}
            <p><b>{t('mread.where.goesTo', { p: goesTo })}</b><small>{t('mread.where.javaClient', { n: num(partitions ?? 0) })}</small><small data-testid="messages-keypart-reserve">{t('messages.keypart.reserve')}</small></p>
          {:else}
            <p><b data-testid="messages-keypart-two">{t('messages.keypart.two', { java: goesTo, lib: otherLib })}</b><small data-testid="messages-keypart-reserve">{t('messages.keypart.reserve')}</small></p>
          {/if}
          <button type="button" class="chip" onclick={() => only(goesTo)} data-testid="messages-where-key-only">{t('mread.where.readOnly', { p: goesTo })}</button>
          {#if otherLib !== undefined}<button type="button" class="chip" onclick={() => only(otherLib)} data-testid="messages-keypart-go-lib">{t('mread.where.readOnly', { p: otherLib })}</button>{/if}
        </div>
      {:else if lines.length}
        <div class="tell"><p><b>{t('mread.where.readAll')}</b><small>{tn('mread.where.noFilter', JUDGED, { n: num(JUDGED) })}</small></p></div>
      {/if}
      <p class="acts">
        <button type="button" class="chip" disabled={!lines.length || blocks.and.length >= LIMITS.and} onclick={() => more('and')} data-testid="messages-where-and">+ {t('mread.where.and')}</button>
        <button type="button" class="chip" disabled={blocks.or.length >= LIMITS.or} onclick={() => more('or')} data-testid="messages-where-or">+ {t('mread.where.or')}</button>
        {#if blocks.and.length > 1}<small data-testid="messages-where-count">{t('messages.fb.count', { n: num(blocks.and.length), max: LIMITS.and })}</small>{/if}
        {#if blocks.or.length > 1}<small data-testid="messages-where-or-count">{t('mread.where.or')}&nbsp;: {t('messages.fb.count', { n: num(blocks.or.length), max: LIMITS.or })}</small>{/if}
        <button type="button" class="chip last" disabled={!lines.length} onclick={() => write({ and: [], or: [] }, { group: 'and', i: 0 })} data-testid="messages-where-clear">{t('mread.where.clear')}</button>
      </p>
      <p class="cold">{t('messages.fb.cold')} <button type="button" class="chip" onclick={goCold} data-testid="messages-fb-cold">{t('messages.fb.coldGo')}</button></p>
      {#if cold}<p class="cold" role="status" data-testid="messages-fb-cold-note">{t('messages.fb.coldNote')}</p>{/if}
    </div>
  </div>
</div>

<style>
  .where {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
  }
  p,
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .head,
  .value,
  .acts,
  .on,
  li,
  .lockline {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .cold {
    color: var(--muted);
    font-size: var(--t1);
  }
  .find {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .find input {
    border: 0;
    background: none;
    width: 18rem;
  }
  .two {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--s3);
  }
  .known {
    flex: 1 1 26rem;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .fields {
    max-height: 190px;
    overflow: auto;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-height: 30px;
    padding: 0 var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
  }
  .chip[aria-pressed='true'],
  .pick[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  small {
    color: var(--muted);
    font-size: var(--t2);
    font-weight: 400;
  }
  small.warn {
    color: var(--warn-ink);
  }
  .cond {
    flex: 1 1 20rem;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
  }
  .pick {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
  }
  .target,
  .pick {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .target {
    padding: var(--s1) var(--s3);
    border: 2px solid var(--accent);
    border-radius: var(--r2);
    font-weight: 600;
  }
  .cond > input,
  .value input {
    flex: 1;
    min-width: 0;
  }
  .bad {
    color: var(--bad-ink);
  }
  .tell {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
  }
  .tell b,
  .tell small {
    display: block;
  }
  .last {
    margin-left: auto;
  }
</style>
