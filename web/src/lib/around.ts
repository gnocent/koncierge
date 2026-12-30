// The box of the links of one object: the same lines in the same order wherever the object is spoken of. Pure: the words of
// each line come from its address (see ways.ts), no Svelte, no browser.
import { aboutAny, onParam, type Alerted, type On } from './alertsOn.ts';
import type { FlowState } from './api/flow';
import type { GroupDetail } from './api/groups';
import { lateLevel } from './groupFacts.ts';
import type { Way } from './ways.ts';
import { brokerList } from './zoomOn.ts';

/** A subject of the schema registry, as a box speaks of it: `open`, its page is the one in view; `query`, what the list shows. */
export interface Subject {
  name: string;
  open?: boolean;
  query?: Record<string, string>;
}

export type Target =
  /** `subject`: the box is asked for that subject, which describes this topic. */
  | { kind: 'topic'; name: string; subject?: Subject }
  /** A subject whose topic is not known. */
  | ({ kind: 'subject' } & Subject)
  /** A connector of a Connect cluster; `group`: that of a sink. */
  | { kind: 'connector'; connect: string; name: string; group?: Line; topics: string[]; total?: number }
  /** A Streams application, which is also the consumer group of its name. */
  | { kind: 'app'; name: string; group: Line }
  | { kind: 'group'; name: string }
  /** The alerts that name its machine or its rack alone are its own too: the server says so. */
  | { kind: 'broker'; ids: number[]; /** An alert of the writes: Health leads to its choice Write; the Replicas count only for the copies. */ write?: { copies: boolean } }
  /** A machine of clients; `group`: the one of its consumer groups that is looked at first. */
  | { kind: 'host'; name: string; group?: string }
  /** `hosts`: the machines of a rack. */
  | { kind: 'machine' | 'rack'; name: string; ids: number[]; hosts?: string[] }
  /** A family of topics, or a team (`-`: what no team owns): their topics and consumer groups. */
  | { kind: 'family'; name: string }
  | { kind: 'team'; name: string };

/** A consumer group of a topic, or a topic of a consumer group. `late`: the age of what it has not read there, ms; absent: not known. */
export interface Line {
  name: string;
  late?: number;
  lag?: number;
  /** What the server makes of this reading: a delay of a few seconds that only grows is no « up to date ». */
  health?: FlowState;
  /** What else is said of it, in its bubble. */
  note?: string;
  /** Nothing is told of a delay here. */
  plain?: boolean;
}

/** What is known of the object. A field that is absent was not read: it is never « none » nor 0. */
export interface Known {
  lines?: Line[];
  /** Of the consumer groups of a machine: how many there are (`lines` may be the first of them only), and the filters they were read at. */
  total?: number;
  filters?: Record<string, string>;
  /** The server says that nothing reads this topic. */
  unread?: boolean;
  /** The messages of this cluster are not open to this account. */
  closed?: boolean;
  topics?: number;
  groups?: number;
  /** Not every consumer group was read (a coordinator did not answer): `groups` is a floor. Live only. */
  groupsPartial?: boolean;
  /** A share group: it has no view of its delays nor of its members. */
  share?: boolean;
  /** Consumer groups of these brokers that are late. */
  behind?: number;
  alerts?: number;
  /** Of the consumer groups of a topic, those on which an alert sounds. */
  alerting?: string[];
}

/** The lists of topics count the technical ones too (`_schemas`, the repartitions of Streams), as the drawings do: the figure of the box is that of the list it opens. */
export const EVERY = { nature: 'all' } as const;

export type Cell = 'flow' | 'partitions' | 'messages' | 'lag' | 'members' | 'replicas' | 'health' | 'alerts' | 'events' | 'access' | 'notes';
/** The identifiers that the links of one screen keep, under names the check of the identifiers reads. */
export type Testids = Partial<Record<`${'subject' | 'self' | 'list' | 'groups' | Cell}Testid`, string>>;
type Keep = (path: string, extra?: Record<string, string | undefined>) => string;

