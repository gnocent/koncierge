<script lang="ts">
  // One annotation, read in the bubble of its mark (v33, lot D4a): its text on two lines at most with "read more", who wrote it, and for an
  // operator: change it, or remove it for good. A change made by somebody else meanwhile is refused (409): their text is shown and the person
  // takes it or keeps their own. Every refusal of the server has its sentence; nothing is written to the cluster.
  import { untrack } from 'svelte';
  import { ApiError } from '../lib/api/http';
  import { changeAnnotation, getAnnotation, removeAnnotation, type Annotation } from '../lib/api/chronicle';
  import { faultOf, momentOf, newDraft, noteBody, refusalOf, type NoteDraft } from '../lib/annotations';
  import { dateTime, timeOfDay } from '../lib/format';
  import { clusters } from '../lib/clusters.svelte';
  import { local, localMoment } from '../lib/localDate';
  import { t, type Key } from '../lib/i18n';
  import { noteDraft, noteKey } from '../lib/noteDraft.svelte';
  import AnnotationForm from './AnnotationForm.svelte';

  // `bare`: what the annotation says is written by the caller; the card adds its gestures.
  let { cluster, id, onchanged, bare = false }: { cluster: string; id: number; onchanged?: () => void; bare?: boolean } = $props();

  const LONG = 110;
  /** undefined: being read; null: gone (404); `unread`: the server did not answer, which says nothing of the annotation. */
  let note = $state<Annotation | null | undefined>(undefined);
  let unread = $state(false);
  let more = $state(false);
  // What is being written lives in `noteDraft`, not here: a card built again finds its text and the fact that it was being written.
  const key = $derived(noteKey.of(cluster, id));
  const editing = $derived(noteDraft.has(key));
  const draft = $derived(noteDraft.get(key) ?? newDraft());
  let shown = $state(false);
  let busy = $state(false);
  let asking = $state(false);
  let theirs = $state<Annotation | null>(null);
  let theirsBy = $state({ by: '', at: 0 });
  let says = $state<{ ok: boolean; text: string } | null>(null);
  const parse = (v: string) => localMoment(v).ms;

  /** Reads the annotation by its number (a date moved by somebody does not lose it); null only on a 404. */
  async function read(): Promise<Annotation | null> {
    try {
      return await getAnnotation(cluster, id);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) return null;
      throw e;
    }
  }
  function load() {
    const mine = id;
    unread = false;
    note = undefined;
    asking = false;
    theirs = null;
    says = null;
    // The answer of another annotation (the person moved on meanwhile) is ignored.
    read().then(
      (a) => mine === id && (note = a),
      () => mine === id && (unread = true),
    );
  }
  $effect(() => {
    void id;
    untrack(load);
  });

  const sentence = (e: unknown, failed: Key = 'note.failed.change') => {
    const r = e instanceof ApiError ? refusalOf(e.status, e.message) : { key: failed as string };
    if (r.key === 'note.failed') r.key = failed;
    return t(r.key as Key, r.n === undefined ? undefined : { n: r.n });
  };

  function edit(a: Annotation) {
    noteDraft.set(key, { ...newDraft({ kind: a.scope, name: a.name }), nature: a.nature === 'change' ? 'change' : 'note', scope: a.scope as NoteDraft['scope'], name: a.name, text: a.text, ref: a.ref, when: 'date', date: local(a.from), span: a.to ? 'until' : '0', until: a.to ? local(a.to) : '' });
    shown = false;
    theirs = null;
    says = null;
    asking = false;
  }

  async function save(stamp: number) {
    shown = true;
    const now = Date.now();
    const m = momentOf(draft, now, parse);
    if (faultOf(draft, now, parse) !== null || 'fault' in m || busy) return;
    busy = true;
    try {
      note = await changeAnnotation(cluster, id, noteBody(draft, m.from, m.to, stamp));
      noteDraft.clear(key);
      theirs = null;
      says = { ok: true, text: t('note.changed') };
      onchanged?.();
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        // The server hands the current version in its refusal; the person's own text stays in the form.
        const cur = e.body?.current as Annotation | undefined;
        theirs = cur ?? (await read().catch(() => null));
        theirsBy = { by: String(e.body?.by ?? theirs?.author ?? ''), at: Number(e.body?.at ?? theirs?.updated ?? 0) };
        if (!theirs) says = { ok: false, text: t('note.unread') };
      } else {
        says = { ok: false, text: sentence(e) };
        if (e instanceof ApiError && e.status === 404) {
          note = null;
          noteDraft.clear(key);
        }
      }
    } finally {
      busy = false;
    }
  }

  function take() {
    note = theirs;
    theirs = null;
    noteDraft.clear(key);
  }

  async function remove() {
    if (busy) return;
    busy = true;
    try {
      await removeAnnotation(cluster, id);
      note = null;
      noteDraft.clear(key);
      says = { ok: true, text: t('note.removed') };
      onchanged?.();
    } catch (e) {
      says = { ok: false, text: sentence(e, 'note.failed.remove') };
      if (e instanceof ApiError && e.status === 404) note = null;
    } finally {
      busy = false;
      asking = false;
    }
  }
