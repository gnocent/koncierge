<script lang="ts">
  // The journal of a connector: what happened to it over the period, newest first. Each failure with its trace (whole, 4 KiB at most),
  // each gesture with who made it and how it ended (held, relapse, under observation, or refused by Connect), each change of the
  // configuration with its keys before and after (a secret is told "masked, not compared"), each stretch where Connect did not answer.
  // Who did it is a person who acted through Koncierge (with the link to the entry of the audit trail, for an operator, who alone is
  // given it), "outside Koncierge", or "unknown" when the audit trail could not be read; a connector that ran again with no gesture of
  // Koncierge says so and names nobody.
  import Blocks, { type Choice } from '../Blocks.svelte';
  import { counts, type JournalKind, type JournalLine } from '../../lib/connectHistory';
  import { bytes, dateTime, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import ConnectGlyph from './ConnectGlyph.svelte';

  let {
    lines,
    base,
    filter,
    onfilter,
    focus,
    onpick,
    quiet = false,
  }: {
    lines: JournalLine[];
    /** The base of the address of the cluster, for the link to the audit trail. */
    base: string;
    filter: JournalKind;
    onfilter: (k: JournalKind) => void;
    /** The line a mark of the frise points at. */
    focus?: string;
    /** A line chosen: its detail opens on the right. */
    onpick?: (key: string) => void;
    /** The connector ran, with all its tasks, over the whole period: only then is an empty journal told as "it was running". */
    quiet?: boolean;
  } = $props();

  const n = $derived(counts(lines));
  const kinds: JournalKind[] = ['all', 'fail', 'gest', 'chg'];
  const choices = $derived<Choice<JournalKind>[]>(kinds.map((k) => ({ value: k, text: t(`connect.jfilter.${k}`), tag: num(n[k]) })));
  const shown = $derived(filter === 'all' ? lines : lines.filter((l) => l.cat === filter));
  const when = (l: JournalLine) => dateTime(l.at, true);
</script>

<div class="journal" data-testid="connector-journal">
  <Blocks label={t('connect.journal')} choices={choices} value={filter} onchange={onfilter} name="journal-filter" bare />
  {#if shown.length}
    <ul class="jr">
      {#each shown as l (l.key)}
        <li class="jl {l.cat}" class:focus={focus === l.key} id={`jl-${l.key}`} data-testid="journal-line" data-type={l.type} data-cat={l.cat} data-by={l.by}>
          <time datetime={new Date(l.at).toISOString()} title={l.between ? t('connect.j.between', { from: dateTime(l.between[0], true), to: dateTime(l.between[1], true) }) : undefined}>{when(l)}</time>
          <ConnectGlyph name={l.icon} size={16} />
          <span class="what">
            {#if onpick}<button type="button" class="open" aria-pressed={focus === l.key} onclick={() => onpick(l.key)} data-testid="journal-open"><b data-testid="journal-title">{l.title}</b></button>{:else}<b data-testid="journal-title">{l.title}</b>{/if}
            {#if l.sub}<span class="sub" data-testid="journal-sub">{l.sub}</span>{/if}
            {#if l.author || l.result || l.refused}
              <span class="sub">
                {#if l.author}<span data-testid="journal-author">{l.author}</span>{/if}
                {#if l.audit}<a class="go" href={href(`${base}/journal`, { entry: l.audit })} title={t('connect.j.audit')} aria-label={t('connect.j.audit')} data-testid="journal-audit">↗</a>{/if}
                {#if l.result}<span class="res {l.result.kind}" data-testid="journal-result" data-result={l.result.kind}>{l.result.text}</span>{/if}
              </span>
            {/if}
            {#if l.trace}
              <details class="trace" data-testid="journal-trace">
                <summary>{t('connect.j.trace')}{#if l.traceCut} <span class="muted">({t('connect.j.traceStart')})</span>{/if}</summary>
                <pre class="code mono">{l.trace}</pre>
                {#if l.traceSize}
                  <p class="muted small" data-testid="journal-trace-cut">{t('connect.j.traceCut', { kept: bytes(4096), size: bytes(l.traceSize) })}</p>
                {/if}
              </details>
            {/if}
            {#if l.changes?.length || l.added?.length || l.removed?.length}
              <details class="chg" data-testid="journal-config" open={focus === l.key}>
                <summary>{t('connect.j.keys')}</summary>
                <table class="data dense">
                  <tbody>
                    {#each l.changes ?? [] as c (c.key)}
                      <tr data-key={c.key}>
                        <td class="mono key">{c.key}</td>
                        {#if c.masked}
                          <td class="muted" colspan="2" data-testid="journal-masked">{t('connect.j.masked')}</td>
                        {:else}
                          <td class="mono before">{c.before}</td>
                          <td class="mono after">→ {c.after}</td>
                        {/if}
                      </tr>
                    {/each}
                    {#each l.added ?? [] as k (k)}<tr><td class="mono key">{k}</td><td class="muted" colspan="2">{t('connect.j.added')}</td></tr>{/each}
                    {#each l.removed ?? [] as k (k)}<tr><td class="mono key">{k}</td><td class="muted" colspan="2">{t('connect.j.removed')}</td></tr>{/each}
                  </tbody>
                </table>
                {#if l.more}<p class="muted small">{t('connect.j.more', { n: num(l.more) })}</p>{/if}
              </details>
            {/if}
          </span>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="muted empty" data-testid="journal-empty">{filter === 'all' ? t(quiet ? 'connect.j.empty' : 'connect.j.emptyNone') : t('connect.j.emptyFilter')}</p>
  {/if}
</div>

<style>
  .journal {
    display: grid;
    gap: var(--s1);
  }
  .jr {
    display: grid;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .jl {
    display: grid;
    grid-template-columns: 9.5rem 1rem minmax(0, 1fr);
    gap: var(--s2);
    align-items: start;
    padding: var(--s1) var(--s1);
    border-bottom: 1px solid var(--border);
    font-size: var(--t1);
  }
  .open {
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    font-family: inherit; font-size: inherit; font-weight: inherit;
    text-align: left;
    cursor: pointer;
  }
  .jl.focus {
    background: var(--tint);
  }
  .jl time {
    color: var(--muted);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .what {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .sub {
    color: var(--muted);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .go {
    margin: 0 var(--s1);
    color: var(--accent);
    font-weight: 600;
  }
  .res {
    display: inline-block;
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--layer);
    font-size: var(--t1);
    font-weight: 500;
  }
  .res.held {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .res.relapse,
  .res.gesture_failed {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .res.observing {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .trace,
  .chg {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .trace summary,
  .chg summary {
    cursor: pointer;
  }
  .code {
    max-height: 18rem;
    margin: var(--s1) 0 0;
    padding: var(--s2) var(--s3);
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    line-height: 1.45;
    white-space: pre;
  }
  .key {
    width: 32%;
    word-break: break-all;
  }
  .before,
  .after {
    word-break: break-all;
  }
  .before {
    color: var(--muted);
  }
  .empty {
    padding: var(--s2) var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
</style>
