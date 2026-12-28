<script lang="ts">
  // History: the answer and its figures, the line of choice, then the frieze of lanes opened on the operations, or the table, under the filters of origin and text. The list is
  // the screen's; the board reads the chronicle for the thin lanes and the detail of the operation the moment is opened on. A failure of
  // the chronicle leaves the operations drawn.
  import { menuOuvert } from '../../../lib/menu';
  import { escapes, inVoid } from '../../../lib/zoomOn';
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import Lanes from '../../../components/lanes/Lanes.svelte';
  import { windowMs } from '../../../components/TimeBand.svelte';
  import { jobTitle } from '../../../lib/actions';
  import { api, type OperationDetail, type OperationList } from '../../../lib/api';
  import { readLanes, type LanesRead } from '../../../lib/api/chronicle';
  import type { Etat } from '../../../lib/frame.svelte';
  import { about, when } from '../../../lib/groupSay';
  import { t, tk, tn } from '../../../lib/i18n';
  import { headingOf, kindLabel, scopeText } from '../../../lib/operations';
  import { Poll } from '../../../lib/poll.svelte';
  import { router } from '../../../lib/router.svelte';
  import { isTable, ORIGINS, originsParam, parseOrigins, type Origin } from '../address';
  import { friezeData } from './data';
  import { chosenRow, focusOf } from './lanes';
  import OperationsTall from './OperationsTall.svelte';
  import { filterRows, rowsOf, type Row, type Words } from './rows';
  import { topline } from './top';

  let {
    cluster,
    at,
    list,
    now,
    failure,
    table,
    todo = $bindable(),
    front = $bindable(),
    listed = $bindable(),
  }: {
    cluster: string;
    at: number | undefined;
    list: OperationList;
    /** The end of the period of the list. */
    now: number;
    /** The reading after the one shown failed. */
    failure?: { message: string; /** When what is shown was read. */ read: number; retry: () => void } | undefined;
    table: Snippet<[Row[], string | undefined, (id: string) => void]>;
    /** The lines kept by the filters, given to the screen, which exports them. */
    listed?: Row[] | undefined;
    /** « Que faire ? », given to the screen, which carries it. */
    /** The intervention the column describes, given to the screen, which carries it. */
    front?: { row: Row; detail: OperationDetail | undefined; asked: boolean; failed: boolean } | undefined;
    todo?: { niveau: Etat['niveau']; texte: string; name?: string | undefined } | undefined;
  } = $props();

  const words: Words = {
    t,
    tn,
    opName: headingOf,
    opShort: (o) => `${kindLabel(o.kind)}, ${scopeText(o)}`,
    jobName: (j) => jobTitle(j.kind, j.target, j.request),
  };

  const win = $derived(windowMs(router.query.get('win')));
  const rows = $derived(rowsOf(list, words));
  // The filters narrow the drawing and the table, not the figures.
  const origins = $derived(parseOrigins(router.query.get('origin')));
  const q = $derived(router.query.get('q') ?? '');
  const drawnRows = $derived(filterRows(rows, origins, q));
  $effect(() => {
    listed = drawnRows;
    return () => (listed = undefined);
  });
  const chips = $derived(
    ORIGINS.map((o) => ({ id: o, texte: t(`opb.h.chip.${o}`), compte: String(rows.filter((r) => r.origin === o).length), on: origins.includes(o), testid: `operations-origin-${o}` })).filter((c) => c.on || c.compte !== '0'),
  );
  const toggle = (id: string) => router.set({ origin: originsParam(origins.includes(id as Origin) ? origins.filter((o) => o !== id) : [...origins, id as Origin]) });
  const clear = () => router.set({ origin: null, q: null });
  const limits = $derived([
    ...(list.jobs_more ? [{ id: 'jobs', text: t('opb.h.limit.jobs') }] : []),
    ...(list.seen_more ? [{ id: 'seen', text: tn('opb.h.limit.seen', list.seen_more) }] : []),
    ...(list.seen_journal_missing ? [{ id: 'journal', text: t('opb.h.limit.journal') }] : []),
  ]);
  const top = $derived(topline(list, rows, now, words, failure?.read));
  $effect(() => {
    todo = top ? { niveau: top.verdict.niveau as Etat['niveau'], texte: top.todo, name: top.name } : undefined;
    return () => (todo = undefined);
  });

  const op = $derived(router.num('op'));
  const job = $derived(router.num('job'));
  const seen = $derived(router.num('seen'));
  const asked = $derived(op !== undefined || job !== undefined || seen !== undefined);
  const chosen = $derived(chosenRow(asked ? rows : drawnRows, { op, job, seen }));

  let detail = $state.raw<OperationDetail | undefined>(undefined);
  const detailPoll = new Poll();
  const opened = $derived(chosen?.op?.id);
  $effect(() => {
    front = chosen && chosen.origin !== 'outside' ? { row: chosen, detail: detail && detail.operation.id === opened ? detail : undefined, asked, failed: detailPoll.status === 'failed' } : undefined;
    return () => (front = undefined);
  });
  $effect(() => {
    const [c, id] = [cluster, opened];
    untrack(() => {
      detail = undefined;
      detailPoll.reset();
      if (id === undefined) return;
      detailPoll.start(async (signal) => {
        const d = await api.operation(c, id, signal);
        if (!signal.aborted) detail = d;
      }, at === undefined);
    });
    return () => detailPoll.stop();
  });

  const focus = $derived(focusOf(chosen, detail, now, words));

  let read = $state.raw<{ cluster: string; lanes: LanesRead } | null>(null);
  const lanesPoll = new Poll();
  // To the minute: the moment of what is going on moves at each reading of the list.
  const minute = (ms: number) => Math.ceil(ms / 60_000) * 60_000;
  const frame = $derived(focus ? `${minute(focus.from)}-${minute(focus.to)}` : '');
  $effect(() => {
    const [c, w, date] = [cluster, win, at];
    const [from, to] = frame.split('-').map(Number);
    untrack(() =>
      lanesPoll.start(
        async (signal) => {
          // Live, the chronicle is asked with no end: the server keeps its answer a minute.
          const bounds = date === undefined ? { from: minute(Date.now() - w) } : { from: date - w, to: date };
          const lanes = await readLanes(c, { ...bounds, ...(to ? { focus_from: from, focus_to: to } : {}) }, signal).catch(() => null);
          if (!signal.aborted) read = lanes && { cluster: c, lanes };
        },
        date === undefined,
        60_000,
      ),
    );
    return () => lanesPoll.stop();
  });

  const held = $derived.by(() => {
    const d = detail && detail.operation.id === opened ? detail : undefined;
    const n = (d?.report?.expected ?? d?.held ?? d?.expected)?.length;
    return n ? { text: tn('opb.h.held', n), short: tn('opb.h.held', n) } : undefined;
  });
  const data = $derived(friezeData(read?.cluster === cluster ? read.lanes : null, drawnRows, focus, { from: now - win, to: now }, now, at !== undefined, { t, tn, tk }, held));
  const legend = $derived(rows.some((r) => r.cancelled) ? [{ signe: cancelled, texte: t('opb.h.state.cancelled') }] : undefined);
  const wider = () => router.set({ win: '15d' });

  /** A bar opens its object on the right; a change made outside has nothing to open. */
  function pick(id: string | null) {
    const at = id?.indexOf(':') ?? -1;
    const [kind, key] = [id?.slice(0, at), id?.slice(at + 1)];
    if (id !== null && kind !== 'op' && kind !== 'job' && kind !== 'seen') return;
    router.set({ op: kind === 'op' ? key! : null, job: kind === 'job' ? key! : null, seen: kind === 'seen' ? key! : null });
  }
