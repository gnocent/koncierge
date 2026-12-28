<script lang="ts">
  // The filter `q=` of a consumer group, at the head of the card of a drawing. An ordinary group filters as one types. A large one is
  // proposed where to zoom (families, machines, members, topics, the most late first): typing writes nothing, a choice does, and the
  // filter then stands as a token with its cross.
  import { tick, untrack } from 'svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { num } from '../../../lib/format';
  import type { GroupModel } from '../../../lib/groupModel';
  import { per, span } from '../../../lib/groupSay';
  import { suggest, type Suggestion } from '../../../lib/groupSuggest';
  import { t, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { popOut } from '../../../lib/popOut';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import CurveIcon from '../../CurveIcon.svelte';
  import FilterLine from '../../frame/FilterLine.svelte';

  let {
    model,
    label,
    testid,
    pending = false,
    partial = null,
    placeholder,
  }: {
    model: GroupModel | null;
    label: string;
    testid: string;
    /** The part kept by the filter is not read yet. */
    pending?: boolean;
    /** The server has not read every partition. */
    partial?: { read: number; total: number } | null;
    /** Shorter words for a narrow field. */
    placeholder?: string;
  } = $props();

  const ICONS: Record<Suggestion['kind'], Picto> = { family: 'folder', host: 'host', member: 'people', topic: 'messages' };
  /** Seconds from which a partition is bad, not only to watch. */
  const BAD = 300;
  /** What the field takes beside the words of its token, px. */
  const BESIDE = 76;

  const query = $derived(router.query.get('q') ?? '');
  const set = (value: string | null) => router.set({ q: value || null });

  let text = $state('');
  let editing = $state(false);
  let open = $state(false);
  let sel = $state(-1);
  let field = $state<HTMLElement>();
  let input = $state<HTMLInputElement>();
  let token = $state<HTMLButtonElement>();
  let wide = $state(300);

  // Chosen elsewhere in the page: what was being typed belongs to the filter before.
  $effect.pre(() => {
    void query;
    untrack(() => {
      text = '';
      editing = false;
      open = false;
    });
  });

  const tagged = $derived(!!query && !editing);
  const result = $derived(model?.crowd && open ? suggest(model, text) : null);
  const found = $derived(result?.found ?? []);
  const typed = $derived(text.trim());
  const shown = $derived(!tagged && open && (found.length > 0 || !!typed));
  const active = $derived(shown && sel >= 0 && sel < found.length ? sel : -1);
  const family = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const short = $derived(tagged ? fitMiddle(query, wide - BESIDE, `600 13px ${family()}`) : '');

  async function choose(value: string) {
    set(value);
    text = '';
    editing = false;
    open = false;
    await tick();
    token?.focus();
  }
  async function edit() {
    text = query;
    editing = true;
    sel = -1;
    await tick();
    input?.focus();
    input?.select();
  }
  async function clear() {
    set(null);
    await tick();
    input?.focus();
    open = false;
  }
  function close() {
    open = false;
    editing = false;
  }
  function keys(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!shown) open = true;
      else if (found.length) {
        const down = e.key === 'ArrowDown';
        sel = active < 0 ? (down ? 0 : found.length - 1) : (active + (down ? 1 : -1) + found.length) % found.length;
      }
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (active >= 0) void choose(found[active].value);
      else if (typed || editing) void choose(typed);
    } else if (e.key === 'Escape' && (shown || editing)) {
      // It closes the list: what is chosen in the page stays.
      e.preventDefault();
      e.stopPropagation();
      close();
    } else if (e.key === 'Tab') open = false;
  }

  const hang = (node: HTMLElement) => popOut(node, field!, { leftward: true });

  function what(s: Suggestion): string {
    const partitions = tn('gfilter.partitions', s.partitions);
    const said =
      s.kind === 'family' ? [tn('gfilter.topics', s.topics), partitions]
      : s.kind === 'host' ? [tn('gfilter.members', s.members), partitions]
      : s.kind === 'member' ? [t('gfilter.on', { host: s.host ?? '' }), partitions]
      : [partitions, ...(s.produced === null ? [] : [t('gfilter.rate', { v: per(s.produced) })])];
    return [t(`gfilter.kind.${s.kind}`), ...said].join(', ');
  }
  /** A topic says its age, what holds several partitions how many are late. */
  function standing(s: Suggestion): { text: string; tone: 'ok' | 'warn' | 'bad' | '' } {
    if (s.late === null) return { text: '–', tone: '' };
    if (!s.late) return { text: t('gfilter.ontime'), tone: 'ok' };
    const tone = s.behind !== null && s.behind < BAD ? 'warn' : 'bad';
    if (s.kind !== 'topic' || s.behind === null) return { text: tn('gfilter.late', s.late), tone };
    return { text: t(s.open ? 'gfilter.atLeast' : 'gfilter.age', { d: span(s.behind) }), tone };
  }
</script>

