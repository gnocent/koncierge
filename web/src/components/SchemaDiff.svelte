<script lang="ts">
  // The difference between two versions of a subject, line by line on the schemas
  // laid out for reading: green what the second adds, red what it removes.
  import type { SchemaVersion } from '../lib/api';
  import { lineDiff } from '../lib/diff';
  import { t } from '../lib/i18n';

  let { from, to }: { from: SchemaVersion; to: SchemaVersion } = $props();

  const lines = $derived(lineDiff(from.formatted, to.formatted));
  const added = $derived(lines.filter((l) => l.kind === 'add').length);
  const removed = $derived(lines.filter((l) => l.kind === 'del').length);
  const mark = { same: ' ', add: '+', del: '−' } as const;
</script>

<div class="diff" data-testid="schema-diff" data-from={from.version} data-to={to.version} data-added={added} data-removed={removed}>
  <p class="head">
    <b data-testid="schema-diff-title">{t('schemas.diff.title', { from: from.version, to: to.version })}</b>
    <span class="muted" data-testid="schema-diff-summary">{t('schemas.diff.summary', { added: `+${added}`, removed: `−${removed}` })}</span>
  </p>
  <p class="muted small">{t('schemas.diff.help', { from: from.version, to: to.version })}</p>
  {#if !added && !removed}<p class="muted" data-testid="schema-diff-same">{t('schemas.diff.same')}</p>{/if}
  <div class="code mono">
    {#each lines as l, i (i)}
      <div class="line {l.kind}" data-testid={l.kind === 'same' ? undefined : `schema-diff-${l.kind}`}>
        <span class="gutter" aria-hidden="true">{mark[l.kind]}</span><span class="text">{l.text}</span>
      </div>
    {/each}
  </div>
</div>

<style>
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
  }
  .small {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .code {
    max-height: 34rem;
    overflow: auto;
    padding: var(--s1) 0;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    line-height: 1.45;
  }
  .line {
    display: flex;
    min-width: max-content;
    white-space: pre;
  }
  .text {
    min-height: 1.45em;
    padding-right: var(--s3);
  }
  .gutter {
    flex: none;
    width: 1.6rem;
    text-align: center;
    color: var(--muted);
    user-select: none;
  }
  .add {
    background: color-mix(in srgb, var(--ok) 16%, transparent);
  }
  .add .gutter {
    color: var(--ok-ink);
    font-weight: 700;
  }
  .del {
    background: color-mix(in srgb, var(--bad) 15%, transparent);
  }
  .del .gutter {
    color: var(--bad-ink);
    font-weight: 700;
  }
</style>
