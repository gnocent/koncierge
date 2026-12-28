<script lang="ts">
  // What a person may do from the header of an object, beside what the object has already (v33, lot D4a): annotate it. The form opens
  // under the header of the page, in its full width (the page gives the place: `host`), the object is fixed. For operators only.
  import { untrack } from 'svelte';
  import { ApiError } from '../lib/api/http';
  import { addAnnotation } from '../lib/api/chronicle';
  import { faultOf, momentOf, newDraft, noteBody, refusalOf, type NoteDraft } from '../lib/annotations';
  import { local, localMoment } from '../lib/localDate';
  import { clusters } from '../lib/clusters.svelte';
  import { t, type Key } from '../lib/i18n';
  import { noteDraft, noteKey } from '../lib/noteDraft.svelte';
  import { pageMark } from '../lib/pageMark';
  import AnnotationForm from './AnnotationForm.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import PhotoButton from './compose/PhotoButton.svelte';
  import type { MessagePhotoBody } from '../lib/api';

  let { cluster, object, host, at, label, onposted, fixed = true, initial, photo }: { /** The photo of the object as its screen shows it (lot J1a): the button « Photo » stands beside the annotation. */ photo?: () => MessagePhotoBody; cluster: string; object: { kind: string; name: string }; host?: HTMLElement; /** The object is the page's: false where the person chooses it (the events of a cluster). */ fixed?: boolean; /** A draft that an address filled: the form opens on it, for operators; nothing is written before the click. */ initial?: NoteDraft; /** A point of a curve (ms): the note is dated there and its form opens in place. */ at?: number; label?: Key; onposted?: () => void } = $props();
  const word = $derived(t(label ?? 'note.add'));

  /** Moves the panel out of the row of buttons into the place the page gave it, under its header. */
  function into(node: HTMLElement, place: HTMLElement | undefined) {
    place?.appendChild(node);
  }

  // The form being written lives in `noteDraft` (by object and date): built again, it opens on its text; another object has its own.
  const key = $derived(noteKey.fresh(cluster, object.kind, object.name, at));
  const open = $derived(noteDraft.has(key));
  const draft = $derived(noteDraft.get(key) ?? newDraft(object));
  let shown = $state(false);
  let busy = $state(false);
  let says = $state<{ ok: boolean; text: string } | null>(null);

  function toggle() {
    says = null;
    shown = false;
    if (open) noteDraft.clear(key);
    else noteDraft.set(key, at ? { ...newDraft(object), when: 'date', date: local(at) } : newDraft(object));
  }

  // The link of a prepared annotation: the form opens filled, once; the person reads it, corrects it and saves it.
  // Applied once (the address makes a new object at each change, and the list of clusters is read again every 20 s): a corrected text is never overwritten, and the form does not reopen after the post.
  let applied = false;
  $effect(() => {
    const i = initial;
    const ok = clusters.operates(cluster);
    if (applied || !i || !ok) return;
    applied = true;
    untrack(() => {
      noteDraft.set(key, i);
    });
  });

  async function post() {
    shown = true;
    const now = Date.now();
    const parse = (v: string) => localMoment(v).ms;
    const m = momentOf(draft, now, parse);
    if (faultOf(draft, now, parse) !== null || 'fault' in m || busy) return;
    busy = true;
    try {
      await addAnnotation(cluster, noteBody(draft, m.from, m.to));
      noteDraft.clear(key);
      says = { ok: true, text: t('note.posted') };
      onposted?.();
    } catch (e) {
      const r = e instanceof ApiError ? refusalOf(e.status, e.message) : { key: 'note.failed' };
      says = { ok: false, text: t(r.key as Key, r.n === undefined ? undefined : { n: r.n }) };
    } finally {
      busy = false;
    }
  }
</script>

{#if photo}<PhotoButton {photo} title={object.name} object={{ cluster, name: object.name }} testid={`${object.kind}-photo`} />{/if}
{#if !clusters.operates(cluster)}
  <button class="act" disabled title={t('note.noRole')} data-testid="object-annotate-locked"><CurveIcon name="annotation" size={14} /> {word}</button>
  <span class="muted small" data-testid="object-annotate-why">{t('note.noRole')}. {t('note.readOnly')}</span>
{:else}
  <button class="act" aria-pressed={open} onclick={toggle} data-testid="object-annotate"><CurveIcon name="annotation" size={14} /> {word}</button>
{/if}
{#if says}<span class={says.ok ? 'muted' : 'err'} role="status" data-testid="note-says">{says.text}</span>{/if}
{#if open && (host || at)}
  <!-- In the place of the page, the page scrolls while the form is open: the drawing under it keeps its height. -->
  <div class="panel" class:placed={!!host} use:into={host} use:pageMark={host ? 'gesture' : false} data-testid="note-panel">
    <h3>{draft.scope === 'cluster' && (object.kind !== 'cluster' || !object.name) ? t('note.title.cluster') : t(object.kind === 'broker' ? 'note.title.broker' : 'note.title', { object: object.name })}</h3>
    <AnnotationForm {draft} onchange={(d) => noteDraft.set(key, d)} {fixed} {shown} />
    <p class="muted small">{t('note.local')}</p>
    <div class="row">
      <button class="go" onclick={post} disabled={busy} data-testid="note-save">{t('note.save')}</button>
      <button class="sec-b" onclick={toggle} data-testid="note-cancel">{t('note.cancel')}</button>
    </div>
  </div>
{/if}

<style>
  .panel { display: grid; gap: 0.7rem; padding: 0.8rem 1rem; border: 1px solid var(--border); border-radius: var(--radius); background: var(--panel); margin-top: 0.6rem; }
  .panel.placed { margin-top: 0; box-shadow: var(--shadow); }
  .panel h3 { margin: 0; }
  .panel p { margin: 0; font-size: var(--t2); }
  .err { color: var(--bad-ink); }
  /* At the foot of the column, the why of a missing right and what a note answered take their own line, under the buttons. */
  :global(.pied) > [data-testid='object-annotate-why'],
  :global(.pied) > [data-testid='note-says'] { order: 1; flex-basis: 100%; }
  .row { display: flex; gap: 0.5rem; }
  .row button { padding: 0.25rem 0.9rem; border-radius: 999px; font-size: var(--t2); border: 1px solid color-mix(in srgb, var(--accent) 50%, var(--border)); background: var(--panel); color: var(--menu-ink); }
  .row .go { background: var(--accent); border-color: var(--accent); color: #fff; }
  .row .go:disabled { opacity: 0.6; }
</style>
