<script lang="ts">
  // The text of a note, in Markdown, as it is read. The HTML written in it is not
  // interpreted: markdown() escapes all of the text before it builds anything, so
  // that what is inserted below holds nothing but the few tags of the Markdown.
  import { markdown, markNames } from '../lib/notes';

  let {
    text,
    testid = 'note-text',
    links = new Map(),
    dead = new Set(),
  }: { text: string; testid?: string; /** Names to link, and names to strike: those of what no longer exists. */ links?: ReadonlyMap<string, string>; dead?: ReadonlySet<string> } = $props();
</script>

<div class="md" data-testid={testid}>{@html markNames(markdown(text), links, dead)}</div>

<style>
  .md {
    font-size: var(--t1);
    line-height: 1.55;
    overflow-wrap: anywhere;
  }
  .md :global(h3),
  .md :global(h4),
  .md :global(h5) {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t2);
  }
  .md :global(h3) {
    font-size: var(--t3);
  }
  .md :global(h5) {
    font-size: var(--t2);
  }
  .md :global(p) {
    margin: var(--s1) 0;
  }
  .md :global(ul),
  .md :global(ol) {
    margin: var(--s1) 0;
    padding-left: var(--s4);
  }
  .md :global(code) {
    font-family: var(--mono);
    font-size: var(--t1);
    background: var(--well);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--tile-border);
  }
  .md :global(pre) {
    margin: var(--s1) 0;
    padding: var(--s2) var(--s2);
    overflow-x: auto;
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
  }
  .md :global(pre code) {
    padding: 0;
    border: none;
    background: none;
  }
</style>
