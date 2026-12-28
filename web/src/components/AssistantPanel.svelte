<script module lang="ts">
  // Kept out of the component: an answer that opens another screen may mount the panel again in the same cycle, and what it knows
  // (the answers already read, the address, whether the person has acted since the reading began) must not be lost nor moved on.
  let lues: number | null = null;
  let adresse = '';
  let entree = false;
</script>

<script lang="ts">
  // The chat block, the last of the column on the right: questions, answers written as
  // they come with the links of the screens as buttons, and the tools each
  // answer called.
  import { PANEL, onEscape } from '../lib/keys';
  import { onDestroy, tick, untrack } from 'svelte';
  import { phrases, phrasesReponse } from '../lib/aide/phrases';
  import { lecteur } from '../lib/aide/lecteur.svelte';
  import Guide from './aide/Guide.svelte';
  import { voix } from '../lib/aide/voix.svelte';
  import { assistant, segments, type Segment } from '../lib/assistant.svelte';
  import { assistantContext } from '../lib/assistant-context';
  import { t, tn } from '../lib/i18n';
  import { prefs } from '../lib/prefs.svelte';
  import { router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import AssistantExchange, { emphasize, firstSentence, group } from './AssistantExchange.svelte';
  import { arrange, fold } from '../lib/answer-layout';
  import AnswerFold from './AnswerFold.svelte';
  import AnswerChart from './AnswerChart.svelte';
  import ChartSkeleton from './ChartSkeleton.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import { autoSends } from '../lib/wav';
  import type { DictationEnd } from '../lib/wav';
  import { dictation, start as micStart, stop as micStop, cancel as micCancel, setDictationSink, MAX_SECONDS, SEND_DELAY_SECONDS } from '../lib/dictation.svelte';

  let list = $state<HTMLElement | null>(null);
  // The object of the screen, when there is one: the questions offered and the prompt follow its type.
  const onScreen = $derived(assistantContext(router.route));
  const examples = $derived(
    onScreen
      ? ([1, 2, 3] as const).map((i) => t(`assistant.example.${onScreen.type}.${i}`))
      : [t('assistant.example1'), t('assistant.example2'), t('assistant.example3')],
  );
  const prompt = $derived(onScreen ? t(`assistant.placeholder.${onScreen.type}`) : t('assistant.placeholder'));
  // With several models, the person picks one, sees which answered, and may
  // put the last question to another to compare.
  const several = $derived(assistant.models.length > 1);
  const last = $derived(assistant.messages.at(-1));
  const exchanges = $derived.by(() => {
    const g = group(assistant.messages);
    return g.length || !assistant.live ? g : [{ answers: [] }];
  });
  // Offered after an answer of another model, or after an error when the model chosen now is not the one that failed.
  const again = $derived(
    several && !assistant.busy && (assistant.error ? !!assistant.failedModel && assistant.failedModel !== assistant.chosen : last?.role === 'assistant' && !!last.model && last.model !== assistant.chosen),
  );

  $effect(() => {
    void assistant.messages.length;
    void assistant.busy;
    void assistant.live?.text;
    void assistant.live?.steps.length;
    tick().then(() => list?.scrollTo({ top: list.scrollHeight }));
  });

  // The voice: the answer is read once it is finished (not the ones that were there when the panel opened).
  lues ??= assistant.messages.length;
  $effect(() => {
    const n = assistant.messages.length;
    const fini = !assistant.busy && !assistant.live && last?.role === 'assistant';
    untrack(() => {
      if (lues === null || n < lues) lues = n;
      if (!fini || n === lues) return;
      lues = n;
      // An answer that lights the screen is heard zone by zone (Explication), not read whole as well.
      if (prefs.voix && last && !last.guide) {
        entree = false;
        voix.lire(phrasesReponse(last.content), { qui: 'assistant' });
      }
    });
  });

  // The voice of the server is asked for the first piece while the answer is written: the sentence of the first step it lights, else the first
  // sentence of the text once a second has begun.
  $effect(() => {
    const live = assistant.live;
    if (!live || !prefs.voix) return;
    const say = live.steps.find((s) => s.tool === 'open_screen' && s.ok)?.args?.steps;
    const premier = Array.isArray(say) ? (say[0] as { say?: unknown } | undefined)?.say : undefined;
    const ph = typeof premier === 'string' && premier.trim() ? [phrases({ titre: '', quoi: '', regarder: '', phrase: premier })[0]] : phrasesReponse(live.text).length > 1 ? [phrasesReponse(live.text)[0]] : [];
    if (ph.length && ph[0]) untrack(() => voix.amorcer(ph));
  });

  /** The reading of an answer ends; the one of an explanation (the bubble) is not the panel's. */
  function taireReponse() {
    if (voix.qui === 'assistant') voix.arreter();
  }

  // The person's own change of screen cuts the reading; the one the answer opens itself (before any action of the person) does not.
  $effect(() => {
    const agit = () => (entree = true);
    addEventListener('pointerdown', agit, true);
    addEventListener('keydown', agit, true);
    addEventListener('popstate', agit);
    return () => {
      removeEventListener('pointerdown', agit, true);
      removeEventListener('keydown', agit, true);
      removeEventListener('popstate', agit);
    };
  });
  $effect(() => {
    const now = router.path + router.search;
    untrack(() => {
      const was = adresse;
      adresse = now;
      if (was && was !== now && entree) taireReponse();
    });
  });
  function parler() {
    if (prefs.voix) {
      prefs.setVoix(false);
      voix.arreter();
    } else {
      prefs.setVoix(true);
      voix.rearmer();
    }
  }

  /** The assistant's veil over the screen ends where the person writes or sends. */
  function sansVoile() {
    if (lecteur.ouvert && lecteur.source === 'assistant') lecteur.fermer();
  }

  function submit(e?: Event) {
    e?.preventDefault();
    sansVoile();
    taireReponse();
    stopTimer();
    cancelled = false;
    done = false;
    const q = assistant.draft;
    assistant.draft = '';
    assistant.send(q);
  }

  // The dictation: the text lands at the cursor of the draft and is never sent.
  let input = $state<HTMLTextAreaElement | null>(null);
  let done = $state(false);
  const insecure = $derived(typeof window !== 'undefined' && !window.isSecureContext);
  const recording = $derived(dictation.state === 'recording');
  const waiting = $derived(dictation.state === 'transcribing');
  // The delay of the hands-free sending: the seconds left (0 = no delay), counted down by one timer of the panel.
  let left = $state(0);
  let timer: ReturnType<typeof setInterval> | undefined;
  let cancelled = $state(false);
  const counting = $derived(left > 0);
  const dictating = $derived(recording || waiting || dictation.starting || counting);
  function stopTimer() {
    if (timer !== undefined) clearInterval(timer);
    timer = undefined;
    left = 0;
  }
  function arm() {
    left = SEND_DELAY_SECONDS;
    timer = setInterval(() => {
      if (--left > 0) return;
      const q = assistant.draft;
      stopTimer();
      if (!assistant.busy && q.trim()) submit();
      else cancelled = true;
    }, 1000);
  }
  // Taking the hand back: the text stays; `focus` puts the cursor at the end of the field.
  function cancelSend(focus = false) {
    if (!counting) return;
    stopTimer();
    cancelled = true;
    if (focus && input) {
      input.focus();
      input.setSelectionRange(input.value.length, input.value.length);
    }
  }
  // The band goes calm after a quarter of the silence only: the short pauses between words must not make it flicker.
  const calm = $derived(dictation.quiet >= 0.25);
  const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`;
  // The last bars of the level, one per block heard.
  let bars = $state<number[]>([]);
  $effect(() => {
    // untrack: the effect writes `bars`, it must not depend on it (it would loop).
    if (recording) { const lv = dictation.level; bars = [...untrack(() => bars).slice(-23), lv]; }
    else bars = [];
  });

  // Where the text goes: the selection of the draft at the click that started, the end of the draft when it is gone or the panel is closed.
  let at: [number, number] | null = null;
  let mounted = true;
  async function insert(text: string, ended: DictationEnd) {
    const d = assistant.draft;
    const [a, b] = mounted && at ? [Math.min(at[0], d.length), Math.min(at[1], d.length)] : [d.length, d.length];
    const sep = a > 0 && !/\s$/.test(d.slice(0, a)) ? ' ' : '';
    assistant.draft = (d.slice(0, a) + sep + text + d.slice(b)).slice(0, 4000);
    if (!mounted) return;
    done = true;
    await tick();
    const pos = Math.min(a + sep.length + text.length, assistant.draft.length);
    input?.focus();
    input?.setSelectionRange(pos, pos);
    if (input) input.scrollTop = input.scrollHeight;
    // A panel closed and reopened meanwhile is a new instance whose `hands` is false: it never arms.
    if (mounted && autoSends(ended, text, hands) && !assistant.busy) arm();
  }
  setDictationSink(insert);
  // Closing the panel: a recording is given up (microphone released, nothing sent); a transcription ends and its text joins the draft.
  onDestroy(() => {
    mounted = false;
    stopTimer();
    // Closed or folded (not mounted again by an answer that opens a screen): nothing is read, and the next opening starts afresh.
    if (!assistant.open) {
      lues = null;
      taireReponse();
    }
    if (dictation.state === 'recording' || dictation.starting) micCancel();
  });

  // The mode read at the click: unticking the box while recording does not change this recording.
  let hands = $state(false);

  async function mic() {
    done = false;
    cancelled = false;
    if (recording) {
      await micStop();
    } else {
      const n = assistant.draft.length;
      at = [input?.selectionStart ?? n, input?.selectionEnd ?? n];
      hands = prefs.handsFree;
      await micStart({ handsFree: hands });
    }
  }

  $effect(() =>
    onEscape(PANEL, () => {
      if (counting) cancelSend(true);
      else if (recording) micCancel();
      else if (voix.qui === 'assistant') voix.arreter();
      else return false;
      return true;
    }),
  );

  function key(e: KeyboardEvent) {
    if (counting) {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        cancelSend(true);
        return;
      }
      // Any other key takes the hand back: an arrow pressed to go and fix a word makes no input event. Enter sends now.
      if (e.key !== 'Enter' && !['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) cancelSend();
    }
    if (e.key === 'Enter' && !e.shiftKey) submit(e);
  }
</script>

{#snippet steps(list: { tool: string; ok: boolean; error?: string; args?: Record<string, unknown> }[])}
  {#if list.length}
    <div class="steps" aria-label={t('assistant.steps')}>
      {#each list as s, j (j)}
        <span class="step" class:failed={!s.ok} title={s.error ?? JSON.stringify(s.args ?? {})}>{s.tool}</span>
      {/each}
    </div>
  {/if}
{/snippet}

{#snippet seg(parts: Segment[], writing: boolean, emph: boolean)}
  {#each parts as s, k (k)}
    {#if s.kind === 'md'}
      <!-- eslint-disable-next-line svelte/no-at-html-tags: escaped by render, links to screens only -->
      <div class="md" class:writing={writing && k === parts.length - 1}>{@html emph && k === parts.findIndex((x) => x.kind === 'md') ? emphasize(s.html) : s.html}</div>
    {:else if s.kind === 'chart'}
      <AnswerChart chart={s.chart} />
    {:else}
      <ChartSkeleton kind={s.chart} />
    {/if}
  {/each}
{/snippet}

{#snippet body(parts: Segment[], writing: boolean)}
  {#if writing}
    {@render seg(parts, true, false)}
  {:else}
    {@const f = fold(arrange(parts))}
    {@render seg(f.shown, false, true)}
    {#if f.hidden.length}<AnswerFold>{@render seg(f.hidden, false, false)}</AnswerFold>{/if}
  {/if}
{/snippet}

<div class="panel" role="region" aria-label={t('assistant.title')} data-testid="assistant-panel">
  {#if assistant.messages.length || voix.disponible}
    <header>
      {#if assistant.messages.length}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex: the bubble opens on focus, for the keyboard -->
        <span class="aide" tabindex="0" role="img" aria-label={t('assistant.notice')} use:tip={t('assistant.notice')} data-testid="assistant-notice-tip">i</span>
      {:else}<span></span>{/if}
      <span class="droite">
        {#if voix.qui === 'assistant' && voix.attend}<small class="attend" role="status" data-testid="assistant-voix-attend">{t('aide.voix.attend')}</small>{/if}
        {#if voix.disponible}
          <button type="button" class="ghost voix" aria-pressed={prefs.voix} onclick={parler} title={t(prefs.voix ? 'aide.voix.arreter' : 'aide.voix.lire')} aria-label={t(prefs.voix ? 'aide.voix.arreter' : 'aide.voix.lire')} data-testid="assistant-voix">
            <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="M2 6h2.5L8 3v10L4.5 10H2Z" fill="currentColor" /><path d="M10.5 5.5a3.6 3.6 0 0 1 0 5M12.4 3.6a6.2 6.2 0 0 1 0 8.8" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" opacity={prefs.voix ? 1 : 0.35} /></svg>
          </button>
        {/if}
        {#if assistant.messages.length}<button class="ghost" onclick={() => { sansVoile(); taireReponse(); assistant.reset(); }} data-testid="assistant-new">{t('assistant.new')}</button>{/if}
      </span>
    </header>
  {/if}
  {#if several}
    <div class="models" role="group" aria-label={t('assistant.models')} data-testid="assistant-models">
      {#each assistant.models as m (m.name)}
        <button aria-pressed={m.name === assistant.chosen} disabled={assistant.busy || dictating} onclick={() => assistant.choose(m.name)}>{m.label}</button>
      {/each}
    </div>
  {/if}
  <div class="list" bind:this={list} data-testid="assistant-messages">
    {#if onScreen}
      {@const where = onScreen.type === 'cluster' ? '' : ` · ${onScreen.cluster}`}
      <p class="screen" data-testid="assistant-screen">
        <span class="what">{t('assistant.screen')}</span>
        <b title={`${t(`assistant.screen.${onScreen.type}`)} ${onScreen.name}${where}`}>{t(`assistant.screen.${onScreen.type}`)} {onScreen.name}{where}</b>
      </p>
    {/if}
    {#if !assistant.messages.length && !assistant.live}
      <p class="notice" data-testid="assistant-notice">{t('assistant.notice')}</p>
      <div class="examples">
        {#each examples as ex (ex)}
          <button disabled={dictating} onclick={() => assistant.send(ex)}>{ex}</button>
        {/each}
      </div>
    {/if}
    {#each exchanges as ex, e (e)}
      {@const isLast = e === exchanges.length - 1}
      <AssistantExchange question={ex.question?.content} summary={firstSentence(ex.answers.at(-1)?.content ?? '')} last={isLast}>
        {#each ex.answers as m, i (i)}
          <div class="msg assistant" data-testid="assistant-assistant">
            {#if several && m.label}<p class="by" data-testid="assistant-by">{m.label}</p>{/if}
            {#if m.guide}
              <!-- The zones lit first: the text says it again, one click away. -->
              <Guide guide={m.guide} />
              {#if m.content.trim()}<details class="whole" data-testid="assistant-whole"><summary>{t('aide.guide.texte')}</summary>{@render body(segments(m.content, m.charts), false)}</details>{/if}
            {:else}
              {@render body(segments(m.content, m.charts), false)}
            {/if}
            {#if m.omitted}
              <p class="omitted" data-testid="chart-omitted"><CurveIcon name="caution" size={16} testid="omitted-icon" />{tn('chart.omitted', m.omitted)}</p>
            {/if}
            {@render steps(m.steps ?? [])}
          </div>
        {/each}
        {#if ex.question?.failed}<p class="bad" data-testid="assistant-error">{t('assistant.error', { msg: ex.question.failed })}</p>{/if}
        {#if isLast}
          {#if again}
            <button class="again" disabled={dictating} onclick={() => { sansVoile(); assistant.again(); }} data-testid="assistant-again">{t('assistant.again', { model: assistant.chosenLabel })}</button>
          {/if}
          {#if assistant.live}
            {@const live = assistant.live}
            <div class="msg assistant live" data-testid="assistant-live">
              {#if live.text}{@render body(segments(live.text, [], live.kinds), true)}{/if}
              {#if !live.text || live.tool}
                <p class="thinking" data-testid="assistant-thinking" aria-live="polite">
                  <span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
                  {live.tool ? t('assistant.calling', { tool: live.tool }) : live.steps.length ? t('assistant.writing') : t('assistant.thinking')}
                </p>
              {/if}
              {@render steps(live.steps)}
            </div>
          {/if}
        {/if}
      </AssistantExchange>
    {/each}
  </div>
  <form onsubmit={submit}>
    {#if recording}
      <div class="enr" class:calme={calm} data-testid="assistant-mic-recording" aria-live="off">
        <span class="pastille"></span>
        <b class="mono">{clock(dictation.elapsed)} / {clock(MAX_SECONDS)}</b>
        <span class="onde" aria-hidden="true">{#each bars as v, i (i)}<i style:height="{Math.round(3 + Math.min(1, v * 3) * 14)}px"></i>{/each}</span>
        {#if calm}<span class="sil" style:width={prefs.reducedMotion ? '100%' : `${Math.round(dictation.quiet * 100)}%`} data-testid="assistant-mic-quiet"></span>{/if}
      </div>
    {:else}
      <textarea
        rows="2"
        placeholder={waiting ? t('assistant.mic.wait.placeholder') : prompt}
        aria-label={prompt}
        maxlength="4000"
        bind:this={input}
        bind:value={assistant.draft}
        disabled={waiting}
        class:fait={done}
        oninput={() => {
          sansVoile();
          done = false;
          cancelSend();
        }}
        onpointerdown={() => cancelSend()}
        onkeydown={key}
        data-testid="assistant-input"
      ></textarea>
    {/if}
    {#if assistant.dictation}
      {#if insecure}
        <span class="tipwrap" use:tip={t('assistant.mic.insecure')}>
          <button type="button" class="mic" disabled aria-label={t('assistant.mic')} data-testid="assistant-mic"><CurveIcon name="micro" size={24} testid="assistant-mic-icon" /></button>
        </span>
      {:else}
        <button
          type="button"
          class="mic"
          class:rec={recording}
          class:wait={waiting}
          disabled={waiting || dictation.starting || assistant.busy || counting}
          title={recording ? t('assistant.mic.stop') : prefs.handsFree ? t('assistant.mic.handsfree') : t('assistant.mic')}
          aria-label={recording ? t('assistant.mic.stop') : waiting ? t('assistant.mic.wait') : t('assistant.mic')}
          onclick={mic}
          data-testid="assistant-mic"
          data-state={dictation.state}
        >
          <CurveIcon name={recording ? 'micro-stop' : 'micro'} size={24} testid="assistant-mic-icon" />
          {#if waiting}<u></u>{/if}
        </button>
      {/if}
    {/if}
    {#if assistant.busy}
      <button type="button" onclick={() => assistant.stop()} data-testid="assistant-stop">{t('assistant.stop')}</button>
    {:else}
      <button type="submit" aria-pressed="true" disabled={!assistant.draft.trim() || recording || waiting}>{t('assistant.send')}</button>
    {/if}
  </form>
  {#if counting}
    <p class="envoi" data-testid="assistant-mic-countdown">
      <b role="status">{t('assistant.mic.hf.sending', { n: left })}</b>
      <span class="jauge" aria-hidden="true" style:--d="{SEND_DELAY_SECONDS}s"><i></i></span>
      <button type="button" onclick={() => cancelSend(true)} data-testid="assistant-mic-fix">{t('assistant.mic.hf.fix')} <kbd>{t('assistant.mic.hf.esc')}</kbd></button>
    </p>
  {:else if recording && hands}
    <p class="micmsg {dictation.noisy ? 'warn' : 'ok'}" role="status" data-testid="assistant-mic-hint" data-reason={dictation.noisy ? 'noisy' : 'handsfree'}>{t(dictation.noisy ? 'assistant.mic.hf.noisy' : 'assistant.mic.hf.hint')}</p>
  {:else if cancelled}
    <p class="micmsg ok" role="status" data-testid="assistant-mic-state" data-reason="cancelled">{t('assistant.mic.hf.cancelled')}</p>
  {:else if dictation.state === 'error' && dictation.error}
    <p class="micmsg {dictation.error === 'silent' ? 'warn' : 'bad'}" role="status" data-testid="assistant-mic-state" data-reason={dictation.error}>{t(`assistant.mic.${dictation.error}`)}</p>
  {:else if done && dictation.state === 'idle'}
    <p class="micmsg ok" role="status" data-testid="assistant-mic-state" data-reason="done">{t('assistant.mic.done')}</p>
  {/if}
</div>

<style>
  /* The last block of the column: it takes the height that is left, the list scrolls and the input stays at the bottom. */
  .panel {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    color: var(--text);
    overscroll-behavior: contain;
  }
  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 0 0 0.3rem;
  }
  .aide {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.1rem;
    height: 1.1rem;
    border: 1px solid var(--muted);
    border-radius: 50%;
    font-size: 0.7rem;
    font-style: italic;
    color: var(--muted);
    cursor: help;
  }
  .attend {
    color: var(--muted);
    font-size: var(--t3);
  }
  .droite {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
  }
  .voix[aria-pressed='true'] {
    color: var(--accent);
  }
  .ghost {
    border: none;
    background: none;
    box-shadow: none;
    font-size: 0.82rem;
    padding: 0.2rem 0.4rem;
    color: var(--muted);
  }
  /* The models, one block each, the one asked pressed. */
  .models {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    padding: 0.3rem 0 0.45rem;
    border-bottom: 1px solid var(--border);
  }
  .models button {
    font-size: 0.78rem;
    padding: 0.15rem 0.55rem;
    background: var(--surface);
    border-color: var(--border);
  }
  .models button[aria-pressed='true'] {
    border-color: var(--accent);
    color: var(--accent);
  }
  .msg .by {
    font-size: 0.72rem;
    font-weight: 600;
    color: var(--text);
    margin-bottom: 0.25rem;
  }
  .again {
    align-self: flex-start;
    font-size: 0.82rem;
    background: var(--surface);
    border-color: var(--accent);
    color: var(--accent);
  }
  .again::before {
    content: '↻ ';
  }
  /* The end of the list stops the wheel: the screen under it stays put. */
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 0.4rem 0;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .notice {
    font-size: 0.82rem;
    margin: 0;
    color: var(--text);
  }
  .examples {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }
  .examples button {
    text-align: left;
    font-size: 0.85rem;
    background: var(--surface);
    border-color: var(--border);
  }
  .examples button:hover {
    border-color: var(--accent);
  }
  .msg {
    border-radius: var(--radius);
    padding: 0.5rem 0.65rem;
    font-size: 0.88rem;
    overflow-wrap: anywhere;
  }
  .msg p {
    margin: 0;
    white-space: pre-wrap;
  }
  .assistant {
    background: var(--surface);
    border: 1px solid var(--border);
  }
  .md :global(p) {
    margin: 0 0 0.4rem;
  }
  .md :global(p:last-child) {
    margin-bottom: 0;
  }
  .md :global(ul) {
    margin: 0.2rem 0 0.4rem;
    padding-left: 1.1rem;
  }
  /* The links of an answer are buttons to the screens. */
  .md :global(a) {
    display: inline-block;
    padding: 0 0.45rem;
    margin: 0.05rem 0;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
    text-decoration: none;
    line-height: 1.5;
    transition:
      background-color var(--fast) var(--ease),
      color var(--fast) var(--ease),
      transform var(--fast) var(--ease);
  }
  .md :global(a:hover),
  .md :global(a:focus-visible) {
    background: var(--accent);
    color: var(--surface);
    text-decoration: none;
    transform: translateY(-1px);
  }
  .md :global(a::after) {
    content: ' →';
  }
  /* Tables and code of an answer. */
  .md :global(.table) {
    overflow-x: auto;
    margin: 0.3rem 0 0.5rem;
  }
  .md :global(table) {
    border-collapse: collapse;
    width: 100%;
    font-size: 0.8rem;
  }
  .md :global(th),
  .md :global(td) {
    border: 1px solid var(--border);
    padding: 0.2rem 0.45rem;
    text-align: left;
    vertical-align: top;
    /* A column is never narrower than its words: the table slides under the finger instead. */
    overflow-wrap: break-word;
  }
  .md :global(th) {
    background: var(--surface);
    font-weight: 600;
  }
  .md :global(tbody tr:nth-child(even)) {
    background: color-mix(in srgb, var(--text) 4%, transparent);
  }
  .md :global(td a::after) {
    content: '';
  }
  .md :global(pre) {
    margin: 0.3rem 0;
    padding: 0.4rem 0.55rem;
    overflow-x: auto;
    font-family: var(--mono, monospace);
    font-size: 0.78rem;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  .omitted {
    display: flex;
    align-items: flex-start;
    gap: 0.4rem;
    font-size: 0.8rem;
    color: var(--warn-ink, var(--muted));
    margin-top: 0.4rem;
  }
  .writing :global(p:last-child)::after {
    content: '▍';
    margin-left: 0.1rem;
    color: var(--text);
    animation: blink 1s steps(2) infinite;
  }
  .steps {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
    margin-top: 0.45rem;
  }
  .step {
    font-size: 0.72rem;
    font-family: var(--mono, monospace);
    color: var(--muted);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0 0.45rem;
  }
  .step.failed {
    border-style: dashed;
  }
  .thinking {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.85rem;
    color: var(--text);
  }
  .dots {
    display: inline-flex;
    gap: 3px;
  }
  .dots i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent);
    animation: bounce 1.1s var(--ease) infinite;
  }
  .dots i:nth-child(2) {
    animation-delay: 0.15s;
  }
  .dots i:nth-child(3) {
    animation-delay: 0.3s;
  }
  @keyframes bounce {
    0%,
    80%,
    100% {
      transform: translateY(0);
      opacity: 0.45;
    }
    40% {
      transform: translateY(-4px);
      opacity: 1;
    }
  }
  @keyframes blink {
    50% {
      opacity: 0;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .dots i,
    .writing :global(p:last-child)::after {
      animation: none;
      opacity: 1;
    }
  }
  .bad {
    color: var(--red);
    font-size: 0.85rem;
    margin: 0;
  }
  /* The object of the screen, on one line at the head of the body: a long name is cut, whole in its title. */
  .screen {
    display: flex;
    gap: 0.3rem;
    margin: 0;
    padding: 0;
    font-size: 0.8rem;
  }
  .screen .what {
    color: var(--muted);
    flex: none;
  }
  .screen b {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }
  form {
    display: flex;
    gap: 0.4rem;
    padding: 0.6rem 0 0;
    border-top: 1px solid var(--border);
  }
  form > :global(.tipwrap) {
    display: flex;
    align-self: flex-end;
    flex: none;
  }
  form button {
    align-self: flex-end;
    height: 2.3rem;
    white-space: nowrap;
  }
  .mic {
    position: relative;
    width: 2.3rem;
    padding: 0;
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .mic:disabled {
    cursor: default;
  }
  .mic:disabled :global(svg) {
    filter: grayscale(1);
    opacity: 0.7;
  }
  .mic.wait {
    opacity: 1;
  }
  .mic.wait :global(svg) {
    filter: none;
    opacity: 1;
    animation: bob 1.1s ease-in-out infinite;
  }
  .mic.wait u {
    position: absolute;
    inset: -1px;
    border-radius: var(--radius);
    border: 2px solid transparent;
    border-top-color: var(--accent);
    border-right-color: var(--accent-2);
    animation: spin 1s linear infinite;
  }
  .mic.rec {
    border-color: var(--bad);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--bad) 22%, transparent);
  }
  .enr {
    flex: 1;
    min-width: 0;
    height: 3.2rem;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0 0.55rem;
    border: 1px solid color-mix(in srgb, var(--bad) 50%, var(--border));
    border-radius: var(--radius);
    background: linear-gradient(180deg, color-mix(in srgb, var(--bad) 8%, var(--surface)), var(--surface));
  }
  .enr {
    position: relative;
    overflow: hidden;
  }
  .enr .sil {
    position: absolute;
    left: 0;
    bottom: 0;
    height: 4px;
    background: linear-gradient(90deg, var(--series-4), var(--series-2) 70%, var(--series-3));
    border-radius: 0 3px 0 0;
  }
  .enr.calme {
    border-color: color-mix(in srgb, var(--series-2) 60%, var(--border));
    background: linear-gradient(180deg, color-mix(in srgb, var(--series-2) 9%, var(--surface)), var(--surface));
  }
  .enr.calme .pastille {
    animation: none;
    opacity: 0.55;
  }
  .enr b {
    font-size: 0.84rem;
    white-space: nowrap;
    font-weight: 600;
  }
  .pastille {
    width: 0.65rem;
    height: 0.65rem;
    border-radius: 50%;
    flex: none;
    background: radial-gradient(circle at 35% 30%, #ffb199, var(--bad) 55%, #8f1d1d);
    animation: pulse 1.2s ease-out infinite;
  }
  .onde {
    display: flex;
    align-items: center;
    gap: 2px;
    height: 20px;
    margin-left: auto;
    min-width: 0;
    overflow: hidden;
  }
  .onde i {
    display: block;
    width: 3px;
    border-radius: 2px;
    background: linear-gradient(180deg, var(--series-4), var(--series-2));
    flex: none;
  }
  textarea:disabled {
    opacity: 0.65;
  }
  textarea.fait {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-ring);
  }
  .micmsg {
    margin: 0;
    padding: 0.3rem 0 0;
    font-size: 0.78rem;
  }
  .micmsg.bad {
    color: var(--bad-ink);
  }
  .micmsg.warn {
    color: var(--warn-ink);
  }
  .micmsg.ok {
    color: var(--muted);
  }
  .envoi {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin: 0;
    padding: 0.3rem 0 0;
    font-size: 0.78rem;
  }
  .envoi b {
    white-space: nowrap;
  }
  .jauge {
    flex: 1;
    min-width: 3rem;
    height: 7px;
    border-radius: 4px;
    background: var(--layer);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  .jauge i {
    display: block;
    height: 100%;
    width: 100%;
    border-radius: 4px;
    background: linear-gradient(90deg, var(--accent), var(--accent-2));
    animation: drain var(--d) linear forwards;
  }
  .envoi button {
    height: 1.6rem;
    padding: 0 0.5rem;
    font-size: 0.76rem;
    white-space: nowrap;
  }
  .envoi kbd {
    font-family: var(--mono);
    font-size: 0.72rem;
    border: 1px solid var(--border-strong);
    border-bottom-width: 2px;
    border-radius: 4px;
    padding: 0 0.3rem;
    background: var(--surface);
  }
  @keyframes drain {
    to { width: 0; }
  }
  @keyframes pulse {
    0% { box-shadow: 0 0 0 0 rgb(212 59 59 / 55%); }
    100% { box-shadow: 0 0 0 0.55rem rgb(212 59 59 / 0%); }
  }
  @keyframes spin {
    to { transform: rotate(360deg); }
  }
  @keyframes bob {
    50% { transform: translateY(-2px) scale(1.06); }
  }
  @media (prefers-reduced-motion: reduce) {
    .pastille, .mic.wait u, .mic.wait :global(svg), .jauge i { animation: none; }
  }
  textarea {
    min-width: 0;
    flex: 1;
    resize: none;
    /* The time bar is fixed at the bottom of the window: a browser that brings the focused input into view must stop above it. */
    scroll-margin-bottom: calc(var(--foot-h, 0px) + var(--s3));
    font: inherit;
    font-size: 0.88rem;
    background: var(--surface);
  }
  .whole {
    margin-top: var(--s2);
  }
  .whole summary {
    color: var(--muted);
    cursor: pointer;
  }
</style>
