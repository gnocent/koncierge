<script lang="ts">
  // The choice of a topic, as a whole page while none is chosen (those read lately, the critical ones, the busiest) and as the panel of
  // the sentence (all of them as cards when they fit, else the busiest and the families). Nothing here reads a message.
  import { untrack } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Spark from '../../components/Spark.svelte';
  import { api, type Family, type TopicRow } from '../../lib/api';
  import { rate } from '../../lib/format';
  import { rateWords } from '../../lib/flow';
  import { t, tn } from '../../lib/i18n';
  import { periodColumns } from '../../lib/period';
  import { packets } from '../../lib/topics/series';
  import { byFamilies, byRate, columns, FEW, LATELY, ready, step, surfaces, type Row } from './topics';

  let { cluster, recent, chosen = '', panel = false, aside = false, onchoose, onknown }: {
    cluster: string;
    recent: string[];
    chosen?: string;
    panel?: boolean;
    /** The screen lists those read lately in its column: they are not drawn again here. */
    aside?: boolean;
    onchoose: (name: string) => void;
    /** The rows that the choice has obtained. */
    onknown?: (rows: TopicRow[]) => void;
  } = $props();

  const FOUND = 8;
  const FAMILIES = 200;
  const MAP_HEIGHT = 380;
  const CURVE = 74;
  const BAR = 92;
  const LIST = 'messages-topic-list';
  type Series = { from: number; step: number; cells: (number | null)[] };

  let search = $state('');
  let family = $state('');
  let sel = $state(0);
  let tries = $state(0);
  let width = $state(0);
  let mapWidth = $state(0);
  let failed = $state(false);
  let all = $state.raw<{ items: TopicRow[]; total: number } | null>(null);
  let critical = $state.raw<TopicRow[]>([]);
  let lately = $state.raw(new Map<string, TopicRow>());
  let families = $state.raw<Family[]>([]);
  let found = $state.raw<{ items: TopicRow[]; total: number; key: string } | null>(null);
  let series = $state.raw(new Map<string, Series>());

  // What the whole choice is drawn from: once by cluster, and again on « Réessayer ».
  $effect(() => {
    const [c, names] = [cluster, untrack(() => (aside ? [] : recent.slice(0, LATELY)))];
    void tries;
    const ctrl = new AbortController();
    failed = false;
    all = null;
    critical = [];
    lately = new Map();
    families = [];
    (async () => {
      const top = await api.topics(c, { sort: 'rate', desc: true, limit: FEW, offset: 0 }, ctrl.signal);
      const items = top.items ?? [];
      // What cannot be had beside the list is left out, the choice stays.
      const [marked, rows, fams] = await Promise.all([
        api.topics(c, { critical: true, sort: 'rate', desc: true, limit: FEW, offset: 0 }, ctrl.signal).catch(() => null),
        Promise.all(
          names.map(async (n) => items.find((r) => r.name === n) ?? (await api.topics(c, { q: n, limit: FOUND, offset: 0 }, ctrl.signal).catch(() => null))?.items?.find((r) => r.name === n)),
        ),
        byFamilies(top.total) ? api.families(c, { limit: FAMILIES, offset: 0 }, ctrl.signal).catch(() => null) : null,
      ]);
      if (ctrl.signal.aborted) return;
      lately = new Map(rows.flatMap((r) => (r ? [[r.name, r] as const] : [])));
      critical = marked?.items ?? [];
      families = fams?.items ?? [];
      all = { items, total: top.total };
      onknown?.([...items, ...critical]);
    })().catch(() => {
      if (!ctrl.signal.aborted) failed = true;
    });
    return () => ctrl.abort();
  });

  const q = $derived(search.trim());
  const key = $derived(`${cluster}\u0000${q}\u0000${family}`);
  $effect(() => {
    const [c, text, fam, k] = [cluster, q, family, key];
    if (!text && !fam) {
      found = null;
      return;
    }
    const ctrl = new AbortController();
    const timer = setTimeout(
      () => {
        api
          .topics(c, { q: text || undefined, family: fam || undefined, sort: 'rate', desc: true, limit: FOUND, offset: 0 }, ctrl.signal)
          .then((r) => {
            if (ctrl.signal.aborted) return;
            const items = r.items ?? [];
            found = { items, total: r.total, key: k };
            sel = Math.max(0, items.findIndex((x) => x.name === text));
          })
          .catch(() => {
            if (!ctrl.signal.aborted) found = null;
          });
      },
      text ? 250 : 0,
    );
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  });

  const cols = $derived(columns(width));
  const many = $derived(!!all && byFamilies(all.total));
  const offer = $derived(all && !panel ? ready(aside ? [] : recent, lately, critical, all.items, cols) : null);
  // On the page a card draws its whole day under its words; in the panel, a bar for its rate.
  const big = $derived(!panel);
  const cardW = $derived(Math.max(64, Math.floor((width - (cols - 1) * 12) / cols) - 2));
  const most = $derived(Math.max(1, ...(all?.items ?? []).map((r) => r.rate ?? 0)));
  const searching = $derived(!!q || !!family);
  const ranked = $derived(panel && !searching && !many);
  const listed = $derived<Row[]>(searching ? (found?.items ?? []) : panel && all ? byRate(all.items).slice(0, many ? FOUND : FEW) : []);
  const drawn = $derived<Row[]>(searching || !offer ? listed : [...offer.lately, ...offer.critical, ...offer.busiest]);
  const map = $derived(panel && many && !searching ? surfaces(families, mapWidth, MAP_HEIGHT) : []);

  // The day of each card: one `grid` call for the names not drawn yet.
  let seriesOf = '';
  $effect(() => {
    const [c, names] = [cluster, big || searching ? drawn.map((r) => r.name) : []];
    if (seriesOf !== c) {
      seriesOf = c;
      series = new Map();
    }
    const todo = untrack(() => names.filter((n) => !series.has(n)));
    if (!todo.length) return;
    const ctrl = new AbortController();
    const { cols: points, step: width } = periodColumns(big ? '24h' : '6h');
    const to = Date.now();
    Promise.all(packets(todo).map((keys) => api.grid(c, 'topic_end', { keys }, to - points * width * 1000, to, points, undefined, ctrl.signal).catch(() => null))).then((grids) => {
      if (ctrl.signal.aborted) return;
      const m = new Map(series);
      for (const g of grids) for (const r of g?.rows ?? []) m.set(r.key, { from: g!.from, step: g!.step, cells: r.cells });
      series = m;
    });
    return () => ctrl.abort();
  });

  function choose(name: string) {
    search = '';
    family = '';
    onchoose(name);
  }
  function keys(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      sel = step(sel, e.key === 'ArrowDown' ? 1 : -1, listed.length);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      // An answer of an older typing is not the one Enter reads.
      if (searching && found?.key === key && listed[sel]) choose(listed[sel].name);
    } else if (e.key === 'Escape' && search) {
      e.stopPropagation();
      search = '';
    }
  }
