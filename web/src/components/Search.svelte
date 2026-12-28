<script lang="ts">
  // Search box of the header: brokers, machines, topics and groups of the
  // current cluster, or of all of them from the home. / and Ctrl+K open it.
  import { api, ApiError, type Hit, type SchemaByID } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { router, href, enc } from '../lib/router.svelte';
  import { brokerPath, groupPath, machinePath, topicPath } from '../lib/objectPath';
  import { t, type Key } from '../lib/i18n';
  import Icon from './Icon.svelte';

  let { cluster }: { cluster?: string } = $props();

  const kinds: Hit['kind'][] = ['broker', 'machine', 'topic', 'group', 'schema'];

  let q = $state('');
  let hits = $state.raw<Hit[]>([]);
  let open = $state(false);
  let active = $state(0);
  let box = $state<HTMLInputElement>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let ctrl: AbortController | undefined;
  /** The text changed and its results have not been asked yet. */
  let waiting = false;
  /** The results asked and not come yet. */
  let reading: Promise<void> | undefined;

  // W-22: a number, "id 1042" or "#1042" asks for a schema. The collection answers while typing; the registry is asked on a click only.
  const idAsked = $derived(Number(/^(?:id\s*|#\s*)?(\d{1,10})$/i.exec(q.trim())?.[1] ?? 0));
  type Ask = { state: 'loading' } | { state: 'mute' | 'failed' | 'absent' } | { state: 'found'; found: SchemaByID };
  let asks = $state<Record<string, Ask>>({});
  /** The clusters with a registry (the one on screen, or all of them from the home) that the collection did not answer for. */
  const unanswered = $derived(
    idAsked && open
      ? clusters.list.filter((c) => c.schema_registry && (!cluster || c.id === cluster) && !hits.some((h) => h.kind === 'schema' && h.cluster === c.id))
      : [],
  );

  async function ask(c: string) {
    const id = idAsked;
    asks[c] = { state: 'loading' };
    try {
      asks[c] = { state: 'found', found: await api.schemaByID(c, id) };
    } catch (e) {
      const err = e as ApiError;
      asks[c] = { state: err.status === 404 ? 'absent' : err.code === 'schema_registry_unreachable' ? 'mute' : 'failed' };
    }
  }


  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(run, 120);
    waiting = true;
    asks = {};
  }

  async function run() {
    clearTimeout(timer);
    waiting = false;
    ctrl?.abort();
    if (!q.trim()) {
      hits = [];
      open = false;
      return;
    }
    ctrl = new AbortController();
    const asked = read(q, ctrl.signal);
    reading = asked;
    await asked;
    if (reading === asked) reading = undefined;
  }

  async function read(text: string, signal: AbortSignal) {
    try {
      const found = await api.search(text, cluster, signal);
      // The order of the sections is the order of the arrows.
      hits = kinds.flatMap((k) => found.filter((h) => h.kind === k));
      active = 0;
      open = true;
    } catch (e) {
      if ((e as Error).name !== 'AbortError') hits = [];
    }
  }

  const sections = $derived(kinds.map((kind) => ({ kind, hits: hits.filter((h) => h.kind === kind) })).filter((s) => s.hits.length));

  // The screen of a hit, at the date of the current screen.
  function target(h: Hit): string {
    const c = `/c/${enc(h.cluster)}`;
    const keep = { at: router.query.get('at'), win: router.query.get('win') };
    switch (h.kind) {
      case 'broker':
        return href(brokerPath(c, h.value), keep);
      case 'machine':
        return href(machinePath(c, h.value), keep);
      case 'topic':
        return href(topicPath(c, h.value), keep);
      case 'group':
        return href(groupPath(c, h.value), keep);
      case 'schema':
        return href(`${c}/schemas`, { ...keep, subject: h.value });
    }
  }

  function openSubject(c: string, subject: string) {
    open = false;
    q = '';
    hits = [];
    box?.blur();
    router.go(href(`/c/${enc(c)}/schemas`, { subject }));
  }

  function choose(h: Hit) {
    open = false;
    q = '';
    hits = [];
    box?.blur();
    router.go(target(h));
  }

  async function key(e: KeyboardEvent) {
    // Faster than the results: Enter takes the first one when it comes.
    if (e.key === 'Enter' && (waiting || reading)) {
      e.preventDefault();
      await (waiting ? run() : reading);
      if (hits.length) choose(hits[0]);
      return;
    }
    if (e.key === 'Escape') {
      open = false;
      q = '';
      hits = [];
      box?.blur();
      e.stopPropagation();
      return;
    }
    if (!open || hits.length === 0) return;
    if (e.key === 'ArrowDown') {
      active = (active + 1) % hits.length;
      e.preventDefault();
    } else if (e.key === 'ArrowUp') {
      active = (active - 1 + hits.length) % hits.length;
      e.preventDefault();
    } else if (e.key === 'Enter') {
      choose(hits[active]);
      e.preventDefault();
    }
  }

  // / everywhere but in a field, Ctrl+K everywhere.
  function shortcut(e: KeyboardEvent) {
    const el = e.target as HTMLElement;
    const typing = el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName);
    if ((e.key === '/' && !typing && !e.ctrlKey && !e.metaKey) || (e.key.toLowerCase() === 'k' && (e.ctrlKey || e.metaKey))) {
      e.preventDefault();
      box?.focus();
      box?.select();
    }
  }
</script>

<svelte:window onkeydown={shortcut} />

<div class="search">
  <span class="icon"><Icon name="search" size={14} /></span>
  <input
    bind:this={box}
    type="search"
    placeholder={t('nav.search')}
    aria-label={t('nav.search')}
    role="combobox"
    aria-expanded={open}
    aria-controls="search-results"
    aria-keyshortcuts="/ Control+K"
    autocomplete="off"
    data-testid="search-input"
    bind:value={q}
    oninput={schedule}
    onkeydown={key}
    onfocus={() => (open = hits.length > 0)}
    onblur={() => setTimeout(() => (open = false), 150)}
  />
  <kbd aria-hidden="true">/</kbd>
  {#if open}
    <div class="results" id="search-results" role="listbox" tabindex="-1" data-testid="search-results">
      {#each sections as s (s.kind)}
        <div class="section" role="group" aria-label={t(`search.group.${s.kind}` as Key)}>
          <div class="title">{t(`search.group.${s.kind}` as Key)}</div>
          {#each s.hits as h (h.cluster + h.value)}
            {@const i = hits.indexOf(h)}
            <button role="option" aria-selected={i === active} class:active={i === active} data-testid="search-hit" onmousedown={() => choose(h)}>
              <Icon name={h.kind} size={14} />
              <span class="value">{h.kind === 'schema' ? t('search.schema.hit', { id: h.schema_id ?? 0, subject: h.value, version: h.version ?? 0 }) : h.value}</span>
              {#if !cluster}<span class="muted cl">{h.cluster}</span>{/if}
            </button>
          {/each}
        </div>
      {/each}
      {#each unanswered as c (c.id)}
        {@const a = asks[c.id]}
        <div class="section ask" role="group" aria-label={t('search.group.schema')} data-testid="search-schema-ask" data-cluster={c.id}>
          {#if !sections.some((s) => s.kind === 'schema')}<div class="title">{t('search.group.schema')}</div>{/if}
          {#if !a}
            <div class="muted none">{t('search.schema.unknown', { id: idAsked })}</div>
            <button type="button" class="askbtn" data-testid="search-schema-ask-button" onmousedown={(e) => { e.preventDefault(); ask(c.id); }}>
              {t('search.schema.ask', { cluster: c.id })}
            </button>
          {:else if a.state === 'loading'}
            <div class="muted none" data-testid="search-schema-loading">{t('search.schema.asking', { cluster: c.id })}</div>
          {:else if a.state === 'mute' || a.state === 'failed'}
            <div class="muted none" data-testid="search-schema-{a.state}">
              {t(a.state === 'mute' ? 'search.schema.mute' : 'search.schema.failed', { cluster: c.id })}
              <button type="button" class="link" onmousedown={(e) => { e.preventDefault(); ask(c.id); }}>{t('search.schema.retry')}</button>
            </div>
          {:else if a.state === 'absent'}
            <div class="muted none" data-testid="search-schema-absent">{t('search.schema.absent', { cluster: c.id, id: idAsked })}</div>
          {:else if a.state === 'found'}
            {@const f = a.found}
            {#if f.subjects.length === 0}
              <div class="muted none" data-testid="search-schema-nowhere">{t('search.schema.nowhere', { cluster: c.id, id: f.id, type: f.type })}</div>
            {:else}
              <div class="muted none" data-testid="search-schema-found">{t('search.schema.found', { cluster: c.id, id: f.id, type: f.type })}</div>
              {#each f.subjects as p (p.subject + p.version)}
                <button type="button" data-testid="search-schema-place" onmousedown={() => openSubject(c.id, p.subject)}>
                  <Icon name="schema" size={14} />
                  <span class="value">{p.subject} v{p.version}</span>
                </button>
              {/each}
            {/if}
          {/if}
        </div>
      {/each}
      {#if sections.length === 0 && unanswered.length === 0}
        <div class="muted none">{t('search.none')}</div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .search {
    position: relative;
    display: flex;
    align-items: center;
    /* The search starts from its smallest and takes the room line 1 has left, up to its full width (well before the spacer, whose weight is 1):
       as long as it is wider than its smallest nothing else shrinks, not even by a fraction of a pixel, which would cut the name of the
       cluster to its ellipsis. Below, the cluster gives way; the pastille of the health and the domains never do. */
    flex: 1000 1 3.5rem;
    min-width: 3.5rem;
    max-width: min(14.25rem, 18vw);
  }
  .icon {
    position: absolute;
    left: 0.5rem;
    display: inline-flex;
    color: var(--muted);
    pointer-events: none;
  }
  input {
    flex: 1 1 auto;
    width: 100%;
    min-width: 0;
    padding: 0.14rem 1.7rem 0.14rem 1.7rem;
    border-radius: 999px;
    background: var(--layer);
    font-size: 0.86rem;
  }
  input::-webkit-search-cancel-button {
    display: none;
  }
  kbd {
    position: absolute;
    right: 0.5rem;
    padding: 0 0.3rem;
    border: 1px solid var(--border);
    border-radius: 4px;
    font: 400 12px var(--mono);
    color: var(--muted);
    pointer-events: none;
  }
  /* On a narrow window the search is an icon (the pastille of the health keeps its words, so the others give way): it opens over the line
     when it has the focus, and closes again when it loses it. */
  @media (max-width: 1100px) {
    .search {
      flex: none;
      width: 2rem;
      min-width: 0;
      max-width: none;
    }
    input {
      width: 2rem;
      min-width: 2rem;
      flex: none;
      padding-right: 0.2rem;
      color: transparent;
      cursor: pointer;
    }
    input::placeholder {
      color: transparent;
    }
    kbd {
      display: none;
    }
    .search:focus-within input {
      position: absolute;
      left: 0;
      top: 50%;
      transform: translateY(-50%);
      width: min(16rem, 60vw);
      max-width: none;
      padding-right: 1.7rem;
      color: inherit;
      cursor: text;
      z-index: 41;
    }
    .search:focus-within input::placeholder {
      color: var(--muted);
    }
  }
  .results {
    position: absolute;
    left: 0;
    top: calc(100% + 4px);
    width: 30rem;
    max-width: 90vw;
    max-height: 70vh;
    overflow: auto;
    padding: 0.3rem;
    background: var(--panel);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-3);
    animation: rise var(--fast) var(--ease);
    z-index: 40;
  }
  .title {
    padding: 0.3rem 0.5rem 0.1rem;
    font-size: 0.72rem;
    font-weight: 600;
    color: var(--muted);
  }
  button {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    width: 100%;
    text-align: left;
    border: none;
    background: none;
    box-shadow: none;
    padding: 0.2rem 0.5rem;
    color: var(--text);
  }
  button:hover {
    background: var(--layer);
  }
  button.active {
    background: var(--accent-soft);
  }
  button:active {
    transform: none;
  }
  .value {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cl {
    margin-left: auto;
  }
  .none {
    padding: 0.4rem 0.5rem;
  }
  .askbtn {
    color: var(--accent);
    font-weight: 600;
  }
  .link {
    display: inline;
    width: auto;
    padding: 0;
    color: var(--accent);
    text-decoration: underline;
  }
</style>
