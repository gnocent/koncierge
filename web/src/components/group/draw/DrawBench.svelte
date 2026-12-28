<script lang="ts">
  // The pieces of the drawings on fixed data, for the page of the bricks: a box, one at fault, one chosen, a name too long, a strip of ages
  // with a hole, an aged area, the hours with and without the folded margin, two ribbons; then a drawing of places, chips and flows, the
  // figure it turns around, its filters and every sign of a legend.
  import { agePaint, link, timeAxis } from '../../../lib/groupDraw';
  import type { Cells } from '../../../lib/fil';
  import { holeSpans, mirror, nice } from '../../../lib/frieze';
  import { lineScale, lineSpan, stacked } from '../../../lib/friezeLayout';
  import { bytes, num, pct, shortDate } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import AgedArea from './AgedArea.svelte';
  import Card from '../../frame/Card.svelte';
  import DrawBox from './DrawBox.svelte';
  import DrawChip from './DrawChip.svelte';
  import DrawDefs from './DrawDefs.svelte';
  import DrawFigure from './DrawFigure.svelte';
  import DrawFlow from './DrawFlow.svelte';
  import DrawObject from './DrawObject.svelte';
  import FlowLine from './FlowLine.svelte';
  import DrawPick from './DrawPick.svelte';
  import Deck from './Deck.svelte';
  import Frieze from './Frieze.svelte';
  import type { FriezeBand, FriezePill } from './frieze.types';
  import Gauge from './Gauge.svelte';
  import ObjectDetail from './ObjectDetail.svelte';
  import Sign from './Sign.svelte';
  import Strip from './Strip.svelte';
  import TimeMarks from './TimeMarks.svelte';
  import Zone from './Zone.svelte';
  import Bar from '../../lanes/Bar.svelte';
  import GesturesTall from '../../lanes/GesturesTall.svelte';
  import Glyph from '../../lanes/Glyph.svelte';
  import LaneRow from '../../lanes/LaneRow.svelte';
  import Link from '../../lanes/Link.svelte';
  import Lanes from '../../lanes/Lanes.svelte';
  import Cause from '../../lanes/Cause.svelte';
  import type { Cell, GestureRow, LaneKey, LanesData, Look, Mark, Tie, Tone } from '../../lanes/types';
  import type { Picto } from '../../../lib/pictos';

  const now = Date.UTC(2026, 11, 23, 16, 2) / 1000;
  const offsetMin = -new Date(now * 1000).getTimezoneOffset();
  // Up to date, then more and more late, with a stretch not collected.
  const cells: Cells = Array.from({ length: 96 }, (_, i) => (i >= 30 && i < 36 ? null : i < 56 ? 1500 + 300 * Math.sin(i / 5) : 1800 + (i - 56) * (i - 40) * 45));
  const ages: Cells = cells.map((v, i) => (v === null ? null : i < 56 ? 12 : (i - 56) * 420));
  const since = 56; // the columns left once the first ones are cut

  let chosen = $state(true);
  let only = $state('');
  const RACKS = ['rack0', 'rack1', 'rack2'] as const;
  const names = ['par1-a', 'par1-b', 'par1-c'];

  // A day of a broker: it stops for 25 minutes, the collection has a hole, the processor crosses a rule, the day before is compared.
  const HOUR = 3_600_000;
  const end = now * 1000;
  const from = end - 24 * HOUR;
  const N = 96;
  const stop = { from: from + 13 * HOUR, to: from + 13.5 * HOUR };
  const series = (f: (i: number) => number): Cells => Array.from({ length: N }, (_, i) => (i >= 70 && i < 78 ? null : i === 52 || i === 53 ? 0 : f(i)));
  const wrote = series((i) => (140 + 90 * Math.exp(-(((i - 24) / 9) ** 2)) + i / 3) * 1024);
  const read = series((i) => (170 + 60 * Math.exp(-(((i - 26) / 9) ** 2))) * 1024);
  const before = wrote.map((v, i) => (v === null ? null : (150 + 25 * Math.sin(i / 8)) * 1024));
  const replicas = series((i) => (i < 20 ? 87 : 95));
  const leaders = series(() => 15);
  const cpu = series((i) => 0.34 + 0.55 * Math.exp(-(((i - 90) / 7) ** 2)));
  const used = series((i) => 0.24 + 0.13 * Math.min(1, Math.max(0, (i - 12) / 10)));
  let at = $state<number | null>(null);
  let picked = $state('traffic');
  let pill = $state('stop');
  let open = $state(false);
  const col = $derived(at ?? N - 1);
  const speed = (v: number | null) => (v === null ? '—' : `${bytes(v)}/s`);
  const friezeBands = $derived<FriezeBand[]>([
    { id: 'traffic', icon: 'messages', name: 'Kafka', sub: t('bricks.frieze.traffic'), part: 3, pickable: true, rows: [{ name: t('bricks.draw.written'), values: [speed(wrote[col])] }, { name: t('bricks.draw.read'), values: [speed(read[col])] }] },
    { id: 'replicas', icon: 'crown', name: 'Leaders', sub: t('bricks.frieze.replicas'), part: 2, pickable: true, rows: [{ name: t('bricks.frieze.replicas'), values: [num(replicas[col])] }, { name: 'leaders', values: [num(leaders[col])] }] },
    { id: 'cpu', icon: 'cpu', name: t('bricks.frieze.cpu'), part: 2, pickable: true, rows: [{ name: t('bricks.frieze.cpu'), values: [cpu[col] === null ? '—' : pct(100 * cpu[col]!)], level: (cpu[col] ?? 0) >= 0.7 ? 'warn' : undefined }] },
    { id: 'disk', icon: 'disk', name: 'fleet-telemetry-data-directory-0042', sub: '2 Tio', part: 2, rows: [{ name: t('bricks.frieze.used'), values: [used[col] === null ? '—' : pct(100 * used[col]!)] }] },
    {
      id: 'around', icon: 'host', name: t('bricks.frieze.around'), part: open ? 3 : 2, rows: [],
      action: { words: t(open ? 'bricks.frieze.fold' : 'bricks.frieze.unfold'), pressed: open, onpick: () => (open = !open), testid: 'bricks-frieze-unfold' },
      lanes: (open ? [6, 7, 8] : [6, 7]).map((id) => ({ id: `broker-${id}`, name: `broker ${id}`, values: [num(id === 7 ? 1 : 0)], pickable: true })),
    },
  ]);
  const slow = series((i) => 0.2 + 0.18 * Math.sin(i / 7));
  const slowBands: FriezeBand[] = [{ id: 'slow', icon: 'messages', name: 'messages', part: 1, rows: [{ name: t('bricks.draw.written'), values: ['0,4/s'] }] }];
  const friezePills: FriezePill[] = [
    { id: 'move', from: from + 3 * HOUR, to: from + 5.5 * HOUR, icon: 'copies', words: t('bricks.frieze.move'), short: '+8' },
    { id: 'again', from: from + 4.7 * HOUR, icon: 'configuration', words: t('bricks.frieze.setting'), short: '40 Mio/s' },
    { id: 'setting', from: from + 4.5 * HOUR, icon: 'configuration', words: t('bricks.frieze.setting'), short: '40 Mio/s' },
    { id: 'stop', from: stop.from, to: stop.to, icon: 'replay', words: t('bricks.frieze.stop'), short: '25 min', tone: 'bad' },
  ];

  // The lines of an activity: the flow and its usual, brokers on one scale, consumer groups behind or stopped, a hole, a long name.
  const part = (l: Cells, f: number): Cells => l.map((v) => (v === null ? null : v * f));
  const copied = part(wrote, 0.25);
  const flowUsual = part(before, 1.05);
  const shares = [0.6, 0.27, 0.08].map((f) => ({ up: part(wrote, f), low: part(read, f) }));
  const stoppedAt = from + 15 * HOUR;
  const lagging = read.map((v, i) => (v === null ? null : wrote[i]! * (i < 40 ? 0.7 : 1)));
  let line = $state('fl-b1');
  const activity = $derived<FriezeBand[]>([
    { id: 'fl-flow', icon: 'messages', name: 'Flux', sub: 'et son habitude', min: 90, rows: [{ name: 'broker 3', values: [speed(wrote[col]), speed(read[col])] }, { name: 'recopié', values: [speed(copied[col])] }] },
    {
      id: 'fl-brokers', icon: 'host', name: 'Ses 3 brokers', section: { note: 'tous à la même échelle', common: true, cols: [{ words: 'part', align: 'start' }, { words: 'écrit/s', paint: 'produced' }, { words: 'lu/s', paint: 'read' }] }, rows: [],
      lanes: shares.map((q, i) => ({
        id: `fl-b${i + 1}`, name: `broker ${i + 1}`, values: [], pickable: true, warn: i === 0, sub: i === 0 ? 'surtout fleet-telemetry-aggregator-events-eu-west-1-0042' : undefined,
        cells: [{ words: pct([63, 29, 8][i]), tone: i === 0 ? ('warn' as const) : undefined }, { words: speed(q.up[col]) }, { words: speed(q.low[col]) }],
        min: 24, most: i === 0 ? 70 : 40, span: lineSpan(q.up, q.low),
      })),
    },
    {
      id: 'fl-topics', icon: 'messages', name: 'Les 9 topics qu’il mène', section: { note: 'chaque ligne à son échelle', cols: [{ words: 'part', align: 'start' }, { words: 'écrit/s' }] }, rows: [],
      lanes: [
        { id: 'fl-long', name: 'fleet-telemetry-aggregator-events-eu-west-1-0042', sub: '16 partitions, 38 % sur p0', values: [], pickable: true, min: 38, most: 48, cells: [{ words: pct(99) }, { words: speed(wrote[col]) }] },
        { id: 'fl-new', name: 'orders.created.v2', sub: 'collecté depuis hier', values: [], min: 38, most: 48, gap: { to: from + 9 * HOUR, words: 'pas gardé par partition' }, cells: [{ words: pct(1) }, { words: 'inconnu', muted: true }] },
        { id: 'fl-machine', name: 'une ligne par broker', values: [], min: 30, most: 40, cells: [{ words: pct(100) }, { words: speed(wrote[col]) }] },
        { id: 'fl-rest', name: 'et 8 autres topics', rest: true, values: [], min: 22, most: 30, cells: [{ words: pct(1), muted: true }, { words: '19 Kio' }] },
      ],
    },
    {
      id: 'fl-groups', icon: 'people', name: 'Ses 3 consumer groups', section: { note: 'ce qu’ils lisent ici, sur ce qui est écrit pour eux', cols: [{ words: 'retard', align: 'start' }, { words: 'lu/s' }] }, rows: [],
      lanes: [
        { id: 'fl-stopped', name: 'audit-archiver-consumer', values: [], min: 30, most: 40, cells: [{ words: '9 h', tone: 'bad' }, { words: speed(0) }] },
        { id: 'fl-late', name: 'fraud-scoring-consumer', values: [], min: 30, most: 40, cells: [{ words: '57 min', tone: 'bad' }, { words: speed(read[col]) }] },
        { id: 'fl-ok', name: 'clickstream-enricher-consumer', values: [], min: 30, most: 40, cells: [{ words: 'à jour', muted: true }, { words: speed(wrote[col]) }] },
      ],
    },
  ]);

  // The frieze of lanes on a day with a moment opened, a week, an hour without a frame, and an ongoing hole with a lane that cannot be read.
  const S = 1000;
  const laneNow = 1798013520 * S;
  const lane = (total: number | null, why?: string) => ({ total, why, items: [] });
  // The alerts of the night of broker 7, as on the drawing of Events.
  const nightAt = (h: number, m: number) => (1797991924 + (h - 3) * 3600 + (m - 12) * 60) * S;
  const alert = (id: number, from: number, to: number | undefined, tone: Tone, text: string, tie?: Tie, group?: string): Mark => ({
    id: `alert:${id}`, at: from, to, open: to === undefined, tone, text, title: text, tie,
    group: group ? { key: group, many: (n) => `${n} ${group}` } : undefined,
  });
  const night: Mark[] = [
    alert(1, nightAt(-20, 0), undefined, 'bad', 'disque presque plein'),
    ...[2, 3, 4, 5].map((i) => alert(i, nightAt(-8, i * 7), nightAt(-6, i), 'warn', 'consumer group en retard')),
    alert(6, nightAt(3, 20), undefined, 'bad', 'legacy-order-importer bloqué', 'time'),
    alert(7, nightAt(3, 13), nightAt(3, 58), 'bad', 'broker 7 perdu', 'established'),
    alert(8, nightAt(3, 19), undefined, 'warn', 'fraud-scoring en retard', 'established'),
    ...[9, 10, 11, 12, 13, 14, 15, 16].map((i) => alert(i, nightAt(3, 13), nightAt(4, 5), 'warn', `alerte close ${i}`, 'established', i < 13 ? 'partitions sous le minimum' : 'consumer groups en retard')),
  ];
  // One column an hour outside the frame of 02:36 to 04:30, one a few minutes inside it.
  const column = (at: number, step: number, i: number): Cell => ({ at, step, n: 2 + ((i * 7) % 5), warn: i % 17 === 8 ? 2 : 0, bad: i % 29 === 11 ? 1 : 0, expected: i % 13 < 3 && i < 14 ? 9 - (i % 13) * 2 : 0 });
  const outside = Array.from({ length: 48 }, (_, i) => column(nightAt(-20, i * 27), 27 * 60 * S, i)).map((c) => ({ ...c, n: c.n + (c.warn ?? 0) + (c.bad ?? 0) + (c.expected ?? 0) })).filter((c) => c.at < nightAt(2, 30) || c.at > nightAt(4, 30));
  const within = Array.from({ length: 24 }, (_, i) => column(nightAt(2, 38 + i * 4.6), 4.6 * 60 * S, i * 3)).map((c) => ({ ...c, n: c.n + (c.warn ?? 0) + (c.bad ?? 0) + (c.expected ?? 0) }));
  const mark = (id: string, from: number, to: number | undefined, tone: Tone, text: string, more: Partial<Mark> = {}): Mark => ({ id, at: from, to, tone, text, title: text, ...more });
  const works: Mark[] = [
    mark('operation:d1', nightAt(-6, 0), nightAt(-5, 5), 'grey', 'Correctifs, par1-a'),
    mark('operation:s7', nightAt(3, 12), nightAt(3, 58), 'grey', 'Redémarrage vu, pas déclaré', { look: 'seen' }),
    mark('operation:j4', nightAt(7, 30), nightAt(8, 25), 'grey', 'Réassignation'),
  ];
  const done: Mark[] = [
    ...[-16, -14.2, -13.4, -6, 11, 15].map((h, i) => mark(`gesture:${i}`, nightAt(h, 0), undefined, 'person', 'geste', { minor: true })),
    mark('gesture:6', nightAt(-9, 0), undefined, 'person', 'note', { note: true }),
    mark('gesture:7', nightAt(3, 21), undefined, 'person', 'astreinte prend 9 alertes', { row: 'astreinte' }),
    mark('gesture:8', nightAt(4, 6), undefined, 'person', 'astreinte rend les leaders', { short: 'leaders rendus', row: 'astreinte' }),
  ];
  const day1: LanesData = {
    from: 1797927120 * S, to: laneNow, now: laneNow, past: false,
    gaps: [{ from: 1797952800 * S, to: 1797958200 * S, ongoing: false }],
    focus: { kind: 'cause', id: 'event:1797991924000:broker_left', from: 1797989760 * S, to: 1797996600 * S, at: 1797991924 * S, end: 1797994711 * S, icon: 'broker', title: 'broker 7', sub: 's’arrête à 03:12', words: 'arrêté 46 min', back: 'revenu 03:58', tone: 'bad' },
    lanes: { alerts: { total: 16, items: night }, events: { total: 355, items: [], cells: outside, inner: within }, operations: { total: 3, items: works }, gestures: { total: 10, items: done } },
  };
  // The rows of the open lane of gestures on the day of the drawing of the Journal; the last account is one of many refused.
  const did = (id: string, h: number, m: number, text: string, more: Partial<Mark> = {}): Mark => mark(id, nightAt(h, m), undefined, 'person', text, more);
  const account = (key: string, items: Mark[], more: Partial<GestureRow> = {}): GestureRow => ({ key, icon: 'people', name: key, total: items.length, bad: items.filter((m) => m.tone === 'refused').length, items, ...more });
  const accounts: GestureRow[] = [
    account('data-paiements', [did('gesture:20', -13, 0, 'suppression refusée', { tone: 'refused' }), did('gesture:21', -2, 0, 'ajout de partitions'), did('gesture:22', 9, 0, 'lit des messages', { tone: 'read' })]),
    account('astreinte', [did('gesture:23', -12, 0, 'prend une alerte'), did('gesture:24', 3, 44, 'lit les logs', { tone: 'read' }), did('gesture:8', 4, 6, 'élit les leaders')], { usual: [{ from: nightAt(-19, 0), to: nightAt(-10, 0) }] }),
    account('koncierge', Array.from({ length: 30 }, (_, i) => did(`gesture:k${i}`, -18 + i * 0.6, 0, 'relevé', { tone: 'read' }))),
    account('hors de Koncierge', [did('gesture:25', -9, 0, 'topic créé', { tone: 'outside' })], { icon: 'fence', blind: true }),
  ];
  const election = {
    id: 'gesture:8', title: 'Élit les leaders', sub: '04:06, réussi', tone: 'person' as Tone,
    panel: { kind: 'cols' as const, head: ['broker', 'avant', 'après'] as [string, string, string], cols: Array.from({ length: 12 }, (_, i) => ({ name: String(i + 1), before: i === 6 ? '0' : '16', after: '15', hit: i === 6 })) },
  };
  const laneCases: { id: string; open: LaneKey; h: number; data: LanesData }[] = [
    { id: 'day', open: 'events', h: 700, data: day1 },
    { id: 'week', open: 'alerts', h: 560, data: { ...day1, from: laneNow - 7 * 24 * HOUR } },
    { id: 'hour', open: 'operations', h: 520, data: { ...day1, from: laneNow - HOUR, focus: undefined, gaps: [] } },
    { id: 'blind', open: 'gestures', h: 520, data: { ...day1, focus: undefined, gaps: [{ from: laneNow - 2 * HOUR, to: laneNow, ongoing: true }], lanes: { ...day1.lanes, operations: lane(null, 'pas lisible sur ce cluster') } } },
  ];
  // Back after the frame: said at its edge, a click opens that moment.
  laneCases.push({ id: 'beyond', open: 'events', h: 520, data: { ...day1, gaps: [], focus: { ...day1.focus!, end: nightAt(9, 0), beyond: 'revenu à 09:00 ↗', back: undefined } } });
  let laneAt = $state<number | undefined>(undefined);
  // Somebody gave the leaders back: what it closed and what it changed. Then a rolling restart and what it expects.
  laneCases.push(
    {
      id: 'journal', open: 'gestures', h: 560,
      data: {
        ...day1,
        focus: { kind: 'gesture', id: 'gesture:8', from: nightAt(3, 34), to: nightAt(5, 4), at: nightAt(4, 6), icon: 'gesture', title: 'Élit les leaders', sub: '04:06, réussi', tone: 'person' },
        lanes: { ...day1.lanes, alerts: { total: 16, items: [...night.map((m) => ({ ...m, tie: undefined })).slice(0, 5), alert(20, nightAt(3, 12), nightAt(4, 7), 'warn', 'leaders hors du préféré', 'effect')] } },
        effects: [
          { id: 'e1', at: nightAt(4, 8), text: '15 leaders rendus au broker 7', tone: 'good' },
          { id: 'e2', at: nightAt(4, 40), text: 'effet pas constaté', tone: 'unknown' },
        ],
      },
    },
    {
      id: 'rolling', open: 'operations', h: 520,
      data: {
        ...day1,
        lanes: { ...day1.lanes, alerts: { total: 16, items: night.map((m) => ({ ...m, tie: undefined })) } },
        focus: { kind: 'operation', id: 'operation:d1', from: nightAt(-7, 0), to: nightAt(-4, 0), at: nightAt(-6, 0), icon: 'operations', title: 'Correctifs, par1-a', sub: '', tone: 'grey' },
        expected: { from: nightAt(-7, 10), to: nightAt(-5, 20), text: '4 attendues, rien n’est envoyé', short: '4 attendues', from_id: 'operation:d1' },
      },
    },
  );
  const laneRows: { icon: Picto; name: string; total: number; bad?: number }[] = [
    { icon: 'broker', name: 'Brokers', total: 6 },
    { icon: 'copies', name: 'Partitions', total: 261 },
    { icon: 'people', name: 'Consumer groups', total: 83, bad: 2 },
    { icon: 'messages', name: 'fleet-telemetry-aggregator-consumer-eu-west-1-0042', total: 1200 },
    { icon: 'lock', name: 'Accès', total: 3 },
  ];
  const tones: Tone[] = ['bad', 'warn', 'info', 'expected', 'grey', 'person', 'read', 'refused', 'off', 'outside', 'pending', 'nobody'];
  const looks: { tone: Tone; look?: Look; open?: boolean; before?: boolean; words: string }[] = [
    { tone: 'bad', words: 'broker 7 perdu' },
    { tone: 'warn', words: 'en retard, encore ouverte', open: true },
    { tone: 'warn', look: 'alone', words: 'close toute seule' },
    { tone: 'bad', look: 'alone', words: 'close toute seule' },
    { tone: 'warn', look: 'seen', words: 'redémarrage vu' },
    { tone: 'grey', words: 'opération déclarée' },
    { tone: 'grey', look: 'cancelled', words: 'annulée' },
    { tone: 'grey', look: 'outside', words: 'hors de Koncierge' },
    { tone: 'expected', words: '4 attendues, rien n’est envoyé' },
    { tone: 'person', words: 'sous silence' },
    { tone: 'bad', words: 'ouverte avant l’échelle', open: true, before: true },
  ];
  const ties: { tie: Tie; n?: number }[] = [{ tie: 'established' }, { tie: 'established', n: 44 }, { tie: 'time' }, { tie: 'effect' }, { tie: 'unknown' }, { tie: 'expected' }];
  let laneChosen = $state<string | undefined>(undefined);