</script>

<div class="card" data-testid="note-card">
  {#if note}
    {@const a = note}
    {#if !bare}<p class="muted small" data-testid="note-card-by">{t('note.card', { who: a.author, from: dateTime(a.from) })}{#if a.ref} · <span class="mono" data-testid="note-card-ref">{a.ref}</span>{/if}</p>{/if}
    {#if editing}
      <AnnotationForm {draft} onchange={(d) => noteDraft.set(key, d)} fixed {shown} />
      {#if theirs}
        <div class="conflict" role="alert" data-testid="note-conflict">
          <strong>{t('note.conflict.title')}</strong>
          <span>{t('note.conflict.text', { text: theirs.text, by: theirsBy.by, at: theirsBy.at ? timeOfDay(theirsBy.at) : '' })}</span>
          <span class="row">
            <button class="sec-b" onclick={take} data-testid="note-take">{t('note.conflict.take')}</button>
            <button class="sec-b" onclick={() => save(theirs!.updated)} data-testid="note-keep">{t('note.conflict.keep')}</button>
          </span>
        </div>
      {/if}
      <div class="row">
        <button class="go" onclick={() => save(a.updated)} disabled={busy || theirs !== null} data-testid="note-card-save">{t('note.save')}</button>
        <button class="sec-b" onclick={() => (noteDraft.clear(key), (theirs = null))} data-testid="note-card-cancel">{t('note.cancel')}</button>
      </div>
    {:else}
      {#if !bare}
      <p class="text" class:clamp={!more} data-testid="note-card-text">{a.text}</p>
      {#if a.text.length > LONG || a.text.includes('\n')}
        <button class="link" onclick={() => (more = !more)} aria-expanded={more} data-testid="note-card-more">{more ? t('note.less') : t('note.readMore')}</button>
      {/if}
      {/if}
      {#if clusters.operates(cluster)}
        {#if asking}
          <div class="row" role="alert"><span>{t('note.removeAsk')}</span><button class="go" onclick={remove} disabled={busy} data-testid="note-remove-yes">{t('note.removeYes')}</button><button class="sec-b" onclick={() => (asking = false)}>{t('note.cancel')}</button></div>
        {:else}
          <div class="row"><button class="sec-b" onclick={() => edit(a)} data-testid="note-edit">{t('note.edit')}</button><button class="sec-b" onclick={() => (asking = true)} data-testid="note-remove">{t('note.remove')}</button></div>
        {/if}
      {/if}
    {/if}
  {:else if note === null}
    <p class="muted" data-testid="note-card-gone">{t('note.gone.one')}</p>
  {:else if unread}
    <p class="err" data-testid="note-card-unread">{t('note.unread')} <button class="link" onclick={load} data-testid="note-card-retry">{t('note.retry')}</button></p>
  {/if}
  {#if says}<p class={says.ok ? 'muted small' : 'err'} role="status" data-testid="note-card-says">{says.text}</p>{/if}
</div>

<style>
  .card { display: grid; gap: 0.45rem; }
  .card p { margin: 0; }
  .text { white-space: pre-wrap; overflow-wrap: anywhere; }
  .text.clamp { display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .link { justify-self: start; background: none; border: 0; padding: 0; color: var(--accent); cursor: pointer; font: inherit; }
  .mono { font-family: var(--mono); font-size: 0.8rem; }
  .row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
  .row button { padding: 0.2rem 0.8rem; border-radius: 999px; font-size: 0.85rem; border: 1px solid color-mix(in srgb, var(--accent) 50%, var(--border)); background: var(--panel); color: var(--menu-ink); cursor: pointer; }
  .row .go { background: var(--accent); border-color: var(--accent); color: #fff; }
  .conflict { display: grid; gap: 0.3rem; padding: 0.5rem 0.7rem; border: 1px solid var(--warn); border-radius: var(--radius); background: color-mix(in srgb, var(--warn) 10%, var(--panel)); }
  .err { color: var(--bad-ink); font-size: 0.9rem; }
</style>
