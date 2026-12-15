<script lang="ts">
  // The chat block, the last of the column on the right: questions, answers written as
  // they come with the links of the screens as buttons, and the tools each
  // answer called.
  import { tick } from 'svelte';
  import { assistant, segments, type Segment } from '../lib/assistant.svelte';
  import { assistantContext } from '../lib/assistant-context';
  import { t, tn } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import AssistantExchange, { emphasize, firstSentence, group } from './AssistantExchange.svelte';
  import { arrange, fold } from '../lib/answer-layout';
  import AnswerFold from './AnswerFold.svelte';
  import AnswerChart from './AnswerChart.svelte';
  import ChartSkeleton from './ChartSkeleton.svelte';
  import CurveIcon from './CurveIcon.svelte';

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

  function submit(e?: Event) {
    e?.preventDefault();
    const q = assistant.draft;
    assistant.draft = '';
    assistant.send(q);
  }

  function key(e: KeyboardEvent) {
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
  {#if assistant.messages.length}
    <header>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex: the bubble opens on focus, for the keyboard -->
      <span class="aide" tabindex="0" role="img" aria-label={t('assistant.notice')} use:tip={t('assistant.notice')} data-testid="assistant-notice-tip">i</span>
      <button class="ghost" onclick={() => assistant.reset()} data-testid="assistant-new">{t('assistant.new')}</button>
    </header>
  {/if}
  {#if several}
    <div class="models" role="group" aria-label={t('assistant.models')} data-testid="assistant-models">
      {#each assistant.models as m (m.name)}
        <button aria-pressed={m.name === assistant.chosen} disabled={assistant.busy} onclick={() => assistant.choose(m.name)}>{m.label}</button>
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
          <button onclick={() => assistant.send(ex)}>{ex}</button>
        {/each}
      </div>
    {/if}
    {#each exchanges as ex, e (e)}
      {@const isLast = e === exchanges.length - 1}
      <AssistantExchange question={ex.question?.content} summary={firstSentence(ex.answers.at(-1)?.content ?? '')} last={isLast}>
        {#each ex.answers as m, i (i)}
          <div class="msg assistant" data-testid="assistant-assistant">
            {#if several && m.label}<p class="by" data-testid="assistant-by">{m.label}</p>{/if}
            {@render body(segments(m.content, m.charts), false)}
            {#if m.omitted}
              <p class="omitted" data-testid="chart-omitted"><CurveIcon name="caution" size={16} testid="omitted-icon" />{tn('chart.omitted', m.omitted)}</p>
            {/if}
            {@render steps(m.steps ?? [])}
          </div>
        {/each}
        {#if ex.question?.failed}<p class="bad" data-testid="assistant-error">{t('assistant.error', { msg: ex.question.failed })}</p>{/if}
        {#if isLast}
          {#if again}
            <button class="again" onclick={() => assistant.again()} data-testid="assistant-again">{t('assistant.again', { model: assistant.chosenLabel })}</button>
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
    <textarea
      rows="2"
      placeholder={prompt}
      aria-label={prompt}
      maxlength="4000"
      bind:value={assistant.draft}
      onkeydown={key}
      data-testid="assistant-input"
    ></textarea>
    {#if assistant.busy}
      <button type="button" onclick={() => assistant.stop()} data-testid="assistant-stop">{t('assistant.stop')}</button>
    {:else}
      <button type="submit" aria-pressed="true" disabled={!assistant.draft.trim()}>{t('assistant.send')}</button>
    {/if}
  </form>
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
  textarea {
    flex: 1;
    resize: none;
    /* The time bar is fixed at the bottom of the window: a browser that brings the focused input into view must stop above it. */
    scroll-margin-bottom: calc(var(--foot-h, 0px) + var(--s3));
    font: inherit;
    font-size: 0.88rem;
    background: var(--surface);
  }
</style>