export interface Around {
  /** Comes before the object of the box: the subject that was asked for. */
  subject?: Way;
  self?: Way;
  brokers?: { id: number; href: string }[];
  moreBrokers: number;
  /** The lines that open a list filtered on the object, each with the named objects under it. */
  /** `headless`: the lines alone, `way` being where « and more » leads. */
  lists: { way: Way; headless?: boolean; lines: (Line & { href: string; tone?: 'bad' | 'warn'; upToDate?: boolean })[]; more: number; unread?: boolean; behind?: number; /** The count is a floor. */ partial?: boolean }[];
  cells: (Way & { key: Cell; href: string })[];
}

/** The consumer groups of a topic. None read: the server alone knows whether nothing reads it or the positions are not known,
    so its state is asked, as the page of the topic does. */
export async function topicKnown(readers: { group: string; lag?: number; health?: FlowState; behind?: { age?: number; lo?: number } }[], state: () => Promise<string | undefined>): Promise<Known> {
  const lines = readers.map((r) => ({ name: r.group, late: r.behind?.age ?? r.behind?.lo, lag: r.lag, health: r.health }));
  return lines.length ? { lines } : { lines, unread: (await state()) === 'no_reader' };
}

/** The topics of a consumer group, those of the list that the box opens: with a position, and those assigned to a member without
    one, of which no delay is known. Absent: not read. */
export function groupLines(g: GroupDetail): Line[] | undefined {
  const read: Line[] = (g.readings ?? []).map((r) => ({ name: r.topic, late: r.behind?.age ?? r.behind?.lo, lag: r.health === undefined ? undefined : r.lag, health: r.health }));
  const seen = new Set(read.map((l) => l.name));
  const assigned = (g.summary.topics ?? []).filter((name) => !seen.has(name)).map((name) => ({ name }));
  return g.readings || assigned.length ? [...read, ...assigned] : undefined;
}

/** Every line is shown up to this many; past it, one less, the latest first, and how many are left. */
export const ALL = 4;
export const PILLS = 8;
/** The object of an event or of an alert, when it has a box: a topic, a consumer group, a broker. */
export function targetOf(kind: string, name: string | undefined): Target | undefined {
  if (!name) return undefined;
  if (kind === 'topic' || kind === 'group') return { kind, name };
  return kind === 'broker' && /^\d+$/.test(name) ? { kind, ids: [Number(name)] } : undefined;
}

/**
 * The object of a gesture, of a request or of a change seen, out of what it did (`action`) and its target. None when it was taken away,
 * when it names several, or when the object is of another kind.
 */
export function targetOfGesture(action: string, target: string | undefined, cluster: string, details?: unknown): Target | undefined {
  if (!target || /[,:]/.test(target)) return undefined;
  const failed = /^action\.failed\./.test(action);
  const what = action.replace(/^action\.((failed|partial|started)\.)?/, '');
  // What was taken away is no more, what could not be made never was.
  if (failed ? /^topic[._]create$/.test(what) : /^(topic|group)[._]deleted?$/.test(what)) return undefined;
  const name = target.startsWith(`${cluster}/`) ? target.slice(cluster.length + 1) : target;
  // Offsets aligned or erased are those of one consumer group, or of all those of a topic, which is then the target: the journal does not say which.
  if (/^offsets[._](align|delete)$/.test(what)) return undefined;
  if (/^offsets[._]clean$/.test(what)) return targetOf('topic', name);
  if (/^group[._]remove_member$/.test(what)) return targetOf('group', name.split('/')[0]);
  if (/^(group|offsets)[._]/.test(what) || (details as { kind?: unknown } | undefined)?.kind === 'group') return targetOf('group', name);
  if (/^(topic|messages?|catalog|critical)[._]/.test(what)) return targetOf('topic', name.split('/')[0]);
  return /^broker[._]/.test(what) ? targetOf('broker', name) : undefined;
}

