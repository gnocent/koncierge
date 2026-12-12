<script lang="ts">
  import { menuOuvert } from '../../lib/menu';
  // The button « Photo » of an object (figure 1): three gestures, none of which writes on the cluster. It adds the photo the screen
  // takes to the mail in progress, copies the constat as text, or opens the mail to the team that owns the object. A gesture whose
  // input is not given is not offered: the constat text (`copy`) and the team (`notify`) come from the screens that have them.
  import CurveIcon from '../CurveIcon.svelte';
  import type { MessagePhotoBody } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { draft } from '../../lib/draft.svelte';
  import { t, tn } from '../../lib/i18n';
  import { samePhoto, takenOf } from '../../lib/photoObjects';

  let {
    photo,
    title,
    object,
    copy,
    notify,
    team = '',
    testid = 'photo',
  }: {
    /** The photo as the screen shows it, taken at the click. */
    photo: () => MessagePhotoBody | Promise<MessagePhotoBody>;
    /** The title of the object: the draft says how many photos it already has. */
    title: string;
    /** The object and its cluster: the draft counts its photos by them (« a déjà 2 photos »), not by a title that other objects share. */
    object?: { cluster: string; name: string };
    /** The constat as text, for a ticket. */
    copy?: () => string | Promise<string>;
    /** The address that opens the mail to the team that owns the object. */
    notify?: string;
    team?: string;
    testid?: string;
  } = $props();

  let open = $state(false);
  let root = $state<HTMLSpanElement | null>(null);
  let toggle = $state<HTMLButtonElement | null>(null);
  let said = $state<{ text: string; ok: boolean; draftId?: number } | null>(null);
  let busy = $state(false);

  const taken = $derived(object ? takenOf(draft.current?.pieces ?? [], object.cluster, object.name) : draft.taken(title));
  /** Where the menu opens: fixed to the window, so that no list or panel around the button cuts it (the last problem, or the only one). */
  let at = $state('');
  function place() {
    const r = toggle?.getBoundingClientRect();
    if (!r) return;
    const right = Math.max(8, window.innerWidth - r.right);
    at = r.bottom + 240 > window.innerHeight && r.top > 240 ? `bottom:${window.innerHeight - r.top + 4}px;right:${right}px` : `top:${r.bottom + 4}px;right:${right}px`;
  }

  /** The menu shuts; a failure stays, said beside the button, until the next gesture or a click elsewhere. */
  function shut() {
    open = false;
    if (said?.ok !== false) said = null;
  }

  /** A scroll (the page, or the list around the button) moves the button: the menu follows it, and shuts when the button has left the window. */
  function follow() {
    if (!open) return;
    const r = toggle?.getBoundingClientRect();
    if (!r || r.bottom < 0 || r.top > window.innerHeight) shut();
    else place();
  }

  function outside(e: MouseEvent) {
    if (root?.contains(e.target as Node)) return;
    if (open) shut();
    else if (said) said = null;
  }

  function escape(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !open || menuOuvert()) return;
    e.stopPropagation();
    shut();
    toggle?.focus();
  }

  async function add() {
    if (busy) return;
    busy = true;
    const body = await Promise.resolve().then(photo).catch((e: unknown) => {
      said = { text: t('compose.photo.failed', { msg: e instanceof Error ? e.message : String(e) }), ok: false };
      return null;
    });
    if (!body) {
      busy = false;
      return;
    }
    busy = false;
    if ((draft.current?.pieces ?? []).some((p) => samePhoto(p, body))) {
      said = { text: t('compose.photo.twice'), ok: false };
      return;
    }
    busy = true;
    const r = await draft.add(body);
    busy = false;
    if (r.ok) said = { text: t('compose.photo.added'), ok: true, draftId: draft.current?.id };
    else if (r.code === 'too_many_pieces') said = { text: t('compose.photo.tooMany'), ok: false };
    else said = { text: t('compose.photo.failed', { msg: r.msg }), ok: false };
  }

  async function copied() {
    const text = (await copy?.()) ?? '';
    said = (await copyText(text)) ? { text: t('compose.photo.copied'), ok: true } : { text: t('compose.photo.copyFailed'), ok: false };
  }
