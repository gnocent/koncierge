<script lang="ts">
  // The sub-view Historique of a subject: where the dates come from, then every change in the order of its date, the newest first —
  // a version registered or deleted, its level — each with how well its date is known, who made it (a gesture of Koncierge has an
  // author; what was seen was made elsewhere), and what it changed in the content. The versions before Koncierge began to follow the
  // registry and that no topic dates are told together, without a date, and the beginning of the following stands between them.
  import Blocks, { type Choice } from '../Blocks.svelte';
  import Icon from '../Icon.svelte';
  import SchemaMark from './SchemaMark.svelte';
  import SchemaSource from './SchemaSource.svelte';
  import SchemaTimeline from './SchemaTimeline.svelte';
  import type { SchemaHistory, SchemaHistoryChange } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { ago, at, inPeriod, isVersion, levelWord, newestFirst, observed, previousVersion, summaryParts, when, type Period } from '../../lib/schemaHistory';
  import { href } from '../../lib/router.svelte';

  let {
    history,
    base,
    subject,
    topics = [],
    now = Date.now(),
    onopen,
  }: {
    history: SchemaHistory;
    base: string;
    subject: string;
    /** The topics that the subject is tied to, for the shortcut to the first one. */
    topics?: string[];
    now?: number;
    /** A click on a version or a comparison: the address of the sub-view that shows it. */
    onopen?: (version: number, withVersion?: number) => string;
  } = $props();

  let period = $state<Period>('all');
  const periods = $derived<Choice<Period>[]>((['all', '12m', '30d'] as const).map((p) => ({ value: p, text: t(`sreg.period.${p}` as Key) })));
  let selected = $state<number | undefined>(undefined);

  const own = $derived(history.changes.filter(isVersion));
  const levels = $derived(history.changes.filter((c) => c.kind === 'level'));
  const shown = $derived(newestFirst(inPeriod(history.changes, period, now)));
  const hidden = $derived(history.changes.length - shown.length);
  // What no source dates: told in one line, with the beginning of the following.
  const undated = $derived(shown.filter((c) => c.precision === 'unknown'));
  const dated = $derived(shown.filter((c) => c.precision !== 'unknown'));
  const versions = (kind: string) => undated.filter((c) => c.kind === kind).sort((a, b) => (a.version ?? 0) - (b.version ?? 0)).map((c) => `v${c.version}`);

  // The level before a change of level: the one of the change before it, or nothing said.
  const before = (c: SchemaHistoryChange): string | undefined => {
    const older = newestFirst(levels).filter((l) => (at(l) ?? 0) < (at(c) ?? 0));
    return older.length ? levelWord(older[0].value) : undefined;
  };
  const link = (version: number, w?: number) => onopen?.(version, w) ?? href(`${base}/schemas`, { subject, view: w === undefined ? 'version' : 'diff', v: version, with: w });
  const word = (c: SchemaHistoryChange) => t(`sreg.hist.${c.kind === 'registered' ? 'registered' : c.kind === 'soft_deleted' ? 'soft' : 'hard'}${c.precision === 'bounded' && c.lo_ms ? '.seen' : ''}` as Key);
  const sinceDay = $derived(history.since_ms ? dateTime(history.since_ms).slice(0, 10) : '');
  // The beginning of the following stands among the changes, between the newer and the older.
  const startAt = $derived(history.since_ms ?? 0);
  const beforeStart = (c: SchemaHistoryChange) => (at(c) ?? 0) < startAt;
  const firstOld = $derived(dated.findIndex(beforeStart));
  const startIndex = $derived(!startAt || period !== 'all' ? -1 : firstOld < 0 ? dated.length : firstOld);
</script>

