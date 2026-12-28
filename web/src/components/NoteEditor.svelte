<script lang="ts">
  // A note of the organization, written or changed: its title, its keywords (typed, or
  // taken among those already used), what it is about (a team, a cluster or neither,
  // as blocks) and its text in Markdown, with the preview beside it and the count of
  // its bytes against what the server takes. The text is never cut: past the limit,
  // saving is off and the count says how much to remove.
  import { untrack } from 'svelte';
  import { ApiError, api, type Note, type NoteBody } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { num } from '../lib/format';
  import { t } from '../lib/i18n';
  import { NOTE_BYTES, NOTE_NEAR, NOTE_TITLE, byteLength, keywordsTooLong, keywordsTooMany, parseKeywords } from '../lib/notes';
  import Blocks, { type Choice } from './Blocks.svelte';

  let {
    note,
    start,
    cluster,
    teams,
    draft = $bindable(),
    onsaved,
    oncancel,
  }: {
    /** The note to change; null for a new one. */
    note: Note | null;
    /** What the form of a new note is filled with. */
    start?: NoteBody;
    /** The cluster of the screen: the one a new note about a cluster starts with, when it may. */
    cluster: string;
    teams: string[];
    /** The text and the state of the form, read by the page: it draws the preview, the save button (`form="note-form"`) and the cancel one at the right. */
    draft: { body: string; ready: boolean; busy: boolean };
    onsaved: (n: Note) => void;
    oncancel: () => void;
  } = $props();

  type About = 'general' | 'team' | 'cluster';

  // The clusters a note may be about: those the person operates.
  const operable = $derived(clusters.list.filter((c) => c.role === 'operator'));

  // What the form opens with: the note to change, else the draft of the new one.
  const from = untrack(() => note ?? start);
  let title = $state(from?.title ?? '');
  let typed = $state(from?.keywords.join(', ') ?? '');
  untrack(() => (draft.body = from?.body ?? ''));
  let about = $state<About>(from?.team ? 'team' : from?.cluster ? 'cluster' : 'general');
  let team = $state(from?.team ?? untrack(() => teams[0] ?? ''));
  let target = $state(untrack(() => from?.cluster ?? (clusters.operates(cluster) ? cluster : (operable[0]?.id ?? ''))));
  let busy = $state(false);
  let failure = $state<{ status: number; msg: string } | null>(null);

  const keywords = $derived(parseKeywords(typed));
  const size = $derived(byteLength(draft.body));
  const over = $derived(size > NOTE_BYTES);
  const near = $derived(!over && size >= NOTE_BYTES * NOTE_NEAR);
  const rest = $derived(over ? t('notes.bytes.over', { n: num(size - NOTE_BYTES) }) : t('notes.bytes.left', { n: num(NOTE_BYTES - size) }));
  const titleOk = $derived(title.trim() !== '' && [...title.trim()].length <= NOTE_TITLE);
  const keywordsOk = $derived(!keywordsTooMany(keywords) && !keywordsTooLong(keywords));
  const aboutOk = $derived(about === 'general' || (about === 'team' ? !!team : !!target));
  const ready = $derived(titleOk && keywordsOk && aboutOk && !over && !busy);
  $effect(() => {
    draft.ready = ready;
    draft.busy = busy;
  });

  // The keywords already used, the most used first: a click takes one.
  let used = $state.raw<string[]>([]);
  $effect(() => {
    const ctrl = new AbortController();
    api
      .notes({ limit: 200 }, ctrl.signal)
      .then((r) => {
        const count = new Map<string, number>();
        for (const n of r.items ?? []) for (const k of n.keywords) count.set(k, (count.get(k) ?? 0) + 1);
        used = [...count].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, 12).map(([k]) => k);
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const usedChoices = $derived(used.map((k): Choice<string> => ({ value: k, text: k })));
  const toggle = (k: string) => (typed = (keywords.includes(k) ? keywords.filter((x) => x !== k) : [...keywords, k]).join(', '));

  const aboutChoices = $derived<Choice<About>[]>([
    { value: 'general', text: t('notes.about.general') },
    ...(teams.length ? [{ value: 'team' as const, text: t('notes.about.team') }] : []),
    ...(operable.length ? [{ value: 'cluster' as const, text: t('notes.about.cluster') }] : []),
  ]);
  const teamChoices = $derived(teams.map((name): Choice<string> => ({ value: name, text: name })));
  const clusterChoices = $derived(operable.map((c): Choice<string> => ({ value: c.id, text: c.id })));

  function failed(e: unknown) {
    const err = e as Error;
    const status = e instanceof ApiError ? e.status : 0;
    failure = { status, msg: status === 403 || status === 404 || status === 413 ? t(`notes.error.${status}` as 'notes.error.403') : t('common.error', { msg: err.message }) };
  }

  async function save() {
    if (!ready) return;
    busy = true;
    failure = null;
    const b: NoteBody = {
      title: title.trim(),
      keywords,
      body: draft.body,
      cluster: about === 'cluster' ? target : undefined,
      team: about === 'team' ? team : undefined,
    };
    try {
      onsaved(note ? await api.noteSave(note.id, b) : await api.noteAdd(b));
    } catch (e) {
      failed(e);
    } finally {
      busy = false;
    }
  }
</script>

<form id="note-form" class="panel action" onsubmit={(e) => (e.preventDefault(), void save())} data-testid="note-editor">
  <header>
    <h3>{note ? t('notes.edit', { title: note.title }) : t('notes.new')}</h3>
    <span class="spacer"></span>
    <button type="button" class="close" onclick={oncancel} aria-label={t('common.close')}>×</button>
  </header>
  <div class="fields">
    <label>
      {t('notes.title')}
      <input type="text" bind:value={title} maxlength={NOTE_TITLE} data-testid="note-title" />
    </label>
    <label>
      {t('notes.keywords')}
      <input type="text" bind:value={typed} data-testid="note-keywords" />
    </label>
    {#if keywordsTooMany(keywords) || keywordsTooLong(keywords)}
      <p class="bad small" data-testid="note-keywords-bad">{t(keywordsTooMany(keywords) ? 'notes.keywords.many' : 'notes.keywords.long')}</p>
    {/if}
    {#if usedChoices.length}
      <Blocks label={t('notes.keywords.used')} choices={usedChoices} values={keywords} ontoggle={toggle} name="note-used" />
    {/if}
    <Blocks label={t('notes.about')} choices={aboutChoices} value={about} onchange={(v) => (about = v)} name="note-about" />
    {#if about === 'team'}
      <Blocks label={t('notes.about.teamOf')} choices={teamChoices} value={team} onchange={(v) => (team = v)} name="note-team" />
    {:else if about === 'cluster'}
      <Blocks label={t('notes.about.clusterOf')} choices={clusterChoices} value={target} onchange={(v) => (target = v)} name="note-cluster" />
    {/if}
    <label>
      {t('notes.body')}
      <textarea bind:value={draft.body} spellcheck="false" data-testid="note-body"></textarea>
    </label>
    <div class="count" class:near class:over data-testid="note-count" data-state={over ? 'over' : near ? 'near' : 'ok'}>
      <span data-testid="note-count-bytes">{t('notes.bytes', { n: num(size), max: num(NOTE_BYTES) })}</span>
      <span class="bar" role="meter" aria-label={t('notes.bytes.gauge')} aria-valuemin="0" aria-valuemax={NOTE_BYTES} aria-valuenow={Math.min(size, NOTE_BYTES)} data-testid="note-count-gauge"><span class="fill" style:width="{Math.min(100, (size / NOTE_BYTES) * 100)}%"></span></span>
      <span data-testid="note-count-rest">{rest}</span>
    </div>
    {#if over}<p class="bad small" data-testid="note-over">{t('notes.over', { n: num(size - NOTE_BYTES) })}</p>{/if}
  </div>
  {#if failure}
    <div class="banner bad small" role="alert" data-testid="note-error" data-status={failure.status}>{failure.msg}</div>
  {/if}
</form>

<style>
  .action {
    padding: var(--s2) var(--s3);
    border-color: var(--accent);
    box-shadow:
      var(--shadow),
      inset 3px 0 0 var(--accent);
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .close {
    border: none;
    background: none;
    box-shadow: none;
    font-size: var(--t3);
    line-height: 1;
  }
  .fields {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  label {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  label input,
  label textarea {
    width: 100%;
    color: var(--text);
    font-size: var(--t1);
  }
  textarea {
    min-height: 15rem;
    font-size: var(--t1);
    line-height: 1.5;
    font-family: var(--mono);
    resize: vertical;
  }
  .small {
    margin: 0;
    font-size: var(--t1);
  }
  .bad {
    color: var(--bad-ink);
  }
  .count {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .count .bar {
    flex: 1;
    height: 8px;
    border-radius: var(--r1);
    background: var(--layer);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  .count .bar .fill {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .count.near {
    color: var(--warn-ink);
  }
  .count.near .bar .fill {
    background: var(--warn);
  }
  .count.over {
    color: var(--bad-ink);
  }
  .count.over .bar .fill {
    background: var(--bad);
  }
  .banner {
    margin: var(--s2) 0 0;
  }
  .banner.bad {
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    background: color-mix(in srgb, var(--bad) 9%, var(--surface));
  }
</style>
