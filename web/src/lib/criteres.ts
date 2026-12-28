// What another object reduces a screen to: « Topics » « sur le broker 3 ». Read from the address, said in the title, the same way on every
// screen. A word typed in the field of a screen is not one: it stays in its field. Pure.
import type { On } from './alertsOn';

export type CritereKind = 'broker' | 'machine' | 'rack' | 'net' | 'topic' | 'family' | 'group' | 'team' | 'tag' | 'connector' | 'cluster' | 'subject';
export interface Critere {
  /** The parameters of the address that its cross takes away. */
  params: string[];
  kind: CritereKind;
  /** The words before the name: « sur le broker ». */
  key: string;
  /** Empty when the words say it all (« sans équipe »). */
  name: string;
  /** What goes with it: a topic with the consumer groups that read it, a rack or a machine with its brokers. */
  more?: 'groups' | 'brokers';
  /** The brokers asked, for a rack or a machine that its link names: they go in the bubble. */
  brokers?: string;
}
type Query = Pick<URLSearchParams, 'get'>;
type Line = [param: string, kind: CritereKind, key: string];

const TOPICS: Line[] = [['group', 'group', 'readBy'], ['family', 'family', 'ofFamily'], ['tag', 'tag', 'tagged'], ['team', 'team', 'ofTeam']];
const GROUPS: Line[] = [['topic', 'topic', 'reading'], ['topic_family', 'family', 'readingFamily'], ['host', 'machine', 'onMachine'], ['net', 'net', 'inNet'], ['coordinator', 'broker', 'coordinatedBy'], ['family', 'family', 'ofFamily'], ['team', 'team', 'ofTeam']];

/** What the server takes for a value of the topology: another one is left out of the request (listFilters), so it reduces nothing. */
export const TOPOLOGY: Partial<Record<string, RegExp>> = { coordinator: /^\d+$/, broker: /^\d+(,\d+)*$/, net: /^[0-9a-fA-F:.]+\/\d{1,3}$/ };

/** The brokers asked; those of a rack or of a machine are told by its name, which the link gives beside them (`on=rack:par1-a`). */
const brokers = (query: Query): Critere[] => {
  const v = query.get('broker');
  const ids = v && TOPOLOGY.broker!.test(v) ? v.split(',') : [];
  if (!ids.length) return [];
  const list = ids.join(', ');
  const [, of, name] = /^(rack|host):(.+)$/.exec(query.get('on') ?? '') ?? [];
  const place = name ? KIND[of] : undefined;
  return place ? [{ params: ['broker', 'on'], kind: place[0], key: place[1], name, brokers: list }] : [{ params: ['broker'], kind: 'broker', key: `onBroker.${ids.length > 1 ? 'other' : 'one'}`, name: list }];
};
const read = (query: Query, lines: Line[]): Critere[] =>
  lines.flatMap(([param, kind, key]) => {
    const name = query.get(param);
    return !name || TOPOLOGY[param]?.test(name) === false ? [] : param === 'team' && name === '-' ? [{ params: [param], kind, key: 'noTeam', name: '' }] : [{ params: [param], kind, key, name }];
  });

export const topicCriteres = (query: Query): Critere[] => [...brokers(query), ...read(query, TOPICS)];
export const groupCriteres = (query: Query): Critere[] => [...brokers(query), ...read(query, GROUPS)];
/** The exchanges between racks, reduced to a family, a topic or a consumer group: its cross takes the choice off too, which is the same object. */
export const exchangeCriteres = (query: Query): Critere[] =>
  read(query, [['family', 'family', 'exchangesOfFamily'], ['topic', 'topic', 'exchangesOfTopic'], ['group', 'group', 'exchangesOfGroup']]).slice(0, 1).map((c) => ({ ...c, params: [...c.params, 'lu'] }));
/** The parameters of an object among those of the list of consumer groups: the others narrow the list itself. */
export const GROUP_OBJECTS = ['broker', 'on', ...GROUPS.map(([param]) => param)];

const KIND: Partial<Record<string, [CritereKind, string]>> = { broker: ['broker', 'onBroker.one'], host: ['machine', 'onMachine'], rack: ['rack', 'onRack'], topic: ['topic', 'onTopic'], group: ['group', 'onGroup'], connector: ['connector', 'onConnector'] };
/** The object of the alerts or of the events shown: the first one and those of its kind, the others being those that go with it. */
export function onCriteres(on: readonly On[] | null | undefined, params: string[]): Critere[] {
  const first = on?.[0];
  const said = first && KIND[first.kind];
  if (!said) return [];
  const same = on!.filter((o) => o.kind === first.kind);
  const rest = on!.filter((o) => o.kind !== first.kind);
  const more = rest.some((o) => o.kind === 'group') ? 'groups' : rest.length ? 'brokers' : undefined;
  return [{ params, kind: said[0], key: same.length > 1 && first.kind === 'broker' ? 'onBroker.other' : said[1], name: same.map((o) => o.name).join(', '), ...(more && { more }) }];
}

/** The object of the events: `subject` says which, `of` what it is; an old link has the subject alone, which keeps its name only. */
export function eventCriteres(query: Query): Critere[] {
  const subject = query.get('subject');
  if (!subject) return [];
  const said = KIND[query.get('of') ?? ''];
  const params = ['subject', 'of'];
  return said ? [{ params, kind: said[0], key: said[1], name: subject }] : [{ params, kind: 'subject', key: '', name: subject }];
}

/** The resource of the rights asked to the letter (`type`, `name`, `match=resource`), and the team: of the rights, of the accounts or of the quotas. */
export function securityCriteres(query: Query, tab: string): Critere[] {
  const type = query.get('type');
  const name = query.get('name');
  const out: Critere[] = [];
  if (tab === 'acls' && type && name && query.get('match') === 'resource') {
    const said = KIND[type];
    out.push({ params: ['name', 'type', 'match'], kind: said && (type === 'topic' || type === 'group') ? said[0] : 'subject', key: type === 'topic' ? 'onTopic' : type === 'group' ? 'onGroup' : 'onResource', name: type === 'topic' || type === 'group' ? name : `${type} ${name}` });
  }
  return [...out, ...read(query, [['team', 'team', 'ofTeam']])];
}

/** What the notes are about: `team:x`, `topic:x`, `cluster:x`, `general`. */
export function notesCriteres(about: string): Critere[] {
  if (about === 'general') return [{ params: ['about'], kind: 'cluster', key: 'generalNotes', name: '' }];
  const at = about.indexOf(':');
  const kind = about.slice(0, at);
  const name = about.slice(at + 1);
  if (at < 1 || !name) return [];
  const params = ['about'];
  if (kind === 'team') return [{ params, kind: 'team', key: name === '-' ? 'noTeam' : 'onTeam', name: name === '-' ? '' : name }];
  if (kind === 'cluster') return [{ params, kind: 'cluster', key: 'onCluster', name }];
  const said = KIND[kind];
  return said ? [{ params, kind: said[0], key: said[1], name }] : [];
}
