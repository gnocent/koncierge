<script lang="ts">
  // The history of the alerts: the verdict and its figures, then the frieze of lanes opened on the alerts, or the table. The period is
  // that of the frieze of the foot, or one of the two pills, or the bounds of the address. A failure of the read says its reason and
  // offers to try again, for this zone alone.
  import { untrack } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import See from '../../../components/frame/See.svelte';
  import Lanes from '../../../components/lanes/Lanes.svelte';
  import { windowMs } from '../../../components/TimeBand.svelte';
  import { alertError, historyRows, objectOf, sixPmIsYesterday, type AlertSev, type Visits } from '../../../lib/alerts';
  import { api, type AlertEpisode, type AlertHistory } from '../../../lib/api';
  import { readLanes, type LanesRead } from '../../../lib/api/chronicle';
  import { snapshotJob, type Format, type Job } from '../../../lib/export';
  import { dateTime } from '../../../lib/format';
  import type { Etat } from '../../../lib/frame.svelte';
  import { about } from '../../../lib/groupSay';
  import { t, tk, tn } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { prefs } from '../../../lib/prefs.svelte';
  import { href, router } from '../../../lib/router.svelte';
  import { onOf, readAddress, shows } from '../address';
  import { onParam } from '../../../lib/alertsOn';
  import { again } from '../../../lib/again.svelte';
  import { alertsUndo, alertsZoom } from '../../../lib/zoomOn';
  import AlertsTall from './AlertsTall.svelte';
  import { objectOfAlert } from '../../../lib/alertKinds';
  import { friezeData, periodOf, withOlder } from './data';
  import Emphasised from '../Emphasised.svelte';
  import Detail from './Detail.svelte';
  import Table from './Table.svelte';
  import Search from '../Search.svelte';
  import { kindName } from './lanes';
  import { defaultEpisode } from './rows';
  import { topline } from './top';

  let {
    cluster,
    visits,
    publicUrl,
    never = false,
    exporter = $bindable(null),
    etat = $bindable(),
  }: { cluster: string; visits: Visits; publicUrl: string; /** No reading of the cluster ever succeeded. */ never?: boolean; /** The file of the history, given to the bar of the screen, which carries the export button; none while there is nothing to export. */ exporter?: ((as: Format, when: number) => Job) | null; /** The state of the period and « Que faire ? », given to the screen, which carries both. */ etat?: Etat } = $props();

  let read = $state.raw<{ history: AlertHistory; lanes: LanesRead | null; win: number } | null>(null);
  let failure = $state('');
  // Older pages added, the list no longer follows the live.
  let busy = $state(false);
  const poll = new Poll();

  const address = $derived(readAddress(router.query));
  const at = $derived(router.num('at'));
  const win = $derived(windowMs(router.query.get('win')));
  const moment = $derived(router.num('moment'));
  // The objects asked for go to the server, which looks for them among all those an episode names.
  const askedOn = $derived(address.on ? onParam(address.on) : '');
  const key = $derived([cluster, askedOn, address.since, address.range?.from, address.range?.to, win, at, moment, address.since === 'visit' ? visits.previous : 0].join('|'));

  $effect(() => {
    key;
    untrack(() => {
      const [c, a, w, date, m] = [cluster, address, win, at, moment];
      failure = '';
      poll.start(
        async (signal) => {
          try {
            const r = periodOf(a, w, date, Date.now(), visits.previous, prefs.zone === 'utc');
            // Live, the chronicle is asked to the minute and with no end: the server keeps its answer a minute.
            const bounds = date === undefined && !a.range ? { from: Math.ceil(r.from / 60_000) * 60_000 } : r;
            const [history, lanes] = await Promise.all([api.alertHistory(c, r.from, r.to, signal, undefined, askedOn), readLanes(c, { ...bounds, moment: m }, signal).catch(() => null)]);
            if (!signal.aborted) [read, failure] = [{ history, lanes, win: r.to - r.from }, ''];
          } catch (e) {
            if (!signal.aborted) failure = alertError(e);
          }
        },
        date === undefined && !a.range,
        60_000,
      );
    });
    return () => poll.stop();
  });

  // The rest of a cut list when there is one, else the window before the one read.
  async function older() {
    const h = read?.history;
    if (!read || !h) return;
    if (!h.next) return router.set({ since: null, from: String(h.from - read.win), to: String(h.from), at: null });
    busy = true;
    poll.stop();
    try {
      const more = await api.alertHistory(cluster, h.from, h.next, undefined, h.judged_at, askedOn);
      read = { ...read, history: withOlder(h, more) };
      failure = '';
    } catch (e) {
      failure = alertError(e);
    }
    busy = false;
  }

  const words = { t, tn, tk };
  // A period that ended is judged at its end, whether the date of the frieze or the bounds of the address say it.
  const past = $derived(address.range ? address.range.to < Date.now() - 60_000 : at !== undefined && !address.since);
  const all = $derived(read?.history.episodes ?? []);
  const episodes = $derived(all.filter((e) => shows(e, address, objectOf, [kindName(e, words)])));
  const data = $derived(read && friezeData({ ...read.history, episodes }, read.lanes, past, words));
  const top = $derived(
    read?.history.summary && topline({ summary: read.history.summary, gaps: read.lanes?.gaps ?? [], truncated: read.history.truncated, span: about(read.win / 1000), now: read.history.judged_at ?? read.history.to, words, past, unread: !read.history || !read.lanes, never }),
  );

  const now = $derived(read?.history.judged_at ?? read?.history.to ?? 0);
  const chosen = $derived(defaultEpisode(episodes, read?.history.summary));

  $effect(() => {
    // The detail of the episode chosen follows the last advice: the column is the screen's, which is told only of the state.
    etat = top && { ...top.etat, conseils: top.conseils.map((c, i) => ({ texte: c.strong ? '' : c.texte, texteTestid: c.strong ? undefined : `alerts-past-todo-${c.id}`, ...(c.strong ? { suite: named } : adviceLink(c.link)), ...(i === top.conseils.length - 1 && !c.strong ? { suite: detail } : {}) })) };
    return () => (etat = undefined);
  });
  const adviceLink = (to: 'rules' | 'health' | undefined) =>
    to === 'rules'
      ? { href: href(`/c/${encodeURIComponent(cluster)}/alerts`, { view: 'rules' }), testid: 'alerts-past-rules' }
      : to === 'health'
        ? { href: href('/koncierge/health', { cluster }), testid: 'alerts-past-health' }
        : {};

  const pills = $derived([
    { id: 'yesterday' as const, text: t(sixPmIsYesterday(Date.now(), prefs.zone === 'utc') ? 'apast.pill.yesterday' : 'apast.pill.sixpm') },
    { id: 'visit' as const, text: t('apast.pill.visit') },
  ]);
  // A second click takes the pill back; either way the date of the frieze no longer holds.
  const pickSince = (id: 'yesterday' | 'visit') => router.set({ since: address.since === id ? null : id, from: null, to: null, at: null });
  const week = () => router.set({ win: '7d', since: null, from: null, to: null });

  const SEVS: AlertSev[] = ['severe', 'watch'];
  const levels = $derived(
    SEVS.map((s) => ({ id: s, n: all.filter((e) => (e.severity === 'severe') === (s === 'severe')).length, on: address.sev === s }))
      .filter((l) => l.n || l.on)
      .map((l) => ({ id: l.id, texte: t(`al.filter.sev.${l.id}`), compte: String(l.n), on: l.on, testid: `alerts-filter-sev-${l.id}` })),
  );

  // Only the signs that the frieze shows.
  const legend = $derived.by(() => {
    const marks = data?.lanes.alerts.items ?? [];
    const signs: [boolean, typeof aloneSign, string][] = [
      [marks.some((m) => m.look === 'alone'), aloneSign, t('apast.alone')],
      [marks.some((m) => m.open), openSign, t('apast.sign.open')],
      [marks.some((m) => m.tie === 'established'), establishedSign, t('apast.sign.established')],
      [marks.some((m) => m.tie === 'time'), timeSign, t('apast.sign.time')],
      [marks.some((m) => m.taken !== undefined), takenSign, t('apast.sign.taken')],
      [marks.some((m) => m.silences?.length), silenceSign, t('apast.silence')],
      [episodes.some((e) => e.closed && !e.seen.length), unseenSign, t('apast.unseen')],
    ];
    return signs.filter(([when]) => when).map(([, signe, texte]) => ({ signe, texte }));
  });

  // A second click on the episode chosen shows the alerts of its object alone.
  const zoomed = $derived.by(() => {
    const e = episodes.find((x) => x.id === address.alert);
    return e && (e.items?.length ?? 0) <= 1 ? onOf(objectOfAlert(e)) : undefined;
  });
  const press = again({
    narrow: (q) => (zoomed ? alertsZoom(q, zoomed.on) : null),
    widen: alertsUndo,
    chosen: () => (router.num('a') ? String(router.num('a')) : undefined),
    choose: (id) => {
      const e = episodes.find((x) => String(x.id) === id);
      if (e) choose(e);
    },
    close: () => router.set({ a: null }),
  });
  const zoom = $derived(address.alert && zoomed && press.opens(String(address.alert)) ? { id: `alert:${address.alert}`, name: zoomed.name } : undefined);
  function pick(id: string | null) {
    if (id === null) press.close();
    else press.pick(id.slice('alert:'.length));
  }
  // Only the address notes an alert as seen: the one shown by default is not.
  const choose = (e: AlertEpisode) => router.set({ a: e.id });

  // The file of the history, made in the browser from what is on the screen; the alerts going on keep their own export.
  const exportHistory = (as: Format, when: number) =>
    snapshotJob({ cluster, view: 'alerts-history', at: when, filters: { from: read?.history.from, to: read?.history.to }, format: as === 'csv' ? 'csv' : 'json', items: () => historyRows(episodes, publicUrl, location.origin) });
  $effect(() => {
    exporter = episodes.length ? exportHistory : null;
    return () => (exporter = null);
  });
