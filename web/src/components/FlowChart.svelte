<script lang="ts">
  // The flow in up to six columns: producers, the family zoomed, topics, brokers or
  // partitions, members, groups; a stage with nothing is skipped. Thickness is
  // the rate; colour tells only what is wrong (a ribbon up to date stays
  // neutral), with a counter so that one stopped group does not hide in a
  // healthy family. Ribbons and nodes glide from a reading to the next, what
  // changes state pulses once; dashes run along the busiest ribbons at a speed
  // that follows their rate, unless motion is turned off. A click on a node or on a
  // ribbon selects it: its panel says what it is and where it leads, and the flow is
  // never left by that click.
  import { PANEL, onEscape } from '../lib/keys';
  import { untrack } from 'svelte';
  import { fade } from 'svelte/transition';
  import type { Flow, FlowNode, GroupUsual } from '../lib/api';
  import { catchView } from '../lib/catchup';
  import { stateTip, stateWord } from '../lib/groupStateText';
  import { trendView } from '../lib/lagtrendText';
  import { duration, num } from '../lib/format';
  import { middle } from '../lib/moves';
  import { gapNodes, gapOff, ratioWords } from '../lib/flowgap';
  import { nodeMarks, pairMarks, ribbonMark } from '../lib/flowcompare';
  import {
    around,
    behindWords,
    catchWord,
    copiesWords,
    dashSeconds,
    groupsOf,
    hasTrouble,
    MAX_ANIMATED,
    nodeFacts,
    nodeName,
    placeFlow,
    producedWords,
    rateWords,
    readWords,
    stagesOf,
    troubleWords,
    type PanelCurve,
    type PanelExit,
    type PlacedLink,
    type PlacedNode,
    type RateWindow,
  } from '../lib/flow';
  import { t, tn } from '../lib/i18n';
  import { curveKeys, curveOf, lagKind, lagOffWhy, type CurveKey, type LagKind, type LagUnit } from '../lib/lagline';
  import { lagValue } from '../lib/lagvalue';
  import { motion, prefs } from '../lib/prefs.svelte';
  import { tip as bubble } from '../lib/tip';
  import { nodeFigure } from '../lib/usual';
  import { curveBytes, panelCurves } from '../lib/flowpanel';
  import { nodeVolume, thenBytes } from '../lib/volume';
  import { fitFigure, flowColumns, groupStopped, labelColumn, legendChips, legendLevel, placeColumns, planLabels, PLOT_MARGIN, type ColumnNode, type LabelPlan } from '../lib/flowColumns';
  import { shortName } from '../lib/dashboardNames';
  import { labelWidth } from '../lib/lineLabels.ts';
  import CurveIcon from './CurveIcon.svelte';
  import FlowPanel from './FlowPanel.svelte';
  import Rate from './Rate.svelte';
  import FlowNodeTip, { type TipRow } from './FlowNodeTip.svelte';
  import Spark from './Spark.svelte';

  let {
    flow,
    href,
    trouble,
    animate,
    over,
    unit = 'msg',
    selected = $bindable(null),
    zoom,
    exits,
    panel = true,
    gapOpen = $bindable(false),
    mute = false,
    columns,
    prefix = '',
  }: {
    flow: Flow;
    href: (n: FlowNode) => string;
    /** Where the pairs in trouble of a node can be seen. */
    trouble: (n: FlowNode) => string;
    /** Dashes run along the ribbons. */
    animate: boolean;
    /** What the rates are computed over: said in a tooltip on each. */
    over: RateWindow;
    /** What the lag of a group node is told in beside its curve: messages, volume or time. */
    unit?: LagUnit;
    /** The node whose panel is open. */
    selected?: string | null;
    /** Where « Zoomer ici » leads from a node; none when it does not zoom. */
    zoom: (n: FlowNode) => string | null;
    /** The ways out of a node, beside its zoom: the tabs where the same object is seen. The caller adds those of its own. */
    exits: (n: FlowNode) => PanelExit[];
    /** The panel of the node selected opens under it; false when the caller shows it elsewhere (the column on the right). */
    panel?: boolean;
    /** « D'où vient l'écart ? » is open on the group selected: its topics are lit. Shared with the caller that shows the panel. */
    gapOpen?: boolean;
    /** The collection is silent: the ribbons are greyed, their figures being the last known. */
    mute?: boolean;
    /** `topics-groups`: only two columns, the topics on the left and their groups on the right, on the height of the box that holds the chart (a dashboard block). Absent: the whole flow. */
    columns?: 'topics-groups';
    /** Two columns only: this prefix is taken off the names of the topics shown (the whole name stays in the tooltip). */
    prefix?: string;
  } = $props();
  const uid = $props.id(); // several flow blocks on one page: their gradient ids must not collide

  /** A node at least this high (px) keeps its curve and its secondary indicators; a lower one keeps its name, its key figure and its state (A7). */
  const TALL = 64;

  let box = $state<HTMLDivElement>();
  let width = $state(0);
  $effect(() => {
    if (!box) return;
    const ro = new ResizeObserver(([e]) => (width = Math.floor(e.contentRect.width)));
    ro.observe(box);
    return () => ro.disconnect();
  });
  let boxH = $state(0);
  // In two columns the labels take a fifth of the block, more when the figures under a group need it (35 % at most); a name is cut in the middle to the room it has.
  const two = $derived(columns ? flowColumns(flow) : null);
  // Never so wide that less than 40 px is left to the ribbons.
  const LABEL = $derived(Math.min(labelColumn(width, two ? two.groups.map((n) => `${nodeName(n, flow)}   ${groupStopped(n) && n.lag ? `${t('flow.two.stopped')}   ${lagLeft(n)}` : lagTime(n)}`) : []), Math.max(0, Math.floor((width - 56) / 2))));
  // A ribbon carries its rate when it is thick enough for the text (its height + 4 px) and the middle of the drawing is wide enough for it.
  const RIBBON_FONT = 12;
  // A node is at least a line high, so that a topic that takes nine tenths of the rate leaves the others readable.
  const LINE_H = 18;
  const ribbonName = (id: string) => {
    const n = drawn2?.nodes.find((x) => x.node.id === id)?.node;
    return n ? nodeName(n, flow) : id;
  };
  const ribbonFits = (rate: number) => width - 2 * LABEL - 16 >= rateWords(rate).length * RIBBON_FONT * 0.62 + 8;
  const drawn2 = $derived(two && width > 0 && boxH > 2 * PLOT_MARGIN ? placeColumns(two, boxH - 2 * PLOT_MARGIN, LABEL + 8, width - LABEL - 8, LINE_H) : null);
  // Labels of each column spread by at least their height; when too many, the biggest nodes keep theirs.
  const labels2 = $derived(
    drawn2
      ? Object.fromEntries(
          (['topic', 'group'] as const).map((side) => [
            side,
            planLabels(drawn2.nodes.filter((n) => n.side === side), (n) => (n.h >= 26 ? n.y + n.h / 2 - 6 : n.y + n.h / 2), boxH - 2 * PLOT_MARGIN),
          ]),
        ) as Record<'topic' | 'group', LabelPlan>
      : null,
  );
  // `reserve`: the width (px) of what follows the name on its line (the « · non lu » of a topic nobody reads), taken out of the budget.
  const short = (s: string, reserve = 0) => middle(s, Math.max(reserve ? 6 : 12, Math.floor((LABEL - 8 - reserve) / (reserve ? 7 : 6.6))));
  const stoppedIds = $derived(new Set((two?.groups ?? []).filter(groupStopped).map((n) => n.id)));
  const isUnread = (n: FlowNode) => n.kind === 'topic' && (n.no_reader ?? 0) > 0;
  const PILL_FONT = 11;
  const pillWidth = () => labelWidth(t('flow.two.stopped').length, PILL_FONT) + 12;
  /** The pastille « à l'arrêt » of a group: under its name when there is a line of figures (`alone`), else after its name; its word is dropped (the node's bubble says it) when the room is short. */
  function pill(n: ColumnNode, ly: number | undefined, alone: boolean) {
    const x0 = width - LABEL + 6;
    const pw = pillWidth();
    const px = alone || ly === undefined ? x0 : x0 + labelWidth(stoppedName(n.node).length, 12) + 6;
    const py = alone ? n.y + n.h / 2 + 8 : (ly ?? n.y + n.h / 2);
    const full = px + pw <= width - 2;
    return { x: px, y: py, w: full ? pw : 12, full, retardX: px + pw + 6 };
  }
  const stoppedWords = (n: ColumnNode) => `${t('flow.two.stopped')} · ${lagFull(n.node)}`;
  let legendW = $state(0);
  const legendWords = $derived(legendChips([t('flow.two.ok'), t('flow.two.warn'), t('flow.two.bad')], t('flow.two.stopped'), two?.groups ?? []));
  const legendLvl = $derived(legendLevel(legendW, t('flow.two.legend'), legendWords));
  /** A delay in seconds: 0,2 s under a second, then 4 min 12 s style. */
  const delayWords = (s: number) => (s < 1 ? `${s.toLocaleString(prefs.lang, { maximumFractionDigits: 1 })} s` : duration(s * 1000));
  // The colour of a consumer group: amber from a minute behind, red from five or when the server says it is lost.
  type Tone = 'ok' | 'warn' | 'bad' | '';
  const toneOf = (n: FlowNode | undefined): Tone => (!n ? '' : n.state === 'bad' || (groupStopped(n) && !!n.lag) || (n.delay ?? 0) >= 300 ? 'bad' : n.state === 'warn' || (n.delay ?? 0) >= 60 ? 'warn' : n.state ? 'ok' : '');
  const toneById = $derived(new Map((two?.groups ?? []).map((n) => [n.id, toneOf(n)])));
  const lagShort = (n: FlowNode) => (n.lag_unknown ? t('flow.lag.unknown') : t('flow.two.lag', { n: num(n.lag ?? 0) }));
  function lagFull(n: FlowNode) {
    return n.delay === undefined ? lagShort(n) : t('flow.two.lagDelay', { n: num(n.lag ?? 0), d: delayWords(n.delay) });
  }
  // Beside the name, the time behind: the messages are in the bubble, and on the second line when there is room.
  const lagTime = (n: FlowNode) => (n.lag_unknown ? t('flow.lag.unknown') : !n.lag ? t('flow.two.uptodate') : n.delay === undefined ? lagShort(n) : t('flow.two.behind', { d: delayWords(n.delay) }));
  // On a narrow block the time alone, its colour saying it is a delay.
  const lagBeside = (n: FlowNode) => (LABEL < 220 && n.lag && n.delay !== undefined ? delayWords(n.delay) : lagTime(n));
  // Of a stopped group, what it leaves unread.
  function lagLeft(n: FlowNode) {
    return t('flow.two.msg', { n: num(n.lag ?? 0) });
  }
  // Its name gives way to the word « stopped » and to that figure, both on its line.
  const stoppedName = (n: FlowNode) => short(nodeName(n, flow), n.lag ? pillWidth() + labelWidth(lagLeft(n).length + 2, 12) : pillWidth());
  const lagWords = (n: FlowNode) => fitFigure(n.lag && n.delay !== undefined ? `${lagTime(n)} · ${t('flow.two.msg', { n: num(n.lag) })}` : lagTime(n), lagTime(n), LABEL - 8);
  const placed = $derived(width > 0 && !columns ? placeFlow(flow, width, (s) => titleOf[s]) : null);

  const nodes = $derived(stagesOf(flow).flat());
  const names = $derived(new Map(nodes.map((n) => [n.id, nodeName(n, flow)])));
  const minutes = $derived(Math.round((flow.producer_window || 900) / 60));

  // Hovering a node brings its path out, from its producers to its readers,
  // and sends the rest back.
  let hover = $state<string | null>(null);
  // The node that has the keyboard focus keeps its card: the pointer that leaves it or goes to another node does not close it.
  let focused = $state<string | null>(null);
  const shown = $derived(focused ?? hover);
  // The selected node keeps its path lit, the rest sent back; without one, the node under the pointer.
  const path = $derived(selected ?? hover ? around(flow, (selected ?? hover) as string) : null);
  const chosen = $derived(selected && placed ? placed.nodes.find((n) => n.node.id === selected) : undefined);
  // A node that is gone with the next reading closes its panel.
  $effect(() => {
    if (selected && placed && !chosen) selected = null;
  });
  // The marks of a comparison with an older date: what is new, started from zero, or changed of rate, on its node and on its ribbon.
  const compare = $derived(flow.compare && !flow.compare.none ? flow.compare : null);
  const marksOfNodes = $derived(compare ? nodeMarks(compare) : new Map());
  const marksOfPairs = $derived(compare ? pairMarks(compare) : new Map());
  // « D'où vient l'écart ? » of the group selected: its topics that produce above their usual are lit, each with its ratio. A new
  // selection starts without it.
  $effect(() => {
    void selected;
    gapOpen = false;
  });
  const gapTopics = $derived(gapOpen && selected ? gapNodes(flow.upstream?.[selected]) : null);
  function pick(e: MouseEvent, n: FlowNode) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    selected = selected === n.id ? null : n.id;
  }
  // A click in the void, or Escape, closes the panel.
  function outside(e: MouseEvent) {
    if (selected && !(e.target as Element).closest('.node, .fpanel, [data-testid="side-panel"], [data-testid="flow-link"], .trouble')) selected = null;
  }

  // The busiest ribbons move, the others stay still: a cap, not one per ribbon.
  const moving = $derived(
    animate && !prefs.reducedMotion && placed
      ? placed.links
          .filter((l) => l.link.rate > 0 && !l.rest)
          .sort((a, b) => b.link.rate - a.link.rate)
          .slice(0, MAX_ANIMATED)
      : [],
  );

  // A node whose state changes pulses once.
  let previous = new Map<string, string | undefined>();
  let changed = $state.raw(new Set<string>());
  let generation = $state(0);
  $effect(() => {
    const now = new Map(nodes.map((n) => [n.id, n.state]));
    const moved = new Set<string>();
    for (const [id, state] of now) if (previous.has(id) && previous.get(id) !== state) moved.add(id);
    previous = now;
    untrack(() => {
      changed = moved;
      generation++;
    });
  });

  function linkWords(l: PlacedLink): string {
    const source = names.get(l.link.source) ?? '';
    const target = names.get(l.link.target) ?? '';
    if (l.link.kind === 'produced') return t('flow.tip.produced', { producers: source, topic: target, rate: producedWords(l.link.rate) });
    if (l.link.kind === 'contains') return t('flow.tip.contains', { family: source, topic: target, rate: producedWords(l.link.rate) });
    if (l.link.kind === 'partition') return t('flow.tip.partition', { topic: source, partition: target, rate: producedWords(l.link.rate) });
    if (l.link.kind === 'leader') return t('flow.tip.leader', { topic: source, broker: target, rate: producedWords(l.link.rate) });
    // A share group has no commit: what it reads is taken as what is produced, and the ribbon says it is an estimate.
    const read = l.link.approx ? `≈ ${readWords(l.link.rate)}` : readWords(l.link.rate);
    const lines = [t('flow.linkTip', { source, target, rate: read, lag: tn('flow.lag', l.link.lag), catch: catchWord(l.link.catchup) || '—' })];
    const base = catchView(l.link.catchup, over)?.base;
    if (base) lines.push(base);
    if (hasTrouble(l.link)) lines.push(t('flow.troubleTip', { n: num(l.link.trouble), of: num(l.link.pairs) }));
    const copies = copiesWords(l.link.copies);
    if (copies) lines.push(copies);
    return lines.join('\n');
  }

  /** The room the name leaves to the counter of trouble, in the size of its words (« 4 sur 4 », « 23 sur 1 134 »), its picture and its arrow. */
  const troubleRoom = (n: FlowNode) => `${(troubleWords(n).length * 0.46 + 2.4).toFixed(1)}rem`;

  /** Puts the counter of trouble of a node on the line of its name, whatever the lines under the name (the facts, the curves). */
  function onNameLine(el: HTMLElement) {
    const host = el.parentElement as HTMLElement;
    const place = () => {
      const name = host.querySelector('.name');
      if (!name) return;
      const at = name.getBoundingClientRect().top - host.getBoundingClientRect().top;
      // Stacked: over the name, in the line that it leaves free.
      el.style.top = `${host.classList.contains('stacked') ? at - el.offsetHeight : at + name.getBoundingClientRect().height / 2 - el.offsetHeight / 2}px`;
    };
    place();
    const watch = new ResizeObserver(place);
    watch.observe(host);
    const label = host.querySelector('.label');
    if (label) watch.observe(label);
    return { destroy: () => watch.disconnect() };
  }

  let tip = $state<{ x: number; y: number; text: string } | null>(null);
  function overLink(e: PointerEvent, l: PlacedLink) {
    tip = { x: Math.min(e.clientX + 14, innerWidth - 340), y: Math.min(e.clientY + 16, innerHeight - 130), text: linkWords(l) };
  }

  // A ribbon selects the node it ends at: its group, its member, its topic.
  function openLink(l: PlacedLink) {
    selected = l.link.target;
  }

  /** The words of a node are read by a screen reader from its link (`aria-description`): its name, its figure and the rest of what its card says to
   *  the sighted reader (which is drawn apart). The name and the figure are read from the link itself, so that they never differ from what it draws. */
  function describe(node: HTMLElement, text: string) {
    let rest = text;
    const refresh = () => {
      const name = (node.querySelector('.name')?.textContent ?? '').trim();
      const facts = (node.querySelector('.facts')?.textContent ?? '').replace(/\s+/g, ' ').trim();
      node.setAttribute('aria-description', [name, facts, rest].filter(Boolean).join('\n'));
    };
    refresh();
    const watch = new MutationObserver(refresh);
    watch.observe(node, { childList: true, subtree: true, characterData: true });
    return {
      update: (next: string) => {
        rest = next;
        refresh();
      },
      destroy: () => watch.disconnect(),
    };
  }

  /** Why a node draws no curve of its lag, said in its bubble (the screen keeps only the hatched line): the series cannot be read, the request
   *  is at its bound, or the lag itself is unreadable. */
  function lagWhy(kind: LagKind | null): string {
    if (kind === 'unknown') return `${t('flow.lag.unknown')}\n${t('flow.lag.unknownTip')}`;
    if (kind !== 'off') return '';
    const capped = lagOffWhy(flow) === 'capped';
    return `${t(capped ? 'flow.lag.capped' : 'flow.lag.off')}\n${t(capped ? 'flow.lag.cappedTip' : 'flow.lag.offTip')}`;
  }

  function nodeTip(n: FlowNode, card = false): string {
    switch (n.kind) {
      case 'producers':
        return t('flow.producersTip', { min: minutes });
      case 'rack':
      case 'broker': {
        const head = t('flow.brokerTip', { name: nodeName(n, flow), produced: producedWords(n.rate), read: readWords(n.read ?? 0), replication: producedWords(n.replication ?? 0) });
        // The groups of the flow that it coordinates (the brokers of a rack, for a rack): a broker in difficulty is felt by all of them together.
        const coordinates = n.coordinates ? tn(n.kind === 'rack' ? 'group.roles.flow.rackCoordinates' : 'group.roles.flow.coordinates', n.coordinates) : '';
        return [head, n.coordinator ? t('group.roles.flow.coordinatorTip') : '', coordinates].filter(Boolean).join('\n');
      }
      case 'member': {
        const parts = (n.assigned ?? []).join(', ') + ((n.partitions ?? 0) > (n.assigned ?? []).length ? ` +${num((n.partitions ?? 0) - (n.assigned ?? []).length)}` : '');
        const head = t('flow.memberTip', { name: n.name, group: n.group ?? '', rack: n.rack ? t('flow.inRack', { rack: n.rack }) : t('flow.noRackDeclared'), parts });
        const copies = copiesWords(n.copies);
        return [head, n.leader ? t('group.roles.flow.leaderTip') : '', copies].filter(Boolean).join('\n');
      }
      case 'group':
      case 'group_family': {
        // The oldest message not read is a quantity of its own, told here beside the lag the node draws.
        const oldest = n.behind ? t('flow.lag.tip.oldest', { b: behindWords(n.behind) }) : '';
        // The slope in its words (with the base it is read on) and the state of the group when Kafka says it is not Stable; an unlisted name is given raw.
        // Zoomed on a topic or a family, the node reads only what is shown: its slope is that of the scope, said so.
        const narrowed = flow.level === 'topic' || flow.level === 'family' ? t('lagtrend.tip.scope', { name: flow.name ?? '' }) : '';
        const slope = n.kind === 'group' && n.catchup?.trend ? [trendView(n.catchup, flow.at)?.tip ?? '', narrowed].filter(Boolean).join(' ') : '';
        const state = n.kind === 'group' && n.group_state && n.group_state !== 'Stable' ? stateTip(n.group_state) : '';
        // On the card the slope and the state have their own rows.
        return (card ? [oldest, copiesWords(n.copies)] : [oldest, slope, state, copiesWords(n.copies)]).filter(Boolean).join('\n');
      }
    }
    return '';
  }

  // The card of the node hovered or focused (v34 A7): its name whole, its facts, its curves and its slope, at once and with no click.
  // Escape closes it until the pointer or the focus goes to another node.
  const CARD_ID = 'flow-node-tip-card';
  let closed = $state<string | null>(null);
  $effect(() => {
    void shown;
    closed = null;
  });
  const card = $derived.by(() => {
    if (!placed || !shown || closed === shown) return null;
    const n = placed.nodes.find((p) => p.node.id === shown);
    if (!n) return null;
    const node = n.node;
    const shape = placed.shapes.get(n.stage);
    const lag = shape ? lagKind(flow, node) : null;
    const read = (sel: string) => (box?.querySelector(`[data-testid="flow-node-${CSS.escape(node.id)}"] ${sel}`)?.textContent ?? '').replace(/\s+/g, ' ').trim();
    const facts = read('.facts');
    const lv = lag === 'curve' || lag === 'off' ? lagValue(unit, node) : null;
    const keys: CurveKey[] = [...(lag === 'curve' ? (['lag'] as CurveKey[]) : []), ...(shape ? curveKeys(node).filter((k) => curveOf(flow, k, node)) : [])];
    const sparks = keys.map((k) => {
      const c = curveOf(flow, k, node)!;
      const mark = !c.na && c.partial ? `${num(c.partial.n)}/${num(c.partial.of)}` : undefined;
      return { label: t(`flow.card.${k}`), cells: c.na ? [] : (c.cells ?? []), from: flow.series_from ?? 0, step: flow.series_step ?? 1, na: c.na ? naWords(c.na) : undefined, fmt: curveFmt(k), ...curveBytes(flow, k, node), mark };
    });
    const rows: TipRow[] = [nodeTip(node, true), lagWhy(lag)].filter(Boolean).flatMap((l) => l.split('\n').map((value) => ({ value })));
    // Zoomed on a topic or a family, the slope is that of what is shown: the card says so, as the bubble did.
    const narrowed = flow.level === 'topic' || flow.level === 'family' ? t('lagtrend.tip.scope', { name: flow.name ?? '' }) : '';
    const trend = node.kind === 'group' && node.catchup?.trend ? [trendView(node.catchup, flow.at)?.tip ?? '', narrowed].filter(Boolean).join(' ') : '';
    let size = '';
    // The stability of a group is always said, Stable included.
    const state = node.kind === 'group' && node.group_state ? (node.group_state !== 'Stable' ? stateTip(node.group_state) : stateWord('Stable')) : '';
    // The facts of the node (catch-up, members, rack, state…) are free text; the size (partitions) has its own row, after the slope.
    const more = nodeFacts(node, n.stage <= 2 ? 'topic' : 'group', false);
    if (more) rows.unshift({ value: more });
    // The lag is the key figure of the card when the node has one (said once); the rate then has its own row.
    if (facts && lv && !lv.none) rows.unshift({ label: t('flow.card.rate'), value: facts });
    else if (facts && lv) rows.unshift({ value: facts });
    if (node.kind === 'member' && node.partitions) size = tn('unit.partitions', node.partitions);
    const f = frame(n, placed.margin, placed.right, placed.step, placed.nodeWidth);
    const right = f.left + f.width + 6;
    const onLeft = right + 240 > width;
    return { id: node.id, name: nodeName(node, flow), key: lv && !lv.none ? lv.text : facts, rows, sparks, trend, state, size, x: onLeft ? f.left - 6 : right, y: Math.max(0, Math.min(n.y - 8, placed.height - 230)), side: onLeft ? ('left' as const) : ('right' as const) };
  });

  /** The pictogram of the tab where the counter of the pairs in trouble leads: the consumers for a reader, the topics for a topic or a family of them. */
  const troublePicto = (n: FlowNode) => (n.kind === 'topic' || n.id === 'others:topics' ? 'cylinder' : n.kind === 'family' ? 'folder' : 'people');

  /** What a curve of the flow says in its tooltip when it has none, or only for the busiest of its series. */
  const naWords = (na: 'capped' | 'old') => t(na === 'old' ? 'flow.curve.old' : 'flow.curve.capped');
  const curveFmt = (key: CurveKey) => (key === 'lag' ? (v: number) => tn('flow.lag', Math.round(v)) : rateWords);

  /** The left of a node box, and its width: a label in the margin at both ends, beside its bar in between. */
  function frame(n: PlacedNode, margin: number, right: number, step: number, nodeWidth: number): { left: number; width: number } {
    if (n.col === 0) return { left: 0, width: margin + nodeWidth };
    if (n.col === (placed?.columns ?? 4) - 1) return { left: margin + n.x, width: right + nodeWidth };
    return { left: margin + n.x, width: step - 8 };
  }

  // Each column says what it holds at this level: families, the topics of a
  // family or those a group reads, partitions, racks or brokers, members, groups.
  const titleOf = $derived.by(() => {
    const name = flow.name ?? '';
    const topics = {
      families: t('flow.families'),
      topics: t('flow.topics'),
      family: t('flow.col.familyTopics', { name }),
      topic: t('flow.col.topic', { name }),
      group: t('flow.col.groupTopics', { name }),
      group_family: t('flow.col.groupFamilyTopics', { name }),
    }[flow.level];
    const cluster = flow.level === 'families' || flow.level === 'topics';
    let readers = t('flow.groups');
    if (flow.level === 'families') readers = t('flow.groupFamilies');
    else if (flow.level === 'group') readers = t('flow.col.group', { name });
    else if (flow.level === 'group_family') readers = t('flow.col.familyGroups', { name });
    let middle = flow.view === 'physical' ? (cluster ? t('flow.col.racks') : t('flow.col.brokers')) : t('flow.col.partitions');
    // Beyond 30 partitions the busiest are drawn: the title says how many there are.
    const folded = flow.view === 'logical' ? (flow.brokers ?? []).find((n) => n.id === 'others:partitions') : undefined;
    if (folded) middle = t('flow.col.partitionsFolded', { shown: (flow.brokers ?? []).length - 1, total: (flow.brokers ?? []).length - 1 + folded.count });
    // The members of share groups read the same partitions: the title says it, when every group of the column is one.
    const groups = flow.groups ?? [];
    const share = groups.length > 0 && groups.every((g) => g.share);
    return [t('flow.col.producers'), t('flow.col.scope', { name }), topics, middle, t(share ? 'flow.col.membersShare' : 'flow.col.membersOnly'), readers];
  });
  const titles = $derived((placed?.stages ?? []).map((s) => titleOf[s]));
  // One press closes the card when it is open, the next one the panel; an open menu takes the press first (`keys`).
  // The card takes the press first only when the keyboard focus opened it; a card shown by the pointer goes with the panel.
  $effect(() =>
    onEscape(PANEL, () => {
      if (card && (focused || !selected)) closed = shown;
      else if (selected) {
        selected = null;
        if (card) closed = shown;
      } else return false;
      return true;
    }),
  );