{#if !model?.crowd}
  <FilterLine compact groupes={[]} actifs={[]} onchange={() => {}} libre={{ titre: label, valeur: query, onchange: (v) => set(v), testid }} />
{:else}
  <div class="filter" aria-busy={pending}>
    {#if pending}
      <span class="note">{t('gfilter.pending')}</span>
    {:else if partial}
      <span class="note">{tn('gfilter.partial', partial.read, { total: num(partial.total) })}</span>
    {/if}
    <div class="field" bind:this={field} bind:clientWidth={wide}>
      <CurveIcon name="magnifier" size={14} testid="group-filter-icon" />
      {#if tagged}
        <span class="token">
          <button type="button" class="kept" bind:this={token} use:tip={short !== query ? query : null} aria-label={t('gfilter.change', { q: query })} onclick={edit}>{short}</button>
          <button type="button" class="off" aria-label={t('gfilter.remove')} data-testid={`${testid}-clear`} onclick={clear}>×</button>
        </span>
      {:else}
        <input
          type="text"
          role="combobox"
          aria-label={label}
          aria-expanded={shown}
          aria-controls={`${testid}-listbox`}
          aria-autocomplete="list"
          aria-activedescendant={active >= 0 ? `${testid}-${active}` : undefined}
          autocomplete="off"
          spellcheck="false"
          placeholder={placeholder ?? t('gfilter.placeholder')}
          bind:this={input}
          bind:value={text}
          oninput={() => ((open = true), (sel = -1))}
          onfocus={() => (open = true)}
          onclick={() => (open = true)}
          onblur={close}
          onkeydown={keys}
          data-testid={testid}
        />
      {/if}
    </div>
    <span class="sr" role="status" aria-live="polite">{shown ? tn('gfilter.found', found.length) : ''}</span>
    {#if shown}
      <!-- A press in the list keeps the focus in the field. -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="asks" use:hang onmousedown={(e) => e.preventDefault()} data-testid={`${testid}-list`}>
        {#if !typed}<p class="title">{t('gfilter.where')}</p>{/if}
        <div role="listbox" id={`${testid}-listbox`} aria-label={t('gfilter.list')}>
          {#each found as s, i (`${s.kind}:${s.value}`)}
            {@const late = standing(s)}
            <button type="button" role="option" id={`${testid}-${i}`} aria-selected={i === active} tabindex="-1" class="ask" class:sel={i === active} onclick={() => choose(s.value)} onmouseenter={() => (sel = i)} data-testid={`${testid}-option`}>
              <CurveIcon name={ICONS[s.kind]} size={18} testid="group-filter-icon" />
              <span class="name"><b>{s.value}</b><small>{what(s)}</small></span>
              <em class={late.tone}>{late.text}</em>
            </button>
          {/each}
        </div>
        {#if !found.length}
          <p class="foot alone">{t('gfilter.none', { q: typed })}</p>
        {:else if result && result.more > 0}
          <p class="foot">{tn('gfilter.more', result.more, { q: typed })}</p>
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .filter {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .note {
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .field {
    display: flex;
    flex: 0 1 300px;
    align-items: center;
    gap: var(--s2);
    box-sizing: border-box;
    width: 300px;
    min-width: 0;
    height: 30px;
    padding-left: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t2);
  }
  .field:focus-within {
    outline: 2px solid var(--accent-ring);
  }
  input {
    flex: 1 1 0;
    width: 0;
    min-width: 0;
    height: 100%;
    padding: 0 var(--s2) 0 0;
    border: none;
    outline: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--text);
  }
  .token {
    display: flex;
    min-width: 0;
    border-radius: var(--r1);
    background: var(--accent-soft);
  }
  .token button {
    padding: 0 var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    line-height: 20px;
    color: var(--accent);
    white-space: nowrap;
    cursor: pointer;
  }
  .kept {
    min-width: 0;
    overflow: hidden;
    font-weight: 600;
  }
  .off {
    flex: none;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  /* A popover (`popOut` places it): the box of the browser is undone. */
  .asks {
    position: fixed;
    inset: auto;
    box-sizing: border-box;
    width: min(28rem, calc(100vw - 16px));
    margin: 0;
    padding: var(--s1);
    overflow-y: auto;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    box-shadow: var(--shadow);
    color: var(--text);
  }
  .ask {
    display: flex;
    align-items: center;
    gap: var(--s2);
    box-sizing: border-box;
    width: 100%;
    padding: var(--s1) var(--s2);
    border: none;
    border-radius: var(--r1);
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--text);
    text-align: left;
    cursor: pointer;
  }
  .ask.sel {
    background: var(--accent-soft);
  }
  .name {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .name b,
  .name small {
    display: block;
  }
  .name small {
    color: var(--muted);
    font-size: var(--t1);
  }
  em {
    flex: none;
    font-style: normal;
    white-space: nowrap;
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .title,
  .foot {
    margin: 0;
    padding: var(--s1) var(--s2);
    color: var(--muted);
    font-size: var(--t1);
  }
  .foot:not(.alone) {
    margin-top: var(--s1);
    border-top: 1px solid var(--border);
  }
  /* On a phone the field has its own line. */
  @media (max-width: 700px) {
    .filter {
      flex: 1 0 100%;
      flex-wrap: wrap;
      justify-content: flex-end;
      width: calc(100vw - 3rem);
      max-width: 100%;
    }
    .field {
      flex: 1 0 100%;
    }
  }
</style>
