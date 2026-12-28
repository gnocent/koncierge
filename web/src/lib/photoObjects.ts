// The photo of a group or of a topic, as its screen shows it (figure 1 of the mock-up): the facts in a few lines, the worst partitions as bars,
// the date of the reading and a link to the screen. Pure: the words and the way a figure is written are given, so that a test runs it alone.
// Never a message of Kafka, never a member's name (the lines hold counts, the bars hold partitions).
import type { BrokerDetail, ChronicleKind, ConnectTotals, GroupDetail, MessagePhotoBar, MessagePhotoBody, TopicDetail } from './api';

/** The words: `n`, when given, picks the singular or the plural of the key (the screen's language decides). */
export type Say = (key: string, vars?: Record<string, string | number>, n?: number) => string;
export type Figure = (n: number) => string;

const BARS = 8;
/** The server refuses a photo with more lines. */
const LINES = 20;
const enc = encodeURIComponent;
const cut = (s: string, max: number): string => (Array.from(s).length <= max ? s : `${Array.from(s).slice(0, max - 1).join('')}…`);
/** The link always carries the date of the reading: opened later, the screen shows the object as it was then, not as it is. */
const link = (cluster: string, rest: string, d: { at: number }): string => `/c/${enc(cluster)}${rest}?at=${d.at}`;

/** The photo of a group: its state and its lag in lines, its partitions most behind as bars (those the search of the page keeps, said when it is set). */
export function groupPhoto(g: GroupDetail, cluster: string, t: Say, fig: Figure, state: (s: string) => string = (s) => s, o: { filter?: string; when?: (ms: number) => string } = {}): MessagePhotoBody {
  const name = g.group.name;
  const bars: MessagePhotoBar[] = (g.positions ?? [])
    .filter((p) => (p.lag ?? 0) > 0)
    .sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0))
    .slice(0, BARS)
    .map((p) => ({ label: cut(`${p.topic} ${p.partition}`, 80), value: p.lag as number, text: fig(p.lag as number) }));
  const lines = [t('photoObj.group', { state: state(g.group.state), members: t('photoObj.members', {}, g.group.members?.length ?? 0) })];
  // The lag stands on the offsets as they were read, which can be older than the screen: said, with the hour.
  if (g.summary.lag !== undefined) lines.push(g.offsets_at && g.offsets_at !== g.at ? t('photoObj.lagAt', { lag: fig(g.summary.lag), when: (o.when ?? String)(g.offsets_at) }) : t('photoObj.lag', { lag: fig(g.summary.lag) }));
  // The page only holds the positions whose topic matches its search: the bars are those, and the photo says so.
  if (o.filter) lines.push(t('photoObj.filtered', { filter: o.filter }));
  return { kind: 'group', clusters: [cluster], object: cut(name, 300), at: g.at, title: cut(name, 200), lines, ...(bars.length ? { bars } : {}), link: link(cluster, `/g/${enc(name)}`, g) };
}

/** The photo of a topic: its partitions, its replication and what is not whole, in lines. */
export function topicPhoto(d: TopicDetail, cluster: string, t: Say): MessagePhotoBody {
  const s = d.summary;
  const lines = [t('photoObj.topic', { partitions: t('photoObj.partitions', {}, s.partitions), replication: s.replication, min: s.min_isr })];
  const bad = [s.under_replicated > 0 ? t('photoObj.underRep', {}, s.under_replicated) : '', s.offline > 0 ? t('photoObj.offline', {}, s.offline) : ''].filter(Boolean);
  if (bad.length) lines.push(t('photoObj.topicBad', { what: bad.join(', ') }));
  return { kind: 'topic', clusters: [cluster], object: cut(s.name, 300), at: d.at, title: cut(s.name, 200), lines, link: link(cluster, `/t/${enc(s.name)}`, d) };
}

/** The photo of a broker: where it is, what it carries and what is not well with it, in lines. */
export function brokerPhoto(b: BrokerDetail, cluster: string, t: Say, fig: Figure): MessagePhotoBody {
  const lines = [t('photoObj.broker', { host: b.host, port: b.port, replicas: b.replicas, leaders: b.leaders })];
  if (b.rack) lines.push(t('photoObj.brokerRack', { rack: b.rack }));
  if (b.fenced || b.lost) lines.push(t(b.fenced ? 'photoObj.brokerFenced' : 'photoObj.brokerLost'));
  if (b.out_of_isr > 0) lines.push(t('photoObj.brokerOut', {}, b.out_of_isr));
  if (b.led_lag !== undefined) lines.push(t('photoObj.lag', { lag: fig(b.led_lag) }));
  const title = `Broker ${b.id}`;
  return { kind: 'broker', clusters: [cluster], object: String(b.id), at: b.at, title, lines, link: link(cluster, `/b/${b.id}`, b) };
}

