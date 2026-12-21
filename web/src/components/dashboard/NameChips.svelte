<script lang="ts">
  // A list of names as chips (topics, groups...) with a field to add one: suggestions come from `suggest`, a free entry is validated by Enter, Backspace in the
  // empty field removes the last chip. A long name is cut in the middle, the whole name is in the bubble (hover and focus). At `max` names the field is greyed
  // and says why. All the texts come in as props (already translated).
  import { fitMiddle } from '../../lib/fitText';
  import { tip } from '../../lib/tip';

  let {
    names,
    max = 12,
    placeholder,
    label,
    fullText,
    removeLabel,
    suggest,
    onchange,
  }: {
    names: string[];
    max?: number;
    placeholder: string;
    label: string;
    /** Said under the field when `max` names are there. */
    fullText: string;
    /** The label of the button of a chip: "Remove <name>". */
    removeLabel: (name: string) => string;
    suggest: (q: string) => Promise<string[]>;
    onchange: (names: string[]) => void;
  } = $props();

  const uid = `nc${Math.random().toString(36).slice(2, 8)}`;
  const CHIP_W = 150; // the room of a name inside a chip, in px
  let q = $state('');
  let found = $state<string[]>([]);
  let open = $state(false);
  let active = $state(-1);
  let ask = 0; // the number of the last request: an older answer is ignored
  const full = $derived(names.length >= max);
  const shown = $derived(found.filter((n) => !names.includes(n)));
  let font = $state('12px sans-serif');
  $effect(() => {
    const cs = getComputedStyle(document.documentElement);
    font = `600 ${cs.getPropertyValue('--t1').trim() || '12px'} ${cs.fontFamily || 'sans-serif'}`;
  });

  function add(name: string) {
    const n = name.trim();
    q = '';
    found = [];
    open = false;
    active = -1;
    if (!n || names.includes(n) || full) return;
    onchange([...names, n]);
  }
  function remove(name: string) {
    onchange(names.filter((n) => n !== name));
  }
  async function typed() {
    const mine = ++ask;
    active = -1;
    const text = q.trim();
    if (!text) {
      found = [];
      open = false;
      return;
    }
    let list: string[] = [];
    try {
      list = await suggest(text);
    } catch {
      list = [];
    }
    if (mine !== ask) return;
    found = list;
    open = true;
  }
  function key(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      add(active >= 0 && shown[active] ? shown[active] : q);
    } else if (e.key === 'Backspace' && q === '' && names.length) {
      remove(names[names.length - 1]);
    } else if (e.key === 'ArrowDown' && open && shown.length) {
      e.preventDefault();
      active = (active + 1) % shown.length;
    } else if (e.key === 'ArrowUp' && open && shown.length) {
      e.preventDefault();
      active = (active - 1 + shown.length) % shown.length;
    } else if (e.key === 'Escape') {
      open = false;
    }
  }
</script>

<div class="names" data-testid="editor-names">
  {#each names as n (n)}
    <span class="chip" use:tip={n}>
      <span class="txt">{fitMiddle(n, CHIP_W, font)}</span>
      <button type="button" aria-label={removeLabel(n)} onclick={() => remove(n)}>
        <svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2 2 8 8M8 2 2 8" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
    </span>
  {/each}
  <span class="field">
    <input
      type="text"
      data-testid="editor-names-input"
      aria-label={label}
      {placeholder}
      disabled={full}
      aria-describedby={full ? `${uid}-full` : undefined}
      role="combobox"
      aria-expanded={open && shown.length > 0}
      aria-controls="{uid}-list"
      aria-autocomplete="list"
      autocomplete="off"
      bind:value={q}
      oninput={typed}
      onkeydown={key}
      onblur={() => (open = false)}
    />
    {#if open && shown.length}
      <ul id="{uid}-list" role="listbox" aria-label={label}>
        {#each shown as s, i (s)}
          <li role="option" aria-selected={i === active} class:active={i === active}>
            <button type="button" tabindex="-1" onmousedown={(e) => e.preventDefault()} onclick={() => add(s)}>{s}</button>
          </li>
        {/each}
      </ul>
    {/if}
  </span>
</div>
{#if full}<p id="{uid}-full" class="full">{fullText}</p>{/if}

<style>
  .names {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    align-items: center;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1) 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border-strong);
    background: linear-gradient(135deg, var(--surface), var(--surface-2));
    font-size: var(--t1);
    font-weight: 600;
    color: var(--text);
  }
  .chip button {
    display: inline-flex;
    width: 18px;
    height: 18px;
    padding: 0;
    align-items: center;
    justify-content: center;
    border: 0;
    border-radius: 50%;
    background: transparent;
    color: var(--muted);
    cursor: pointer;
  }
  .chip button:hover,
  .chip button:focus-visible {
    color: var(--bad-ink);
    background: var(--surface-2);
  }
  .chip svg {
    width: 8px;
    height: 8px;
  }
  .field {
    position: relative;
    flex: 1;
    min-width: 160px;
  }
  input {
    width: 100%;
    box-sizing: border-box;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t1);
  }
  input:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
  ul {
    position: absolute;
    z-index: 5;
    left: 0;
    right: 0;
    margin: var(--s1) 0 0;
    padding: var(--s1);
    list-style: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    max-height: 180px;
    overflow: auto;
  }
  li button {
    width: 100%;
    padding: var(--s1) var(--s2);
    border: 0;
    background: transparent;
    color: var(--text);
    font-size: var(--t1);
    text-align: left;
    cursor: pointer;
  }
  li.active button,
  li button:hover {
    background: var(--surface-2);
  }
  .full {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