</script>

<!-- The sentence that names an object, with its link, then the episode chosen. -->
{#snippet named()}
  {#each (top?.conseils ?? []).filter((c) => c.strong) as c (c.id)}
    {@const to = adviceLink(c.link)}
    <p class="named" data-testid="alerts-past-todo-{c.id}"><Emphasised texte={c.texte} strong={c.strong!} /> </p>
    {#if to.href}<p><See href={to.href} testid={to.testid} /></p>{/if}
  {/each}
  {@render detail()}
{/snippet}
{#snippet detail()}
  <Detail {cluster} episodes={all} {chosen} id={address.alert} {now} {past} />
{/snippet}
{#snippet period()}
    <span class="period">
      <span>{t('apast.question')}</span>
      {#each pills as p (p.id)}
        <button type="button" aria-pressed={address.since === p.id} onclick={() => pickSince(p.id)} data-testid="alerts-period-{p.id}">{p.text}</button>
      {/each}
      {#if address.range}
        <button type="button" aria-pressed="true" title={t('apast.pill.range.off')} onclick={() => router.set({ from: null, to: null })} data-testid="alerts-period-custom">
          {t('apast.pill.range', { from: dateTime(address.range.from), to: dateTime(address.range.to) })} ✕
        </button>
      {/if}
      {#if read}<span class="muted" data-testid="alert-history-range">{t('al.per.range', { from: dateTime(read.history.from), to: dateTime(read.history.to) })}</span>{/if}
    </span>
{/snippet}
{#snippet search()}
  <Search q={address.q} testid="alerts-past-search" />
{/snippet}
<svelte:window onkeydown={press.escape} />

{#snippet aloneSign()}<svg width="24" height="12"><pattern id="apast-alone" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" fill="var(--warn)" opacity=".45" /></pattern><rect x="0.5" y="0.5" width="23" height="11" rx="3" fill="url(#apast-alone)" stroke="var(--warn)" /></svg>{/snippet}
{#snippet openSign()}<svg width="24" height="12"><path d="M24 .5H3a2.5 2.5 0 0 0-2.5 2.5v6a2.5 2.5 0 0 0 2.5 2.5H24" fill="color-mix(in srgb, var(--warn) 11%, var(--surface))" stroke="var(--warn)" /></svg>{/snippet}
{#snippet establishedSign()}<svg width="26" height="14"><path d="M2 13C2 4 10 3 24 3" fill="none" stroke="color-mix(in srgb, var(--bad) 55%, var(--surface))" stroke-width="3" stroke-linecap="round" /></svg>{/snippet}
{#snippet timeSign()}<svg width="26" height="14"><path d="M2 13C2 4 10 3 24 3" fill="none" stroke="var(--bad)" stroke-width="2" stroke-dasharray="4 4" /></svg>{/snippet}
{#snippet takenSign()}<svg width="12" height="12"><circle cx="6" cy="6" r="4" fill="color-mix(in srgb, var(--series-2) 45%, var(--accent))" /></svg>{/snippet}
{#snippet silenceSign()}<svg width="22" height="12"><path d="M2 6h18" stroke="color-mix(in srgb, var(--series-2) 45%, var(--accent))" stroke-width="3" stroke-linecap="round" /></svg>{/snippet}
{#snippet unseenSign()}<svg width="14" height="14"><DrawPicto name="eye-off" x={0} y={0} size={14} /></svg>{/snippet}

<section class="past" aria-label={t('al.hist.title')} data-testid="alert-history" data-from={read?.history.from} data-period={address.since ?? (address.range ? 'custom' : (router.query.get('win') ?? 'window'))}>
  {#if failure}
    <p class="banner warn" data-testid="alert-history-failed">
      {t('al.hist.failed', { why: failure })}
      <button type="button" onclick={() => poll.reload()} data-testid="alert-history-retry">{t('al.hist.retry')}</button>
    </p>
  {/if}
  {#if !read || !data}
    {#if !failure}<p class="muted">{t('al.hist.loading')}</p>{/if}
  {:else}
    {#if top && all.length}<Indicators items={top.items} verdict={address.on ? { ...top.verdict, texte: `${tn('anow.open', all.length)} ${t('again.cluster')}`, bulle: top.verdict.texte || undefined } : top.verdict} testid="alerts-past-top" />{/if}
    <ChoiceLine
      name="alerts-view"
      question={period}
      vues={[
        { forme: 'drawing', id: 'drawing', testid: 'alerts-view-graph' },
        { forme: 'table', id: 'table', testid: 'alerts-view-table' },
      ]}
      vue={address.table ? 'table' : 'drawing'}
      onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
    />
    {#if read.history.truncated}<p class="banner warn" data-testid="alert-history-truncated">{t('al.hist.truncated')}</p>{/if}
    {#if !all.length}
      <section class="panel empty"><Empty testid="alert-history-empty" picto="bell" phrase={top?.verdict.nom ?? t('apast.empty', { span: about(read.win / 1000) })} action={read.win < 7 * 86_400_000 ? { texte: t('apast.empty.week'), testid: 'alerts-period-week', onclick: week } : undefined} /></section>
    {:else if !episodes.length}
      <Card testid="alerts-past-none" filtre={search}>
        <Empty testid="alerts-filter-empty" picto="bell" phrase={t('apast.none')} action={{ texte: t('apast.none.clear'), testid: 'alerts-filter-clear', onclick: () => router.set({ q: null, on: null, sev: null, obj: null }) }} />
      </Card>
    {:else if address.table}
      <Card testid="alerts-past-table-card" filtre={search} plein>
      <div class="zone">
      <Table {cluster} {publicUrl} {episodes} {all} {now} {past} chosen={address.alert ?? chosen?.id} onchoose={(e) => press.pick(String(e.id))} zoom={zoom && { key: String(address.alert), name: zoom.name }} />
      <p class="foot">
        {#if read.history.truncated}<span class="muted">{t('apast.atLeastRead', { n: all.length })}</span>{/if}
        <button type="button" disabled={busy} onclick={older} data-testid="alerts-older">{t('apast.older')}</button>
      </p>
      </div>
      </Card>
    {:else}
      <div class="frieze">
        <Card testid="alerts-past-card" filtre={search} plein legende={legend} filtres={levels} onfiltre={(id) => router.set({ sev: address.sev === id ? null : id })}>
          <DrawDefs />
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div style="display: contents" onclick={press.outside}>
            <Lanes {data} open="alerts" {zoom} chosen={address.alert ? `alert:${address.alert}` : undefined} onpick={pick} onfocus={(ms) => router.set({ moment: String(Math.round(ms)) })}>
              {#snippet tall(ctx)}
                <AlertsTall {ctx} {episodes} />
              {/snippet}
            </Lanes>
          </div>
        </Card>
      </div>
    {/if}
  {/if}
</section>

<style>
  .empty {
    display: flex;
    min-height: 16rem;
  }
  .named {
    margin: 0;
  }
  .past {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  .period {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .period button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .frieze {
    display: flex;
    flex-direction: column;
    height: max(540px, calc(100vh - 400px));
  }
  /* A low window that holds the screen: the card gives up what the window lacks and scrolls inside, its legend in sight. */
  @media (min-width: 1101px) and (min-height: 700px) and (max-height: 899px) {
    .past {
      min-height: 0;
      margin-bottom: 0;
    }
    .past > :global(*) {
      flex: none;
    }
    .past > .frieze,
    .past > :global(.carte) {
      flex: 0 1 auto;
      min-height: 0;
    }
  }
  .zone {
    padding: var(--s2) var(--s3);
    overflow-x: auto;
  }
  .foot {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t1);
  }
</style>
