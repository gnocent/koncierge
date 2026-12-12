<script lang="ts">
  // The table view of one reading: a line a message, the columns drawn from the fields of the decoded values (the
  // server lists them, the most frequent first). The fields of one object form a group that folds into one column;
  // a table that would pass FOLD_ABOVE columns opens with every group folded, and the person hides what she does
  // not need. All of it is text: a message is untrusted content. Nothing here reads again.
  import type { MaskedField, Message, TableCell, TableColumn } from '../lib/api';
  import { bytes, dateTime, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { oneLine } from '../lib/json';
  import { tip } from '../lib/tip';
  import { undecodedWords } from '../lib/undecoded';
  import Icon from './Icon.svelte';

  let {
    items,
    columns,
    cut = false,
    pivot,
  }: {
    items: Message[];
    columns: TableColumn[];
    /** The server left columns out: it keeps 200. */
    cut?: boolean;
    /** The offset the reading is about (the position of a group): its line is marked. */
    pivot?: number;
  } = $props();

  /** Past this many columns every group starts folded, and showing them all asks first. */
  const FOLD_ABOVE = 40;
  /** The columns every line has: partition, offset, date, key. */
  const FIXED = 4;

  // --- what the columns are: single fields, and the groups of the fields of one object --------------------
  interface Unit {
    /** The path of a field, or `name.` of a group. */
    id: string;
    group: boolean;
    paths: string[];
  }
  const units = $derived.by(() => {
    const top = (p: string) => p.slice(0, p.indexOf('.'));
    const sizes = new Map<string, number>();
    for (const c of columns) if (c.path.includes('.')) sizes.set(top(c.path), (sizes.get(top(c.path)) ?? 0) + 1);
    const out: Unit[] = [];
    const at = new Map<string, Unit>();
    for (const { path } of columns) {
      const name = path.includes('.') ? top(path) : '';
      if (!name || (sizes.get(name) ?? 0) < 2) {
        out.push({ id: path, group: false, paths: [path] });
        continue;
      }
      let u = at.get(name);
      if (!u) {
        u = { id: `${name}.`, group: true, paths: [] };
        at.set(name, u);
        out.push(u);
      }
      u.paths.push(path);
    }
    return out;
  });
  const wide = $derived(columns.length > FOLD_ABOVE);

  // What the person did: the columns she hid, and the groups she opened or folded against the default.
  let hidden = $state<Set<string>>(new Set());
  let flipped = $state<Set<string>>(new Set());
  let confirming = $state(false);
  const folded = (u: Unit) => u.group && wide !== flipped.has(u.id);

  function toggle(set: Set<string>, id: string): Set<string> {
    const next = new Set(set);
    if (!next.delete(id)) next.add(id);
    return next;
  }

  // The columns of the table, left to right: a folded group is one, an unfolded one gives its fields.
  interface Col {
    id: string;
    unit: Unit;
    /** The path of a field, or the name of a folded group. */
    label: string;
    path?: string;
    /** The first field of an unfolded group carries the button that folds it. */
    foldable?: boolean;
  }
  const cols = $derived.by(() => {
    const out: Col[] = [];
    for (const u of units) {
      if (hidden.has(u.id)) continue;
      if (folded(u)) out.push({ id: u.id, unit: u, label: `${u.id}*` });
      else u.paths.forEach((p, i) => out.push({ id: p, unit: u, label: p, path: p, foldable: u.group && i === 0 }));
    }
    return out;
  });
  const hiddenPaths = $derived(units.filter((u) => hidden.has(u.id)).flatMap((u) => (u.group ? [`${u.id}*`] : u.paths)));
  const anyFolded = $derived(units.some(folded));
  const everything = $derived(hidden.size > 0 || anyFolded);
  // A column of the text of the value, for a topic whose messages have no fields.
  const plain = $derived(columns.length === 0);
  const shown = $derived(FIXED + (plain ? 1 : cols.length));
  const total = $derived(FIXED + (plain ? 1 : columns.length));

  function showAll() {
    hidden = new Set();
    flipped = wide ? new Set(units.filter((u) => u.group).map((u) => u.id)) : new Set();
    confirming = false;
  }

  // --- what a cell says -----------------------------------------------------------------------------------
  const marked = (m: Message) => new Map((m.masked ?? []).map((f) => [f.path, f]));
  const hit = (marks: Map<string, MaskedField>, path: string) => marks.get(`value.${path}`) ?? marks.get('value');
  const tipOf = (f: MaskedField) => t('masking.tip', { method: f.method, rule: f.rule, category: f.category });
  const count = (m: Message, u: Unit) => u.paths.filter((p) => m.cells && p in m.cells).length;
  const cellText = (c: TableCell) => (c.kind === 'null' ? 'null' : (c.text ?? ''));
  /** A value that has no fields to draw: why, in a word. */
  function said(m: Message): { text: string; warn?: boolean; masked?: boolean; tip?: string } {
    const v = m.value;
    if (v.reason === 'undecodable') return { text: t('masking.undecodedAny'), masked: true };
    if (v.truncated) return { text: t('table.cut', { size: bytes(v.size) }), warn: true };
    if (v.undecoded) return { text: t('messages.undecoded', { reason: undecodedWords(v) }), warn: true, tip: v.undecoded };
    if (!v.format) return { text: t('messages.none') };
    if (v.format === 'binary') return { text: t('messages.binaryShort') };
    return { text: oneLine(v.text) };
  }
</script>

<div class="bar small" data-testid="table-columns-bar">
  <span class="muted" data-testid="table-columns-count">{t('table.columns', { n: shown, m: total })}</span>
  {#if !plain}<span class="muted">{t('table.columnsFrom')}</span>{/if}
  <span class="spacer"></span>
  {#if !plain && everything}
    {#if confirming}
      <span class="ask" data-testid="table-show-all-ask">{t('table.showAllAsk', { n: columns.length })}</span>
      <button onclick={showAll} data-testid="table-show-all-yes">{t('table.showAllYes')}</button>
      <button onclick={() => (confirming = false)}>{t('table.showAllNo')}</button>
    {:else}
      <button onclick={() => (wide ? (confirming = true) : showAll())} data-testid="table-show-all">{t('table.showAll')}</button>
    {/if}
  {/if}
</div>
{#if !plain && units.length > 1}
  <div class="toggles" role="group" aria-label={t('table.groups')} data-testid="table-toggles">
    {#each units as u (u.id)}
      <button class="tg" aria-pressed={!hidden.has(u.id)} onclick={() => (hidden = toggle(hidden, u.id))} data-testid={`table-toggle-${u.id}`}>
        {u.group ? `${u.id}*` : u.id}
        {#if u.group}<span class="tag">{u.paths.length} · {t(folded(u) ? 'table.folded' : 'table.unfolded')}</span>{/if}
      </button>
    {/each}
  </div>
{/if}

<div class="scroll">
  <table class="data dense" aria-label={t('messages.title')} data-testid="messages-table">
    <thead>
      <tr class="grp">
        <th colspan={FIXED}>{t('table.message')}</th>
        {#if plain}<th></th>{:else if cols.length}<th colspan={cols.length} class="val">{t('table.value')}</th>{/if}
      </tr>
      <tr>
        <th class="num">{t('messages.partition')}</th>
        <th class="num">{t('messages.offset')}</th>
        <th>{t('messages.date')}</th>
        <th>{t('messages.key')}</th>
        {#if plain}
          <th>{t('table.text')}</th>
        {:else}
          {#each cols as c (c.id)}
            <th class="field" data-col={c.id}>
              {#if folded(c.unit)}
                <button class="fold" onclick={() => (flipped = toggle(flipped, c.unit.id))} aria-expanded="false" aria-label={t('table.unfold', { group: c.label })} data-testid={`table-unfold-${c.unit.id}`}><Icon name="chevron" size={11} /> {c.label}</button>
              {:else if c.foldable}
                <button class="fold" onclick={() => (flipped = toggle(flipped, c.unit.id))} aria-expanded="true" aria-label={t('table.fold', { group: `${c.unit.id}*` })} data-testid={`table-fold-${c.unit.id}`}><span class="down"><Icon name="chevron" size={11} /></span> {c.label}</button>
              {:else}{c.label}{/if}
            </th>
          {/each}
        {/if}
      </tr>
    </thead>
    <tbody>
      {#each items as m (`${m.partition}:${m.offset}`)}
        {@const marks = marked(m)}
        {@const key = marks.get('key')}
        <tr class:pivot={m.offset === pivot} data-testid={`trow-${m.offset}`}>
          <td class="num">{m.partition}</td>
          <td class="num">{num(m.offset)}</td>
          <td class="date">{dateTime(m.timestamp, true)}</td>
          <td class="mono">
            {#if key}<span class="mk" use:tip={tipOf(key)} data-testid="masked-field">{m.key.text}</span>
            {:else if m.key.text}{m.key.text}{:else}<span class="abs">{t('table.noKey')}</span>{/if}
          </td>
          {#if m.cells && !plain}
            {#each cols as c (c.id)}
              {#if folded(c.unit)}
                {@const n = count(m, c.unit)}
                <td class={n ? 'sum' : 'abs'} data-col={c.id}>{#if n}{'{…} '}<b>{n}</b> {n === 1 ? t('table.field') : t('table.fields')}{:else}—{/if}</td>
              {:else}
                {@const cell = c.path ? m.cells[c.path] : undefined}
                {@const mk = c.path ? hit(marks, c.path) : undefined}
                {#if !cell}
                  <td class="abs" data-col={c.id}>—</td>
                {:else if cell.kind === 'array'}
                  <td class="sum" data-col={c.id}><b>{cell.count ?? 0}</b> {(cell.count ?? 0) === 1 ? t('table.item') : t('table.items')}</td>
                {:else if mk}
                  <td class={cell.kind === 'number' ? 'num mono' : 'mono'} data-col={c.id}><span class="mk" use:tip={tipOf(mk)} data-testid="masked-field">{cellText(cell)}</span></td>
                {:else}
                  <td class={cell.kind === 'number' ? 'num mono' : cell.kind === 'null' ? 'abs' : 'mono'} data-col={c.id} title={cell.truncated ? t('table.cellCut') : undefined}>{cellText(cell)}{cell.truncated ? '…' : ''}</td>
                {/if}
              {/if}
            {/each}
          {:else if plain || cols.length}
            {@const why = said(m)}
            <td colspan={plain ? 1 : cols.length} class="ws" class:warn={why.warn} use:tip={why.tip} data-testid="table-text">
              {#if why.masked}<span class="mk">{why.text}</span>{:else}{#if why.warn}<Icon name="info" size={13} /> {/if}{why.text}{/if}
            </td>
          {/if}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
{#if cut}<p class="muted small cap" data-testid="table-cut">{t('table.columnsCut', { n: columns.length })}</p>{/if}
{#if hiddenPaths.length}<p class="muted small cap" data-testid="table-hidden">{t('table.hidden')} <span class="mono">{hiddenPaths.join(', ')}</span></p>{/if}
{#if anyFolded}<p class="muted small cap">{tn('table.foldedNote', units.filter(folded).length)}</p>{/if}

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
  .bar button {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .ask {
    color: var(--warn-ink);
  }
  .toggles {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-bottom: var(--s2);
    max-height: 7rem;
    overflow-y: auto;
  }
  .tg {
    display: inline-flex;
    align-items: baseline;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: 999px;
    font-weight: 400;
    font-size: var(--t1);
    line-height: normal;
    font-family: var(--mono);
  }
  .tg[aria-pressed='false'] {
    color: var(--muted);
    text-decoration: line-through;
  }
  .tag {
    font-weight: 400;
    font-size: var(--t1);
    line-height: normal;
    font-family: var(--font);
    color: var(--muted);
  }
  /* The table scrolls inside its box: the page never does. */
  .scroll {
    max-width: 100%;
    overflow-x: auto;
  }
  table {
    width: max-content;
    min-width: 100%;
    font-size: var(--t1);
  }
  th,
  td {
    padding: 0 var(--s2);
    white-space: nowrap;
  }
  tr.grp th {
    font-size: var(--t1);
    border-bottom: 1px solid var(--tile-border);
  }
  tr.grp th.val {
    border-left: 1px solid var(--border);
  }
  th.field {
    font-family: var(--mono);
    font-weight: 500;
  }
  .mono {
    font-family: var(--mono);
    font-size: var(--t1);
  }
  .date {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  td.abs,
  .abs {
    color: var(--muted);
  }
  td.sum {
    color: var(--muted);
  }
  td.ws {
    white-space: normal;
    word-break: break-word;
    min-width: 14rem;
    max-width: 48rem;
  }
  td.ws.warn {
    color: var(--warn-ink);
  }
  /* The line of the position: a bar and a tint, which the dark theme keeps (not the colour alone). */
  tr.pivot td {
    background: color-mix(in srgb, var(--warn) 11%, transparent);
  }
  tr.pivot td:first-child {
    box-shadow: inset 3px 0 0 var(--warn);
  }
  .fold {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1);
    border: 0;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
    color: inherit;
    cursor: pointer;
  }
  .fold .down {
    display: inline-flex;
    transform: rotate(90deg);
  }
  .cap {
    margin: var(--s1) 0 0;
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
</style>