/** The name an object is said by. */
export const targetName = (t: Target): string => ('name' in t ? t.name : `broker ${t.ids.join(', ')}`);

const enc = encodeURIComponent;
const pathOf = (href: string) => href.split('?')[0];

export function picked(lines: Line[], total = lines.length): { shown: Line[]; more: number } {
  const sorted = [...lines].sort((a, b) => (b.late ?? -1) - (a.late ?? -1) || (b.lag ?? -1) - (a.lag ?? -1));
  const shown = total <= ALL ? sorted : sorted.slice(0, ALL - 1);
  return { shown, more: total - shown.length };
}

/** The objects whose alerts are those of the object: a topic goes with those of its consumer groups on which one sounds, a rack or a machine with its brokers, and with the places the screen knows of them: an alert may name the machine or the rack alone. The server marks those of a broker's machine and rack as about the broker. */
export function alertsOf(target: Target, readers: string[] = []): On[] {
  const brokers = 'ids' in target ? target.ids.map((id): On => ({ kind: 'broker', name: String(id) })) : [];
  if (target.kind === 'topic') return [{ kind: 'topic', name: target.name }, ...readers.map((name): On => ({ kind: 'group', name }))];
  if (target.kind === 'group' || target.kind === 'app') return [{ kind: 'group', name: target.name }];
  // A sink is late by its consumer group.
  if (target.kind === 'connector') return [{ kind: 'connector', name: `${target.connect}/${target.name}` }, ...(target.group ? [{ kind: 'group' as const, name: target.group.name }] : [])];
  if (target.kind === 'subject' || target.kind === 'family' || target.kind === 'team') return [];
  // A machine of consumers has no alert of its own: those of the consumer group it was chosen in.
  if (target.kind === 'host') return target.group ? [{ kind: 'group', name: target.group }] : [{ kind: 'host', name: target.name }];
  if (target.kind === 'broker') return brokers;
  const hosts = [...new Set(target.hosts)].filter((h) => h && !(target.kind === 'machine' && h === target.name)).map((name): On => ({ kind: 'host', name }));
  return [{ kind: target.kind === 'rack' ? 'rack' : 'host', name: target.name }, ...hosts, ...brokers];
}

/** The alerts of the list that the screen of the alerts shows for these objects: those that are ending too. */
export const heard = (alerts: Alerted[], on: On[]): number => alerts.filter((a) => aboutAny(a, on)).length;

