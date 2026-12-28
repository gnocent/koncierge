<script lang="ts">
  // The cleanup of a cluster (0.50): the topics and the consumer groups that no longer serve, drawn at the scale of what they hold, with
  // what giving them back would free. The page reads the collection (never the cluster) and keeps the objects that are checked; the views
  // (map, timeline, table) draw the same preparation. Nothing is checked at first.
  import { onDestroy, untrack, type Snippet } from 'svelte';
  import { api, type CleanupReport } from '../lib/api';
  import { closed, errorText } from '../lib/actions';
  import { clusters } from '../lib/clusters.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import { listJob, type Format } from '../lib/export';
  import { viewPhoto } from '../lib/photoView';
  import { bytes, dateTime, fullDate, num, timeOfDay } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { prepare, type Menage } from '../lib/menage';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import type { Choice } from '../components/Blocks.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import MenageDefs from '../components/menage/MenageDefs.svelte';
  import Families from '../components/cleanup/Families.svelte';
  import Gates from '../components/cleanup/Gates.svelte';
  import Serving from '../components/cleanup/Serving.svelte';
  import Pick from '../components/cleanup/Pick.svelte';
  import Tables from '../components/cleanup/Tables.svelte';
  import Time from '../components/cleanup/Time.svelte';
  import { DEFAULT_DELAY, DELAYS, readAddress, translate } from './cleanup/address';
  import { CROWD, allServes, dropped, familyKeys, familyLines, familyOf, items, outOfDate, tickable, why, type Dropped, type Item } from './cleanup/gates';
  import type { ACL } from '../lib/api/security';
  import { askedHold, heldBy, outbox, readAsked, stillMine, type Sent } from './cleanup/send';
  import { topline } from './cleanup/top';
  import type { Words } from './topics/top';

  const ACL_WHY = ['pending', 'no_authorizer', 'denied', 'unsupported', 'error', 'reading_incomplete', 'history', 'topics_unseen'];

  let {
    cluster,
    base,
    keep,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // The delay, the view and the object opened are in the address; the old values are translated once, as the screen opens.
  const old = translate(router.query);
  if (old) router.set(old);
  const address = $derived(readAddress(router.query));
  const idle = $derived(address.idle);
  const view = $derived(address.view);
  const to = (extra: Record<string, string | undefined>) => keep(`${base}/cleanup`, { idle: idle === DEFAULT_DELAY ? undefined : String(idle), as: view === 'draw' ? undefined : view, lu: address.lu, ...extra });

  // --- the reading -----------------------------------------------------------------------------
  const poll = new Poll();
  let report = $state.raw<CleanupReport | null>(null);
  // The delay the report shown was read for: until it is the one asked, nothing is prepared on it.
  let readFor = $state<number>();
  $effect(() => {
    const [c, d] = [cluster, idle];
    untrack(() =>
      poll.start(async (signal) => {
        const r = await api.cleanup(c, d, signal);
        if (signal.aborted) return;
        report = r;
        readFor = d;
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });
  // A report of another cluster is not shown under this one's name.
  $effect(() => {
    void cluster;
    untrack(() => {
      report = null;
      picked = new Set();
      mine = new Map();
      waiting = new Map();
      askedRead = false;
      lost = [];
      box.leave();
    });
  });
  // The requests that already wait: a reload of the page forgets what was asked on it.
  // Where nothing can be asked (a reader, a cluster open to reading only), the requests are not read.
  const asks = $derived(closed(cluster, undefined) === null);
  const askedPoll = new Poll();
  let askedRead = $state(false);
  // The rules of the requests already opened, by their number.
  const opened = new Map<number, ACL[]>();
  $effect(() => {
    if (!asks) return;
    const c = cluster;
    untrack(() => {
      askedPoll.reset();
      askedPoll.start(async (signal) => {
        const before = new Set(mine.keys());
        const found = await readAsked(api, c, signal, opened);
        if (signal.aborted) return;
        mine = stillMine(mine, before, found);
        waiting = found;
        askedRead = true;
      }, true, LIVE_MS);
    });
    return () => askedPoll.stop();
  });
  const unasked = $derived(askedHold(asks, askedPoll.status, askedRead));
  // What is drawn and exported is judged at the delay of the reading shown, not at the one just asked.
  const judged = $derived(readFor ?? idle);
  const otherDelay = $derived(report && readFor !== idle ? readFor : undefined);
  const failed = $derived(outOfDate(poll.status) && !!report);
  const m = $derived<Menage | null>(report ? prepare(report, judged) : null);

  // --- what is checked: the objects (`topic:name`, `group:name`) ----------------------------------------------
  let picked = $state.raw<ReadonlySet<string>>(new Set());
  // Only what every gate lets through counts: a change of delay or a new reading may take an object away.
  const listed = $derived<Item[]>(report ? items(report) : []);
  const security = $derived(clusters.changesSecurity(cluster));
  // The objects a request waits for, read or made on this screen: they stay candidates, and are not ticked twice.
  let waiting = $state.raw<ReadonlyMap<string, number>>(new Map());
  let mine = $state.raw<ReadonlyMap<string, number>>(new Map());
  // A rule whose account has a request not opened is held by it.
  const asked = $derived(heldBy(waiting, mine, listed));
  const ready = $derived(new Set(listed.filter((i) => tickable(i, security) && !asked.has(i.key)).map((i) => i.key)));
  const checked = $derived(new Set([...picked].filter((k) => ready.has(k))));
  // At each reading, what no longer passes loses its tick, and the column says which and why.
  let lost = $state.raw<Dropped[]>([]);
  $effect(() => {
    if (!report) return;
    const [l, kept] = [listed, report.kept];
    untrack(() => {
      const gone = dropped(picked, l, kept);
      const back = lost.filter((d) => !l.some((i) => i.ready && i.key === d.key));
      if (!gone.length && back.length === lost.length) return;
      lost = [...back.filter((d) => !gone.some((g) => g.key === d.key)), ...gone];
      uncheckAll(gone.map((d) => d.key));
    });
  });
  const uncheckAll = (keys: string[]) => {
    const gone = new Set(keys);
    picked = new Set([...picked].filter((k) => !gone.has(k)));
  };
  // The page holds the sending: another view or another delay does not stop it; leaving the page or the cluster does.
  let sent = $state.raw<Sent>({ busy: false, results: [] });
  const box = outbox(api, (e) => errorText(e), (s) => (sent = s), (key, id) => {
    mine = new Map([...mine, [key, id]]);
    uncheckAll([key]);
  });
  onDestroy(() => box.leave());
  const recheck = (c: string) => ({
    asked: () =>
      readAsked(api, c, undefined, opened).catch((e) => {
        askedPoll.reload();
        throw e;
      }),
    unread: t('cls.pick.unasked'),
    unopened: (id: number) => t('cls.pick.unopened', { id }),
    already: (id: number) => t('cls.pick.already', { id }),
  });
  // While the requests are sent, what is checked is what was sent: nothing is checked or unchecked under the loop.
  const toggle = (key: string) => {
    if (sent.busy) return;
    const next = new Set(checked);
    if (!next.delete(key)) {
      if (!ready.has(key)) return;
      next.add(key);
    }
    lost = lost.filter((d) => d.key !== key);
    picked = next;
  };
  const choose = (key: string) => router.set({ lu: key }, false);
  // The object of the column: the one of the address, else the first that can go.
  const chosen = $derived(address.lu ? listed.find((i) => i.key === address.lu) : listed.find((i) => i.ready));
  const stale = $derived.by(() => {
    const why = failed ? t('cls.pick.stale', { time: timeOfDay(Date.parse(report!.context.collected_at)) }) : readFor !== idle ? t('cls.pick.reading') : undefined;
    return why && otherDelay !== undefined ? `${why} (${tn('cls.top.judged', otherDelay, { n: otherDelay })})` : why;
  });

  // --- the crowd: a line is a family ---------------------------------------------------------------
  const crowd = $derived(listed.length > CROWD);
  const lines = $derived(crowd && report ? familyLines(report.families, 10) : []);
  let familyKey = $state<string>();
  const line = $derived(lines.find((l) => l.key === familyKey) ?? lines.find((l) => l.folded === 1 && l.ready));
  const nameOfLine = (l: (typeof lines)[number]) => (l.folded > 1 ? tn('cls.fam.other', l.folded, { n: num(l.folded) }) : l.name || t('cls.fam.none'));
  const family = $derived(
    !line || address.lu || line.folded > 1
      ? undefined
      : {
          line,
          name: nameOfLine(line),
          ready: familyKeys(listed, line, security, asked),
          onprepare: () => {
            if (sent.busy) return;
            picked = new Set([...checked, ...familyKeys(listed, line, security, asked)]);
          },
          onsee: () => router.set({ as: 'table' }),
        },
  );
  const chooseFamily = (key: string) => {
    familyKey = key;
    router.set({ lu: null }, false);
  };
  const members = $derived(line && line.folded === 1 ? familyOf(listed, line) : []);

  // What keeps the column from asking: the reading shown, else the requests that wait.
  const hold = $derived(stale ?? (unasked && t(unasked === 'failed' ? 'cls.pick.unasked' : 'cls.pick.unasked.reading')));

  // « Que faire ? » follows what is ticked, else what is chosen.
  function todo(): string {
    if (stale) return t('cls.pick.todo.wait');
    if (sent.busy) return t('cls.pick.todo.busy');
    if (unasked === 'failed') return t('cls.pick.todo.unasked');
    if (checked.size) return t('cls.pick.todo.selection');
    if (sent.results.length) return t('cls.pick.todo.results');
    if (report?.context.too_short) return t('cls.pick.todo.early');
    if (crowd && family && family.ready.length) return t('cls.fam.todo', { name: family.name, n: num(family.ready.length) });
    if (!chosen || (crowd && !address.lu)) return address.lu ? t('cls.pick.todo.gone', { name: address.lu.slice(address.lu.indexOf(':') + 1) }) : t('cls.pick.todo.nothing');
    const c = chosen.object;
    const held = asked.get(chosen.key);
    if (held) return held.unread ? t('cls.pick.todo.unopened', { name: c.name, id: held.id }) : t('cls.pick.todo.asked', { name: c.name });
    if (!chosen.ready) {
      const w = why(chosen.stop?.gate);
      return t('cls.pick.todo.keep', { name: c.name, why: t(w.key as 'cls.why.held', w.vars) });
    }
    if (c.kind === 'group') return t('cls.pick.todo.group', { name: c.name });
    if (c.kind === 'acl') return t('cls.pick.todo.acl', { name: c.name });
    return c.bytes === undefined ? t('cls.pick.todo.topic.unsized', { name: c.name }) : t('cls.pick.todo.topic', { name: c.name, size: bytes(c.bytes) });
  }

  const info = $derived(clusters.byId(cluster));
  const retentionDays = $derived(report?.context.offsets_retention_minutes ? Math.round(report.context.offsets_retention_minutes / 1440) : undefined);

  // --- the head ----------------------------------------------------------------------------------
  const here = $derived(to({}));
  const head = $derived(report ? topline(report, { t: t as Words['t'], tn: tn as Words['tn'] }, { failed, judged: otherDelay }) : null);
  // What there is to say when nothing can go: never « nothing to delete » while something is held or not read.
  const answer = $derived(
    !report ? undefined : report.context.too_short ? ('early' as const) : allServes(report) ? ('serving' as const) : report.context.groups_incomplete && !listed.some((i) => i.ready) ? ('partial' as const) : undefined,
  );
  // Too early with objects drawn below: the verdict says it, its bubble says why, and no box repeats it.
  const boxed = $derived(answer === 'early' && listed.length ? undefined : answer);
  const whyEarly = $derived.by(() => {
    if (answer !== 'early' || !m) return undefined;
    const date = report?.context.judgeable_from;
    return t('menage.short.text', { observed: num(m.observedDays ?? 0), days: m.idleDays, date: date === undefined ? t('cls.pick.unknown') : fullDate(date) });
  });
  const etat = $derived<Etat | undefined>(head ? { niveau: head.verdict.niveau === 'note' ? 'mute' : head.verdict.niveau, texte: head.verdict.nom, bulle: whyEarly, conseils: [{ texte: todo(), gras: [family?.name, chosen?.object.name, address.lu?.slice(address.lu.indexOf(':') + 1)], texteTestid: 'menage-todo' }] } : undefined);
  const verdict = $derived(head ? { ...head.verdict, bulle: whyEarly } : undefined);
  const band = $derived<Indicateur[]>(
    (head?.items ?? []).map((i) => ({ ...i, href: here, ...(i.id === 'observed' && retentionDays !== undefined ? { bulle: t('menage.retention', { n: num(retentionDays) }) } : {}) })),
  );

  // --- the foot of the column: the physical view, the photo, the annotation, the export of what is listed ---------
  let noteHost = $state<HTMLElement>();
  const noted = $derived(
    chosen && chosen.object.kind !== 'acl' && !(crowd && !address.lu) ? { kind: chosen.object.kind, name: chosen.object.name } : { kind: 'cluster', name: info?.name ?? cluster },
  );
  const photo = () => {
    const when = m?.collectedAt;
    return when ? viewPhoto({ name: router.route.name, params: router.route.params, path: router.path, query: router.query, clusterName: info?.name ?? cluster, at: when }) : null;
  };
  const exportJob = (format: Format, at: number) =>
    listJob({
      cluster,
      view: 'cleanup',
      at,
      filters: { idle: judged },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: async () => ({ items: listed.map((i) => ({ ...i.object, can_go: i.ready })), total: listed.length }),
    });
  const unjudged = $derived(report?.context.acls);
  const more = $derived(report ? report.held_total - report.held.length : 0);

  const delays = $derived<Choice<string>[]>(DELAYS.map((n) => ({ value: String(n), testid: `menage-idle-${n}`, text: t('menage.idle.days', { n }) })));
  const views = [
    { forme: 'drawing' as const, id: 'draw', testid: 'menage-view-map' },
    { forme: 'time' as const, id: 'time', testid: 'menage-view-timeline' },
    { forme: 'table' as const, id: 'table', testid: 'menage-view-table' },
  ];
</script>

{#snippet column()}
  {#if m}
    <Pick {cluster} {m} chosen={crowd && !address.lu ? undefined : chosen} {family} {listed} {security} {asked} selected={checked} {sent} {lost} stale={hold} onuncheck={toggle} onsend={(list, reasonOf) => ((lost = []), box.send(cluster, list, reasonOf, recheck(cluster)))} onclose={box.close} />
  {/if}
{/snippet}

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={info?.name ?? cluster} object={{ cluster, name: cluster }} testid="menage-photo" />{/if}
  {#key `${noted.kind}:${noted.name}`}<ObjectActs {cluster} object={noted} host={noteHost} />{/key}
  <ExportButton {cluster} view="cleanup" title={t('export.title.list')} at={undefined} filters={{ idle: judged }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={async () => listed.length} what={t('export.what.list')} />
{/snippet}

<Screen id={screenId} {fil} {etat} tient pied={foot} voies={chosen && !(crowd && !address.lu) && (chosen.object.kind === 'topic' || chosen.object.kind === 'group') ? undefined : [{ href: keep(`${base}/flow`, { view: 'physical' }), testid: 'menage-flow-physical', title: t('flow.viewHelp') }]} conseilsEnTete droite={column} droiteSansTitre>
{@render banners?.()}
<MenageDefs />
{#if m === null}
  {#if poll.status === 'failed'}
    <div class="note warn" role="alert" data-testid="menage-error">
      <span>{t('common.error', { msg: poll.message })}</span>
      <button type="button" data-testid="menage-retry" onclick={() => poll.reload()}>↻</button>
    </div>
  {:else}
    <p class="muted" data-testid="menage-loading">{t('common.loading')}</p>
  {/if}
{:else}
  {#if failed}
    <div class="note warn" role="alert" data-testid="menage-stale-note">
      <span>{t('cls.pick.stale', { time: timeOfDay(Date.parse(report!.context.collected_at)) })}</span>
      <button type="button" data-testid="menage-retry" onclick={() => poll.reload()}>{t('cls.serve.reread')}</button>
    </div>
  {/if}

  {#if unasked === 'failed'}
    <div class="note warn" role="alert" data-testid="menage-unasked">
      <span>{t('cls.pick.unasked')}</span>
      <button type="button" data-testid="menage-unasked-retry" onclick={() => askedPoll.reload()}>{t('cls.pick.unasked.retry')}</button>
    </div>
  {/if}

  {#if answer !== 'serving' && !(answer && !listed.length)}
    <Indicators items={band} {verdict} testid="menage-indicators" />
  {/if}

  <ChoiceLine name="menage-idle" question={t('menage.idle.label')} axes={delays} axe={String(idle)} onaxe={(v) => router.set({ idle: Number(v) === DEFAULT_DELAY ? null : String(v) })} vues={views} vue={view} onvue={(v) => router.set({ as: v === 'draw' ? null : v })} />

  {#if boxed}
    <Serving old={failed || otherDelay !== undefined} bare={listed.length > 0} state={boxed} idle={m.idleDays} readAt={m.collectedAt} observedDays={m.observedDays} judgeableFrom={report?.context.judgeable_from} kept={report?.kept} keptTotal={report?.kept_total} onreread={() => poll.reload()} />
  {:else if m.groupsUnjudged}
    <div class="note" data-testid="menage-incomplete">
      <CurveIcon name="caution" size={16} testid="menage-incomplete-icon" />
      <span><b>{t('menage.incomplete.title')}.</b> {t('menage.incomplete.text', { time: dateTime(m.collectedAt) })}</span>
    </div>
  {/if}

  <div class="main">
      <div class="note-host" bind:this={noteHost}></div>
      {#if !listed.length}
        <!-- Nothing to draw: the answer above says why. -->
      {:else if view === 'table'}
        <div class="card">
          <Tables {cluster} {asked} items={crowd && members.length ? members : listed} families={lines} chosenFamily={family?.line.key} readAt={m.collectedAt} selected={checked} {security} ontoggle={toggle} onchoose={choose} onfamily={chooseFamily} />
        </div>
      {:else if view === 'time' && !crowd}
        <div class="card">
          <Time {cluster} {asked} items={listed} readAt={m.collectedAt} idle={m.idleDays} observedDays={m.observedDays} retentionMinutes={report?.context.offsets_retention_minutes} selected={checked} chosen={chosen?.key} {security} ontoggle={toggle} onchoose={choose} />
        </div>
      {:else}
        {#if view === 'time'}<p class="ident" data-testid="menage-time-shut">{tn('cls.time.crowd', CROWD, { n: num(CROWD) })}</p>{/if}
        <div class="card">
          {#if crowd}
            <Families reserve={boxed ? 40 : 0} {lines} chosen={family?.line.key} onchoose={chooseFamily} />
          {:else}
            <Gates {cluster} {asked} reserve={boxed ? 40 : 0} items={listed} selected={checked} chosen={chosen?.key} {security} ontoggle={toggle} onchoose={choose} />
          {/if}
        </div>
      {/if}
      {#if more > 0}<p class="ident" data-testid="menage-more">{tn('cls.held.more', more, { n: num(more) })}</p>{/if}
      {#if !security && listed.some((i) => i.ready && i.object.kind === 'acl')}<p class="ident" data-testid="menage-acls-shut">{t('cls.pick.acl.shut')}</p>{/if}
      {#if unjudged}<p class="ident" data-testid="menage-acls">{t((ACL_WHY.includes(unjudged) ? `cls.acls.${unjudged}` : 'cls.acls.other') as 'cls.acls.other', { code: unjudged })}</p>{/if}
  </div>
{/if}
</Screen>

<style>
  .ident {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .card {
    flex: 1 0 auto;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
  }
  /* A table ends after its last row, as on the other screens. */
  .card:has(:global([data-table])) {
    flex: 0 0 auto;
  }
  .note {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
    margin-bottom: var(--s2);
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    line-height: 1.35;
    color: var(--text);
    border: 1px dashed var(--mute);
    border-radius: var(--r1);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--mute) 20%, transparent) 0 4px, transparent 4px 8px);
  }
  .note.warn {
    border-color: var(--warn);
  }
  .main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-y: auto;
  }
</style>
