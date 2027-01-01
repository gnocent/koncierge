<script lang="ts">
  // The sheet of a draft (figures 3 and 4 of the mock-up): the recipient, the subject and the words, then the sheet exactly as the recipient
  // will read it (the server makes it; it is shown in a frame that has no script and loads nothing from outside), or its text alone.
  // What is typed is kept on the draft after a short rest, then the sheet is made again. Exporting and copying are always allowed.
  import { onDestroy, onMount, untrack } from 'svelte';
  import Blocks from '../Blocks.svelte';
  import { ApiError, composeApi, type MessageDraft, type MessagePreview, type MessageRecipient } from '../../lib/api';
  import { loose } from '../../lib/boldNames';
  import { copyText } from '../../lib/clipboard';
  import { draft } from '../../lib/draft.svelte';
  import { dateTime } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import SendPanel from './SendPanel.svelte';

  let { d, onread, onrecipients }: { d: MessageDraft; onread?: (p: MessagePreview | null) => void; onrecipients?: (r: MessageRecipient[]) => void } = $props();

  // One sheet per draft (the page keys it on the draft's number): the fields start as the draft has them.
  let subject = $state(untrack(() => d.subject));
  let body = $state(untrack(() => d.body));
  let channels = $state<string[]>(untrack(() => [...d.channels]));
  let preview = $state<MessagePreview | null>(null);
  let recipients = $state<MessageRecipient[]>([]);
  /** What reading the recipients came to: no relay set is said as such, and so is a reading that failed. */
  let relay = $state<'wait' | 'ok' | 'none' | 'error'>('wait');
  let relayMsg = $state('');
  let view = $state<'sheet' | 'text'>('sheet');
  let saving = $state(false);
  let problem = $state('');
  let failure = $state('');
  /** The export that failed: said beside its button, apart from what a save refused (which holds the reading). */
  let exportFailure = $state('');
  /** Another tab wrote the draft since these fields were read: what was typed stays, and the other version is held for the choice. */
  let conflict = $state(false);
  let theirs = $state<MessageDraft | null>(null);
  let said = $state('');
  /** The second moment: what is shown is the preview just read, and nothing can be typed. */
  let review = $state(false);
  let reading = $state(false);
  const note = $derived(draft.results[d.id]);
  $effect(() => onread?.(preview));
  // The send panel freezes the photos too (Pieces reads this).
  $effect(() => {
    const id = review ? d.id : 0;
    draft.reviewing = id;
    return () => {
      if (draft.reviewing === id) draft.reviewing = 0;
    };
  });
  let dirty = $state(false);
  let seq = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let again: ReturnType<typeof setTimeout> | undefined;
  let queue: Promise<void> = Promise.resolve();

  const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
  /** The draft went (or may have): read only, nothing is typed, no second send. */
  const sent = $derived((d.sent_ms ?? 0) > 0);
  // The server marked the draft (it went, or may have): the panel is shut, the sheet is read only, and no second send is offered.
  $effect(() => {
    if (sent) review = false;
  });
  /** What the server says is missing for a send (`reason`): the sheet and the copy are made all the same. */
  // Without a relay there is no recipient to choose: the line above says what to set, and no other asks for one.
  const need = $derived(preview?.reason === 'no_recipient' && relay !== 'none' ? t('compose.sheet.needTo') : preview?.reason === 'no_subject' ? t('compose.sheet.needSubject') : '');
  /** The send is not offered while the server names one of these: the reason is said and no button can send. */
  const unsendable = $derived(['no_relay', 'no_recipient', 'no_subject'].includes(preview?.reason ?? ''));
  // A channel that the settings no longer have stays in the draft: it is shown, to be unticked (the server refuses it as unknown).
  const gone = $derived(relay === 'ok' ? channels.filter((c) => !recipients.some((r) => r.channel === c)) : []);
  const toChoices = $derived([
    ...recipients.map((r) => ({ value: r.channel, text: channelName(r.channel), off: review || sent })),
    ...gone.map((c) => ({ value: c, text: `${channelName(c)} (${t('compose.to.gone')})`, off: review || sent })),
  ]);
  const viewChoices = $derived([
    { value: 'sheet' as const, text: t('compose.sheet') },
    { value: 'text' as const, text: t('compose.sheet.text') },
  ]);
  const channelName = (ch: string) => (ch === 'mail' ? t('compose.to.alerts') : t('compose.to.team', { team: recipients.find((r) => r.channel === ch)?.team ?? ch.split(':')[1] ?? ch }));

  /** The sheet in its frame: no link of it can be followed (the frame is sealed, and a click on a link would only lose the reading). */
  const sealed = (html: string): string => {
    const guard = '<base target="_blank"><style>a{pointer-events:none;cursor:default}</style>';
    return /<head[^>]*>/i.test(html) ? html.replace(/<head[^>]*>/i, (m) => m + guard) : guard + html;
  };

  onMount(() => {
    draft.adopt(d);
    const back = draft.takeTyped(d.id);
    if (back) {
      subject = back.subject;
      body = back.body;
      channels = [...back.channels];
      dirty = true;
      conflict = true; // the choice is asked again: the version of the other tab, or this one
    }
    composeApi
      .messageRecipients()
      .then((r) => {
        recipients = r.items;
        onrecipients?.(r.items);
        relay = r.items.length ? 'ok' : 'none';
      })
      .catch((e) => {
        relay = 'error';
        relayMsg = msg(e);
      });
    return () => {
      clearTimeout(timer);
      clearTimeout(again);
    };
  });

  // The sheet leaves (another draft, another page): what was typed and not yet kept is kept for this draft, on its line. What another tab's version refused
  // is held by the page and comes back with the choice when the sheet opens again. A session that ended keeps nothing (the next one sees nothing of this one).
  onDestroy(() => {
    if (!dirty) return;
    if (conflict) draft.keepTyped(d.id, { subject, body, channels: [...channels] });
    else void draft.save(d.id, { subject, body, channels: [...channels] }).catch(() => {});
  });

  async function remake() {
    // While the panel is open the reading shown is the one whose token is sent: it is not made again under it.
    if (review) return;
    const mine = ++seq;
    problem = '';
    // A sheet is the mail as a recipient will read it: it needs a recipient and a subject. Said here, in words, before the server is asked.
    try {
      const p = await composeApi.previewMessage(d.id, channels);
      if (mine === seq) preview = p;
    } catch (e) {
      if (mine !== seq) return;
      preview = null;
      const code = e instanceof ApiError ? e.code : '';
      if (code === 'already_sent') {
        void draft.settle(d.id); // another tab sent it: the draft is read again, and says so
        return;
      }
      problem =
        code === 'invalid_address' ? t('compose.sheet.badAddress')
        : code === 'no_relay' ? t('compose.send.noRelay')
        : code === 'no_recipient' ? t('compose.sheet.needTo')
        : t('compose.sheet.failed', { msg: msg(e) });
    }
  }

  async function save() {
    if (!dirty || conflict) return;
    const typed = { subject, body, channels: [...channels] };
    dirty = false;
    saving = true;
    failure = '';
    try {
      await draft.save(d.id, typed);
    } catch (e) {
      // Not kept: it stays to be kept (the screen does not say « Enregistré », and nothing is read or exported on the old text).
      dirty = true;
      if (e instanceof ApiError && e.code === 'stale') {
        // Another tab changed the draft: what was typed stays on the screen, the other version is held, and the person chooses.
        conflict = true;
        theirs = await composeApi.messageDraft(d.id).catch(() => null);
      } else if (e instanceof ApiError && e.code === 'already_sent') {
        failure = t('compose.draft.sentRefused');
        void draft.settle(d.id); // the draft is read again: it is read only here too
      } else failure = t('compose.draft.failed', { msg: msg(e) });
    } finally {
      saving = false;
    }
    await remake();
  }

  async function keepMine() {
    const other = theirs ?? (await composeApi.messageDraft(d.id).catch(() => null));
    if (!other) return;
    draft.adopt(other);
    theirs = null;
    conflict = false;
    await flush();
  }

  async function takeTheirs() {
    const other = theirs ?? (await composeApi.messageDraft(d.id).catch(() => null));
    if (!other) return;
    draft.adopt(other);
    subject = other.subject;
    body = other.body;
    channels = [...other.channels];
    theirs = null;
    conflict = false;
    dirty = false;
    await (queue = queue.then(remake));
  }

  /** Keeps what was typed, now; the pending change is waited for. */
  function flush(): Promise<void> {
    clearTimeout(timer);
    queue = queue.then(save);
    return queue;
  }

  function edit() {
    dirty = true;
    said = '';
    clearTimeout(timer);
    timer = setTimeout(() => void flush(), 500);
  }

  function toggle(ch: string) {
    channels = channels.includes(ch) ? channels.filter((c) => c !== ch) : [...channels, ch];
    edit();
  }

  // The photos changed (ticked, moved, commented, removed) or another draft opened: the sheet is made again.
  const did = $derived(d.id);
  const sig = $derived(JSON.stringify((d.pieces ?? []).map((p) => [p.id, p.pos, p.kept, p.note, p.masked ?? false])));
  $effect(() => {
    void sig;
    void did;
    untrack(() => {
      // A change of the photos while the panel is open (another screen added one) is a gap: the panel closes, a new reading is needed.
      review = false;
      clearTimeout(again);
      again = setTimeout(() => (queue = queue.then(remake)), 250);
    });
  });

  /** « Relire et envoyer »: what was typed is kept, the state of the last send is read, the sheet is made again (a new token), and the send panel opens on that reading. */
  async function readAgain() {
    if (reading) return;
    reading = true;
    try {
      await flush();
      if (dirty || failure || conflict) return; // what is on the screen is not what the draft holds: nothing is read on the old text
      // Only the state is asked here (a send leaves by the button « Envoyer » alone): when the server holds a send, the screen says it and nothing is read.
      if (await draft.settle(d.id)) return;
      draft.clearNote(d.id);
      await (queue = queue.then(remake));
      review = preview !== null;
    } finally {
      reading = false;
    }
  }

  /** The panel closes (a gap, or the send is over): the sheet is made again, so that what is shown is what the draft says now. */
  function closed(stale: boolean) {
    review = false;
    if (stale) queue = queue.then(remake);
  }

  async function exportHtml() {
    exportFailure = '';
    try {
      await flush();
      if (dirty || failure || conflict) return;
      const html = await composeApi.exportMessage(d.id);
      const url = URL.createObjectURL(new Blob([html], { type: 'text/html' }));
      const a = document.createElement('a');
      a.href = url;
      a.download = `courrier-${d.id}.html`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      said = t('compose.sheet.exported');
    } catch (e) {
      exportFailure = t('compose.draft.failed', { msg: msg(e) });
    }
  }

  async function copy() {
    if (!preview) return;
    said = (await copyText(loose(preview.text))) ? t('compose.sheet.copied') : t('compose.photo.copyFailed');
  }