export function around(target: Target, o: { base: string; keep: Keep; here: string; known: Known; testids?: Testids }): Around {
  const { base, keep, known, testids = {} } = o;
  const at = (path: string, extra?: Record<string, string>) => keep(`${base}${path}`, extra);
  const cell = (key: Cell, href: string): Around['cells'][number] => ({ key, href, testid: testids[`${key}Testid`] });
  const alerts = (on: On[]) => ({ ...cell('alerts', at('/alerts', { on: onParam(on) })), count: known.alerts || undefined, tone: 'bad' as const });
  const out: Around = { moreBrokers: 0, lists: [], cells: [] };
  const own = (path: string) => {
    const href = at(path);
    // On the pages of the object, a link to itself says nothing.
    if (pathOf(href) !== o.here) out.self = { href, testid: testids.selfTestid };
    return href;
  };
  const lineOf = (l: Line, href: string): Around['lists'][number]['lines'][number] => {
    const aged = l.late === undefined ? (l.lag === 0 ? 'ok' : null) : lateLevel(l.late);
    const level = aged === 'bad' || !l.health || l.health === 'ok' ? aged : l.health;
    return { ...l, href, tone: level === 'bad' || level === 'warn' ? level : undefined, upToDate: level === 'ok' && (!!l.health || !l.lag) };
  };
  const list = (way: Way, lines: Line[] | undefined, page: (name: string) => string, unread?: boolean, total = lines?.length) => {
    const { shown, more } = picked(lines ?? [], total);
    out.lists.push({
      way: { ...way, count: total || (unread ? 0 : undefined) },
      lines: shown.map((l) => lineOf(l, page(l.name))),
      more,
      unread: !!unread && !lines?.length,
    });
  };
  const subject = (s: Subject) => {
    if (!s.open) out.subject = { href: at('/schemas', { ...s.query, subject: s.name, view: 'diff' }), testid: testids.subjectTestid };
  };
  // The consumer group of a connector or of an application: its link, then its line with its delay.
  const itsGroup = (line: Line) => {
    const href = at(`/g/${enc(line.name)}`);
    out.lists.push({ way: { href, testid: testids.groupsTestid }, lines: [lineOf(line, href)], more: 0 });
  };

  const counted = (way: Way, count?: number, behind?: number, partial?: boolean) => out.lists.push({ way: { ...way, count }, lines: [], more: 0, behind: behind || undefined, partial: partial || undefined });

  if (target.kind === 'subject') {
    subject(target);
  } else if (target.kind === 'connector') {
    const { connect, name, group, topics, total = topics.length } = target;
    const page = `/connect/${enc(connect)}/${enc(name)}`;
    own(page);
    const { shown, more } = picked(topics.map((t) => ({ name: t })), total);
    const lines = shown.map((l) => lineOf({ ...l, plain: true }, at(`/t/${enc(l.name)}`)));
    // Only the topics of a sink have a list of their own: those its consumer group reads. The lines are those it is set to read:
    // that list may be shorter, and no figure is said for it.
    if (lines.length) out.lists.push(group ? { way: { href: at('/org', { tab: 'topics', group: group.name, ...EVERY }), testid: testids.listTestid }, lines, more } : { way: { href: at(page, { view: 'flow' }) }, headless: true, lines, more });
    if (group) itsGroup(group);
    out.cells = [
      ...(group ? [cell('flow', at('/flow', { group: group.name }))] : total === 1 && topics.length ? [cell('flow', at('/flow', { topic: topics[0], level: 'topics' }))] : []),
      alerts(alertsOf(target)),
      cell('events', at('/events', { subject: `${connect}/${name}`, of: 'connector' })),
    ];
  } else if (target.kind === 'app') {
    const { name, group } = target;
    own(`/streams/${enc(name)}`);
    itsGroup(group);
    out.lists.push({ way: { href: at('/org', { tab: 'topics', group: name, ...EVERY }), testid: testids.listTestid, count: known.topics }, lines: [], more: 0 });
    out.cells = [
      cell('flow', at('/flow', { group: name })),
      cell('members', at(`/g/${enc(name)}`, { view: 'members', sub: 'machines' })),
      alerts(alertsOf(target)),
      cell('events', at('/events', { subject: name, of: 'group' })),
    ];
  } else if (target.kind === 'topic') {
    const { name } = target;
    const page = `/t/${enc(name)}`;
    if (target.subject) subject(target.subject);
    own(page);
    list({ href: at('/org', { tab: 'groups', topic: name }), testid: testids.listTestid }, known.lines, (g) => at(`/g/${enc(g)}`), known.unread);
    out.cells = [
      cell('flow', at('/flow', { topic: name, level: 'topics' })),
      cell('partitions', at(page, { tab: 'partitions' })),
      ...(known.closed ? [] : [cell('messages', at(page, { tab: 'messages' }))]),
      alerts(alertsOf(target, known.alerting)),
      cell('events', at('/events', { subject: name, of: 'topic' })),
      cell('access', at('/security', { type: 'topic', name, match: 'resource' })),
    ];
  } else if (target.kind === 'group') {
    const { name } = target;
    const page = `/g/${enc(name)}`;
    own(page);
    list({ href: at('/org', { tab: 'topics', group: name, ...EVERY }), testid: testids.listTestid }, known.lines, (t) => at(`/t/${enc(t)}`));
    out.cells = [
      // The Flow reads the older `members=1` as this choice: the group is told, with its members.
      cell('flow', at('/flow', { group: name, lu: `group:${name}` })),
      ...(known.share ? [] : [cell('lag', at(page, { view: 'topics' })), cell('members', at(page, { view: 'members' }))]),
      alerts(alertsOf(target)),
      cell('events', at('/events', { subject: name, of: 'group' })),
      cell('access', at('/security', { type: 'group', name, match: 'resource' })),
    ];
  } else if (target.kind === 'host') {
    const { name, group } = target;
    list({ href: at('/org', { tab: 'groups', ...known.filters, host: name }), testid: testids.listTestid }, known.lines, (g) => at(`/g/${enc(g)}`), false, known.total);
    out.cells = [
      ...(group ? [cell('flow', at('/flow', { group }))] : []),
      alerts(alertsOf(target)),
      ...(group ? [cell('events', at('/events', { subject: group, of: 'group' }))] : []),
    ];
  } else if (target.kind === 'family' || target.kind === 'team') {
    const { name, kind } = target;
    const of: Record<string, string> = kind === 'family' ? { family: name } : { team: name };
    const read: Record<string, string> = kind === 'family' ? { topic_family: name } : of;
    counted({ href: at('/org', { tab: 'topics', ...of, ...EVERY }), testid: testids.listTestid }, known.topics);
    counted({ href: at('/org', { tab: 'groups', ...read }), testid: testids.groupsTestid }, known.groups, known.behind, known.groupsPartial);
    out.cells =
      kind === 'family'
        ? [cell('flow', at('/flow', of))]
        : [
            cell('access', at('/security', { tab: 'users', ...of })),
            // What nobody owns has neither notes nor channels.
            ...(name === '-' ? [] : [cell('notes', at('/org', { tab: 'notes', about: `team:${name}` })), cell('alerts', at('/alerts', { view: 'channels' }))]),
          ];
  } else {
    const ids = target.ids.join(',');
    const one = target.kind === 'broker' && target.ids.length === 1 ? target.ids[0] : undefined;
    const wr = target.kind === 'broker' ? target.write : undefined;
    if (one !== undefined) own(`/b/${one}`);
    else if (target.kind !== 'broker') {
      own(`/${target.kind === 'rack' ? 'rack' : 'm'}/${enc(target.name)}`);
      out.brokers = target.ids.slice(0, PILLS).map((id) => ({ id, href: at(`/b/${id}`) }));
      out.moreBrokers = target.ids.length - out.brokers.length;
    }
    // Whose brokers these are: the title of the list names the rack or the machine, not its brokers one by one.
    const on: Record<string, string> = target.kind === 'rack' ? { on: `rack:${target.name}` } : target.kind === 'machine' ? { on: `host:${target.name}` } : {};
    counted({ href: at('/org', { tab: 'topics', broker: ids, ...on, ...EVERY }), testid: testids.listTestid }, known.topics);
    counted({ href: at('/org', { tab: 'groups', broker: ids, ...on }), testid: testids.groupsTestid }, known.groups, known.behind, known.groupsPartial);
    out.cells = [
      // The thing stays chosen on the Flow: a broker, a rack; a machine is not one of its drawing, its title names it.
      cell('flow', at('/flow', { view: 'physical', broker: brokerList(target.ids), ...(one !== undefined ? { lu: `broker:${one}` } : target.kind === 'rack' ? { lu: `rack:${target.name}` } : on) })),
      ...(one === undefined ? [] : [...(!wr || wr.copies ? [cell('replicas', at(`/b/${one}`, { tab: 'replicas' }))] : []), cell('health', at(`/b/${one}`, wr ? { tab: 'health', by: 'write' } : { tab: 'health' }))]),
      alerts(alertsOf(target)),
      // The chronicle filters on one exact object: it has none for several brokers.
      ...(one === undefined ? [] : [cell('events', at('/events', { subject: String(one), of: 'broker' }))]),
    ];
  }
  // What is a tab of the page in view is not said again. The notes are another tab of the organization, not of the object.
  out.cells = out.cells.filter((c) => c.key === 'notes' || pathOf(c.href) !== o.here);
  return out;
}
