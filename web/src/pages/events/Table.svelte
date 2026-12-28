<script lang="ts">
  // The table of the events, newest first, one line for what a capture saw of one type. A click chooses a line: the column tells it.
  import { notifiedPart } from './notified';
  import type { Snippet } from 'svelte';
  import { MediaQuery } from 'svelte/reactivity';
  import Card from '../../components/frame/Card.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { eventKinds, eventLabel, eventSentence, eventSubject, exactTime, gapSpan, isrFlap, sentenceKinds, type Sentence } from '../../lib/events';
  import { channelsText } from '../../lib/notified';
  import { dateTime, num, shortTime, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { EventGroup, StoredEvent } from '../../lib/api';
  import type { Picto } from '../../lib/pictos';
  import type { Sev } from './address';
  import { pillsOf } from './pills';
  import type { Line } from './rows';

  let {
    lines,
    counts,
    holes = {},
    sev,
    onsev,
    chosen,
    onpick,
    zoom,
    sentence,
    tools,
    foot,
  }: {
    lines: Line[];
    counts: Partial<Record<Sev, number>>;
    /** Holes of the collection by level: they are shown, not counted. */
    holes?: Partial<Record<Sev, number>>;
    sev: Sev[];
    onsev: (sev: Sev) => void;
    chosen?: string;
    onpick: (key: string) => void;
    zoom?: { key: string; name: string };
    sentence: Snippet<[Sentence]>;
    tools: Snippet;
    /** Under the lines: the older ones, the way back to the live. */
    foot: Snippet;
  } = $props();

  const PICTOS: Record<string, Picto> = { brokers: 'broker', topics: 'queue', partitions: 'queue', groups: 'people', connect: 'plug', schema: 'schema', acl: 'shield' };
  const pictoOf = (type: string): Picto => PICTOS[Object.keys(PICTOS).find((k) => eventKinds[k].includes(type)) ?? ''] ?? 'cluster';
  const [GAP, LINE] = [{ testid: 'events-gap' }, { testid: 'events-line' }];
  const named = (g: EventGroup) => (g.type.startsWith('broker_') ? `broker ${g.subject}` : eventSubject(g.type, g.subject));
  const gap = (l: Line) => l.group.type === 'metadata_log_gap' && l.group.count === 1;
  const said = (l: Line) => (l.own && sentenceKinds.includes(l.group.type) ? eventSentence(l.own) : undefined);
  const when = (l: Line) => (dateTime(l.group.ts_hi).slice(0, -5) === dateTime(Date.now()).slice(0, -5) ? shortTime(l.group.ts_hi) : dateTime(l.group.ts_hi));
  // A phone keeps two columns, the date and what happened: the rest of a line folds under them.
  const small = new MediaQuery('max-width: 700px');
  const byWhom = (l: Line) => (l.by === 'outside' ? t('evb.table.outside') : l.by === 'koncierge' ? 'Koncierge' : (l.by ?? '–'));
  const all = $derived<Column<Line>[]>([
    { id: 'when', label: `${t('journal.when')} ↓`, text: when },
    { id: 'severity', label: t('events.severity'), text: (l) => l.level, cell: severity },
    { id: 'what', label: t('journal.what'), text: (l) => l.group.type, cell: what },
    { id: 'count', label: t('evb.table.count'), num: true, text: (l) => num(l.group.count) },
    { id: 'objects', label: t('evb.table.objects'), text: (l) => l.group.subject, cell: objects },
    { id: 'by', label: t('evb.table.by'), text: byWhom },
    { id: 'notified', label: t('events.notified'), text: () => '', cell: notified },
  ]);
  const columns = $derived(small.current ? all.filter((c) => c.id === 'when' || c.id === 'what') : all);
</script>

{#snippet name(l: Line)}
  <span class="when" title={l.group.ts_lo && !l.exact ? t('events.between', { from: dateTime(l.group.ts_lo, true), to: dateTime(l.group.ts_hi, true) }) : l.exact ? exactTime(l.group.ts_hi) : undefined}>{when(l)}</span>
  {#if l.exact}<span class="exact" title={t('events.exactTitle')} data-testid="events-exact">{t('events.exact')}</span>{/if}
  {#if small.current}<div>{@render severity(l)}</div>{/if}
{/snippet}

{#snippet severity(l: Line)}
  <span class="level {l.level}" data-level={l.level}><i></i>{t(`evb.pill.${l.level}`)}</span>
{/snippet}

{#snippet hole(l: Line)}
  <span class="hole">{t('events.gap', { from: timeOfDay(l.group.ts_lo, true), to: timeOfDay(l.group.ts_hi, true), span: gapSpan(l.group.ts_hi - l.group.ts_lo) })}</span>
{/snippet}

{#snippet what(l: Line)}
  {@const s = said(l)}
  {@const flap = l.own && isrFlap(l.own)}
  <span class="what" class:flag={s?.flag} data-testid={s ? 'events-sentence' : undefined}>
    {#if s}{@render sentence(s)}{:else}{flap ? t('events.isrFlap', { id: flap.broker }) : eventLabel(l.group.type)}{/if}
  </span>
  {#if flap}<span class="muted small">{flap.length}</span>{/if}
  {#if small.current}
    <div class="under">
      <div>{@render objects(l)}</div>
      <div><span class="muted">{t('evb.table.count')}</span> {num(l.group.count)} · <span class="muted">{t('evb.table.by')}</span> {byWhom(l)}</div>
      <div><span class="muted">{t('events.notified')}</span> {@render notified(l)}</div>
    </div>
  {/if}
{/snippet}

{#snippet objects(l: Line)}
  <span class="obj"><CurveIcon name={pictoOf(l.group.type)} size={16} /><b>{named(l.group)}</b></span>
  {#if l.others > 0}<button type="button" class="others" onclick={() => onpick(l.key)} data-testid="events-open">{tn('evb.table.others', l.others)}</button>{/if}
{/snippet}

{#snippet notified(l: Line)}
  <span data-testid="events-notified">
    {#each l.group.notified ?? [] as n (n.rule)}
      <span class="nt" title={n.rule} data-testid="events-notified-rule">
        <CurveIcon name="bell" size={16} testid="events-bell" />{channelsText(n)}{#if notifiedPart(n.events, l.group.count)}&nbsp;· {t('events.notifiedPart', { n: num(n.events!), total: num(l.group.count) })}{/if}
      </span>
    {:else}
      <span class="muted">–</span>
    {/each}
  </span>
{/snippet}

<Card testid="events-card" plein filtres={pillsOf(counts, sev, holes)} onfiltre={(id) => onsev(id as Sev)} outils={tools}>
  <DataTable
    {columns}
    rows={lines}
    cle={(l) => l.key}
    {name}
    sort=""
    down={false}
    onsort={() => {}}
    testid="events"
    rowAttrs={(l) => ({ 'data-testid': (gap(l) ? GAP : LINE).testid, 'data-type': l.group.type, 'data-count': String(l.group.count) })}
    choisi={chosen}
    onchoisi={onpick}
    {zoom}
    whole={{ when: gap, cell: hole }}
  />
  {@render foot()}
</Card>

<style>
  /* The date takes its own width, the objects the slack. */
  :global(table.data.dense[data-testid='events'] th[data-head='when']),
  :global(table.data.dense[data-testid='events'] td:first-child) {
    width: 7rem;
    min-width: 0;
    max-width: 9rem;
    white-space: nowrap;
  }
  :global(table.data.dense[data-testid='events'] th[data-head='objects']) {
    width: 100%;
  }
  .under {
    font-weight: 400;
  }
  .obj {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    margin-right: var(--s2);
    vertical-align: middle;
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .exact {
    margin-left: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .level {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    white-space: nowrap;
  }
  .level i {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--muted);
  }
  .level.severe i {
    border-radius: 0;
    background: var(--bad);
  }
  .level.warn i {
    border-radius: 0;
    background: var(--warn);
    clip-path: polygon(50% 0, 100% 100%, 0 100%);
  }
  .level.expected i {
    border-radius: 0;
    background: color-mix(in srgb, var(--warn) 40%, var(--surface));
  }
  .what {
    font-weight: 600;
  }
  .flag {
    color: var(--warn-ink);
  }
  .hole {
    color: var(--note-ink);
  }
  .others {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: inherit;
    cursor: pointer;
    white-space: nowrap;
    vertical-align: middle;
  }
  .nt {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    margin-right: var(--s2);
    white-space: nowrap;
  }
  @media (max-width: 700px) {
    :global(table.data.dense[data-testid='events'] td:first-child) {
      vertical-align: top;
    }
    :global(table.data.dense[data-testid='events'] th[data-head='what']) {
      width: 100%;
    }
    :global(table.data.dense[data-testid='events'] td[data-col='what']) {
      white-space: normal;
      overflow-wrap: anywhere;
    }
    .nt {
      white-space: normal;
    }
  }
</style>
