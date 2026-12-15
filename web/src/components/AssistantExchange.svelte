<script lang="ts" module>
  import type { ChatMessage } from '../lib/assistant.svelte';

  export interface Exchange {
    question?: ChatMessage;
    answers: ChatMessage[];
  }

  /** A question and the answers that follow it, up to the next question. */
  export function group(messages: ChatMessage[]): Exchange[] {
    const out: Exchange[] = [];
    for (const m of messages) {
      if (m.role === 'user') out.push({ question: m, answers: [] });
      else if (out.length) out[out.length - 1].answers.push(m);
      else out.push({ answers: [m] });
    }
    return out;
  }

  /** The first sentence of a markdown text, without its marks. */
  export function firstSentence(md: string): string {
    const plain = md
      .replace(/\[\[(?:graphique|chart):[^\]\n]*\]{0,2}/gi, '') // a chart marker is never shown as written
      .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/[*_`#>|]/g, '')
      .replace(/\s+/g, ' ')
      .trim();
    const m = plain.match(/^.*?[.!?…](?=\s|$)/);
    return (m ? m[0] : plain).trim();
  }

  /** The first sentence of the first paragraph in bold, when it holds no markup of its own. */
  export function emphasize(html: string): string {
    const m = html.match(/^<p>([^<]*?[.!?…])(?=\s|<|$)/);
    return m ? html.replace(m[0], `<p><strong>${m[1]}</strong>`) : html;
  }
</script>

<script lang="ts">
  import type { Snippet } from 'svelte';

  let { question, summary = '', last, children }: { question?: string; summary?: string; last: boolean; children: Snippet } = $props();
  // Until the person clicks the title, the last exchange is open and the others are folded.
  let chosen = $state<boolean | null>(null);
  const open = $derived(chosen ?? last);
</script>

<section class="ech" class:open data-testid="assistant-exchange">
  {#if question !== undefined}
    <button type="button" class="q" aria-expanded={open} onclick={() => (chosen = !open)} data-testid="assistant-exchange-title">
      <span class="text" data-testid="assistant-user">{question}</span>
      {#if !open && summary}<span class="v">{summary}</span>{/if}
    </button>
  {/if}
  <div class="corps" hidden={!open}>{@render children()}</div>
</section>

<style>
  .ech {
    border-bottom: 1px solid var(--border);
    padding-bottom: var(--s2);
  }
  .q {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    width: 100%;
    text-align: left;
    border: none;
    background: none;
    box-shadow: none;
    padding: var(--s1) 0;
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 600;
    color: var(--text);
    cursor: pointer;
  }
  .text {
    flex: 1 1 auto;
    min-width: 0;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }
  .q::before {
    content: '▸';
    color: var(--muted);
    flex: none;
  }
  .ech.open .q::before {
    content: '▾';
  }
  .ech:not(.open) .text {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .v {
    flex: 0 1 auto;
    max-width: 45%;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .corps {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding-top: var(--s1);
  }
  .corps[hidden] {
    display: none;
  }
</style>