</script>

<svelte:window onclick={outside} onkeydowncapture={escape} onresize={shut} onscrollcapture={follow} />

<span class="photo" bind:this={root}>
  <button type="button" class="act cam" bind:this={toggle} aria-expanded={open} aria-haspopup="true" aria-label={t('compose.photo')} title={t('compose.photo.title')} data-testid={`${testid}-toggle`} onclick={() => {
      if (!open) place();
      open = !open;
    }}>
    <CurveIcon name="camera" size={15} testid={`${testid}-icon`} /><span class="lab" data-testid={`${testid}-label`}>{t('compose.photo')}</span>
  </button>
  {#if !open && said && !said.ok}<p class="fail" role="status" data-testid={`${testid}-fail`}>{said.text}</p>{/if}
  {#if open}
    <div class="menu" role="group" aria-label={t('compose.photo')} style={at} data-testid={`${testid}-menu`}>
      <button type="button" disabled={busy} data-testid={`${testid}-add`} onclick={add}>
        <b>{t('compose.photo.add')}</b>
        {#if taken > 0}<span>{tn('compose.photo.has', taken, { title })}</span>{/if}
      </button>
      {#if copy}
        <button type="button" data-testid={`${testid}-copy`} onclick={copied}>
          <b>{t('compose.photo.copy')}</b>
          <span>{t('compose.photo.copy.hint')}</span>
        </button>
      {/if}
      {#if notify}
        <a href={notify} data-testid={`${testid}-notify`} onclick={shut}>
          <b>{team ? t('compose.photo.notify', { team }) : t('compose.photo.notifyNoTeam')}</b>
          <span>{t('compose.photo.notify.hint')}</span>
        </a>
      {/if}
      {#if said}
        <p class="said" class:bad={!said.ok} role="status" data-testid={`${testid}-said`}>
          {said.text}
          {#if said.ok && said.draftId}<a href={`/courriers?draft=${said.draftId}`} data-testid={`${testid}-to-draft`}>{t('compose.page.title')} ↗</a>{/if}
        </p>
      {/if}
    </div>
  {/if}
</span>

<style>
  .photo {
    position: relative;
    display: inline-flex;
    flex: none;
  }
  /* From 1300 px down the camera is alone: its word would narrow the line of the problem beside it. */
  @media (max-width: 1300px) {
    .lab {
      display: none;
    }
  }
  .fail {
    position: absolute;
    top: 100%;
    right: 0;
    z-index: 15;
    width: max-content;
    max-width: 18rem;
    margin: var(--s1) 0 0;
    padding: var(--s1) var(--s2);
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    font-size: var(--t1);
    white-space: normal;
  }
  .menu {
    position: fixed;
    z-index: 15;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    width: 19rem;
    max-width: 80vw;
    padding: var(--s1);
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    box-shadow: var(--shadow);
  }
  .menu > button,
  .menu > a {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0;
    padding: var(--s1) var(--s2);
    border: 0;
    border-radius: var(--r1);
    background: none;
    color: var(--text);
    text-align: left;
    text-decoration: none;
    font-family: inherit;
    font-weight: inherit;
    line-height: inherit;
    font-size: var(--t1);
    cursor: pointer;
  }
  .menu > button:hover,
  .menu > a:hover,
  .menu > button:focus-visible,
  .menu > a:focus-visible {
    background: var(--accent-soft);
  }
  .menu span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .said {
    margin: 0 var(--s2) var(--s1);
    font-size: var(--t1);
    color: var(--ok);
  }
  .said.bad {
    color: var(--muted);
  }
</style>
