<script lang="ts">
  // What a version changes, section by section and line by line: the lines added and removed carry a sign and a word for
  // assistive technology, never a colour alone; the lines around them are context, and `…` stands for what is left out.
  import { tk, t } from '../lib/i18n';
  import type { SectionDiff } from '../lib/settings';

  let { diff, label }: { diff: SectionDiff[]; label?: string } = $props();

  interface Row {
    op: ' ' | '+' | '-' | 'gap';
    n?: number;
    text: string;
  }

  /** The rows of a section: the numbers are those of the text before for a removed or an unchanged line, of the text after for an added one. */
  function rows(d: SectionDiff): Row[] {
    const out: Row[] = [];
    let last = 0;
    for (const h of d.hunks) {
      // A gap when the lines between two hunks are not shown.
      if (out.length > 0 && h.new_start > last + 1) out.push({ op: 'gap', text: '…' });
      let o = h.old_start;
      let n = h.new_start;
      for (const l of h.lines) {
        if (l.op === '+') out.push({ op: '+', n: n++, text: l.text });
        else if (l.op === '-') out.push({ op: '-', n: o++, text: l.text });
        else {
          out.push({ op: ' ', n: n, text: l.text });
          o++;
          n++;
        }
      }
      last = n - 1;
    }
    return out;
  }
</script>

<div class="code" role="group" aria-label={label ?? t('settings.diff.label')} data-testid="settings-diff">
  {#each diff as d (d.section)}
    <div class="dl sec" data-diff-section={d.section}>
      <span class="n"></span><span class="g"></span>
      <span class="c">{tk(`settings.name.${d.section}`)} · {t('settings.diff.lines', { added: d.added, removed: d.removed })}</span>
    </div>
    {#each rows(d) as r}
      <div class="dl" class:add={r.op === '+'} class:del={r.op === '-'} class:gap={r.op === 'gap'}>
        <span class="n">{r.n ?? ''}</span>
        <span class="g" aria-label={r.op === '+' ? t('settings.diff.added') : r.op === '-' ? t('settings.diff.removed') : undefined}>{r.op === '+' ? '+' : r.op === '-' ? '−' : ''}</span>
        <span class="c">{r.text}</span>
      </div>
    {/each}
  {/each}
</div>

<style>
  .code {
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.55;
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    padding: var(--s1) 0;
    min-width: 0;
  }
  .dl {
    display: grid;
    grid-template-columns: 2.6rem 1.2rem minmax(0, 1fr);
  }
  .n {
    color: var(--muted);
    text-align: right;
    padding-right: var(--s2);
    user-select: none;
  }
  .c {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    padding-right: var(--s2);
  }
  .g {
    font-weight: 700;
    text-align: center;
  }
  /* A change is a choice, not a fault: the accent for what comes, grey for what goes. */
  .dl.add {
    background: var(--accent-soft);
  }
  .dl.add .g {
    color: var(--accent);
  }
  .dl.del {
    background: var(--layer);
    color: var(--muted);
  }
  .dl.sec {
    background: var(--layer);
    font-family: var(--font);
    font-size: var(--t1);
    color: var(--muted);
    padding: var(--s1) 0;
    margin: var(--s1) 0;
  }
  .dl.sec .c {
    grid-column: 2 / -1;
    font-weight: 600;
    padding-left: var(--s1);
  }
  .dl.gap .c {
    color: var(--muted);
  }
</style>