/** What a curve gives for its photo: its title, a line of facts, its image (a PNG, base64). */
export interface CurveTake {
  title: string;
  lines: string[];
  image: string;
}

const ROUTE: Partial<Record<ChronicleKind, string>> = { group: '/g/', topic: '/t/', broker: '/b/' };

/** The photo of the list of the connectors: what its figures say, counted over every connector whatever the filters. */
export function connectPhoto(totals: ConnectTotals, cluster: string, at: number, t: Say, fig: Figure): MessagePhotoBody {
  const lines = [
    t('photoObj.connect', { connectors: t('photoObj.connectors', {}, totals.connectors), failed: fig(totals.failed?.n ?? 0) }),
    t('photoObj.connectTasks', { running: fig(totals.tasks_running), total: fig(totals.tasks) }),
  ];
  // A lag that no sink gave is not written as 0.
  if (totals.lag !== undefined) lines.push(t('photoObj.lag', { lag: fig(totals.lag) }));
  return { kind: 'screen', clusters: [cluster], object: 'connect', at, title: 'Connect', lines, link: link(cluster, '/connect', { at }) };
}

/** The photo of the schemas of a cluster, or of one subject: the lines its screen says, each already in words. */
export function schemaPhoto(cluster: string, at: number, title: string, lines: string[], subject?: string): MessagePhotoBody {
  const of = subject ? `subject=${enc(subject)}&` : '';
  return { kind: 'screen', clusters: [cluster], object: cut(subject ?? 'schemas', 300), at, title: cut(title, 200), lines, link: `/c/${enc(cluster)}/schemas?${of}at=${at}` };
}

/** The photo of a curve at the point the person marked: the image as the page draws it, and the screen of the object dated at that point. */
export function curvePhoto(c: CurveTake, cluster: string, kind: ChronicleKind, name: string, at: number, sub = ''): MessagePhotoBody {
  // `sub` is the topic of a curve of a group on a topic (the crossing): the object, the title and the link name it.
  const rest = ROUTE[kind] ? `${ROUTE[kind]}${enc(name)}${sub ? `/t/${enc(sub)}` : ''}` : '';
  const object = sub ? `${name} / ${sub}` : name;
  const title = kind === 'cluster' || c.title.includes(object) ? c.title : `${object} · ${c.title}`;
  return { kind: 'curve', clusters: [cluster], object: cut(object, 300), at, title: cut(title, 200), lines: c.lines, link: link(cluster, rest, { at }), image: c.image };
}

/** Whether two photos are the same one: the same kind of photo, of the same object of the same cluster (the link names the screen), under the same title, at the same date. */
export function samePhoto(a: MessagePhotoBody, b: Pick<MessagePhotoBody, 'kind' | 'clusters' | 'object' | 'title' | 'at' | 'link'>): boolean {
  return a.kind === b.kind && (a.link ?? '') === (b.link ?? '') && (a.object ?? '') === (b.object ?? '') && a.title === b.title && a.at === b.at && (a.clusters ?? []).join(',') === (b.clusters ?? []).join(',');
}

/** How many photos of the mail are of this object (« a déjà 2 photos »), whatever their title. */
export function takenOf(pieces: Pick<MessagePhotoBody, 'clusters' | 'object'>[], cluster: string, object: string): number {
  return pieces.filter((p) => p.object === object && (p.clusters ?? []).includes(cluster)).length;
}

/** A PNG as base64, for the body of a photo. */
export async function pngBase64(png: Blob): Promise<string> {
  const bytes = new Uint8Array(await png.arrayBuffer());
  let s = '';
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}

/** The photo of a screen headed by a verdict and figures: what they say, in lines; a figure that is not known is left out. */
export function screenPhoto(cluster: string, rest: string, object: string, at: number, verdict: { nom: string; texte: string }, figures: { valeur: string; libelle: string; indisponible?: boolean }[]): MessagePhotoBody {
  const lines = [`${verdict.nom} · ${verdict.texte}`, ...figures.filter((f) => !f.indisponible).map((f) => `${f.valeur} ${f.libelle}`)]
    .slice(0, LINES)
    .map((l) => cut(l, 300));
  return { kind: 'screen', clusters: [cluster], object: cut(object, 300), at, title: cut(object, 200), lines, link: link(cluster, rest, { at }) };
}
