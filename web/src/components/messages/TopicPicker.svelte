<script lang="ts">
  // The choice of the topic of Données › Messages: a field that suggests from the first letter, and under it, always shown while no
  // topic is chosen, the blocks of the recent topics, of those that write the most and of the families. A suggestion or a block
  // chooses (`onchoose`); « Lire » does what Enter does. Nothing here reads a message: the choice goes to the address.
  import { untrack } from 'svelte';
  import { api, type Family, type TopicRow } from '../../lib/api';
  import { num, rate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { periodColumns } from '../../lib/period';
  import { packets } from '../../lib/topics/series';
  import { tip } from '../../lib/tip';
  import CurveIcon from '../CurveIcon.svelte';
  import Spark from '../Spark.svelte';

  let { cluster, recent, chosen = '', onchoose }: { cluster: string; recent: string[]; chosen?: string; onchoose: (name: string) => void } = $props();

  const SHOWN = 8;
  const BLOCKS = 4;
  const NAME_MAX = 26;
  const LIST = 'messages-topic-list';
  type Line = { name: string; family?: string; rate?: number };
  type Series = { from: number; step: number; cells: (number | null)[] };

  let search = $state('');
  let family = $state('');
  let sel = $state(0);
  // With a topic chosen the blocks and the suggestions give way to one line; « changer », or a key typed in the field, brings them back.
  let open = $state(false);
  const shown = $derived(!chosen || open);
  // The answer for one typing (`key`): an answer of an older typing is not the one to read (Enter, « Lire »), whatever is still drawn.
  let found = $state.raw<{ items: Line[]; total: number; key: string; got: number } | null>(null);
  let top = $state.raw<Line[]>([]);
  let kept = $state.raw<Line[]>([]);
  let fams = $state.raw<{ items: Family[]; total: number }>({ items: [], total: 0 });
  let series = $state.raw(new Map<string, Series>());

  const q = $derived(search.trim());
  const key = $derived(`${cluster}\u0000${q}\u0000${family}`);
  const line = (r: TopicRow): Line => ({ name: r.name, family: r.family, rate: r.rate });
  const cut = (n: string) => (n.length > NAME_MAX ? `${n.slice(0, NAME_MAX - 1)}…` : n);

  // The suggestions: from the first letter, or from a family; 250 ms after the last key, the older answer aborted. When more than a page
  // contains the typing, the topic of that exact name is asked for by itself and put first, so that Enter reads what was typed.
  $effect(() => {
    const [c, text, fam, k] = [cluster, q, family, key];
    if (!text && !fam) {
      found = null;
      return;
    }
    if (untrack(() => found && !found.key.startsWith(`${c}\u0000`))) found = null;
    const ctrl = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const r = await api.topics(c, { q: text || undefined, family: fam || undefined, limit: SHOWN, offset: 0 }, ctrl.signal);
        let items = (r.items ?? []).map(line);
        if (ctrl.signal.aborted) return;
        if (text && !fam && r.total > items.length && !items.some((x) => x.name === text)) {
          const one = await api.topic(c, text, undefined, ctrl.signal).catch(() => null);
          if (ctrl.signal.aborted) return;
          if (one) items = [one.summary ? { ...line(one.summary), name: text } : { name: text }, ...items];
        }
        found = { items, total: r.total, key: k, got: (r.items ?? []).length };
        const at = items.findIndex((x) => x.name === text);
        sel = at >= 0 ? at : 0;
      } catch {
        if (!ctrl.signal.aborted) found = null;
      }
    }, text ? 250 : 0);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  });

  // The blocks, asked for only while the panel is shown, and once by cluster: those that write the most and the families (the busiest first).
  let blocksOf = '';
  $effect(() => {
    const [c, on] = [cluster, shown];
    if (!on || blocksOf === c) return;
    blocksOf = c;
    top = [];
    fams = { items: [], total: 0 };
    const ctrl = new AbortController();
    untrack(() => {
      api
        .topics(c, { sort: 'rate', desc: true, limit: BLOCKS, offset: 0 }, ctrl.signal)
        .then((r) => !ctrl.signal.aborted && (top = (r.items ?? []).map(line)))
        .catch(() => {});
      api
        .families(c, { limit: SHOWN, offset: 0 }, ctrl.signal)
        .then((r) => !ctrl.signal.aborted && (fams = { items: r.items ?? [], total: r.total }))
        .catch(() => {});
    });
    return () => {
      ctrl.abort();
      if (blocksOf === c && !top.length && !fams.items.length) blocksOf = '';
    };
  });

  // The recent ones (one search by name each, choice 19), asked for only while the panel is shown and only for the names not known yet;
  // the blocks are drawn once, when all are answered.
  const known = new Map<string, Line>();
  let knownOf = '';
  $effect(() => {
    const [c, names, on] = [cluster, recent.slice(0, BLOCKS), shown];
    if (!on) return;
    if (knownOf !== c) {
      known.clear();
      knownOf = c;
    }
    const ctrl = new AbortController();
    const draw = () => (kept = names.map((name) => known.get(name) ?? { name }));
    untrack(() => {
      draw();
      const todo = names.filter((name) => !known.has(name));
      if (!todo.length) return;
      Promise.all(
        todo.map((name) =>
          api
            .topics(c, { q: name, limit: SHOWN, offset: 0 }, ctrl.signal)
            .then((r) => {
              const row = (r.items ?? []).find((x) => x.name === name);
              if (row) known.set(name, line(row));
            })
            .catch(() => {}),
        ),
      ).then(() => !ctrl.signal.aborted && draw());
    });
    return () => ctrl.abort();
  });

  // The micro-curves of what is on screen: one `grid` call for the names not drawn yet (at most 16 at a time), none while the panel is hidden.
  const visible = $derived(shown ? [...new Set([...kept, ...top, ...(found?.items ?? [])].map((l) => l.name))] : []);
  let seriesOf = '';
  $effect(() => {
    const [c, all] = [cluster, visible];
    if (seriesOf !== c) {
      seriesOf = c;
      series = new Map();
    }
    const names = all.filter((n) => !untrack(() => series.has(n)));
    if (!names.length) return;
    const ctrl = new AbortController();
    const { cols, step } = periodColumns('6h');
    const to = Date.now();
    Promise.all(packets(names).map((keys) => api.grid(c, 'topic_end', { keys }, to - cols * step * 1000, to, cols, undefined, ctrl.signal).catch(() => null))).then((grids) => {
      if (ctrl.signal.aborted) return;
      const m = new Map(series);
      for (const g of grids) for (const r of g?.rows ?? []) m.set(r.key, { from: g!.from, step: g!.step, cells: r.cells });
      series = m;
    });
    return () => ctrl.abort();
  });

  const famRows = $derived(fams.items);
  const suggestions = $derived(found?.items ?? []);
  const fresh = $derived(found?.key === key);
  const none = $derived(!!found && found.total === 0);
  const seeFamily = $derived(q ? fams.items.find((f) => f.name.toLowerCase().includes(q.toLowerCase()))?.name : undefined);
  // The name typed in full is the first choice, the arrows move from it.
  const target = $derived(fresh ? suggestions[sel] : undefined);
  const count = $derived(
    !found ? '' : none ? (family ? t('tpick.noneTitleFam', { f: family, q }) : t('tpick.noneTitle', { q })) : found.total > suggestions.length ? t('tpick.firstOf', { shown: suggestions.length, n: num(found.total) }) : family ? tn('tpick.topicsFam', found.total, { f: family }) : tn('tpick.topics', found.total),
  );

  // « 8 suivants »: the next page of the same search (by the offset of the listing, the exact name put first is not part of it).
  let paging = $state(false);
  async function next() {
    const f = found;
    if (!f || f.key !== key || paging) return;
    paging = true;
    const [c, text, fam, k] = [cluster, q, family, key];
    try {
      const r = await api.topics(c, { q: text || undefined, family: fam || undefined, limit: SHOWN, offset: f.got });
      if (found !== f || key !== k) return;
      const have = new Set(f.items.map((x) => x.name));
      const more = (r.items ?? []).filter((x) => !have.has(x.name)).map(line);
      found = { ...f, items: [...f.items, ...more], got: f.got + (r.items ?? []).length, total: r.total };
    } catch {
      // the button stays: a second click asks again
    } finally {
      paging = false;
    }
  }

  function parts(name: string): { text: string; hit: boolean }[] {
    const i = q ? name.toLowerCase().indexOf(q.toLowerCase()) : -1;
    if (i < 0) return [{ text: name, hit: false }];
    return [
      { text: name.slice(0, i), hit: false },
      { text: name.slice(i, i + q.length), hit: true },
      { text: name.slice(i + q.length), hit: false },
    ];
  }
  function choose(l: Line) {
    if (l.rate !== undefined) known.set(l.name, l);
    search = '';
    family = '';
    open = false;
    onchoose(l.name);
  }
  const read = () => target && choose(target);
  function keys(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      if (!suggestions.length) return;
      e.preventDefault();
      sel = (sel + (e.key === 'ArrowDown' ? 1 : -1) + suggestions.length) % suggestions.length;
    } else if (e.key === 'Enter') {
      e.preventDefault();
      read();
    } else if (e.key === 'Escape') search = '';
  }
