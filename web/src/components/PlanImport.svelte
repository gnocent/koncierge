<script lang="ts">
  // A plan of positions read from a CSV file (`topic,partition,offset`, with or without a header): the file is read in the browser and filtered
  // before anything is asked of the server, and what becomes of each line is said, line by line. Nothing is written: the plan is filled in and
  // read again before its preview.
  import { api } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { MAX_IMPORT_LINES, readPlanCsv, topicsOf, withoutLine, type PlanLine, type PlanRead } from '../lib/planCsv';

  let {
    cluster,
    topics,
    onfill,
    onclose,
  }: {
    cluster: string;
    /** The topics of the group: a line on any other is set aside. */
    topics: string[];
    onfill: (lines: PlanLine[]) => void;
    onclose: () => void;
  } = $props();

  let file = $state('');
  let text = $state('');
  let read = $state.raw<PlanRead | null>(null);
  let missing = $state.raw<{ topic: string; partitions: number[] }[]>([]);
  let failed = $state('');
  let busy = $state(false);

  async function choose(e: Event) {
    const f = (e.currentTarget as HTMLInputElement).files?.[0];
    read = null;
    failed = '';
    if (!f) return;
    file = f.name;
    busy = true;
    try {
      text = await f.text();
      // The partitions of the topics the file names that the group reads: what a line is checked against.
      const named = topicsOf(text).filter((x) => topics.includes(x));
      const known = new Map<string, Set<number>>();
      await Promise.all(
        named.map(async (name) => {
          const d = await api.topic(cluster, name);
          known.set(name, new Set((d.partitions ?? []).map((p) => p.id)));
        }),
      );
      const r = readPlanCsv(text, known);
      missing = withoutLine(r, known, named);
      read = r;
    } catch (err) {
      failed = (err as Error).message;
    } finally {
      busy = false;
    }
  }
  // The ignored lines are told one by one up to this many, then counted: a file of thousands of lines does not make a page of thousands.
  const SHOWN = 20;
  const without = $derived(missing.reduce((n, x) => n + x.partitions.length, 0));
  const range = (ids: number[]) => ids.join(', ');
  const why = (i: PlanRead['ignored'][number]) =>
    t(`action.import.why.${i.why}` as Key, { line: i.line, text: i.text, n: i.partitions ?? 0, first: i.first ?? 0, max: num(MAX_IMPORT_LINES) });
</script>

<section class="import" data-testid="plan-import">
  <header>
    <b>{t('action.import.title')}</b>
    {#if file}<span class="muted mono" data-testid="plan-import-file-name">{file}</span>{/if}
    <span class="spacer"></span>
    <button type="button" class="link" onclick={onclose} data-testid="plan-import-close">{t('action.import.close')}</button>
  </header>
  <p class="note">{t('action.import.format')}</p>
  <label class="file">{t('action.import.choose')}<input type="file" accept=".csv,text/csv,text/plain" onchange={choose} data-testid="plan-import-file" /></label>
  {#if busy}<p class="muted loading">{t('common.loading')}</p>{/if}
  {#if failed}<p class="banner warn small" role="alert" data-testid="plan-import-error">{t('common.error', { msg: failed })}</p>{/if}
  {#if read}
    <div data-testid="plan-import-report">
      <p class="sum" data-testid="plan-import-summary">
        <strong>{tn('action.import.kept', read.kept.length)}</strong>
        <span>· {tn('action.import.ignored', read.ignored.length)}</span>
        {#if without}<span>· {tn('action.import.without', without)}</span>{/if}
        {#if read.header}<span class="muted">· {t('action.import.header')}</span>{/if}
      </p>
      {#if read.ignored.length}
        <ul class="lines">
          {#each read.ignored.slice(0, SHOWN) as i (i.line)}
            <li data-testid="plan-import-ignored" data-line={i.line} data-why={i.why}>{why(i)}</li>
          {/each}
          {#if read.ignored.length > SHOWN}<li class="muted" data-testid="plan-import-ignored-more" data-n={read.ignored.length - SHOWN}>{tn('action.import.ignored.more', read.ignored.length - SHOWN)}</li>{/if}
        </ul>
      {/if}
      {#each missing as m (m.topic)}
        <p class="note" data-testid="plan-import-without" data-topic={m.topic}>{t('action.import.without.line', { topic: m.topic, partitions: range(m.partitions) })}</p>
      {/each}
      <p class="note">{t('action.import.nothing')}</p>
      <div class="acts">
        <button type="button" class="act" disabled={!read.kept.length} onclick={() => read && onfill(read.kept)} data-testid="plan-import-fill">{tn('action.import.fill', read.kept.length)}</button>
      </div>
    </div>
  {/if}
</section>

<style>
  .import {
    flex: 1 1 100%;
    min-width: 0;
    display: grid;
    gap: 0.35rem;
    padding: 0.55rem 0.75rem;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--layer);
  }
  header {
    display: flex;
    gap: 0.6rem;
    align-items: baseline;
  }
  .spacer {
    flex: 1;
  }
  .sum {
    margin: 0;
    font-variant-numeric: tabular-nums;
  }
  .lines {
    margin: 0.2rem 0;
    padding-left: 1.1rem;
    font-size: 0.82rem;
  }
  .note {
    margin: 0;
    font-size: 0.78rem;
    color: var(--muted);
  }
  .acts {
    display: flex;
    gap: 0.5rem;
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font: inherit;
    text-decoration: underline;
  }
</style>
