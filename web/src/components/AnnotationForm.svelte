<script lang="ts">
  // What a person writes on a cluster (v33, lot D4a): its nature, what it is about, its text and a free reference. The choices are blocks;
  // an object that the page fixed is said, not asked again. The date comes with the next step; nothing here is sent to the cluster.
  import { NOTE_NATURES, NOTE_SPANS, NOTE_WHENS, momentOf, NOTE_REF_MAX, NOTE_SCOPES, NOTE_TEXT_MAX, faultOf, withScope, type NoteDraft, type NoteFault, type NoteNature, type NoteScope, type NoteSpan, type NoteWhen } from '../lib/annotations';
  import { dateTime } from '../lib/format';
  import { clockWord, local, localMoment } from '../lib/localDate';
  import { t, type Key } from '../lib/i18n';
  import Blocks, { type Choice } from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';

  let { draft, onchange, names = {}, fixed = false, shown = false }: {
    draft: NoteDraft;
    onchange: (d: NoteDraft) => void;
    /** The names to choose among, by scope; a scope without a list takes a name typed. */
    names?: Partial<Record<NoteScope, string[]>>;
    /** The page fixed the object: its scope and name are not asked. */
    fixed?: boolean;
    /** The faults are pointed at (after a try to post). */
    shown?: boolean;
  } = $props();

  const parse = (v: string) => localMoment(v).ms;
  const fault = $derived<NoteFault>(faultOf(draft, Date.now(), parse));
  const natures = $derived<Choice<NoteNature>[]>(NOTE_NATURES.map((n) => ({ value: n, text: t(`note.nature.${n}` as Key) })));
  const scopes = $derived<Choice<NoteScope>[]>(NOTE_SCOPES.map((s) => ({ value: s, text: t(`note.scope.${s}` as Key) })));
  const whens = $derived<Choice<NoteWhen>[]>(NOTE_WHENS.map((w) => ({ value: w, text: t(`note.when.${w}` as Key) })));
  const spans = $derived<Choice<NoteSpan>[]>(NOTE_SPANS.map((v) => ({ value: v, text: t(`note.dur.${v}` as Key) })));
  const moment = $derived(momentOf(draft, Date.now(), parse));
  const what = $derived(draft.scope === 'cluster' ? t('evnote.scope.cluster') : draft.scope === 'broker' && draft.name ? t('note.what.broker', { id: draft.name }) : draft.name);
  const preview = $derived('fault' in moment ? '' : moment.to ? t('note.preview.span', { from: dateTime(moment.from), to: dateTime(moment.to), what }) : t('note.preview.instant', { from: dateTime(moment.from), what }));
  const set = (patch: Partial<NoteDraft>) => onchange({ ...draft, ...patch });
  const left = $derived(NOTE_TEXT_MAX - [...draft.text].length);
</script>

<div class="form" data-testid="note-form">
  <Blocks label={t('note.nature')} choices={natures} value={draft.nature} onchange={(v) => set({ nature: v })} name="note-nature" />
  {#if !fixed}
    <Blocks label={t('note.scope')} choices={scopes} value={draft.scope} onchange={(v) => onchange(withScope(draft, v))} name="note-scope" />
    {#if draft.scope !== 'cluster'}
      <NamePicker names={names[draft.scope] ?? []} picked={draft.name ? [draft.name] : []} onchange={(p) => set({ name: p[0] ?? '' })} title={t('note.name')} name="note-name" single free={!names[draft.scope]} />
      {#if shown && fault === 'name'}<p class="err" role="alert" data-testid="note-err-name">{t('note.err.name')}</p>{/if}
    {/if}
  {/if}
  <Blocks label={t('note.when')} choices={whens} value={draft.when} onchange={(v) => set({ when: v, date: v === 'date' && !draft.date ? local(Date.now()) : draft.date })} name="note-when" />
  {#if draft.when === 'date'}
    <label class="fld"><span class="muted small">{t('note.date')} ({clockWord()})</span><input class="inp" type="datetime-local" step="1" value={draft.date} oninput={(e) => set({ date: e.currentTarget.value })} aria-invalid={shown && fault === 'date'} data-testid="note-date" /></label>
    {#if shown && fault === 'date'}<p class="err" role="alert" data-testid="note-err-date">{t('note.err.date')}</p>{/if}
  {/if}
  <Blocks label={t('note.duration')} choices={spans} value={draft.span} onchange={(v) => set({ span: v, until: v === 'until' && !draft.until ? local(Date.now() + 3_600_000) : draft.until })} name="note-span" />
  {#if draft.span === 'until'}
    <label class="fld"><span class="muted small">{t('note.until')} ({clockWord()})</span><input class="inp" type="datetime-local" step="1" value={draft.until} oninput={(e) => set({ until: e.currentTarget.value })} aria-invalid={shown && fault === 'until'} data-testid="note-until" /></label>
    {#if shown && fault === 'until'}<p class="err" role="alert" data-testid="note-err-until">{t('note.err.until')}</p>{/if}
  {/if}
  <label class="fld">
    <span class="muted small">{t('note.text')}</span>
    <textarea class="inp" rows="3" value={draft.text} oninput={(e) => set({ text: e.currentTarget.value })} aria-invalid={shown && fault === 'text'} data-testid="note-text"></textarea>
    <span class="muted hint" data-testid="note-left" class:over={left < 0}><span>{t('note.textHint', { n: NOTE_TEXT_MAX })}</span><strong>{left}</strong></span>
    {#if shown && fault === 'text'}<span class="err" role="alert" data-testid="note-err-text">{t('note.err.text', { n: NOTE_TEXT_MAX })}</span>{/if}
  </label>
  <label class="fld">
    <span class="muted small">{t('note.ref')}</span>
    <input class="inp" type="text" value={draft.ref} oninput={(e) => set({ ref: e.currentTarget.value })} aria-invalid={shown && fault === 'ref'} data-testid="note-ref" />
    <span class="muted small">{t('note.refHint', { n: NOTE_REF_MAX })}</span>
    {#if shown && fault === 'ref'}<span class="err" role="alert" data-testid="note-err-ref">{t('note.err.ref', { n: NOTE_REF_MAX })}</span>{/if}
  </label>
  {#if preview}<p class="muted small" data-testid="note-preview">{preview}</p>{/if}
</div>

<style>
  .form { display: grid; gap: 0.7rem; }
  .fld { display: grid; gap: 0.2rem; }
  .fld > span { font-size: var(--t1); }
  textarea.inp { width: 100%; resize: vertical; font: inherit; }
  .hint { display: flex; justify-content: space-between; gap: 1rem; }
  .err, .over { color: var(--bad-ink); }
  .err { margin: 0; font-size: var(--t2); }
</style>
