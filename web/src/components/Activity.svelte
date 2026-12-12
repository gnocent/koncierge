<script lang="ts">
  // The Activity tab of an object (v33, lot D4a, steps 29 to 31): what changed on it and around it over the window of the time band, on one
  // ribbon. It reads the chronicle once a minute (once at a past date). Four things that must not be mixed up are said apart: nothing seen
  // (empty), a hole of the collection (hatched), the cluster that does not answer (the activity read before stays), a date of the past.
  import { untrack } from 'svelte';
  import { api, type ChronicleAnswer, type ChronicleItem, type ChronicleKind } from '../lib/api';
  import { windowMs } from './TimeBand.svelte';
  import { Poll } from '../lib/poll.svelte';
  import { isGap, markKind } from '../lib/marks';
  import { ribbonOf, type Entry } from '../lib/ribbon';
  import { dateTime, timeOfDay } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import ActivityItem from './ActivityItem.svelte';
  import ActivityRibbon from './ActivityRibbon.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import JustBefore from './JustBefore.svelte';
  import { reloadMarks } from '../lib/marksRead.svelte';
  import { reloadRails } from './TimeRail.svelte';

  let { cluster, kind, name, at, win, before, items = $bindable([]) }: { /** The entries read, given back to the page that wants them as lines. */ items?: ChronicleItem[]; cluster: string; kind: ChronicleKind; name: string; /** A past date, ms; undefined: now. */ at: number | undefined; win: string | null; /** A date (ms) to look just before: the view opens on it. */ before?: number } = $props();

  const EVERY_MS = 60_000;
  let answer = $state.raw<ChronicleAnswer | null>(null);
  let range = $state({ from: 0, to: 0 });
  let down = $state(0);
  let width = $state(0);
  let filter = $state('all');
  let filtering = $state(false);
  let open = $state<Entry[] | null>(null);
  let changed = $state(0);
  const poll = new Poll();
  $effect(() => {
    items = answer?.items ?? [];
  });

  $effect(() => {
    const [c, k, n, a, w] = [cluster, kind, name, at, win];
    untrack(() => {
      answer = null;
      down = 0;
      open = null;
      poll.reset();
      poll.start(
        async (signal) => {
          const to = a ?? Math.ceil(Date.now() / 60_000) * 60_000;
          const from = to - windowMs(w);
          try {
            const r = await api.chronicle(c, { kind: k, name: n, from, to, near: 'near' }, signal);
            if (signal.aborted) return;
            answer = r;
            range = { from, to };
            down = 0;
          } catch {
            if (signal.aborted) return;
            down ||= Date.now();
          }
        },
        a === undefined,
        EVERY_MS,
      );
    });
    return () => poll.stop();
  });

  // The kinds present, for the filter: only what the window holds is offered.
  const kinds = $derived([...new Set((answer?.items ?? []).map((i) => markKind(i)).filter((k) => k !== null))]);
  const choices = $derived<Choice<string>[]>([{ value: 'all', text: t('act.show.all') }, ...kinds.map((k) => ({ value: k, text: t(`marks.kind.${k}` as Key) }))]);
  const seen = $derived(filter === 'all' || kinds.includes(filter as never) ? filter : 'all');
  const ribbon = $derived(ribbonOf(answer ? { object: answer.object, items: answer.items.filter((i) => isGap(i) || seen === 'all' || markKind(i) === seen) } : null, { from: range.from, to: range.to, width }));
  const empty = $derived(!!answer && !(answer.items ?? []).some((i) => !isGap(i)));
  // An annotation removed or moved from a card: the ribbon, « Just before », the marks of the page and the rail read again.
  const onChanged = () => {
    open = null;
    changed++;
    poll.reload();
    reloadMarks();
    reloadRails();
  };
  const picked = $derived(open?.[0]?.key ?? '');
</script>

<section class="actv" data-testid="activity" aria-label={t('act.title')}>
  {#if before}<JustBefore {cluster} {kind} {name} {before} refresh={changed} onchanged={onChanged} />{/if}
  {#if at !== undefined}
    <div class="co" role="status" data-testid="act-past"><b>{t('act.past.title', { date: dateTime(at) })}</b><p>{t('act.past.body')}</p></div>
  {/if}
  {#if !answer && !down && poll.status !== 'failed'}
    <p class="muted" data-testid="act-loading">{t('act.loading')}</p>
  {/if}
  {#if down || poll.status === 'failed'}
    <div class="co" role="status" data-testid="act-down"><b>{t('act.down.title', { at: timeOfDay(down || Date.now()) })}</b>{#if answer}<p>{t('act.down.body')}</p>{/if}<button onclick={() => ((down = 0), poll.reload())} data-testid="act-retry">{t('act.retry')}</button></div>
  {/if}
  {#if answer?.collection && answer.collection.state !== 'ok'}
    <div class="co" role="status" data-testid="act-collection" data-state={answer.collection.state}>{answer.collection.state === 'late' && answer.collection.last_seen ? t('act.collection.late', { at: dateTime(answer.collection.last_seen) }) : t('act.collection.none')}</div>
  {/if}
  {#if answer?.pending}
    <div class="co" role="status" data-testid="act-pending">{t('act.pending')}</div>
  {/if}
  {#if answer && !answer.gestures}
    <div class="co" role="status" data-testid="act-nogestures"><b>{t('marks.noGestures.title')}</b><p>{t('marks.noGestures.body')}</p></div>
  {/if}
  {#if answer?.near_today}
    <div class="co" role="status" data-testid="act-neartoday">{t('act.nearToday', { at: dateTime(answer.near_at ?? 0) })}</div>
  {/if}
  {#if answer?.near_more}
    <p class="muted small" data-testid="act-nearmore">{t('act.nearMore', { n: answer.near_more })}</p>
  {/if}
  {#if answer?.partial}
    <div class="co" role="status" data-testid="act-partial"><b>{t('marks.partial.title')}</b></div>
  {/if}
  {#if answer}
    <div class="bar">
      <button class="flt" aria-expanded={filtering} onclick={() => (filtering = !filtering)} data-testid="act-filter-toggle">{t('act.show')} : {seen === 'all' ? t('act.show.all') : t(`marks.kind.${seen}` as Key)} {filtering ? '▴' : '▾'}</button>
    </div>
    {#if filtering}<Blocks label={t('act.show')} {choices} value={seen} onchange={(v) => (filter = v)} name="act-filter" />{/if}
  {/if}
  {#if empty}
    <p class="muted" data-testid="act-empty">{t('act.empty')}</p>
  {/if}
  {#if answer}
    <ActivityRibbon {ribbon} from={range.from} to={range.to} bind:width {picked} onpick={(e) => (open = e)} />
    {#each ribbon.gaps as g, i (i)}
      <p class="muted small" data-testid="act-gap-say">{t('act.gap', { from: timeOfDay(g.from), to: timeOfDay(g.to) })}</p>
    {/each}
  {/if}
  {#if open}<ActivityItem entries={open} {cluster} gestures={answer?.gestures !== false} onclose={() => (open = null)} onchanged={onChanged} />{/if}
</section>

<style>
  .actv {
    display: grid;
    gap: var(--s2);
  }
  .co {
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .co p {
    margin: var(--s1) 0 0;
  }
  .bar {
    display: flex;
    gap: var(--s2);
  }
  .flt {
    border: 0;
    background: none;
    color: var(--text);
    cursor: pointer;
    padding: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
</style>