</script>

{#snippet nameOf(n: PlacedNode)}
  <span class="name" class:whole={n.node.kind === 'producers'}
    >{nodeName(n.node, flow)}{#if n.node.kind === 'rack' && n.node.count}<span class="muted">{' · '}{tn('flow.brokerCount', n.node.count)}</span>{/if}{#if n.node.coordinator}<span class="mark muted" data-testid={`flow-coordinator-${n.node.id}`} use:bubble={t('group.roles.flow.coordinatorTip')}> · <CurveIcon name="coordinator" size={14} testid="flow-coordinator-icon" /> {t('group.roles.flow.coordinator')}</span>{/if}{#if n.node.leader}<span class="mark muted" data-testid={`flow-leader-${n.node.id}`} use:bubble={t('group.roles.flow.leaderTip')}> · <CurveIcon name="crown" size={14} testid="flow-leader-icon" /> {t('group.roles.flow.leader')}</span>{/if}</span
  >
{/snippet}

<!-- The lag of a group node now, in the unit the blocks chose: beside the curve, or beside the name when the column is dense. -->
{#snippet lagNow(n: FlowNode, kind: LagKind)}
  {#if kind === 'unknown'}
    <b class="cur unk" data-testid={`flow-lag-value-${n.id}`} use:bubble={t('flow.lag.unknownTip')}>?</b>
  {:else}
    {@const v = lagValue(unit, n)}
    <b class="cur" class:unk={v.none} data-testid={`flow-lag-value-${n.id}`} data-unit={unit} use:bubble={v.tip}>{v.text}</b>
  {/if}
{/snippet}

<svelte:window onclick={outside} />

<!-- A curve of a node on the period of the band: Spark, hatched when the node has none, with a mark when it adds up the busiest of its series. -->
{#snippet curve(n: FlowNode, key: CurveKey, w = 64)}
  {@const c = curveOf(flow, key, n)}
  {#if c}
    {@const testid = key === 'lag' ? `flow-lag-curve-${n.id}` : `flow-curve-${key}-${n.id}`}
    {#if c.na}
      <Spark cells={[]} from={flow.series_from ?? 0} step={flow.series_step ?? 1} {w} na={naWords(c.na)} {testid} />
    {:else}
      <Spark cells={c.cells ?? []} from={flow.series_from ?? 0} step={flow.series_step ?? 1} {w} fmt={curveFmt(key)} {...curveBytes(flow, key, n)} {testid} />
      {#if c.partial}
        <span class="part" data-testid={`flow-partial-${key}-${n.id}`} use:bubble={t('flow.curve.partialTip', { n: num(c.partial.n), of: num(c.partial.of) })}>{num(c.partial.n)}/{num(c.partial.of)}</span>
      {/if}
    {/if}
  {/if}
{/snippet}

{#if placed}
  <div class="columns" data-testid="flow-columns">
    {#each titles as title, c (c)}
      <span
        class="col c{c}"
        class:end={c === placed.columns - 1}
        style:left={c === 0 ? '0' : `${placed.margin + c * placed.step}px`}
        style:width={c === 0 ? `${placed.margin}px` : c === placed.columns - 1 ? `${placed.right}px` : `${placed.step}px`}
        {title}>{title}</span
      >
    {/each}
  </div>
{/if}
{#if columns}
  <div class="two" data-testid="flow-chart-two" bind:this={box} class:mute>
    <div class="heads"><span class="head">{t('flow.two.headTopics')}</span><span class="head">{t('flow.two.headGroups')}</span></div>
    <div class="plot" bind:clientHeight={boxH}>
    {#if drawn2}
      <svg width={width} height={boxH} aria-hidden="true">
        <defs>
          <pattern id="fh-{uid}" patternUnits="userSpaceOnUse" width="6" height="6" patternTransform="rotate(45)">
            <rect class="hatch" width="3" height="6" />
          </pattern>
          <pattern id="fp-{uid}" patternUnits="userSpaceOnUse" width="6" height="6" patternTransform="rotate(45)">
            <rect class="hatch-pill" width="3" height="6" />
          </pattern>
        </defs>
        <g transform="translate(0 {PLOT_MARGIN})">
        {#each drawn2.ribbons as r, i (r.source + r.target)}
          {@const tone = toneById.get(r.target) || 'none'}
          <linearGradient id="fc2-{uid}-{i}" gradientUnits="userSpaceOnUse" x1={LABEL + 8} x2={width - LABEL - 8} y1="0" y2="0">
            <stop offset="0" class="s {tone}" stop-opacity="0.28" />
            <stop offset="1" class="s {tone}" stop-opacity="0.62" />
          </linearGradient>
          <path
            class="link2"
            d={r.d}
            stroke="url(#fc2-{uid}-{i})"
            stroke-width={r.width}
            data-testid="flow-link"
            data-source={r.source}
            data-target={r.target}
            data-state={r.state}
            data-stopped={stoppedIds.has(r.target)}
          ><title>{ribbonName(r.source)} → {ribbonName(r.target)} · {thenBytes(rateWords(r.rate), r.bytes_rate, r.bytes_partial)}</title></path>
          {#if stoppedIds.has(r.target)}
            <path class="link2 hatched" d={r.d} stroke="url(#fh-{uid})" stroke-width={r.width} aria-hidden="true" />
          {/if}
          {#if r.width > RIBBON_FONT + 4 && ribbonFits(r.rate)}
            <text class="rib" x={(LABEL + 8 + width - LABEL - 8) / 2} y={(r.y1 + r.y2) / 2} text-anchor="middle" dominant-baseline="middle" data-testid="flow-link-rate">{rateWords(r.rate)}</text>
          {/if}
        {/each}
        {#each drawn2.nodes as n (n.node.id)}
          {@const left = n.side === 'topic'}
          {@const cy = n.y + n.h / 2}
          {@const both = n.h >= 26}
          {@const ly = labels2?.[left ? 'topic' : 'group'].y.get(n.node.id)}
          {@const stopped = !left && stoppedIds.has(n.node.id)}
          {@const unread = left && isUnread(n.node)}
          {@const alone = ly !== undefined && both && Math.abs(ly - (cy - 6)) < 1}
          {@const pl = stopped ? pill(n, ly, alone) : null}
          {@const tone = left ? '' : toneOf(n.node)}
          {@const beside = ly !== undefined && !alone && !stopped ? (left ? rateWords(n.node.rate) : lagBeside(n.node)) : ''}
          {#if unread}<path class="dead" d="M{LABEL + 10} {cy}h24M{LABEL + 36} {cy - 6}v12" />{/if}
          <rect class="bar {left ? 'topic' : tone}" x={left ? LABEL : width - LABEL - 8} y={n.y} width="8" height={n.h} rx="2"><title>{nodeName(n.node, flow)}{stopped ? ` · ${stoppedWords(n)}` : ''}{unread ? ` · ${t('flow.two.unread')}` : ''}</title></rect>
          {#if ly !== undefined}
            <text class="lab" x={left ? LABEL - 6 : width - LABEL + 6} y={ly} text-anchor={left ? 'end' : 'start'} dominant-baseline="middle" data-testid="flow-node" data-id={n.node.id}><title>{nodeName(n.node, flow)}{stopped ? ` · ${stoppedWords(n)}` : ''}{unread ? ` · ${t('flow.two.unread')}` : ''}</title>{stopped && !alone ? stoppedName(n.node) : short(left ? shortName(nodeName(n.node, flow), prefix) : nodeName(n.node, flow), (unread ? labelWidth(t('flow.two.unread').length + 3, 12) : 0) + (beside ? labelWidth(beside.length + 2, 12) : 0))}{#if unread}<tspan class="unread" data-testid="flow-node-unread"> · {t('flow.two.unread')}</tspan>{/if}{#if beside}<tspan class="fig {left ? 'written' : tone}" dx="8">{beside}</tspan>{/if}</text>
            {#if alone && !stopped}
              <text class="fig {left ? 'written' : tone}" x={left ? LABEL - 6 : width - LABEL + 6} y={cy + 8} text-anchor={left ? 'end' : 'start'} dominant-baseline="middle">{#if !left}<title>{lagFull(n.node)}</title>{/if}{left ? rateWords(n.node.rate) : lagWords(n.node)}</text>
            {/if}
          {/if}
          {#if pl}
            <g data-testid="flow-node-stopped">
              <title>{t('flow.two.stopped')}</title>
              <rect class="pill" x={pl.x} y={pl.y - 7} width={pl.w} height="14" rx="7" fill="url(#fp-{uid})" />
              {#if pl.full}<text class="pill-t" x={pl.x + 6} y={pl.y} dominant-baseline="middle">{t('flow.two.stopped')}</text>{/if}
            </g>
            {#if pl.full && n.node.lag && labelWidth(lagLeft(n.node).length, 12) <= width - 2 - pl.retardX}
              <text class="fig {tone}" x={pl.retardX} y={pl.y} dominant-baseline="middle"><title>{lagFull(n.node)}</title>{lagLeft(n.node)}</text>
            {/if}
          {/if}
        {/each}
        {#each [['topic', true], ['group', false]] as [side, left] (side)}
          {@const p = labels2?.[side as 'topic' | 'group']}
          {#if p && p.more > 0}
            <text class="fig" x={left ? LABEL - 6 : width - LABEL + 6} y={p.moreY} text-anchor={left ? 'end' : 'start'} dominant-baseline="middle" data-testid="flow-more">{t('dashboard.more', { n: p.more })}</text>
          {/if}
        {/each}
        </g>
      </svg>
    {/if}
    </div>
    <div class="legend" data-testid="flow-two-legend" bind:clientWidth={legendW} use:bubble={legendLvl ? t('flow.two.legend') : ''}>
      {#if legendLvl === 0}<span>{t('flow.two.legend')}</span>{/if}
      {#each legendWords.length > 3 ? ['ok', 'warn', 'bad', 'stopped'] : ['ok', 'warn', 'bad'] as k, i (k)}
        <span class="chip {k}" use:bubble={legendLvl === 2 ? `${t('flow.two.legend')} ${legendWords[i]}` : ''}></span>{#if legendLvl < 2}{legendWords[i]}{/if}
      {/each}
    </div>
  </div>
{:else}
<div class="chart" data-testid="flow-chart" class:mute bind:this={box} data-mute={mute} style:height={`${placed?.height ?? 0}px`}>
  {#if placed}
    <svg style:left={`${placed.margin}px`} width={placed.inner} height={placed.height} aria-hidden="true">
      {#each placed.links as l (l.key)}
        <path
          class="link {l.link.state || 'none'}"
          class:stopped={l.stopped}
          class:rest={l.rest}
          class:open={hasTrouble(l.link)}
          class:lit={path !== null && path.links.has(l.key)}
          class:dim={path !== null && !path.links.has(l.key)}
          d={l.d}
          style:d={`path("${l.d}")`}
          style:stroke-width={`${l.width}px`}
          data-testid="flow-link"
          data-kind={l.link.kind}
          data-source={l.link.source}
          data-target={l.link.target}
          data-state={l.link.state}
          data-approx={l.link.approx ?? false}
          data-stopped={l.stopped}
          data-rest={l.rest}
          role="presentation"
          onpointermove={(e) => overLink(e, l)}
          onpointerleave={() => (tip = null)}
          onclick={() => openLink(l)}
          in:fade={{ duration: motion(300) }}
        ></path>
      {/each}
      {#each moving as l (l.key)}
        <path
          class="dash"
          class:dim={path !== null && !path.links.has(l.key)}
          d={l.d}
          style:d={`path("${l.d}")`}
          style:stroke-width={`${Math.min(5, Math.max(2, l.width * 0.3))}px`}
          style:animation-duration={`${dashSeconds(l.link.rate).toFixed(2)}s`}
          data-testid="flow-dash"
          data-rate={l.link.rate}
        ></path>
      {/each}
      {#each placed.links as l (l.key)}
        {#if path !== null && path.links.has(l.key) && hasTrouble(l.link)}
          <text class="count {l.link.state}" x={l.mid.x} y={l.mid.y} data-testid="flow-link-trouble">{troubleWords(l.link)}</text>
        {/if}
      {/each}
    </svg>
    {#each placed.nodes as n (n.node.id)}
      {@const side = n.stage <= 2 ? 'topic' : 'group'}
      {@const facts = nodeFacts(n.node, side)}
      {@const at = frame(n, placed.margin, placed.right, placed.step, placed.nodeWidth)}
      {@const shape = placed.shapes.get(n.stage)}
      {@const lag = shape ? lagKind(flow, n.node) : null}
      {@const said = [facts, nodeTip(n.node), lagWhy(lag)].filter(Boolean).join('\n')}
      {@const compact = shape === 'compact'}
      {@const tall = n.h >= TALL}
      {@const keys = shape ? curveKeys(n.node).filter((k) => curveOf(flow, k, n.node)) : []}
      <div
        class="node c{n.col} {n.node.state ?? 'none'}"
        class:start={n.col === 0}
        class:end={n.col > 0 && n.col === placed.columns - 1}
        class:mid={n.col > 0 && n.col < placed.columns - 1}
        class:stopped={(n.node.state === 'bad' || n.node.state === 'warn') && n.node.rate === 0}
        class:counted={hasTrouble(n.node)}
        class:stacked={n.stacked}
        class:uncounted={n.node.uncounted}
        class:faded={(path !== null && !path.nodes.has(n.node.id)) || (gapTopics !== null && n.node.kind === 'topic' && !gapTopics.has(n.node.id))}
        class:gaphit={gapTopics?.has(n.node.id)}
        class:cmpnew={marksOfNodes.get(n.node.id)?.kind === 'new'}
        class:sel={selected === n.node.id}
        class:pulse-a={changed.has(n.node.id) && generation % 2 === 0}
        class:pulse-b={changed.has(n.node.id) && generation % 2 === 1}
        style:left={`${at.left}px`}
        style:width={`${at.width}px`}
        style:height={`${n.h}px`}
        style:transform={`translateY(${n.y}px)`}
        style:--trouble-w={hasTrouble(n.node) ? (n.stacked ? '0px' : troubleRoom(n.node)) : undefined}
        data-testid={`flow-node-${n.node.id}`}
        data-kind={n.node.kind}
        data-state={n.node.state ?? 'none'}
        role="presentation"
        onpointerenter={() => (hover = n.node.id)}
        onpointerleave={() => (hover = null)}
        in:fade={{ duration: motion(300) }}
      >
        {#if marksOfNodes.get(n.node.id)}
          {@const m = marksOfNodes.get(n.node.id)!}
          <span class="mark {m.kind}" data-testid={`flow-mark-${n.node.id}`}>{m.text}</span>
        {/if}
        {#if gapTopics?.has(n.node.id)}
          <span class="gapbadge" data-testid={`flow-gap-badge-${n.node.id}`}>{t('flow.gap.badge', { x: ratioWords(gapTopics.get(n.node.id) ?? 0) })}</span>
        {:else if gapOpen && selected === n.node.id && flow.upstream?.[n.node.id]?.is_slow}
          <span class="gapbadge slow" data-testid={`flow-gap-badge-${n.node.id}`}>{t('flow.gap.badge', { x: ratioWords(flow.upstream[n.node.id].slow ?? 0) })}</span>
        {/if}
        <a class="hit" href={href(n.node)} data-menu-node={n.node.id} onclick={(e) => pick(e, n.node)} aria-expanded={selected === n.node.id} onfocus={(e) => {
            // The card follows the keyboard focus only: a click leaves the focus on the link, and the card goes with the pointer.
            if (e.currentTarget.matches(':focus-visible')) hover = focused = n.node.id;
          }} onblur={() => {
            focused = null;
            if (hover === n.node.id) hover = null;
          }} aria-describedby={card?.id === n.node.id ? CARD_ID : undefined} use:describe={said}>
          <i class="bar" style:width={`${placed.nodeWidth}px`}></i>
          <span class="label" class:lagged={lag !== null}>
            {#if compact && lag}
              <span class="head">{@render nameOf(n)}{@render lagNow(n.node, lag)}</span>
            {:else if compact && tall && keys.length}
              <!-- Dense column: the curves stand beside the name, the facts keep their line. -->
              <span class="head">{@render nameOf(n)}<span class="inl">{#each keys as k (k)}{@render curve(n.node, k, 40)}{/each}</span></span>
            {:else}
              {@render nameOf(n)}
            {/if}
            <span class="facts" class:folded={compact && lag !== null}>
              {#if n.node.kind === 'producers'}
                {n.node.uncounted ? '' : t('flow.producersWindow', { min: minutes })}
              {:else if n.stage === 3}
                <Rate gesture="produced" n={n.node.rate} {over} /> · <Rate gesture="read" n={n.node.read ?? 0} {over} />
              {:else}
                <Rate gesture={side === 'topic' ? 'produced' : 'read'} n={n.node.rate} groups={groupsOf(n.node, side)} {over} bytes={nodeVolume(n.node, side, flow.live)} usual={flow.live ? nodeFigure(flow.usual, n.node.id, side) : undefined} />
              {/if}
              {#if !tall && side === 'group' && catchWord(n.node.catchup)} · {catchWord(n.node.catchup)}{/if}
            </span>
            <!-- The secondary indicators, on a node tall enough (the card of the hover has them all). -->
            {#if tall && facts && n.stage !== 3 && n.node.kind !== 'producers'}
              <span class="more" data-testid={`flow-more-${n.node.id}`}>{facts}</span>
            {/if}
            {#if tall && n.node.share && (flow.members ?? []).length}
              <span class="note" data-testid={`flow-share-${n.node.id}`} use:bubble={t('flow.shareTip')}>{t('flow.shareNote')}</span>
            {/if}
            {#if lag}
              <span class="l3" class:compact data-testid={`flow-lag-${n.node.id}`} data-kind={lag}>
                {#if lag === 'curve'}
                  {#if tall}{@render curve(n.node, 'lag')}{/if}
                {:else if lag === 'off'}
                  <span class="nolag" aria-hidden="true"></span>
                {:else}
                  <span class="nolag" aria-hidden="true"></span>
                {/if}
                {#if !compact}{@render lagNow(n.node, lag)}{:else if tall}{#each keys as k (k)}{@render curve(n.node, k, 56)}{/each}{/if}
              </span>
            {/if}
            {#if !compact && tall}
              {#each keys as k (k)}
                <span class="l3 row" data-testid={`flow-row-${k}-${n.node.id}`}>{@render curve(n.node, k)}</span>
              {/each}
            {/if}
          </span>
        </a>
        {#if hasTrouble(n.node)}
          <a
            class="trouble"
            href={trouble(n.node)}
            data-testid={`flow-trouble-${n.node.id}`}
            use:onNameLine
            use:bubble={t('flow.troubleTip', { n: num(n.node.trouble), of: num(n.node.pairs) })}
            ><CurveIcon name={troublePicto(n.node)} size={13} testid="flow-picto-trouble" />{troubleWords(n.node)}<span class="ext" aria-hidden="true">↗</span></a
          >
        {/if}
      </div>
    {/each}
    {#if card}
      <FlowNodeTip id={card.id} name={card.name} key={card.key} rows={card.rows} sparks={card.sparks} trend={card.trend} state={card.state} size={card.size} x={card.x} y={card.y} side={card.side} elId={CARD_ID} />
    {/if}
    {#each placed.links as l (l.key)}
      {@const m = ribbonMark(l.link, marksOfPairs)}
      {#if m}
        <span class="mark pair {m.kind}" style:left={`${placed.margin + l.mid.x}px`} style:top={`${l.mid.y}px`} data-testid={`flow-mark-pair-${l.link.source}>${l.link.target}`}>{m.text}</span>
      {/if}
    {/each}
    {#if chosen && panel}
      <FlowPanel
        node={chosen.node}
        title={nodeName(chosen.node, flow)}
        live={flow.live}
        at={flow.at}
        zoom={zoom(chosen.node)}
        exits={exits(chosen.node)}
        curves={panelCurves(flow, chosen.node)}
        upstream={flow.upstream?.[chosen.node.id]}
        usualRead={(flow.usual?.[chosen.node.id] as GroupUsual | undefined)?.read}
        gapOff={gapOff(flow)}
        others={flow.topics?.find((n) => n.id === 'others:topics')?.count ?? 0}
        {gapOpen}
        ongap={() => (gapOpen = !gapOpen)}
        left={Math.max(0, Math.min(placed.margin + chosen.x - 6, width - 300))}
        top={chosen.y + chosen.h + 10}
        onclose={() => (selected = null)}
      />
    {/if}
  {/if}
</div>
{/if}
{#if tip}
  <div class="tip-bubble shown" style:left={`${tip.x}px`} style:top={`${tip.y}px`} data-testid="flow-tip">{tip.text}</div>
{/if}
<span class="sr" aria-live="off">{num(flow.topics_total)} → {num(flow.brokers_total)} → {num(flow.groups_total)}</span>

<style>
  .two {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    min-height: 0;
  }
  .two .heads {
    display: flex;
    justify-content: space-between;
    gap: 8px;
    height: 20px;
    flex: none;
  }
  .two .plot {
    position: relative;
    flex: 1;
    min-height: 0;
  }
  .two svg {
    display: block;
    position: absolute;
    left: 0;
    top: 0;
  }
  .two .head {
    max-width: 48%;
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .link2 {
    fill: none;
  }
  .two .s {
    stop-color: var(--rack-n);
  }
  .two .rib {
    fill: var(--text);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    paint-order: stroke;
    stroke: var(--panel);
    stroke-width: 3px;
    stroke-linejoin: round;
    pointer-events: none;
  }
  .two .dead {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.4;
    stroke-dasharray: 4 3;
  }
  .two .s.ok {
    stop-color: var(--series-2);
  }
  .two .s.warn {
    stop-color: var(--warn);
  }
  .two .s.bad {
    stop-color: var(--bad);
  }
  .two.mute .s {
    stop-color: var(--muted);
  }
  .two .bar {
    fill: var(--rack-n);
    fill-opacity: 0.85;
  }
  .two .bar.topic {
    fill: var(--series-1);
  }
  .two .bar.ok {
    fill: var(--series-2);
  }
  .two .bar.warn {
    fill: var(--warn);
  }
  .two .bar.bad {
    fill: var(--bad);
  }
  .two .lab {
    fill: var(--text);
    font-size: var(--t1);
    font-weight: 600;
  }
  .two .fig {
    fill: var(--muted);
    font-size: var(--t1);
  }
  .two .hatch {
    fill: var(--panel);
    fill-opacity: 0.7;
  }
  .two .hatch-pill {
    fill: var(--muted);
    fill-opacity: 0.22;
  }
  .two .hatched {
    pointer-events: none;
  }
  .two .pill {
    stroke: var(--muted);
    stroke-width: 1px;
    stroke-dasharray: 3 2;
  }
  .two .pill-t {
    fill: var(--text);
    font-size: var(--t1);
    paint-order: stroke;
    stroke: var(--panel);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .two .unread {
    fill: var(--muted);
    font-weight: 400;
  }
  .two .fig {
    font-weight: 400;
  }
  .two .fig.written {
    fill: color-mix(in srgb, var(--series-1) 70%, var(--text));
  }
  .two .fig.warn {
    fill: var(--warn-ink);
  }
  .two .fig.bad {
    fill: var(--bad-ink);
  }
  .two .legend {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    height: 18px;
    padding-left: 8px;
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
    overflow: hidden;
  }
  .two .chip {
    width: 22px;
    height: 6px;
    margin-left: 8px;
    border-radius: 3px;
  }
  .two .chip.ok {
    background: var(--series-2);
  }
  .two .chip.warn {
    background: var(--warn);
  }
  .two .chip.bad {
    background: var(--bad);
  }
  .two .chip.stopped {
    background: var(--mute-hatch), var(--panel);
    border: 1px solid var(--muted);
    box-sizing: border-box;
    height: 8px;
  }
  .columns {
    position: relative;
    height: 1.1rem;
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
    margin-bottom: var(--s2);
  }
  .col {
    position: absolute;
    top: 0;
    padding-inline: var(--s4) var(--s1);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .col.c0 {
    text-align: right;
    padding-inline: var(--s1) var(--s4);
  }
  .col.end {
    padding-inline: var(--s4) var(--s1);
  }
  .chart {
    position: relative;
    width: 100%;
    transition: height 420ms var(--ease);
  }
  svg {
    position: absolute;
    top: 0;
    overflow: visible;
  }
  /* A ribbon is neutral: colour only tells what is wrong. */
  .link {
    fill: none;
    stroke: var(--role-follower);
    stroke-opacity: 0.3;
    transition:
      d 420ms var(--ease),
      stroke-width 420ms var(--ease),
      stroke-opacity 200ms var(--ease),
      stroke 320ms var(--ease);
  }
  .link.warn {
    stroke: var(--warn);
    stroke-opacity: 0.5;
  }
  .link.bad {
    stroke: var(--bad);
    stroke-opacity: 0.46;
  }
  .link.stopped {
    stroke-dasharray: 7 5;
    stroke-opacity: 0.9;
  }
  .link.open {
    cursor: pointer;
  }
  /* A silent collection: every ribbon is grey, whatever its state, the colours telling a state that is no longer read. */
  .chart.mute .link,
  .chart.mute .link.warn,
  .chart.mute .link.bad {
    stroke: var(--muted);
    stroke-opacity: 0.25;
    stroke-dasharray: none;
  }
  /* What is folded on both sides is context: it stays in the back, whatever its state. */
  .link.rest {
    stroke: var(--role-follower);
    stroke-opacity: 0.2;
    stroke-dasharray: none;
  }
  .link.lit {
    stroke-opacity: 0.72;
  }
  .link.none.lit {
    stroke: var(--accent);
    stroke-opacity: 0.45;
  }
  .link.rest.lit {
    stroke-opacity: 0.4;
  }
  .link.dim {
    stroke-opacity: 0.07;
  }
  /* Dashes run along a ribbon: one step of the dash per cycle, the cycle
     shorter as the rate grows. No script per frame. */
  .dash {
    fill: none;
    stroke: var(--text);
    stroke-opacity: 0.32;
    stroke-linecap: round;
    stroke-dasharray: 1 15;
    pointer-events: none;
    animation-name: flow-dash;
    animation-timing-function: linear;
    animation-iteration-count: infinite;
  }
  .dash.dim {
    stroke-opacity: 0.06;
  }
  @keyframes flow-dash {
    to {
      stroke-dashoffset: -16;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .dash {
      display: none;
    }
  }
  .count {
    font-size: var(--t1);
    font-weight: 600;
    text-anchor: middle;
    dominant-baseline: central;
    paint-order: stroke;
    stroke: var(--panel);
    stroke-width: 4px;
    fill: var(--warn-ink);
    pointer-events: none;
    font-variant-numeric: tabular-nums;
  }
  .count.bad {
    fill: var(--bad-ink);
  }
  .node {
    position: absolute;
    top: 0;
    transition:
      transform 420ms var(--ease),
      height 420ms var(--ease),
      opacity 200ms var(--ease);
  }
  .node.faded {
    opacity: 0.3;
  }
  /* The marks of a comparison: a pill on the node (or on the middle of the ribbon of a couple), the new ones tinted. */
  .mark {
    position: absolute;
    top: -0.1rem;
    right: 0;
    z-index: 4;
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border-strong);
    background: var(--panel);
    font-size: var(--t1);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .mark.pair {
    transform: translate(-50%, -50%);
    right: auto;
  }
  .mark.new,
  .mark.zero {
    border-color: var(--accent);
    color: var(--accent);
  }
  .mark.up {
    border-color: var(--warn);
  }
  .mark.many {
    border-color: var(--accent);
  }
  .mark.down {
    border-color: var(--muted);
    color: var(--muted);
  }
  .node.cmpnew .bar {
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 35%, transparent);
  }
  /* A topic that produces above its usual while the group reads under its own: a ring and its ratio. */
  .gapbadge {
    position: absolute;
    top: -0.1rem;
    right: 0;
    z-index: 3;
    padding: 0 var(--s1);
    border-radius: 999px;
    background: color-mix(in srgb, var(--warn) 15%, transparent);
    border: 1px solid var(--warn, var(--accent));
    font-size: var(--t1);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  /* The group that reads under its usual: its own ratio, under 1. */
  .gapbadge.slow {
    border-color: var(--muted);
    color: var(--muted);
  }
  .node.gaphit .bar {
    outline: 2px solid var(--warn, var(--accent));
    outline-offset: 2px;
  }
  /* The node selected keeps a ring round its bar. */
  .node.sel .bar {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  /* In between, a label sits over the ribbons: only the bar and the words
     catch the pointer, so that a ribbon under the label can still be read. */
  .node.mid,
  .node.mid .hit,
  .node.mid .label {
    pointer-events: none;
  }
  .node.mid .bar,
  .node.mid .label > span,
  .node.mid .trouble {
    pointer-events: auto;
  }
  .hit {
    position: absolute;
    inset: 0;
    color: var(--text);
    text-decoration: none;
  }
  /* Discreet, and on the same line as the name: a healthy family stays calm. */
  .trouble {
    position: absolute;
    top: 0;
    /* One line of the name and no more: at 12 px the counter would cover the facts under it. */
    line-height: 1.1;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 600;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    color: var(--warn-ink);
  }
  .trouble:hover {
    background: var(--layer);
  }
  /* The counter leads to another tab: its pictogram and the arrow say so. */
  .trouble {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .trouble .ext {
    opacity: 0.7;
  }
  .bad .trouble {
    color: var(--bad-ink);
  }
  .start .trouble {
    left: 0;
  }
  .end .trouble {
    right: 0;
  }
  .mid .trouble {
    left: 17px;
  }
  /* The counter over the name (see placeFlow): a line of its own above it. */
  .stacked .name {
    margin-top: 1.4em;
  }
  .start.counted .name {
    padding-left: var(--trouble-w, 4.5rem);
  }
  /* Beside, not under: the name stays a target of its own. */
  .mid.counted .label > .name {
    margin-left: var(--trouble-w, 4.5rem);
    max-width: calc(100% - var(--trouble-w, 4.5rem));
  }
  .end.counted .name {
    padding-right: var(--trouble-w, 4.5rem);
  }
  /* In a dense column the value of the lag stands at the end of the head, under the counter: the room is the head's, not the name's. */
  .end.counted .head {
    padding-right: var(--trouble-w, 4.5rem);
  }
  .end.counted .head > .name {
    padding-right: 0;
  }
  /* The name of a node in a dense column stands in its head, beside the curves. */
  .mid.counted .head > .name {
    margin-left: var(--trouble-w, 4.5rem);
    max-width: calc(100% - var(--trouble-w, 4.5rem));
  }
  .bar {
    position: absolute;
    top: 0;
    bottom: 0;
    border-radius: var(--r1);
    background: var(--role-follower);
    transition: background-color 320ms var(--ease);
  }
  .start .bar {
    right: 0;
  }
  .end .bar,
  .mid .bar {
    left: 0;
  }
  .ok .bar {
    background: var(--ok);
  }
  .warn .bar {
    background: var(--warn);
  }
  .bad .bar {
    background: var(--bad);
  }
  /* Not on colour alone: a stopped group is dashed. */
  .stopped .bar {
    background: repeating-linear-gradient(90deg, var(--bad) 0 3px, transparent 3px 5px);
    outline: 1px solid var(--bad);
  }
  .label {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
    display: flex;
    flex-direction: column;
    min-width: 0;
    line-height: 1.22;
    white-space: nowrap;
  }
  .start .label {
    right: 20px;
    left: 0;
    text-align: right;
  }
  .end .label {
    left: 20px;
    right: 0;
  }
  .mid .label {
    left: 17px;
    right: 0;
    align-items: flex-start;
  }
  .mid .label > span {
    max-width: 100%;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--panel) 82%, transparent);
  }
  /* Between its name and its facts a node leaves no gap to the ribbon under it: the facts reach two pixels up (a border that takes
     no room). Beside its words, the ribbon is read. */
  .mid .label > .facts {
    margin-top: calc(-1 * var(--s1));
    border-top: 2px solid transparent;
    background-clip: padding-box;
  }
  /* The name is never cut before the rest (A7): it goes to the next line, anywhere, three lines at most; only a longer one ends in an ellipsis
     (the card of the hover gives it whole). */
  .name {
    font-weight: 600;
    font-size: var(--t1);
    white-space: normal;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    overflow: hidden;
  }
  /* A count of producers is two words: they go to the next line whole, never a letter alone ("producteur" / "s"). */
  .name.whole {
    overflow-wrap: break-word;
  }
  /* Beside its curve, the count keeps its line: the curve goes under it, on the side of the ribbon, when both do not fit. */
  .head:has(> .name.whole) {
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  .head .name.whole {
    flex: 1 0 auto;
    max-width: 100%;
  }
  .name .muted {
    font-weight: 400;
    font-size: var(--t1);
  }
  .uncounted .name {
    font-weight: 400;
    color: var(--muted);
  }
  .node:hover .name,
  .node:focus-visible .name {
    text-decoration: underline;
  }
  .more,
  .facts {
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .warn .more,
  .warn .facts {
    color: var(--warn-ink);
  }
  .bad .more,
  .bad .facts {
    color: var(--bad-ink);
  }
  /* The lag of a group node (v25): a curve without axes and the value in the unit chosen, under the facts; in a dense
     column the facts are folded away, the value stands beside the name and the curve keeps a line of its own. */
  .l3 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin-top: var(--s1);
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: var(--s1);
    min-width: 0;
  }
  .head .name {
    flex: 1;
    min-width: 0;
  }
  /* A share group says what its ribbons are, under its node. */
  .note {
    font-size: var(--t1);
    font-style: italic;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .facts.folded {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  /* The curves of a node: Spark draws them in the colour of the state of the node. */
  .l3.row {
    margin-top: 0;
  }
  .inl {
    display: inline-flex;
    gap: var(--s1);
    flex: none;
    align-items: center;
  }
  .part {
    flex: none;
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    border-bottom: 1px dotted var(--muted);
    cursor: help;
  }
  .warn :global(.spark .ar) {
    fill: color-mix(in srgb, var(--warn) 22%, transparent);
  }
  .warn :global(.spark .ln),
  .warn :global(.spark .pre) {
    stroke: var(--warn);
  }
  .warn :global(.spark .dot) {
    fill: var(--warn);
  }
  .bad :global(.spark .ar) {
    fill: color-mix(in srgb, var(--bad) 20%, transparent);
  }
  .bad :global(.spark .ln) {
    stroke: var(--bad);
  }
  .bad :global(.spark .dot) {
    fill: var(--bad);
  }
  .cur {
    flex: none;
    font-size: var(--t1);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    min-width: 3.3rem;
    text-align: right;
  }
  .head .cur {
    min-width: 0;
    font-size: var(--t1);
  }
  .warn .cur {
    color: var(--warn-ink);
  }
  .bad .cur {
    color: var(--bad-ink);
  }
  .cur.unk {
    color: var(--muted);
    font-weight: 500;
  }
  .nolag {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--t1);
    font-style: italic;
    color: var(--muted);
    border-top: 1px dashed var(--border-strong);
    padding-top: var(--s1);
  }
  .shown {
    display: block;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .pulse-a .bar {
    animation: flow-pulse-a 900ms var(--ease) 1;
  }
  .pulse-b .bar {
    animation: flow-pulse-b 900ms var(--ease) 1;
  }
  @keyframes flow-pulse-a {
    0% {
      box-shadow: 0 0 0 0 color-mix(in srgb, var(--text) 55%, transparent);
    }
    100% {
      box-shadow: 0 0 0 9px transparent;
    }
  }
  @keyframes flow-pulse-b {
    0% {
      box-shadow: 0 0 0 0 color-mix(in srgb, var(--text) 55%, transparent);
    }
    100% {
      box-shadow: 0 0 0 9px transparent;
    }
  }
</style>