</script>

<section class="sheet" data-testid="sheet">
  <div class="to">
    {#if toChoices.length}
      <Blocks label={t('compose.to')} choices={toChoices} values={channels} ontoggle={toggle} name="sheet-to" />
    {:else if relay === 'none'}
      <p class="ban warn" data-testid="sheet-norelay">{t('compose.send.noRelay')} <a href="/settings?section=alerts">{t('compose.send.noRelay.link')} ↗</a></p>
    {:else if relay === 'error'}
      <p class="ban warn" role="alert" data-testid="sheet-recipients-failed">{t('compose.sheet.failed', { msg: relayMsg })}</p>
    {:else}
      <b>{t('compose.to')}</b> <span class="muted">{t('compose.to.none')}</span>
    {/if}
  </div>

  <label class="field">
    <span>{t('compose.draft.subject')}</span>
    <input type="text" bind:value={subject} oninput={edit} disabled={review || sent} data-testid="sheet-subject" />
  </label>
  <label class="field">
    <span>{t('compose.draft.body')}</span>
    <textarea rows="3" bind:value={body} oninput={edit} disabled={review || sent} data-testid="sheet-body"></textarea>
  </label>
  <p class="state" data-testid="sheet-state">{saving ? t('compose.draft.saving') : dirty || failure || conflict ? '' : t('compose.draft.saved')}</p>
  {#if conflict}
    <div class="ban warn" role="alert" data-testid="sheet-changed">
      <span>{t('compose.draft.conflict')}</span>
      <button type="button" data-testid="sheet-keep" onclick={keepMine}>{t('compose.draft.conflict.keep')}</button>
      <button type="button" data-testid="sheet-take" onclick={takeTheirs}>{t('compose.draft.conflict.take')}</button>
    </div>
  {/if}
  {#if failure}<p class="ban warn" role="alert" data-testid="sheet-failure">{failure}</p>{/if}

  <div class="views">
    <Blocks label={t('compose.sheet')} choices={viewChoices} value={view} onchange={(v) => (view = v)} name="sheet-tab" bare />
  </div>

  {#if sent}<p class="ban info" data-testid="sheet-sent">{t('compose.sent.readonly', { at: dateTime(d.sent_ms ?? 0) })}</p>{/if}
  {#if need}<p class="ban info" data-testid="sheet-need" data-reason={preview?.reason}>{need}</p>{/if}
  {#if problem}
    <p class="ban warn" role="alert" data-testid="sheet-problem">{problem}</p>
  {:else if !preview && (relay === 'none' || relay === 'error')}
    <!-- the server could not make the sheet: the reason is said above, the export stays -->
  {:else if !preview}
    <p class="muted" data-testid="sheet-loading">{t('common.loading')}</p>
  {:else if view === 'sheet'}
    <iframe title={t('compose.sheet.frame')} sandbox="" srcdoc={sealed(preview.html)} referrerpolicy="no-referrer" data-testid="sheet-frame"></iframe>
  {:else}
    <pre data-testid="sheet-text">{preview.text}</pre>
  {/if}
  {#if preview && preview.excluded > 0}
    <p class="muted" data-testid="sheet-excluded">{tn('compose.sheet.excluded', preview.excluded, { n: preview.excluded })}</p>
  {/if}

  <div class="acts">
    <button type="button" data-testid="sheet-export" onclick={exportHtml}>{t('compose.export')}</button>
    <button type="button" data-testid="sheet-copy" disabled={!preview} onclick={copy}>{t('compose.copyText')}</button>
    {#if !review && !sent}
      <button type="button" class="go" data-testid="compose-review" disabled={!preview || unsendable || reading || saving || conflict} onclick={readAgain}>{t('compose.review')}</button>
    {/if}
  </div>
  {#if review && preview}
    <SendPanel {d} {preview} onback={() => (review = false)} onclose={closed} />
  {/if}
  {#if note}
    {#if note.kind === 'sent'}
      <div class="result" role="status" data-testid="send-result">
        <b>{note.title?.()}</b>
        <span>{note.text()}</span>
        {#if note.gap}<span class="warnline" data-testid="send-log-gap">{t('compose.send.logGap')}</span>{/if}
        <a href="/courriers?tab=sent" data-testid="send-to-sent">{t('compose.result.toSent')} ↗</a>
      </div>
    {:else if note.kind === 'unknown'}
      <p class="ban warn" role="alert" data-testid="send-unknown"><b>{note.title?.()}</b> {note.text()}</p>
    {:else}
      <p class="ban warn" role="alert" data-testid="send-error">{note.text()}</p>
    {/if}
  {/if}
  {#if exportFailure}<p class="ban warn" role="alert" data-testid="sheet-export-failure">{exportFailure}</p>{/if}
  {#if said}<p class="muted" role="status" data-testid="sheet-said">{said}</p>{/if}
</section>

<style>
  .sheet {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .to,
  .views,
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
  .result {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
  .warnline {
    color: var(--warn);
  }
  .go {
    font-weight: 600;
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
  }
  .field {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .field input,
  .field textarea {
    width: 100%;
    box-sizing: border-box;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    line-height: inherit;
  }
  .state,
  .muted {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  iframe {
    width: 100%;
    height: min(70vh, 42rem);
    background: #fff;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
  }
  pre {
    margin: 0;
    padding: var(--s3) var(--s4);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    font-size: var(--t1);
  }
  .ban {
    margin: 0;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .ban.info {
    border-color: var(--accent-ring);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .ban.warn {
    border-color: color-mix(in srgb, var(--warn) 60%, transparent);
    background: color-mix(in srgb, var(--warn) 10%, var(--surface));
  }
</style>
