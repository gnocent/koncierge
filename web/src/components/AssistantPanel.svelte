<script lang="ts">
  // The chat panel, a note laid on the screens: questions, answers written as
  // they come with the links of the screens as buttons, and the tools each
  // answer called.
  import { tick } from 'svelte';
  import { assistant, segments, type Segment } from '../lib/assistant.svelte';
  import { t, tn } from '../lib/i18n';
  import AnswerChart from './AnswerChart.svelte';
  import ChartSkeleton from './ChartSkeleton.svelte';
  import CurveIcon from './CurveIcon.svelte';

  let text = $state('');
  let list = $state<HTMLElement | null>(null);
  const examples = $derived([t('assistant.example1'), t('assistant.example2'), t('assistant.example3')]);
  // With several models, the person picks one, sees which answered, and may
  // put the last question to another to compare.
  const several = $derived(assistant.models.length > 1);
  const last = $derived(assistant.messages.at(-1));
  const again = $derived(several && !assistant.busy && last?.role === 'assistant' && !!last.model && last.model !== assistant.chosen);

  $effect(() => {
    void assistant.messages.length;
    void assistant.busy;
    void assistant.live?.text;
    void assistant.live?.steps.length;
    tick().then(() => list?.scrollTo({ top: list.scrollHeight }));
  });

  function submit(e?: Event) {
    e?.preventDefault();
    const q = text;
    text = '';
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

{#snippet body(parts: Segment[], writing: boolean)}
  {#each parts as s, k (k)}
    {#if s.kind === 'md'}
      <!-- eslint-disable-next-line svelte/no-at-html-tags: escaped by render, links to screens only -->
      <div class="md" class:writing={writing && k === parts.length - 1}>{@html s.html}</div>
    {:else if s.kind === 'chart'}
      <AnswerChart chart={s.chart} />
    {:else}
      <ChartSkeleton kind={s.chart} />
    {/if}
  {/each}
{/snippet}

<aside class="panel" aria-label={t('assistant.title')} data-testid="assistant-panel">
  <header>
    <h2><span class="spark" aria-hidden="true">✦</span> {t('assistant.title')}</h2>
    {#if assistant.messages.length}
      <button class="ghost" onclick={() => assistant.reset()} data-testid="assistant-new">{t('assistant.new')}</button>
    {/if}
    <button class="ghost close" aria-label={t('assistant.close')} onclick={() => assistant.toggle(false)}>✕</button>
  </header>
  {#if several}
    <div class="models" role="group" aria-label={t('assistant.models')} data-testid="assistant-models">
      {#each assistant.models as m (m.name)}
        <button aria-pressed={m.name === assistant.chosen} disabled={assistant.busy} onclick={() => assistant.choose(m.name)}>{m.label}</button>
      {/each}
    </div>
  {/if}
  <div class="list" bind:this={list} data-testid="assistant-messages">
    {#if !assistant.messages.length && !assistant.live}
      <p class="notice" data-testid="assistant-notice">{t('assistant.notice')}</p>
      <div class="examples">
        {#each examples as ex (ex)}
          <button onclick={() => assistant.send(ex)}>{ex}</button>
        {/each}
      </div>
    {/if}
    {#each assistant.messages as m, i (i)}
      <div class="msg {m.role}" data-testid="assistant-{m.role}">
        {#if m.role === 'assistant'}
          {#if several && m.label}<p class="by" data-testid="assistant-by">{m.label}</p>{/if}
          {@render body(segments(m.content, m.charts), false)}
          {#if m.omitted}
            <p class="omitted" data-testid="chart-omitted"><CurveIcon name="caution" size={16} testid="omitted-icon" />{tn('chart.omitted', m.omitted)}</p>
          {/if}
          {@render steps(m.steps ?? [])}
        {:else}
          <p>{m.content}</p>
        {/if}
      </div>
    {/each}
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
    {#if assistant.error}<p class="bad" data-testid="assistant-error">{t('assistant.error', { msg: assistant.error })}</p>{/if}
  </div>
  <form onsubmit={submit}>
    <textarea
      rows="2"
      placeholder={t('assistant.placeholder')}
      aria-label={t('assistant.placeholder')}
      maxlength="4000"
      bind:value={text}
      onkeydown={key}
      data-testid="assistant-input"
    ></textarea>
    {#if assistant.busy}
      <button type="button" onclick={() => assistant.stop()} data-testid="assistant-stop">{t('assistant.stop')}</button>
    {:else}
      <button type="submit" aria-pressed="true" disabled={!text.trim()}>{t('assistant.send')}</button>
    {/if}
  </form>
</aside>

<style>
  /* Laid on the screens, apart from the top and the edge, a note of its own colour. */
  .panel {
    position: fixed;
    top: 4.4rem;
    right: 1rem;
    bottom: 1rem;
    width: var(--assist-w);
    max-width: calc(100vw - 2rem);
    z-index: 25;
    display: flex;
    flex-direction: column;
    background: var(--note);
    color: var(--text);
    border: 1px solid var(--note-border);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-3);
    overflow: hidden;
    overscroll-behavior: contain;
    animation: rise var(--slow) var(--ease);
  }
  header {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.55rem 0.8rem;
    background: var(--note-2);
    border-bottom: 1px solid var(--note-border);
  }
  h2 {
    margin: 0;
    font-size: 1rem;
    flex: 1;
    color: var(--note-ink);
  }
  .spark {
    margin-right: 0.15rem;
  }
  .ghost {
    border: none;
    background: none;
    box-shadow: none;
    font-size: 0.82rem;
    padding: 0.2rem 0.4rem;
    color: var(--note-ink);
  }
  /* The models, one block each, the one asked pressed. */
  .models {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    padding: 0.45rem 0.8rem;
    border-bottom: 1px solid var(--note-border);
  }
  .models button {
    font-size: 0.78rem;
    padding: 0.15rem 0.55rem;
    background: var(--surface);
    border-color: var(--note-border);
  }
  .models button[aria-pressed='true'] {
    border-color: var(--accent);
    color: var(--accent);
  }
  .msg .by {
    font-size: 0.72rem;
    font-weight: 600;
    color: var(--note-ink);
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
  /* The end of the list stops the wheel: the screen under the note stays put. */
  .list {
    flex: 1;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 0.8rem;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .notice {
    font-size: 0.82rem;
    margin: 0;
    color: var(--note-ink);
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
    border-color: var(--note-border);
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
  .user {
    align-self: flex-end;
    max-width: 85%;
    background: var(--accent-soft);
  }
  .assistant {
    background: var(--surface);
    border: 1px solid var(--note-border);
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
    border: 1px solid var(--note-border);
    padding: 0.2rem 0.45rem;
    text-align: left;
    vertical-align: top;
  }
  .md :global(th) {
    background: var(--note-2);
    font-weight: 600;
  }
  .md :global(tbody tr:nth-child(even)) {
    background: var(--note);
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
    background: var(--note-2);
    border: 1px solid var(--note-border);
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
    color: var(--note-ink);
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
    color: var(--note-ink);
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
  form {
    display: flex;
    gap: 0.4rem;
    padding: 0.6rem 0.8rem;
    border-top: 1px solid var(--note-border);
    background: var(--note-2);
  }
  textarea {
    flex: 1;
    resize: none;
    font: inherit;
    font-size: 0.88rem;
    background: var(--surface);
  }
</style>