</script>

<svelte:window onkeydown={(e) => asked && escapes(e) && !menuOuvert() && pick(null)} />

{#snippet cancelled()}<Sign kind="frame" dashed />{/snippet}

{#if failure}
  <div class="banner warn" data-testid="operations-past-stale">
    {t('opb.h.stale.banner', { time: when(failure.read / 1000, Date.now() / 1000), msg: failure.message })}
    <button type="button" class="act" onclick={failure.retry} data-testid="operations-past-retry">{t('opb.h.retry')}</button>
  </div>
{/if}
{#if top}<div class="figures"><Indicators testid="operations-past-top" verdict={top.verdict} items={top.items} /></div>{/if}
<ChoiceLine
  name="operations-past"
  question={t('opb.h.question')}
  vues={[
    { forme: 'drawing', id: 'frieze', testid: 'operations-view-frieze' },
    { forme: 'table', id: 'table', testid: 'operations-view-table' },
  ]}
  vue={isTable(router.query) ? 'table' : 'frieze'}
  onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
/>
{#snippet field()}
  <input class="q" type="search" value={q} placeholder={t('opb.h.q')} aria-label={t('opb.h.q')} oninput={(e) => router.set({ q: e.currentTarget.value || null }, false)} data-testid="operations-past-q" />
{/snippet}
{#snippet none()}
  <Empty testid="operations-past-nomatch" picto="operations" phrase={t('opb.h.nomatch')} action={{ texte: t('opb.h.nomatch.clear'), testid: 'operations-past-clear', onclick: clear }} />
{/snippet}

<section class="past" data-testid="operation-frieze">
  {#if !rows.length}
    <Card testid="operations-past-card">
      <Empty testid="operations-empty" picto="operations" phrase={[t(failure || list.seen_journal_missing || list.outside_missing ? 'opb.h.empty.partial' : 'opb.h.empty', { span: about(win / 1000) }), ...limits.map((l) => l.text), ...(list.outside_missing ? [t('opb.h.fig.outside.missing')] : [])].join(' ')} action={win < 15 * 86_400_000 ? { texte: t('opb.h.empty.wider'), testid: 'operations-past-wider', onclick: wider } : undefined} />
    </Card>
  {:else}
    <div class:frieze={!isTable(router.query)}>
      <Card testid="operations-past-card" plein filtre={field} filtres={chips} onfiltre={toggle} legende={isTable(router.query) ? undefined : legend}>
        {#if !drawnRows.length}
          {@render none()}
        {:else if isTable(router.query)}
          {@render table(drawnRows, chosen?.id, pick)}
        {:else}
          <DrawDefs />
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div style="display: contents" onclick={(e) => asked && inVoid(e) && pick(null)}>
            <Lanes {data} open="operations" chosen={asked ? chosen?.id : undefined} onpick={pick}>
              {#snippet tall(ctx)}
                <OperationsTall {ctx} rows={drawnRows} {words} {detail} />
              {/snippet}
            </Lanes>
          </div>
        {/if}
      </Card>
    </div>
    {#each limits as l (l.id)}<p class="muted small" data-testid="operations-past-limit-{l.id}">{l.text}</p>{/each}
  {/if}
</section>

<style>
  .figures {
    min-width: 0;
    margin-bottom: var(--s2);
  }
  .past {
    margin-bottom: var(--s2);
  }
  .q {
    margin-left: auto;
    width: 14rem;
    max-width: 100%;
  }
  .frieze {
    display: flex;
    flex-direction: column;
    height: max(min(540px, 100vh - 320px), calc(100vh - 400px));
  }
</style>