</script>

<section aria-labelledby="b-groupdraw" data-testid="bricks-groupdraw">
  <h2 id="b-groupdraw">{t('bricks.draw.title')}</h2>
  <DrawDefs />
  <div class="card">
    <DrawBox label={t('bricks.draw.label')} h={600}>
      {#snippet children(w)}
        {@const x0 = 16}
        {@const x1 = w - 16}
        {@const col = (x1 - x0 - 36) / 4}
        {@const axis = timeAxis({ from: now - 86400, now, x0, x1, offsetMin })}
        {@const cut = timeAxis({ from: now - (96 - since) * 900, now, short: true, x0: x0 + 96, x1, offsetMin })}
        <DrawObject x={x0} y={16} w={col} h={60} icon="broker" title="broker 1" sub="rack par1-a" />
        <DrawObject x={x0 + col + 12} y={16} w={col} h={60} icon="host" title="10.152.108.72" sub="rack par1-a" right="49 %" rightSub={t('bricks.draw.read')} level="bad" />
        <DrawPick label={t('bricks.draw.pick')} pressed={chosen} onpick={() => (chosen = !chosen)}>
          <DrawObject x={x0 + 2 * (col + 12)} y={16} w={col} h={60} icon="people" title="consumer-5" sub={t('bricks.draw.partitions')} on={chosen} />
        </DrawPick>
        <DrawObject x={x0 + 3 * (col + 12)} y={16} w={col} h={60} icon="people" title="fleet-telemetry-aggregator-consumer-eu-west-1-0042" sub={t('bricks.draw.partitions')} />

        <Strip paints={ages.map((a) => agePaint(a))} {x0} {x1} y={96} h={20} />

        <AgedArea {cells} {ages} {x0} {x1} base={270} k={100 / 90000} />
        <TimeMarks {axis} y={290} />

        <AgedArea cells={cells.slice(since)} ages={ages.slice(since)} x0={cut.x0} {x1} base={420} k={90 / 90000} />
        <TimeMarks axis={cut} y={440} folded={{ from: now - (96 - since) * 900, y0: 316, y1: 420 }} />

        <DrawObject x={x0} y={470} w={220} h={44} icon="broker" title="broker 6" />
        <DrawObject x={x0} y={534} w={220} h={44} icon="broker" title="broker 9" />
        <path d={link(x0 + 220, 477, x1 - 220, 484, 30, 30)} fill="url(#gd-late)" opacity="0.9" />
        <path d={link(x0 + 220, 550, x1 - 220, 532, 12, 24)} fill="url(#gd-ok)" opacity="0.9" />
        <DrawObject x={x1 - 220} y={470} w={220} h={108} icon="people" title="consumer-1" sub={t('bricks.draw.partitions')} />
      {/snippet}
    </DrawBox>
    <p class="signs">
      {#each ['read', 'unread', 'stuck', 'missing', 'ribbon', 'estimate', 'scale'] as const as kind (kind)}<Sign {kind} />{/each}
      <Sign paint="url(#gd-produced)" />
      {t('bricks.draw.scale')}
    </p>
  </div>
  <h3>{t('bricks.frieze.title')}</h3>
  <div class="card" data-testid="bricks-frieze">
    <Frieze
      label={t('bricks.frieze.title')}
      {from}
      {end}
      now={end}
      n={N}
      bind:at
      bands={friezeBands}
      h={640}
      chosen={pill}
      chosenBand={picked}
      onpick={(id) => (picked = id)}
      onpill={(ids) => (pill = ids[0])}
      pills={friezePills}
      pillsName={t('bricks.frieze.on')}
      marks={[{ at: from + 21 * HOUR, to: from + 23 * HOUR, words: t('bricks.frieze.mark'), tone: 'warn' }]}
      holes={holeSpans(wrote, from, end).map((q) => ({ ...q, words: t('bricks.draw.hole') }))}
      before={t('bricks.frieze.before')}
      rightNote={t('bricks.frieze.note')}
    >
      {#snippet band(id, { y, h, F, lanes })}
        {#if id === 'traffic'}
          {@const m = mirror(y + 16, h - 16, [...wrote, ...before], read)}
          {@render F.level(m.up + m.way * m.step * m.k, `${bytes(m.step)}/s`)}
          {@render F.curve(wrote, m.up, m.k, 1, { paint: 'produced', past: before })}
          {@render F.curve(read, m.low, -m.k, 1, { paint: 'read' })}
          {@render F.base(m.up)}
          {#if F.at === null}{@render F.peak(wrote, m.up, m.k, 1, (v) => speed(v), 'produced')}{/if}
          {#if wrote[F.col] !== null}{@render F.dot(m.up - wrote[F.col]! * m.k, 'produced')}{/if}
        {:else if id === 'replicas'}
          {@render F.level(y + h - nice(95) * (h / 100), num(nice(95)))}
          {@render F.curve(replicas, y + h, h, 100, { paint: 'kept' })}
          {@render F.curve(leaders, y + h, h, 100, { paint: 'produced' })}
          {@render F.base(y + h)}
          {@render F.said(F.x(from + 6 * HOUR), y + h / 2, '87 → 95')}
        {:else if id === 'cpu'}
          {@render F.curve(cpu, y + h, h, 1)}
          {@render F.level(y + h - 0.7 * h, t('bricks.frieze.rule'), { rule: true })}
          {@render F.base(y + h)}
          {#if cpu[F.col] !== null}{@render F.dot(y + h - cpu[F.col]! * h, 'plain')}{/if}
        {:else if id === 'around'}
          {#each lanes as l (l.id)}
            {@render F.sep(l.y + l.h / 2)}
            {#if l.id === 'broker-7'}{@render F.said(F.x(from + 6 * HOUR), l.y + l.h / 2 + 4, t('bricks.frieze.move'), { muted: true })}{/if}
            {#if l.id === 'broker-6'}{@render F.hole(from + 2 * HOUR, from + 5 * HOUR, l.y + 2, l.h - 4)}{/if}
          {/each}
        {:else}
          {@render F.level(y, pct(100))}
          {@render F.curve(used, y + h, h, 1, { paint: 'kept' })}
          {@render F.base(y + h)}
        {/if}
      {/snippet}
    </Frieze>
    <Frieze label={t('bricks.frieze.quiet')} {from} {end} now={end} n={N} bands={slowBands} h={160} pills={[]} pillsName={t('bricks.frieze.on')} pillsEmpty={t('bricks.frieze.quiet')}>
      {#snippet band(_, { y, h, F })}
        {@const m = mirror(y + 16, h - 16, slow, [], { step: nice, floor: 0.001 })}
        {@render F.level(m.up - m.step * m.k, `${num(m.step)}/s`)}
        {@render F.curve(slow, m.up, m.k, 1, { paint: 'produced' })}
        {@render F.base(m.up)}
      {/snippet}
    </Frieze>
  </div>
  <div class="card" data-testid="bricks-flowline">
    <Frieze label="Bandes d’activité" {from} {end} now={end} n={N} bind:at bands={activity} h={760} chosenBand={line} onpick={(id) => (line = id)} sides={{ names: 268, values: 244 }} holes={holeSpans(wrote, from, end)} marks={[{ at: stoppedAt, words: 'arrêt à 09:02', tone: 'bad', side: 'right' }]}>
      {#snippet band(id, { y, h, F, lanes, k })}
        {#if id === 'fl-flow'}
          {@const q = { up: wrote, over: copied, low: read, usualUp: flowUsual, usualLow: part(read, 0.95) }}
          {@const s = lineScale(y, h, q)}
          {@render F.level(s.base - nice(200 * 1024) * s.k, speed(nice(200 * 1024)))}
          <FlowLine {F} {y} {h} {...q} />
          {#if F.at === null}{@render F.peak(wrote, s.base, s.k, 1, (v) => speed(v), 'produced')}{/if}
        {:else if id === 'fl-brokers'}
          {#each lanes as l, i (l.id)}<FlowLine {F} y={l.y} h={l.h} {k} {...shares[i]} />{/each}
        {:else if id === 'fl-topics'}
          {#each lanes as l (l.id)}
            {#if l.id === 'fl-new'}
              <FlowLine {F} y={l.y} h={l.h} up={wrote.map((v, i) => (i < 36 ? null : v))} low={read.map((v, i) => (i < 36 ? null : v))} />
            {:else if l.id === 'fl-machine'}
              <FlowLine {F} y={l.y} h={l.h} up={shares.map((q) => q.up).reduce((a, b) => stacked(a, b))} low={shares.map((q) => q.low).reduce((a, b) => stacked(a, b))} layers={shares} />
            {:else}
              <FlowLine {F} y={l.y} h={l.h} up={wrote} low={read} usualUp={before} />
            {/if}
          {/each}
        {:else}
          {#each lanes as l (l.id)}
            {#if l.id === 'fl-stopped'}
              <FlowLine {F} y={l.y} h={l.h} wanted={wrote} low={part(wrote, 0.98)} {stoppedAt} late />
            {:else if l.id === 'fl-late'}
              <FlowLine {F} y={l.y} h={l.h} wanted={wrote} low={lagging} usualUp={before} late />
            {:else}
              <FlowLine {F} y={l.y} h={l.h} wanted={wrote} low={wrote} />
            {/if}
          {/each}
        {/if}
      {/snippet}
    </Frieze>
  </div>
  <div class="card">
    <DrawBox label={t('bricks.frieze.gauges')} h={150} minW={280}>
      {#snippet children(w)}
        {@const wide = w < 640 ? w - 32 : 320}
        <Gauge x={16} y={24} w={wide} v={0.62} was={0.5} next={0.8} warn={0.85} bad={0.95} rule={0.75} />
        <Gauge x={16} y={64} w={wide} h={10} v={0.97} warn={0.85} bad={0.95} />
        <Gauge x={16} y={96} w={wide} h={10} v={0} warn={0.85} bad={0.95} blind />
        {#if w >= 640}
          <Deck x={w - 260} y={16} cells={[0.52, 0.55, 0.55, 0.6, 0.62, null, 0.68, 0.7, 0.72, 0.74]} from={end - 15 * 24 * HOUR} {end} now={end} warn={0.85} bad={0.95} dates={[{ at: end + 4 * 24 * HOUR, words: shortDate(end + 4 * 24 * HOUR), level: 'bad' }, { at: end + 9 * 24 * HOUR, words: shortDate(end + 9 * 24 * HOUR), level: 'warn' }]} />
        {/if}
      {/snippet}
    </DrawBox>
  </div>
  <h3>{t('bricks.draw.places')}</h3>
  {#snippet leader()}<Sign kind="icon" icon="crown" />{/snippet}
  {#snippet copy()}<Sign kind="chip" tint="rack0" small />{/snippet}
  {#snippet gone()}<Sign kind="chip" tint="bad" dashed />{/snippet}
  {#snippet late()}<Sign kind="chip" tint="warn" />{/snippet}
  {#snippet flow()}<Sign kind="flow" tint="produced" />{/snippet}
  {#snippet guess()}<Sign kind="line" tint="read" dashed />{/snippet}
  {#snippet off()}<Sign kind="off" />{/snippet}
  {#snippet hole()}<Sign kind="missing" />{/snippet}
  {#snippet aim()}<Sign kind="mark" />{/snippet}
  <Card
    testid="bricks-draw-card"
    titre={t('bricks.draw.places')}
    filtres={[
      { id: 'late', texte: t('bricks.draw.late'), compte: '2', signe: late, on: only === 'late', testid: 'bricks-draw-late' },
      { id: 'gone', texte: t('bricks.draw.gone'), compte: '1', signe: gone, on: only === 'gone', testid: 'bricks-draw-gone' },
    ]}
    onfiltre={(id) => (only = only === id ? '' : id)}
    legende={[
      { signe: leader, texte: 'leader' },
      { signe: copy, texte: t('bricks.draw.copy') },
      { signe: flow, texte: t('bricks.draw.written') },
      { signe: guess, texte: t('bricks.draw.guess') },
      { signe: off, texte: t('bricks.draw.off') },
      { signe: hole, texte: t('bricks.draw.hole') },
      { signe: aim, texte: t('bricks.draw.aim') },
    ]}
  >
    <DrawBox label={t('bricks.draw.places')} h={420}>
      {#snippet children(w)}
        {@const wide = (w - 56) / 3}
        <DrawObject x={16} y={16} w={220} h={60} icon="messages" title="orders.checkout" sub={t('bricks.draw.partitions')} />
        <DrawFigure x={w / 2} y={44} value="6 h 12" words={t('bricks.draw.late')} level="bad" />
        <DrawObject x={w - 236} y={16} w={220} h={60} icon="people" title="order-service" level="stale" sub={t('bricks.draw.off')} />
        {#each RACKS as rack, i (rack)}
          {@const x = 16 + i * (wide + 12)}
          <DrawFlow points={[{ x: 236, y: 46, w: 26 }, { x: x + wide / 2, y: 128, w: 14 + 6 * i }]} tint={i === 1 ? 'warn' : 'produced'} strong={i === 1} on={i === 2} missing={i === 0} />
          <Zone {x} y={130} w={wide} h={260} tint={rack} icon="rack" title={names[i]} right={t('bricks.draw.partitions')} edge={i === 0 ? 'left' : i === 1 ? 'top' : 'right'} level={i === 1 ? 'warn' : undefined} on={i === 2} />
          {#each Array.from({ length: 3 }, (_, n) => n) as n (n)}
            <DrawObject x={x + 16} y={168 + n * 72} w={wide - 32} h={60} icon="broker" title={`broker ${i * 3 + n + 1}`} level={i === 1 && n === 1 ? 'off' : undefined} />
            {#each Array.from({ length: 4 }, (_, p) => p) as p (p)}
              <DrawChip
                x={x + wide - 170 + p * 36}
                y={198 + n * 72}
                w={30}
                tint={rack}
                text={`p${p + i}`}
                level={i === 0 && n === 0 && p < 2 ? (p ? 'warn' : 'bad') : undefined}
                ghost={i === 2 && n === 0 && p === 3}
                missing={i === 1 && n === 2}
                on={i === 2 && n === 1 && p === 1}
                bubble={`p${p + i}`}
              />
            {/each}
          {/each}
        {/each}
      {/snippet}
    </DrawBox>
  </Card>
  <h3>Frise à voies</h3>
  {#each laneCases as k (k.id)}
    <div class="card lanes" style="height: {k.h}px" data-testid="bricks-lanes-{k.id}">
      <Lanes data={k.data} open={k.open} chosen={laneChosen} onpick={(id) => (laneChosen = id ?? undefined)} onfocus={(at) => (laneAt = at)}>
        {#snippet tall(ctx)}
          {@const rh = (ctx.h - 36) / laneRows.length}
          {#if k.id === 'journal' || k.id === 'blind'}
            <GesturesTall {ctx} rows={accounts} rest={{ n: 56, total: 140, bad: 3 }} opened={k.id === 'journal' ? election : undefined} />
          {:else}
            {#each laneRows as r, i (r.name)}
              <LaneRow {ctx} y={ctx.y + 32 + i * rh} h={rh} {...r} />
            {/each}
          {/if}
          {#if k.id === 'rolling'}<g data-anchor={void ctx.anchor('operation:d1', ctx.x(ctx.focus!.at), ctx.y + 32 + rh / 2)}></g>{/if}
          {#if k.open === 'events' && ctx.focus}<Cause {ctx} y={ctx.y + 32 + rh / 2} h={Math.min(44, rh - 4)} />{/if}
        {/snippet}
        {#snippet header()}<input placeholder="Objet, compte…" aria-label="Objet, compte" />{/snippet}
      </Lanes>
    </div>
  {/each}
  {#if laneAt !== undefined}<p data-testid="bricks-lanes-at">{shortDate(laneAt)}</p>{/if}
  <div class="card" data-testid="bricks-lanes-pieces">
    <DrawBox label="Pièces de la frise à voies" h={300}>
      {#snippet children()}
        {#each looks as l, i (i)}
          <Bar x={60} to={300} y={12 + i * 22} h={17} tone={l.tone} look={l.look} open={l.open} before={l.before ? 72 : undefined} title={l.words} />
          <text x={l.before ? 84 : 67} y={25 + i * 22} font-size="12">{l.words}</text>
        {/each}
        <line x1="380" x2="380" y1="20" y2="60" stroke="var(--text)" />
        {#each ties as k, i (i)}
          <Link from={{ x: 380, y: 40, h: 30 }} to={{ x: 520, y: 80 + i * 34 }} tie={k.tie} n={k.n} />
          <text x="528" y={84 + i * 34} font-size="12">{k.tie}{k.n ? `, ${k.n}` : ''}</text>
        {/each}
        {#each tones as tone, i (tone)}
          <Glyph {tone} x={700} y={20 + i * 22} />
          <text x="716" y={24 + i * 22} font-size="12">{tone}</text>
        {/each}
      {/snippet}
    </DrawBox>
  </div>
  <div class="card side">
    <ObjectDetail
      icon="host"
      title="fleet-telemetry-aggregator-consumer-eu-west-1-0042"
      sub="rack par1-a"
      rows={[
        { label: t('bricks.draw.partitions'), value: 'p0, p1' },
        { label: t('bricks.draw.read'), value: '49 %', tone: 'bad' },
      ]}
      actions={[
        { text: t('bricks.draw.pick'), onclick: () => (chosen = true) },
        { text: t('bricks.draw.move'), onclick: () => {}, shut: t('bricks.draw.shut') },
      ]}
      links={[{ href: '#b-groupdraw', name: t('bricks.draw.pick'), icon: 'people' }]}
    />
  </div>
</section>

<style>
  h2 {
    margin: var(--s4) 0 var(--s2);
    font-size: var(--t3);
  }
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
    font-weight: 500;
    color: var(--muted);
  }
  .signs {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3);
    margin: 0;
    padding: var(--s3);
  }
  .card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--r2);
  }
  .lanes {
    display: flex;
    flex-direction: column;
    margin-bottom: var(--s3);
    padding: var(--s2) 0;
  }
  .side {
    width: 260px;
    margin-top: var(--s3);
    padding: var(--s3);
  }
</style>