<section class="hist" data-testid="schema-history">
  <div class="hh">
    <Blocks label={t('sreg.period')} choices={periods} value={period} onchange={(p) => (period = p)} name="schema-period" bare />
    <span class="legend">
      <span class="gl"><SchemaMark kind="registered" precision="exact" size={14} /> {t('sreg.hist.exact')}</span>
      <span class="gl"><SchemaMark kind="registered" precision="bounded" size={14} /> {t('sreg.hist.bounded')}</span>
      <span class="gl"><SchemaMark kind="registered" precision="unknown" size={14} /> {t('sreg.hist.unknown')}</span>
    </span>
  </div>
  <SchemaSource {history} {base} />
  <SchemaTimeline {history} {period} {now} {link} bind:selected />

  <ul class="chg" data-testid="schema-changes">
    {#each dated as c, i (`${c.kind}-${c.version}-${c.at_ms}-${i}`)}
      {#if i === startIndex}
        <li class="start" data-testid="schema-start">
          <span class="when">{sinceDay}<small>{t('sreg.hist.start')}</small></span><span></span>
          <span class="what muted">{t('sreg.hist.startMore')}</span><span></span>
        </li>
      {/if}
      {@const w = when(c, history.since_ms)}
      {@const prev = c.kind === 'registered' && c.version ? previousVersion(own, c.version) : undefined}
      <li class:sel={isVersion(c) && selected === c.version} data-testid="schema-change" data-kind={c.kind} data-version={c.version ?? ''} data-precision={c.precision} data-source={c.source} data-at={c.at_ms ?? ''}>
        <span class="when" title={w.title}>{w.text}<small>{w.small ?? (c.precision === 'exact' && c.at_ms ? ago(c.at_ms, now) : '')}</small></span>
        <SchemaMark kind={c.kind} precision={c.precision} />
        <span class="what">
          {#if isVersion(c)}
            <a href={link(c.version ?? 0)} class="ver" data-testid="schema-change-open"><b>v{c.version}</b></a> {word(c)}{#if c.schema_id} · {t('schemas.id', { id: c.schema_id })}{/if}
            {#if c.source === 'before' && c.kind === 'registered' && c.precision === 'bounded'}
              <span class="sub">{t('sreg.hist.lost')}</span>
            {/if}
            {#if c.kind === 'soft_deleted'}<span class="pill del">{t('schemas.deleted.version')}</span>{/if}
            {#if c.actor || c.source === 'gesture'}<span class="pill geste" data-testid="schema-change-gesture">{t('sreg.hist.gesture')}</span>{/if}
            {@const parts = summaryParts(c.summary)}
            {#if parts.length}
              <span class="sub" data-testid="schema-change-summary">{#each parts as p, j (j)}{j ? ', ' : ''}{p.sign ?? ''}{p.text}{#if p.names?.length} (<span class="mono">{p.names.join(', ')}</span>){/if}{/each}</span>
            {/if}
          {:else if c.kind === 'level'}
            <b>{t('sreg.hist.level')}</b> {#if before(c)}{before(c)} → {/if}<b class="mono">{levelWord(c.value)}</b>
          {:else}
            <b>{t('sreg.hist.mode')}</b> <b class="mono">{c.value}</b>
          {/if}
        </span>
        <span class="who">
          {#if c.actor}
            <span data-testid="schema-change-actor">{t('sreg.hist.by', { actor: c.actor })}{#if c.approver}{t('sreg.hist.approved', { approver: c.approver })}{/if}</span>
            {#if c.source === 'gesture' && c.precision === 'exact'}<br /><span class="small">{t('sreg.hist.datedByGesture')}</span>{/if}
          {:else if observed(c, history.since_ms)}
            {t('sreg.hist.seen')}
          {/if}
          {#if c.journal}<br /><a href={href(`${base}/journal`)} title={c.journal} data-testid="schema-change-journal">{t('sreg.hist.journal')}</a>{/if}
          {#if prev !== undefined}{c.journal ? ' · ' : ''}{#if !c.journal}<br />{/if}<a href={link(c.version ?? 0, prev)} data-testid="schema-change-compare">{t('sreg.hist.compare', { v: prev })}</a>{/if}
        </span>
      </li>
    {/each}
    {#if startIndex === dated.length && startAt}
      <li class="start" data-testid="schema-start">
        <span class="when">{sinceDay}<small>{t('sreg.hist.start')}</small></span><span></span>
        <span class="what muted">{t('sreg.hist.startMore')}</span><span></span>
      </li>
    {/if}
    {#if undated.length && period === 'all'}
      <li class="unk" data-testid="schema-undated">
        <span class="when">{t('sreg.when.before', { date: sinceDay })}</span>
        <SchemaMark kind="registered" precision="unknown" />
        <span class="what">
          {#if versions('registered').length}<b>{versions('registered').join(', ')}</b> {tn('sreg.hist.registeredMany', versions('registered').length)}{/if}{#if versions('soft_deleted').length}{versions('registered').length ? ' ; ' : ''}<b>{versions('soft_deleted').join(', ')}</b> {t('sreg.hist.soft')}{/if}{#if versions('hard_deleted').length}{' ; '}<b>{versions('hard_deleted').join(', ')}</b> {t('sreg.hist.hard')}{/if}
          <span class="sub">{t('sreg.hist.undated')}</span>
        </span>
        <span></span>
      </li>
    {/if}
  </ul>
  {#if !shown.length}<p class="muted" data-testid="schema-history-empty">{t('sreg.hist.none')}</p>{/if}
  {#if hidden > 0 && period !== 'all'}<p class="muted small" data-testid="schema-history-hidden">{tn('sreg.hist.hidden', hidden)}</p>{/if}

  {#if history.global.length}
    <details class="glob" data-testid="schema-history-global">
      <summary>{t('sreg.hist.global')}</summary>
      <ul>
        {#each newestFirst(history.global) as c, i (i)}
          {@const w = when(c, history.since_ms)}
          <li><span class="mono">{w.text}</span> <SchemaMark kind={c.kind} precision={c.precision} size={12} /> {c.kind === 'mode' ? t('sreg.hist.mode') : t('sreg.hist.level')} <b class="mono">{c.value}</b></li>
        {/each}
      </ul>
    </details>
  {/if}
  <p class="row small links">
    {#if topics[0]}<a data-go class="act sm" href={`${base}/t/${encodeURIComponent(topics[0])}`} data-testid="schema-history-topic"><Icon name="topic" size={14} /> {topics[0]} ↗</a>{/if}
    <a data-go class="act sm" href={href(`${base}/events`, { kind: 'schema', q: subject })} data-testid="schema-history-events"><Icon name="events" size={14} /> {t('sreg.hist.events')}</a>
    <span class="muted">{t('sreg.hist.eventsMore')}</span>
  </p>
</section>

<style>
  .hist {
    min-width: 0;
  }
  /* The fixed width letters are set smaller by the app: never under the smallest size. */
  .hist :global(.mono) {
    font-size: var(--t1);
  }
  .hh {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s1) var(--s4);
  }
  .legend {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
  .gl {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .chg {
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  .chg li {
    display: grid;
    grid-template-columns: 11rem 1rem minmax(0, 1fr) minmax(8rem, 15rem);
    gap: var(--s2);
    align-items: start;
    padding: var(--s1) var(--s1);
    border-bottom: 1px solid var(--border);
  }
  .chg li.sel {
    background: var(--tint);
  }
  .chg li.start {
    background: var(--layer);
    font-size: var(--t1);
  }
  .when {
    display: flex;
    flex-direction: column;
    font-variant-numeric: tabular-nums;
  }
  .when small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .sub {
    display: block;
    color: var(--muted);
    font-size: var(--t1);
  }
  .who {
    font-size: var(--t1);
    color: var(--muted);
  }
  .small {
    font-size: var(--t1);
  }
  .pill {
    display: inline-block;
    padding: 0 var(--s2);
    margin-left: var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .pill.geste {
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
    background: var(--accent-soft);
    color: var(--accent);
  }
  .pill.del {
    border-style: dashed;
    color: var(--muted);
  }
  .glob {
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .links {
    margin-top: var(--s2);
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
  @media (max-width: 900px) {
    .chg li {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