</script>

{#snippet card(r: Row, on: boolean)}
  {@const s = series.get(r.name)}
  <button type="button" class="card" class:on class:tall={big && !searching} title={r.name} onclick={() => choose(r.name)} data-testid={`messages-topic-${r.name}`}>
    <span class="head">
      <CurveIcon name="messages" size={18} testid="messages-topic-icon" />
      <span class="words">
        <b title={r.name}>{r.name}</b>
        <span><strong>{r.rate === undefined ? '—' : t('mread.topics.rate', { r: rate(r.rate) })}</strong>{#if !panel}, {tn('mread.topics.parts', r.partitions)}{/if}</span>
        {#if !panel && r.readers !== undefined}<small>{r.readers ? tn('mread.topics.readers', r.readers) : t('mread.topics.noReader')}</small>{/if}
      </span>
      {#if panel && r.rate !== undefined}<i class="rate" title={t('col.barHelp')} style:width={`${Math.max(8, Math.round(BAR * Math.sqrt(r.rate / most)))}px`}></i>{/if}
    </span>
    {#if big && s}<Spark cells={s.cells} from={s.from} step={s.step} w={cardW} h={CURVE} fade fmt={rateWords} msgBytes={r.mean_size} testid="messages-topic-spark" />{/if}
  </button>
{/snippet}

{#snippet cards(rows: Row[])}
  <div class="cards" style:--cols={cols}>
    {#each rows as r (r.name)}{@render card(r, r.name === chosen)}{/each}
  </div>
{/snippet}

<!-- What the typing or the family finds: a list the arrows walk, each with its family. -->
{#snippet suggestions()}
  <p class="muted keys">{t('mread.topics.keys')}</p>
  <div class="found" role="listbox" id={LIST} aria-label={t('mread.topics.label')} data-testid="messages-topic-found">
    {#each listed as r, i (r.name)}
      {@const s = series.get(r.name)}
      <button type="button" role="option" id={`${LIST}-${i}`} aria-selected={i === sel} tabindex="-1" class="sug" class:on={i === sel} title={r.name} onclick={() => choose(r.name)} onmouseenter={() => (sel = i)} data-testid={`messages-topic-${r.name}`}>
        <CurveIcon name="messages" size={16} testid="messages-topic-icon" />
        <b>{r.name}</b>
        <span class="token">{r.family ?? '—'}</span>
        <span>{r.rate === undefined ? '—' : t('mread.topics.rate', { r: rate(r.rate) })}</span>
        {#if s}<Spark cells={s.cells} from={s.from} step={s.step} w={56} h={16} fmt={rateWords} msgBytes={r.mean_size} testid="messages-topic-spark" />{:else}<span></span>{/if}
      </button>
    {/each}
  </div>
{/snippet}

<div class="pick" bind:clientWidth={width} data-testid="messages-topic-panel">
  <div class="top">
    <input type="search" role="combobox" aria-expanded={searching && !!found?.total} aria-controls={LIST} aria-autocomplete="list" aria-activedescendant={searching && listed[sel] ? `${LIST}-${sel}` : undefined} bind:value={search} onkeydown={keys} autocomplete="off" placeholder={t('mread.topics.search')} aria-label={t('mread.topics.label')} data-testid="messages-topic-search" />
    {#if family}<button type="button" class="token" title={t('mread.topics.dropFamily', { f: family })} onclick={() => (family = '')} data-testid="messages-topic-family-drop">{family} ✕</button>{/if}
    {#if all}<span class="muted" role="status">{tn(ranked ? 'mread.topics.ranked' : 'mread.topics.count', all.total)}{#if many && families.length}, {tn('mread.topics.families', families.length)}{/if}</span>{/if}
  </div>

  {#if failed}
    <p class="muted" data-testid="messages-topic-failed">{t('mread.topics.failed')} <button type="button" class="btn" onclick={() => tries++}>{t('mread.topics.retry')}</button></p>
  {:else if searching}
    {#if found && !found.total}
      <p class="muted" data-testid="messages-topic-none">{t('mread.topics.none', { q: q || family })} <button type="button" class="btn" onclick={() => ((search = ''), (family = ''))} data-testid="messages-topic-clear">{t('mread.topics.clear')}</button></p>
    {:else if found}
      {@render suggestions()}
      {#if found.total > listed.length}<p class="muted">{tn('mread.topics.more', found.total, { shown: listed.length })}</p>{/if}
    {/if}
  {:else if offer}
    {#if offer.lately.length}<h3>{t('mread.topics.recent')}</h3>{@render cards(offer.lately)}{/if}
    {#if offer.critical.length}<h3>{t('mread.topics.critical')}</h3>{@render cards(offer.critical)}{/if}
    {#if offer.busiest.length}<h3>{t('mread.topics.active')} <small>{t('mread.topics.dayNote')}</small></h3>{@render cards(offer.busiest)}{/if}
  {:else if panel && many}
    <div class="split">
      <div>
        <h3>{t('mread.topics.active')}</h3>
        <div class="list">{#each listed as r (r.name)}{@render card(r, r.name === chosen)}{/each}</div>
      </div>
      <div>
        <h3><small>{t('mread.topics.byFamily')}</small></h3>
        <div class="map" style:height={`${MAP_HEIGHT}px`} bind:clientWidth={mapWidth}>
          {#each map as s (s.item.name)}
            <button
              type="button"
              class="family"
              style:left={`${s.x}px`}
              style:top={`${s.y}px`}
              style:width={`${s.w}px`}
              style:height={`${s.h}px`}
              style:--shade={`${Math.round(s.shade * 100)}%`}
              title={`${s.item.name} : ${tn('mread.topics.inFamily', s.item.topics, { f: s.item.name })}, ${t('mread.topics.rate', { r: rate(s.item.rate) })}`}
              onclick={() => (family = s.item.name)}
              data-testid={`messages-topic-family-${s.item.name}`}
            >
              <b>{s.item.name}</b><small>{s.item.topics}</small>
            </button>
          {/each}
        </div>
      </div>
    </div>
  {:else if panel}
    {@render cards(listed)}
  {/if}
</div>

<style>
  .pick {
    display: grid;
    gap: var(--s3);
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s3);
  }
  input {
    width: min(360px, 100%);
    min-height: 40px;
    padding: 0 var(--s3);
    color: var(--text);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
  }
  h3 small {
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  p {
    margin: 0;
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(var(--cols), minmax(0, 1fr));
    gap: var(--s3);
  }
  .card {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: var(--s2);
    min-width: 0;
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    text-align: left;
  }
  .card:hover,
  .card.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .card.tall {
    justify-content: space-between;
    overflow: hidden;
    padding: var(--s3) 0 0;
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .tall .head {
    padding: 0 var(--s3);
  }
  .rate {
    flex: none;
    height: 10px;
    border: 1px solid var(--accent);
    border-radius: var(--r2);
    background: linear-gradient(180deg, var(--surface), var(--accent-soft));
  }
  .keys {
    font-size: var(--t1);
  }
  .found {
    display: grid;
    gap: var(--s1);
  }
  .sug {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto 8rem 60px;
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    text-align: left;
  }
  .sug.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .sug b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .words {
    flex: 1;
    min-width: 0;
    display: grid;
    font-size: var(--t2);
  }
  .words b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .words small {
    font-size: var(--t1);
    color: var(--muted);
  }
  .split {
    display: grid;
    grid-template-columns: minmax(0, 300px) minmax(0, 1fr);
    gap: var(--s4);
  }
  .list {
    display: grid;
    gap: var(--s2);
  }
  .map {
    position: relative;
  }
  .family {
    position: absolute;
    overflow: hidden;
    padding: var(--s1) var(--s2);
    border: 2px solid var(--surface);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--series-1) var(--shade), var(--surface));
    color: var(--text);
    text-align: left;
  }
  .family b,
  .family small {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t2);
  }
  .token {
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--surface);
    color: var(--muted);
  }
  @media (max-width: 700px) {
    .split {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