</script>

{#snippet fact(l: Line)}
  <span class="muted t1">{l.family ?? '—'} · {l.rate === undefined ? '—' : t('tpick.rate', { r: rate(l.rate) })}</span>
{/snippet}

{#snippet block(l: Line, name: string)}
  {@const s = series.get(l.name)}
  <button type="button" class="bloc" use:tip={l.name} data-testid={`messages-topic-${name}`} onclick={() => choose(l)}>
    <span class="row"><b>{cut(l.name)}</b>{#if s}<Spark cells={s.cells} from={s.from} step={s.step} w={36} h={14} testid="messages-topic-spark" />{/if}</span>
    {@render fact(l)}
  </button>
{/snippet}

{#snippet label()}
  <label class="lbl" for="messages-topic-input">{t('tpick.label')}</label>
{/snippet}

<div class="picker" class:done={!shown}>
  {@render label()}
  <div class="field">
    <input
      id="messages-topic-input"
      type="search"
      role="combobox"
      aria-expanded={shown && !!found && !none}
      aria-controls={LIST}
      aria-autocomplete="list"
      aria-activedescendant={shown && target ? `${LIST}-${sel}` : undefined}
      bind:value={search}
      oninput={() => (open = true)}
      onkeydown={keys}
      autocomplete="off"
      placeholder={t('tpick.placeholder')}
      aria-label={t('tpick.label')}
      data-testid="messages-topic-search"
    />
    <button type="button" class="read" disabled={!target} title={target ? undefined : t('tpick.readWhy')} onclick={read} data-testid="messages-topic-read">{t('tpick.read')}</button>
  </div>

  <span class="sr" role="status" aria-live="polite">{shown ? count : ''}</span>

  {#if !shown}
    <div class="chosen">
      <CurveIcon name="cylinder" size={16} testid="messages-topic-icon" /><b class="mono" title={chosen} data-testid="messages-topic-chosen">{chosen}</b>
      <button type="button" class="btn" onclick={() => (open = true)} data-testid="messages-topic-change">{t('tpick.change')}</button>
    </div>
  {:else}
    <div class="panel-pick" data-testid="messages-topic-panel">
      {#if kept.length}
        <section data-testid="messages-topic">
          <h3><CurveIcon name="hourglass" size={14} testid="messages-topic-icon" /> {t('tpick.recent')}</h3>
          <div class="blocs">{#each kept as l (l.name)}{@render block(l, l.name)}{/each}</div>
        </section>
      {/if}
      {#if top.length}
        <section>
          <h3><CurveIcon name="messages" size={14} testid="messages-topic-icon" /> {t('tpick.top')}</h3>
          <div class="blocs">{#each top as l (l.name)}{@render block(l, `top-${l.name}`)}{/each}</div>
        </section>
      {/if}
      {#if famRows.length}
        <section>
          <h3>
            <CurveIcon name="folder" size={14} testid="messages-topic-icon" />
            {t('tpick.families')}
            {#if family}<button type="button" class="token" title={t('tpick.dropFamily', { f: family })} onclick={() => (family = '')} data-testid="messages-topic-family-drop">{family} ✕</button>{/if}
          </h3>
          <div class="fams">
            {#each famRows as f (f.name)}
              <button type="button" class="fam" class:on={f.name === family} aria-pressed={f.name === family} onclick={() => (family = f.name === family ? '' : f.name)} data-testid={`messages-topic-family-${f.name}`}>
                <CurveIcon name="folder" size={16} testid="messages-topic-icon" /><b>{f.name}</b><span class="muted t1">{tn('tpick.topics', f.topics)}</span>
              </button>
            {/each}
            {#if fams.total > fams.items.length}<span class="muted t1 more">{t('tpick.moreFamilies', { n: num(fams.total - fams.items.length) })}</span>{/if}
          </div>
        </section>
      {/if}
    </div>

  {#if found}
    <div class="found" data-testid="messages-topic-found">
      {#if none}
        <div class="empty" data-testid="messages-topic-none">
          <CurveIcon name="magnifier" size={32} testid="messages-topic-icon" />
          <b>{family ? t('tpick.noneTitleFam', { f: family, q }) : t('tpick.noneTitle', { q })}</b>
          <span>{t('tpick.noneHint')}</span>
          <span class="acts">
            <button type="button" class="btn" onclick={() => ((search = ''), (family = ''))} data-testid="messages-topic-clear">{t('tpick.clear')}</button>
            {#if seeFamily}<button type="button" class="btn" onclick={() => ((family = seeFamily))} data-testid="messages-topic-none-family">{t('tpick.seeFamily', { f: seeFamily })}</button>{/if}
          </span>
        </div>
      {:else}
        <div class="count t1">
          <span class="cnt"><CurveIcon name="magnifier" size={14} testid="messages-topic-icon" />{count}</span>
          <span class="keys muted">{t('tpick.keys')}</span>
        </div>
        <div role="listbox" id={LIST} aria-label={t('tpick.label')} class="list">
        {#each suggestions as l, i (l.name)}
          {@const s = series.get(l.name)}
          <button type="button" role="option" id={`${LIST}-${i}`} aria-selected={i === sel} tabindex="-1" class="sug" class:sel={i === sel} title={l.name} onclick={() => choose(l)} onmouseenter={() => (sel = i)} data-testid={`messages-topic-found-${l.name}`}>
            <CurveIcon name="cylinder" size={16} testid="messages-topic-icon" />
            <span class="nom mono">{#each parts(l.name) as p}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}</span>
            <span class="token">{l.family ?? '—'}</span>
            <span class="num">{l.rate === undefined ? '—' : t('tpick.rate', { r: rate(l.rate) })}</span>
            {#if s}<Spark cells={s.cells} from={s.from} step={s.step} w={56} h={16} testid="messages-topic-spark" />{:else}<span></span>{/if}
          </button>
        {/each}
        </div>
        {#if found.total > found.got}
          <div class="t1 muted rest" data-testid="messages-topic-rest">
            <span>{t('tpick.rest', { n: num(found.total - found.got), p: SHOWN })}</span>
            <button type="button" class="btn" disabled={paging || !fresh} onclick={next} data-testid="messages-topic-next">{t('tpick.next', { p: SHOWN })}</button>
          </div>
        {/if}
      {/if}
    </div>
  {/if}
  {/if}
</div>

<style>
  .picker {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .picker.done {
    grid-template-columns: auto auto minmax(0, 1fr);
    align-items: center;
    column-gap: var(--s3);
  }
  .picker.done .chosen {
    grid-column: 2;
    grid-row: 1;
  }
  .picker.done .field {
    grid-column: 3;
    grid-row: 1;
  }
  @media (max-width: 700px) {
    .picker.done {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .picker.done .chosen {
      grid-column: 1 / -1;
      grid-row: 2;
    }
    .picker.done .field {
      grid-column: 2;
    }
  }
  .cnt {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .rest {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
    flex-wrap: wrap;
    padding: var(--s2) var(--s3);
  }
  .list {
    display: grid;
    gap: var(--s1);
  }
  .lbl {
    font-size: var(--t1);
    color: var(--muted);
  }
  .field {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .field input {
    flex: 1;
    min-width: 0;
    min-height: 40px;
    padding: 0 var(--s3);
    font-size: var(--t2);
    color: var(--text);
  }
  .chosen {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .chosen b {
    overflow-wrap: anywhere;
  }
  .read {
    min-height: 40px;
    padding: 0 var(--s4);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: var(--accent);
    color: var(--accent-ink, #fff);
    font-weight: 600;
  }
  .read:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
  .panel-pick {
    display: grid;
    gap: var(--s4);
    padding: var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
  }
  h3 {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .blocs {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr));
    gap: var(--s2);
  }
  .bloc,
  .fam,
  .sug {
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    text-align: left;
    min-width: 0;
  }
  .bloc {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
  }
  .bloc:hover,
  .fam:hover {
    border-color: var(--accent);
    background: var(--row-hover);
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
  }
  .row b {
    font-size: var(--t2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fams {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr));
    gap: var(--s2);
  }
  .fam {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .fam b {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .fam span {
    margin-left: auto;
    flex: none;
    white-space: nowrap;
  }
  .fam.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .more {
    grid-column: 1 / -1;
  }
  .token {
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--muted);
    background: var(--surface);
    justify-self: start;
  }
  .found {
    display: grid;
    gap: var(--s1);
    border-top: 1px solid var(--border);
    padding-top: var(--s3);
  }
  .count {
    display: flex;
    justify-content: space-between;
    gap: var(--s3);
    flex-wrap: wrap;
    font-weight: 600;
    color: var(--muted);
  }
  .sug {
    display: grid;
    grid-template-columns: 20px minmax(0, 1fr) minmax(0, 110px) 100px 64px;
    gap: var(--s3);
    align-items: center;
    padding: var(--s2) var(--s3);
    width: 100%;
    border-color: transparent;
  }
  .sug.sel,
  .sug:hover {
    background: var(--accent-soft);
  }
  .nom {
    overflow-wrap: anywhere;
    line-height: 1.3;
    font-size: var(--t2);
  }
  .num {
    text-align: right;
    font-size: var(--t1);
    color: var(--muted);
  }
  mark {
    background: color-mix(in srgb, var(--accent) 28%, transparent);
    color: inherit;
  }
  .empty {
    display: grid;
    justify-items: start;
    gap: var(--s2);
    padding: var(--s3);
  }
  .acts {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  @media (max-width: 700px) {
    .sug {
      grid-template-columns: 20px minmax(0, 1fr) 64px;
    }
    .sug .token,
    .sug .num {
      display: none;
    }
  }
</style>
