<script lang="ts">
  // The flow of a cluster: by families or by topics (?level=topics), then a
  // family, a topic or a group. The zoom lives in the address (?family=,
  // ?topic=, ?group=), with the view (?view=physical), the detail of the
  // consumers (?members=) and the search (?q=), which every level keeps.
  import { onlyNatures, onlyUnread, parseNatures, NATURES } from '../lib/flowFilter';
  import { untrack } from 'svelte';
  import FlowChart from '../components/FlowChart.svelte';
  import FlowPanel from '../components/FlowPanel.svelte';
  import FlowList from '../components/FlowList.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import type { Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import type { Etat, Niveau } from '../lib/frame.svelte';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { flowFigures } from '../lib/flowSummary';
  import Icon from '../components/Icon.svelte';
  import Info from '../components/Info.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import FlowCompare from '../components/FlowCompare.svelte';
  import { goneName, goneOf, goneWords } from '../lib/flowcompare';
  import ExportButton from '../components/ExportButton.svelte';
  import Rate from '../components/Rate.svelte';
  import { api, ApiError, type Flow, type FlowNode } from '../lib/api';
  import { snapshotJob, type Format } from '../lib/export';
  import { nodeName, producedWords, rateWords, stagesOf, windowHelp, windowWords, type PanelExit, type RateWindow } from '../lib/flow';
  import { panelCurves } from '../lib/flowpanel';
  import { gapOff } from '../lib/flowgap';
  import type { GroupUsual } from '../lib/api';
  import { asLagUnit, lagKind, LAG_UNITS, type LagUnit } from '../lib/lagline';
  import { t, tn, type Key } from '../lib/i18n';
  import { dateTime, timeOfDay } from '../lib/format';
  import { periodColumns } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import { prefs } from '../lib/prefs.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { enc, href, router } from '../lib/router.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    /** Builds a link that keeps the date and the window. */
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** Tells the replay which reading to wait for. */
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const family = $derived(router.query.get('family') ?? undefined);
  const topic = $derived(router.query.get('topic') ?? undefined);
  const group = $derived(router.query.get('group') ?? undefined);
  const groupFamily = $derived(router.query.get('group_family') ?? undefined);
  const view = $derived(router.query.get('view') === 'physical' ? 'physical' : undefined);
  // The view of the screen: the flow drawn (the default, absent from the address) or the list of its pairs (?as=table).
  const table = $derived(router.query.get('as') === 'table');
  const level = $derived(router.query.get('level') === 'topics' ? 'topics' : undefined);
  const q = $derived(router.query.get('q') ?? undefined);
  // « Afficher »: everything (the default, absent from the address), or the readers in trouble only (?trouble=1), which every zoom keeps.
  const trouble = $derived(router.query.get('trouble') === '1' ? '1' : undefined);
  // « Topics sans lecteur » (?unread=1): the topics nobody reads and their producers, drawn from the flow already served.
  const unread = $derived(router.query.get('unread') === '1' ? '1' : undefined);
  // « Nature du groupe » (?nature=app,connect,streams, several allowed): the group nodes of those natures, drawn from the flow already served.
  const natures = $derived(parseNatures(router.query.get('nature')));
  // The comparison with an older date (?vs=, ms): read once, the flow drawn is the one of the newer side. « Comparer… » opens its row.
  const vs = $derived(router.num('vs'));
  let comparing = $state(false);
  const compared = $derived(vs !== undefined || comparing);
  // The comparison could not be read: the flow of the date is drawn without it, with the reason, and it is read again as a flow is (live, every few seconds, the comparison tried again each time).
  let compareFailed = $state<'order' | 'unread' | 'nodata' | null>(null);
  // The replay between the two dates leaves the comparison: it shows successive dates, not two states.
  const playHref = (from: number, to: number) =>
    keep(`${base}/flow`, { family, topic, group, group_family: groupFamily, level, view, as: table ? 'table' : undefined, members: membersParam, q, trouble, unread, nature: natures.length ? natures.join(',') : undefined, at: undefined, play_from: String(from), play_to: String(to) });
  // « Détail des consommateurs »: the members of the groups. Off, except on a group, where the address can turn it off (members=0).
  const membersParam = $derived(router.query.get('members') ?? undefined);
  const detail = $derived(membersParam === '1' || (membersParam !== '0' && !!group));
  // What the lag of a group node is told in, beside its curve: messages (the default, absent from the address), volume or time.
  const unit = $derived(asLagUnit(router.query.get('lag')));
  const lagChoices: Choice<LagUnit>[] = $derived(LAG_UNITS.map((u) => ({ value: u, text: t(`flow.lag.${u}` as Key), tag: t(`flow.lag.${u}.tag` as Key) })));

  // The search is instant and written in the address, a moment after the last key.
  let text = $state(router.query.get('q') ?? '');
  let field = $state<HTMLInputElement>();
  let typing: ReturnType<typeof setTimeout> | undefined;
  function search(v: string) {
    text = v;
    clearTimeout(typing);
    typing = setTimeout(() => router.set({ q: v.trim() || null }), 200);
  }
  // Left before the moment: the search must not land in the next screen's address.
  $effect(() => () => clearTimeout(typing));
  // Back and forward bring their search along, unless it is being typed.
  $effect(() => {
    const now = q ?? '';
    untrack(() => {
      if (document.activeElement !== field) text = now;
    });
  });

  // Dashes run along the ribbons unless the system asks for less motion, or
  // this switch stops them.
  let animate = $state(true);

  const poll = new Poll();
  let flow = $state.raw<Flow | null>(null);
  // The flow on screen is the newer side of a comparison read from the history: its rates are those of slices of 5 minutes. Not so when the comparison could not be read, or when the collection is silent (the flow is then the live one, as the address would give it without the comparison).
  const compareOn = $derived(vs !== undefined && !compareFailed && flow?.compare?.none !== 'collect_silent');
  // What was asked for the flow on screen: it is what its export says.
  let asked = $state.raw<Record<string, unknown>>({});
  // The name of the family zoomed that is not in this cluster (at this date): said only while that name is the one asked for, so that
  // leaving the family (the breadcrumb) or changing it never shows the message of the one before.
  let unknownName = $state<string | undefined>(undefined);
  const unknown = $derived(!!family && unknownName === family);
  // The answer of the list of families for the name asked: the flow is read again every few seconds, the list is not.
  let known: { key: string; none: boolean } | null = null;
  // The deepest name wins; the family stays in the address for the way back.
  const zoom = $derived({
    ...(group ? { group } : topic ? { topic } : groupFamily ? { group_family: groupFamily } : family ? { family } : {}),
    level,
    view,
    members: detail ? '1' : undefined,
    q,
    trouble,
    vs: vs === undefined ? undefined : String(vs),
  });

  // The curves of the nodes are cut in the columns of the period of the band, ending at the date shown or now.
  const columns = $derived(periodColumns(router.query.get('win')));
  $effect(() => {
    const [c, d, z, cols] = [cluster, at, zoom, columns];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const ask = { series: '1', cols: String(cols.cols), from: String(to - cols.cols * cols.step * 1000), to: String(to) };
        let r: Flow;
        let failed: typeof compareFailed = null;
        try {
          r = await api.flow(c, { ...z, ...ask }, d, signal);
        } catch (e) {
          // A comparison that cannot be read leaves the flow itself: it is read again without it, and the reason is said. No reading
          // of the newer side (no_data) is told as the state of a date with nothing, not as a failure of the page.
          if (!z.vs || signal.aborted || !(e instanceof ApiError) || e.code === 'no_reading' || e.code === 'not_found') throw e;
          failed = e.code === 'no_data' ? 'nodata' : e.code === 'bad_request' ? 'order' : 'unread';
          r = await api.flow(c, { ...z, vs: undefined, ...ask }, d, signal);
        }
        // A family zoomed with nothing in its scope is a family the cluster does not have, or one the search leaves empty: the list of families tells which.
        let none = false;
        const zoomedFamily = 'family' in z ? z.family : undefined;
        if (zoomedFamily && !r.scope?.length) {
          const key = `${c}|${zoomedFamily}|${d ?? ''}`;
          if (known?.key !== key) {
            const list = await api.families(c, { q: zoomedFamily, limit: 1000, offset: 0, at: d }, signal);
            if (signal.aborted) return;
            known = { key, none: !(list.items ?? []).some((f) => f.name === zoomedFamily) };
          }
          none = known.none;
        } else known = null;
        if (signal.aborted) return;
        compareFailed = failed;
        flow = r;
        asked = z;
        unknownName = none ? zoomedFamily : undefined;
      }, () => d === undefined && (z.vs === undefined || compareFailed !== null));
    });
    return () => poll.stop();
  });
  // The flow as the screen has it: the answer of the API, whole, at the zoom, the view and the search it was asked with.
  // The curves are what the screen adds for its period: the export is the answer of the API at the zoom, the view and the search.
  const exportFlow = (_as: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'flow',
      at: when,
      filters: asked,
      format: 'json',
      items: () => {
        if (!flow) return flow;
        const { series_from, series_step, produced_series, read_series, lag_series, intake_series, series_unavailable, ...plain } = flow;
        void [series_from, series_step, produced_series, read_series, lag_series, intake_series, series_unavailable];
        return plain;
      },
    });

  // The list of the pairs, as the table shows it: what its export holds.
  let listed = $state.raw<Record<string, unknown>[]>([]);
  const exportList = (as: Format, when: number) =>
    snapshotJob({ cluster, view: 'flow-list', at: when, filters: asked, format: as === 'csv' ? 'csv' : 'json', items: () => listed });

  // The node whose panel is open; a new zoom, view or detail starts without one.
  let selected = $state<string | null>(null);
  // « D'où vient l'écart ? » of the panel: the chart lights the topics it names.
  let gapOpen = $state(false);
  const chosen = $derived(flow && selected && !table ? stagesOf(flow).flat().find((n) => n.id === selected) : undefined);
  $effect(() => {
    void [family, topic, group, groupFamily, level, view, detail, cluster];
    selected = null;
  });

  const zoomed = $derived(!!(family || topic || group || groupFamily));
  const title = $derived.by(() => {
    if (group) return t('flow.scope.group', { name: group });
    if (topic) return t('flow.scope.topic', { name: topic });
    if (groupFamily) return t('flow.scope.groupFamily', { name: groupFamily });
    return family ? t('flow.scope.family', { name: family }) : '';
  });
  // What is not read in trouble is not drawn: the topics nobody reads are said apart only when everything is shown.
  const silent = $derived(trouble ? [] : (flow?.topics ?? []).filter((n) => n.readers === 0));
  // The reads in trouble of the scope: the pairs of group and topic that the reading nodes count (each is in one of them).
  const troubled = $derived((flow?.groups ?? []).reduce((n, g) => n + g.trouble, 0));
  // The filters of the drawer: what the server filters already. The families offered are those the flow draws (the one zoomed included); a
  // zoom on a topic or a group has none to offer. Their identifiers are written `flow-filter-family-<name>` (the guard of the identifiers reads this line).
  const shown = $derived(flow ? onlyNatures(unread ? onlyUnread(flow) : flow, natures) : flow);
  const groupsDrawn = $derived((flow?.groups ?? []).some((g) => g.kind === 'group'));
  const natureCount = $derived((n: string) => (flow?.groups ?? []).filter((g) => g.kind === 'group' && (g.nature ?? 'app') === n).length);
  const unreadCount = $derived((flow?.topics ?? []).filter((n) => n.readers === 0).length);
  const deeper = $derived(!!(topic || group || groupFamily));
  const families = $derived([...(flow?.scope ?? []), ...(flow?.topics ?? [])].filter((n) => n.kind === 'family').map((n) => n.name));
  const filterGroups = $derived([
    {
      id: 'show',
      titre: t('flow.show'),
      options: [
        { id: 'trouble', titre: `${t('flow.filter.trouble')} · ${troubled}` },
        { id: 'unread', titre: `${t('flow.filter.unread')} · ${unreadCount}`, desactive: unreadCount === 0 && !unread },
      ],
    },
    // Offered only where groups are drawn one by one: a family of groups has no nature, and its counts of 0 would mislead.
    ...(groupsDrawn || natures.length
      ? [{
          id: 'nature',
          titre: t('flow.filter.nature'),
          options: NATURES.map((n) => ({ id: n, titre: `${t(`flow.filter.nature.${n}`)} · ${natureCount(n)}`, desactive: natureCount(n) === 0 && !natures.includes(n) })),
        }]
      : []),
    ...(deeper ? [] : [{ id: 'family', titre: t('flow.filter.family'), options: [...new Set([...(family ? [family] : []), ...families])].map((f) => ({ id: f, titre: f })) }]),
  ]);
  const filterTestids = $derived<Record<string, string>>({
    'show:trouble': 'flow-filter-trouble',
    'show:unread': 'flow-filter-unread',
    'nature:app': 'flow-filter-nature-app',
    'nature:connect': 'flow-filter-nature-connect',
    'nature:streams': 'flow-filter-nature-streams',
    ...Object.fromEntries(filterGroups.flatMap((g) => (g.id === 'family' ? g.options.map((o) => [`family:${o.id}`, `flow-filter-family-${o.id}`]) : []))),
  });
  const activeFilters = $derived([...(trouble ? ['show:trouble'] : []), ...(unread ? ['show:unread'] : []), ...natures.map((n) => `nature:${n}`), ...(family && !deeper ? [`family:${family}`] : [])]);
  function filterChange(next: string[]) {
    const picked = next.filter((a) => a.startsWith('family:') && a !== `family:${family}`).pop() ?? (next.some((a) => a.startsWith('family:')) ? `family:${family}` : undefined);
    router.set({ trouble: next.includes('show:trouble') ? '1' : null, unread: next.includes('show:unread') ? '1' : null, nature: NATURES.filter((n) => next.includes(`nature:${n}`)).join(',') || null, family: picked ? picked.slice('family:'.length) : null });
  }
  const hhmm = $derived(flow ? timeOfDay(flow.at) : '');

  // The state of the screen and what to do: a silent source first (the figures are then the last known), then the reads in trouble. The topics
  // nobody reads are advice, not trouble: a dead-letter queue has no reader.
  const sourceCells = $derived(at === undefined ? (konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets') && (x.level === 'warn' || x.level === 'bad')) ?? []) : []);
  // Silent source: only live (a past date is the history, which says nothing of today's collection); the ribbons are then greyed and the state says it, once.
  const mute = $derived(sourceCells.length > 0);
  const names = (l: string[]) => l.slice(0, 3).join(', ') + (l.length > 3 ? ` +${l.length - 3}` : '');
  const etat = $derived.by<Etat | undefined>(() => {
    if (!flow && !mute) return undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (mute) conseils.push({ texte: t('flow.advice.mute'), texteTestid: 'flow-advice-mute', href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), lien: t('flow.advice.muteLink'), testid: 'flow-advice-mute-link' });
    if (troubled) {
      const who = (flow?.groups ?? []).filter((g) => g.trouble > 0).map((g) => g.name);
      conseils.push({
        texte: tn('flow.advice.trouble', troubled, { names: names(who) }),
        texteTestid: 'flow-advice-trouble',
        ...(trouble ? {} : { action: { texte: t('flow.advice.troubleAction'), run: () => router.set({ trouble: '1' }) } }),
      });
    }
    if (silent.length) conseils.push({ texte: tn('flow.advice.noreader', silent.length, { names: names(silent.map((n) => n.name)) }), texteTestid: 'flow-advice-noreader' });
    if (!conseils.length) conseils.push({ texte: t('flow.advice.none'), texteTestid: 'flow-advice-none' });
    const niveau: Niveau = mute ? 'mute' : troubled ? 'bad' : 'ok';
    return { niveau, texte: mute ? t('flow.state.mute') : troubled ? tn('flow.state.bad', troubled) : t('flow.state.ok'), conseils };
  });

  // A zoom keeps the level of the cluster, the view, the detail of the consumers and the search.
  const flowAt = (zoom: Record<string, string | undefined>) => keep(`${base}/flow`, { ...zoom, level, view, as: table ? 'table' : undefined, members: membersParam, q, trouble, vs: vs === undefined ? undefined : String(vs), lag: unit === 'msg' ? undefined : unit });
  /** « Filtrer sur lui »: the same flow, the search set to the name of a topic, a group or a family (the zoom is kept as it is). */
  const filterOf = (n: FlowNode): string | null =>
    n.kind === 'topic' || n.kind === 'group' || n.kind === 'family' || n.kind === 'group_family'
      ? keep(`${base}/flow`, { family, topic, group, group_family: groupFamily, level, view, as: table ? 'table' : undefined, members: membersParam, q: n.name, trouble, vs: vs === undefined ? undefined : String(vs), lag: unit === 'msg' ? undefined : unit })
      : null;
  const topicOfPartition = (n: FlowNode) => n.id.slice(3, n.id.lastIndexOf('/'));

  /** Where « Zoomer ici » leads from a node; none for a node that does not zoom, or that is the zoom already. */
  function zoomOf(n: FlowNode): string | null {
    switch (n.kind) {
      case 'producers': {
        const of = [...(flow?.scope ?? []), ...(flow?.topics ?? [])].find((tp) => `p:${tp.id}` === n.id);
        return of ? zoomOf(of) : null;
      }
      case 'family':
        // The family zoomed is the scope; a family of the cluster zooms.
        return (flow?.scope ?? []).some((s) => s.id === n.id) ? null : flowAt({ family: n.name });
      case 'topic':
        return n.name === topic ? null : flowAt({ family, group_family: groupFamily, topic: n.name });
      case 'group':
        return n.name === group ? null : flowAt({ family, group_family: groupFamily, group: n.name });
      case 'group_family':
        return n.name === groupFamily ? null : flowAt({ group_family: n.name });
    }
    return null;
  }

  /** The ways out of a node: the tabs where the same object is seen, with the pictogram of each. */
  function exitsOf(n: FlowNode): PanelExit[] {
    const exit = (key: string, picto: PanelExit['picto'], label: string, href: string): PanelExit => ({ key, picto, label, href });
    const groups = (family?: string) => exit('groups', 'people', t('flow.exit.groups'), keep(`${base}/org`, { tab: 'groups', family }));
    switch (n.kind) {
      case 'family':
        return [
          exit('families', 'folder', t('flow.exit.families'), keep(`${base}/org`, { q: n.name })),
          exit('topics', 'cylinder', t('flow.exit.topics'), keep(`${base}/org`, { tab: 'topics', family: n.name })),
        ];
      case 'topic': {
        const out = [
          exit('topics', 'cylinder', t('flow.exit.topics'), keep(`${base}/t/${enc(n.name)}`)),
          { ...exit('messages', 'messages', t('flow.exit.messages'), keep(`${base}/messages`, { topic: n.name })), note: t('flow.exit.messages.note') },
          exit('groups', 'people', t('flow.exit.groups'), keep(`${base}/t/${enc(n.name)}`, { tab: 'consumers' })),
        ];
        // The tab of the schemas is there when the cluster declares a registry; neither the subject nor its version is read for this.
        if (clusters.byId(cluster)?.schema_registry) out.push({ ...exit('schemas', 'overview', t('flow.exit.schemas'), keep(`${base}/t/${enc(n.name)}`, { tab: 'schemas' })), note: t('flow.exit.schemas.note') });
        return out;
      }
      case 'group': {
        const g = `${base}/g/${enc(n.name)}`;
        const out = [exit('groups', 'people', t('flow.exit.groups'), keep(g)), exit('group-topics', 'cylinder', t('flow.exit.groupTopics'), keep(g, { view: 'topics' }))];
        // The topic the group is most behind on: its position there, then the messages around it (nothing is read on opening).
        if (n.worst_topic) {
          out.push({ ...exit('position', 'overview', t('flow.exit.position', { topic: n.worst_topic }), keep(`${g}/t/${enc(n.worst_topic)}`)), note: t('flow.exit.position.note') });
          const msgs = { ...exit('group-messages', 'messages', t('flow.exit.groupMessages'), keep(`${base}/messages`, { topic: n.worst_topic, group: n.name, wait: '1' })), note: t('flow.exit.groupMessages.note') };
          out.push(clusters.operates(cluster) ? msgs : { ...msgs, off: t('flow.exit.groupMessages.off') });
        }
        return out;
      }
      case 'group_family':
        return [groups(n.name)];
      case 'member':
        return [exit('groups', 'people', t('flow.exit.groups'), keep(`${base}/g/${enc(n.group ?? '')}`))];
      case 'partition': {
        const tp = topicOfPartition(n);
        return [
          exit('partition', 'cylinder', t('flow.exit.partition'), keep(`${base}/t/${enc(tp)}`, { tab: 'activity', view: 'curves', partition: n.name })),
          exit('around', 'messages', t('flow.exit.around'), keep(`${base}/messages`, { topic: tp, partition: n.name })),
        ];
      }
      case 'rack':
        return [exit('overview', 'overview', t('flow.exit.rack'), keep(`${base}/rack/${enc(n.name)}`))];
      case 'broker':
        return [exit('overview', 'overview', t('flow.exit.broker'), keep(`${base}/b/${enc(n.name)}`))];
      case 'others':
        if (n.id === 'others:brokers') return [exit('overview', 'overview', t('flow.exit.overview'), keep(base))];
        if (n.id === 'others:partitions') return [exit('topics', 'cylinder', t('flow.exit.topics'), keep(`${base}/t/${enc(topic ?? '')}`, { tab: 'partitions' }))];
        if (n.id === 'others:groups' || n.id === 'others:members') return [groups(groupFamily)];
        return [exit('topics', 'cylinder', t('flow.exit.topics'), keep(`${base}/org`, { tab: 'topics', family }))];
    }
    return [];
  }

  // The link of a node, for the middle click and the keyboard: its zoom, else its first way out, else the flow itself.
  const nodeHref = (n: FlowNode): string => zoomOf(n) ?? exitsOf(n)[0]?.href ?? flowAt({ family, topic, group, group_family: groupFamily });

  // Where the pairs in trouble of a node are told. Groups sort by lag; the list
  // of topics does not know the lag: on that side the flow of the family, where
  // what is in trouble comes first, and the page of a topic, shows them.
  function troubleHref(n: FlowNode): string {
    const worst = { tab: 'groups', sort: 'lag', dir: 'desc' };
    switch (n.kind) {
      case 'group_family':
        return keep(`${base}/org`, { ...worst, family: n.name });
      case 'group':
        return keep(`${base}/g/${enc(n.name)}`);
      case 'member':
        return keep(`${base}/g/${enc(n.group ?? '')}`);
      case 'topic':
        return keep(`${base}/t/${enc(n.name)}`);
      case 'family':
        return keep(`${base}/flow`, { family: n.name });
      case 'others':
        return keep(`${base}/org`, { ...worst, family: n.id === 'others:groups' ? groupFamily : undefined });
    }
    return keep(`${base}/flow`, { family, view, q });
  }

  // The band of the first line: the figures of the flow on screen, each a link to where it is told (the series of the figures are in `flowFigures`; the brick draws none).
  const band = $derived.by<Indicateur[] | null>(() => {
    if (!flow) return null;
    const f = flowFigures(flow);
    const self = flowAt({ family, topic, group, group_family: groupFamily });
    const topicsList = keep(`${base}/org`, { tab: 'topics' });
    // Silent collection: the live rates are not known (the ribbons keep the last reading, the tiles do not pass it off as the present).
    // A search or the filter « in trouble » changes the figures (the flow is asked with them): every tile says « filtered » while one is on.
    const filtre = q || trouble || unread || natures.length ? { filtre: true } : {};
    const off = mute ? { indisponible: true, bulle: t('flow.band.muteWhy') } : {};
    return [
      { id: 'producers', valeur: `${f.producers.approx ? '≥ ' : ''}${f.producers.n}`, libelle: t('flow.band.producers'), href: self, testid: 'flow-band-producers', ...filtre },
      { id: 'topics', valeur: String(f.topics.total), libelle: f.topics.unread ? t('flow.band.topicsUnread', { n: f.topics.unread }) : t('flow.band.topics'), href: f.topics.unread ? keep(`${base}/org`, { tab: 'topics', readers: 'none' }) : topicsList, testid: 'flow-band-topics', ...filtre },
      { id: 'groups', valeur: String(f.groups.total), libelle: f.groups.toTreat ? t('flow.band.groupsToTreat', { n: f.groups.toTreat }) : t('flow.band.groups'), niveau: f.groups.toTreat ? 'bad' : undefined, href: keep(`${base}/org`, { tab: 'groups', sort: 'lag', dir: 'desc' }), testid: 'flow-band-groups', ...filtre },
      { id: 'produced', valeur: rateWords(f.produced.rate), libelle: t('flow.band.produced'), href: keep(`${base}/org`, { tab: 'topics', as: 'time', by: 'produced' }), testid: 'flow-band-produced', ...filtre, ...off },
      { id: 'read', valeur: rateWords(f.read.rate), libelle: t('flow.band.read'), href: keep(`${base}/org`, { tab: 'topics', as: 'time', by: 'read' }), testid: 'flow-band-read', ...filtre, ...off },
      { id: 'replication', valeur: rateWords(f.replication.rate), libelle: t('flow.band.replication'), href: self, testid: 'flow-band-replication', ...filtre, ...off },
    ];
  });
  // The testids of the two views are written here for the guard of the identifiers: flow-as-flow, flow-as-table.
  const asItems = $derived([
    { id: 'flow', titre: t('flow.as.flow'), picto: 'overview' as const, testid: 'flow-as-flow' },
    { id: 'table', titre: t('flow.as.table'), picto: 'configuration' as const, testid: 'flow-as-table' },
  ]);
  const LEVELS = ['families', 'topics'] as const;
  const VIEWS = ['logical', 'physical'] as const;
  // Blocks names its blocks `${name}-${value}`: data-testid={`flow-level-${l}`} and data-testid={`flow-view-${v}`} (the guard of the identifiers reads them here).
  const levelChoices: Choice<(typeof LEVELS)[number]>[] = LEVELS.map((l) => ({ value: l, text: t(`flow.level.${l}` as Key) }));
  const viewChoices: Choice<(typeof VIEWS)[number]>[] = VIEWS.map((v) => ({ value: v, text: t(`flow.view.${v}` as Key) }));
  const moving = $derived(animate && !prefs.reducedMotion);
  const deduced = $derived(flow ? flow.copies.rack + flow.copies.rack_any : 0);
  // The rates of the flow are those of its sliding window of readings, or at a date those of the slices of 5 minutes.
  const over: RateWindow = $derived(at === undefined && !compareOn ? 'flux' : 'slice');
  const uncounted = $derived((flow?.producers ?? []).some((n) => n.uncounted));
  // The stages of the flow in a line, as many as it draws: 1 topic → 12 partitions → 5 members → 2 groups.
  const summary = $derived.by(() => {
    if (!flow) return '';
    const parts = [tn('flow.topicCount', flow.topics_total)];
    if (flow.view === 'physical') parts.push(tn('flow.brokerCount', flow.brokers_total));
    else if (flow.level === 'topic' && (flow.brokers ?? []).length) parts.push(tn('unit.partitions', flow.topics?.[0]?.partitions ?? 0));
    if ((flow.members ?? []).length) parts.push(tn('flow.members', flow.consumers_total ?? 0));
    parts.push(tn('flow.groupCount', flow.groups_total));
    return parts.join(' → ');
  });
  // The blocks are there when a reader (a group, a family of groups, a member) tells its lag.
  const lagged = $derived(!!flow && [...(flow.groups ?? []), ...(flow.members ?? [])].some((n) => lagKind(flow!, n) !== null));
</script>

{#snippet zoomTitle()}
  <h1><Icon name={group || groupFamily ? 'group' : topic ? 'topic' : 'family'} size={20} /> {title}</h1>
{/snippet}

{#snippet nodePanel()}
  {#if flow && chosen}
    <FlowPanel
      deplie
      node={chosen}
      title={nodeName(chosen, flow)}
      live={flow.live}
      at={flow.at}
      zoom={zoomOf(chosen)}
      filter={filterOf(chosen)}
      exits={exitsOf(chosen)}
      curves={panelCurves(flow, chosen)}
      upstream={flow.upstream?.[chosen.id]}
      usualRead={(flow.usual?.[chosen.id] as GroupUsual | undefined)?.read}
      gapOff={gapOff(flow)}
      others={flow.topics?.find((n) => n.id === 'others:topics')?.count ?? 0}
      {gapOpen}
      ongap={() => (gapOpen = !gapOpen)}
      onclose={() => (selected = null)}
    />
  {/if}
{/snippet}

{#snippet bar()}
  <ActionBar items={[]}>
    {#if table}
      <ExportButton {cluster} view="flow-list" title={t('export.title.flow')} {at} filters={asked} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportList} compact />
    {:else}
      <ExportButton {cluster} view="flow" title={t('export.title.flow')} {at} filters={asked} formats={[{ id: 'json' }]} start={exportFlow} compact />
    {/if}
  </ActionBar>
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('flow.help')} titre={zoomed ? zoomTitle : undefined} actions={flow ? bar : undefined} droite={chosen ? nodePanel : undefined}>
{@render banners?.()}

<!-- The band comes first under the title line, the bar of the view under it (the band stands at the same place on every screen that has one, frame.spec.ts). -->
{#if band}
  <Indicators items={band} testid="flow-band" />
  <p class="line" data-testid="flow-line">
    <span class="muted count" data-testid="flow-summary">{summary}</span>
    <span class="muted count" data-testid="flow-rate-window" title={windowHelp(over)}>{t('flow.rateWindow', { window: windowWords(over) })}</span>
  </p>
{/if}

<div class="viewbar" data-testid="viewbar">
  <ViewSwitch items={asItems} valeur={table ? 'table' : 'flow'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} />
  {#if !zoomed}
    <Blocks label={t('flow.levels')} choices={levelChoices} value={level ?? 'families'} onchange={(l) => router.set({ level: l === 'families' ? null : l })} name="flow-level" />
    <Info text={t('flow.levelHelp')} />
  {/if}
  <Blocks label={t('flow.views')} choices={viewChoices} value={view ?? 'logical'} onchange={(v) => router.set({ view: v === 'logical' ? null : v })} name="flow-view" />
  <Info text={t('flow.viewHelp')} />
  <button class="switch" role="switch" aria-checked={detail} title={t('flow.detailHelp')} onclick={() => router.set({ members: detail === !!group ? (detail ? '0' : '1') : null })} data-testid="flow-members"
    ><span class="track"><span class="knob"></span></span>{t('flow.detail')}</button
  >
  <input
    type="search"
    bind:this={field}
    value={text}
    oninput={(e) => search(e.currentTarget.value)}
    placeholder={t('flow.search')}
    aria-label={t('flow.search')}
    data-testid="flow-search"
  />
</div>

<div class="show" data-testid="flow-show">
  <FilterLine groupes={filterGroups} actifs={activeFilters} onchange={filterChange} testids={filterTestids} />
</div>

{#if poll.status === 'nodata' && !flow}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if !flow}
  <div class="state panel">
    {#if poll.status === 'failed'}
      <strong>{t('common.error', { msg: poll.message })}</strong>
    {:else if poll.status === 'waiting'}
      <strong class="loading">{t('panel.firstReading')}</strong>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  </div>
{:else}
  <section class="panel flow" aria-label={t('flow.title')} data-testid="flow" data-level={flow.level}>
    <header>
      <h2>{t('flow.title')}</h2>
      <!-- What the flow says of its copies and its producers, behind the (i): opened by the pointer or the keyboard. -->
      <span class="saidhost">
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <span class="info" tabindex="0" role="note" aria-label={t('flow.saidLabel')} data-testid="flow-said-info">i</span>
        <span class="said muted" data-testid="flow-said">
          <span data-testid="flow-replication">{t('flow.replication', { rate: producedWords(flow.replication) })}</span>
          {#if flow.rack_aware}
            <span data-testid="flow-deduced">{tn('flow.deduced', deduced)}</span>
          {:else}
            <span data-testid="flow-deduced">{t('flow.leaderOnly')}</span>
          {/if}
          {#if flow.copies.cross_rack}
            <span data-testid="flow-cross">{tn('flow.copies.cross', flow.copies.cross_rack)}</span>
          {/if}
          {#if uncounted}
            <span data-testid="flow-uncounted">{flow.live ? t('flow.producersZoom') : t('flow.producersPast')}</span>
          {/if}
        </span>
      </span>
      <div class="legend">
        <span><span class="sw" style:background="var(--ok)"></span>{t('flow.legend.ok')}</span>
        <span><span class="sw" style:background="var(--warn)"></span>{t('flow.legend.warn')}</span>
        <span><span class="sw" style:background="var(--bad)"></span>{t('flow.legend.bad')}</span>
        <span><span class="sw dashed"></span>{t('flow.legend.stopped')}</span>
      </div>
      <div class="drawing" data-testid="flow-drawing-controls">
        {#if lagged}
          <Blocks label={t('flow.lag.label')} choices={lagChoices} value={unit} onchange={(u) => router.set({ lag: u === 'msg' ? null : u })} name="flow-lag-unit" />
        {/if}
        <button
          class="switch"
          role="switch"
          aria-checked={moving}
          disabled={prefs.reducedMotion}
          title={prefs.reducedMotion ? t('flow.animateOff') : t('flow.animateHelp')}
          onclick={() => (animate = !animate)}
          data-testid="flow-animate"><span class="track"><span class="knob"></span></span>{t('flow.animate')}</button
        >
      </div>
      <button type="button" class="act cmp" aria-pressed={compared} onclick={() => (vs === undefined ? (comparing = !comparing) : router.set({ vs: null }))} data-testid="flow-compare-open">{t('flow.compare.open')}</button>
    </header>
    {#if vs !== undefined}
      <FlowCompare {flow} {vs} {at} failed={compareFailed} playHref={playHref(vs, flow.compare?.at ?? at ?? flow.at)} onpick={(v) => router.set({ vs: String(v) })} onreload={() => poll.reload()} onquit={() => { comparing = false; router.set({ vs: null }); }} />
    {:else if comparing}
      <FlowCompare {flow} {at} onpick={(v) => router.set({ vs: String(v) })} onreload={() => poll.reload()} onquit={() => (comparing = false)} />
    {/if}
    {#if vs !== undefined && flow.compare && !flow.compare.none && goneOf(flow.compare).length}
      <section class="gone" data-testid="flow-compare-gone" aria-label={t('flow.compare.gone.title', { vs: dateTime(vs) })}>
        <h3>{t('flow.compare.gone.title', { vs: dateTime(vs) })} <span class="count">{goneOf(flow.compare).length}</span> <Info text={t('flow.compare.gone.help')} /></h3>
        <div class="chips">
          {#each goneOf(flow.compare) as c (c.id)}
            <span class="chip goneChip" data-testid={`flow-gone-${c.id}`} data-kind={c.kind}>
              <span class="name">{goneName(c)}</span>
              <span class="muted">{goneWords(c)}</span>
            </span>
          {/each}
        </div>
      </section>
    {/if}
    {#if unknown}
      <p class="muted none" data-testid="flow-unknown">{t('flow.unknownFamily', { name: family ?? '' })}</p>
    {:else if (flow.links ?? []).length && table}
      <FlowList flow={shown ?? flow} selected={flow.groups?.concat(flow.topics ?? [], flow.scope ?? []).find((n) => n.id === selected) ?? null} onselect={(n) => (selected = n.id)} bind:items={listed} />
    {:else if (flow.links ?? []).length}
      <FlowChart flow={shown ?? flow} mute={mute} href={nodeHref} trouble={troubleHref} {animate} {over} {unit} zoom={zoomOf} exits={exitsOf} panel={false} bind:selected bind:gapOpen />
    {:else if trouble}
      <div class="none" data-testid="flow-filter-none">
        <p><strong>{t('flow.filter.none')}</strong></p>
        <p class="muted">{t('flow.trouble.noneAt', { time: hhmm })}</p>
        <button onclick={() => router.set({ trouble: null, q: null })} data-testid="flow-filter-none-all">{t('flow.filter.clearAll')}</button>
      </div>
    {:else}
      <p class="muted none" data-testid="flow-none">{q ? t('flow.searchNone', { q }) : t('flow.noLink')}</p>
    {/if}
    {#if trouble && (flow.links ?? []).length}
      <p class="muted hidden" data-testid="flow-filter-hidden">
        {t('flow.trouble.hidden')}
        <button class="linklike" onclick={() => router.set({ trouble: null })} data-testid="flow-filter-hidden-all">{t('flow.trouble.showAll')}</button>
      </p>
    {/if}
    {#if silent.length}
      <section class="silent" data-testid="flow-noreader" aria-label={t('flow.noReader')}>
        <h3>{t('flow.noReader')} <span class="count">{silent.length}</span> <Info text={t('flow.noReaderHelp')} /></h3>
        <div class="chips">
          {#each silent as n (n.id)}
            <a class="chip" href={nodeHref(n)} data-testid={`flow-node-${n.id}`} data-state="none">
              <span class="name">{n.name}</span>
              <span class="muted"><Rate gesture="produced" n={n.rate} {over} />{n.count > 1 ? ` · ${tn('flow.topicCount', n.count)}` : ''}</span>
            </a>
          {/each}
        </div>
      </section>
    {/if}
  </section>
{/if}
</Screen>

<style>
  .flow {
    padding: var(--s2) var(--s3) var(--s3);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .line {
    display: flex;
    gap: var(--s3);
    margin: var(--s2) 0;
  }
  .count {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .legend {
    margin: 0;
    gap: var(--s1) var(--s3);
    font-size: var(--t1);
  }
  .legend .sw {
    width: 0.7rem;
    height: 0.45rem;
    border-radius: 0;
    margin-right: var(--s1);
    vertical-align: 0.05rem;
  }
  /* The label of the blocks of the lag stands beside them, so that the bar keeps the height it has on every tab. */
  .drawing {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .drawing :global(.choice),
  .viewbar :global(.choice) {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  /* The bar holds the levels, the views, the detail, the search, the lag and the two actions (the export is the icon alone, its name in
     the bubble): tighter gaps than the other bars, and the search takes what is left (20 rem at most, 11 rem when the bar is full), so
     that the bar stays on one line from 1280 px. */
  .viewbar {
    column-gap: var(--s2);
  }
  .viewbar input[type='search'] {
    width: auto;
    flex: 1 1 11rem;
    max-width: 20rem;
    min-width: 7rem;
  }
  /* A switch: the knob slides to the right when the dashes run. */
  .switch {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    font-size: var(--t1);
  }
  .switch:hover,
  .switch:active {
    border-color: transparent;
    transform: none;
  }
  .track {
    position: relative;
    width: 2.2rem;
    height: 1.25rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--layer);
    box-shadow: inset 0 1px 2px color-mix(in srgb, var(--text) 18%, transparent);
    transition:
      background-color var(--fast) var(--ease),
      border-color var(--fast) var(--ease);
  }
  .switch:hover:enabled .track {
    border-color: var(--accent);
  }
  .switch .knob {
    position: absolute;
    top: 50%;
    left: 0.14rem;
    width: 0.88rem;
    height: 0.88rem;
    border-radius: 50%;
    background: var(--muted);
    transform: translateY(-50%);
    transition:
      transform var(--fast) var(--ease),
      background-color var(--fast) var(--ease);
  }
  .switch[aria-checked='true'] .track {
    background: var(--go-bg);
    border-color: var(--go-border);
  }
  .switch[aria-checked='true'] .knob {
    background: var(--panel);
    transform: translate(0.95rem, -50%);
  }
  /* The (i) of the title and the bubble it opens, the lines of what the flow says apart from what it draws. */
  .saidhost {
    position: relative;
    display: inline-flex;
    align-items: center;
  }
  .info {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.15rem;
    height: 1.15rem;
    border-radius: 50%;
    border: 1px solid var(--muted);
    color: var(--muted);
    font-family: Georgia, 'Times New Roman', serif;
    font-style: italic;
    font-weight: 600;
    font-size: var(--t1);
    line-height: 1;
    cursor: help;
    user-select: none;
  }
  .saidhost:hover .info,
  .info:focus-visible {
    border-color: var(--accent);
    color: var(--accent);
    outline: none;
  }
  .said {
    position: absolute;
    top: 100%;
    left: 0;
    z-index: 30;
    margin-top: var(--s1);
    width: max-content;
    max-width: min(36rem, 86vw);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--panel);
    box-shadow: 0 8px 22px color-mix(in srgb, var(--text) 18%, transparent);
    font-size: var(--t1);
    line-height: 1.4;
    visibility: hidden;
    opacity: 0;
    transition: opacity 120ms var(--ease);
  }
  .said > span {
    display: block;
  }
  .saidhost:hover .said,
  .saidhost:focus-within .said {
    visibility: visible;
    opacity: 1;
  }
  .legend .dashed {
    background: repeating-linear-gradient(90deg, var(--bad) 0 3px, transparent 3px 5px);
  }
  .none {
    padding: var(--s3) 0;
  }
  .cmp {
    margin-left: auto;
  }
  .show {
    margin: var(--s2) 0;
  }
  .gone {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
  }
  .gone h3 {
    margin: 0;
  }
  .goneChip {
    border-style: dashed;
    color: var(--muted);
  }
  .hidden {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .linklike {
    padding: 0 var(--s1);
    border: none;
    background: none;
    box-shadow: none;
    color: var(--accent);
    font-family: inherit;
    text-decoration: underline;
    cursor: pointer;
  }
  .silent {
    margin-top: var(--s3);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .chip {
    display: inline-flex;
    gap: var(--s2);
    align-items: baseline;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    color: var(--text);
    font-size: var(--t1);
  }
  .chip:hover {
    border-color: var(--accent);
    text-decoration: none;
  }
  .chip .name {
    font-weight: 500;
  }
  .chip .muted {
    font-size: var(--t1);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s1) 0 0;
  }
</style>
