// What the right column says of the object chosen in the list of consumer groups. Pure: the words are given, no Svelte, no DOM, no clock.
// A figure that is not known is a dash or has no line, never 0. The addresses of the ways out are those of the component.
import type { Board, BoardRow, NetRow } from '../../lib/api/groups';
import { count, DASH, kilo, part, per, span } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';
import type { Picto } from '../../lib/pictos';
import { lateLevel } from '../../lib/groupFacts.ts';
import { calmKind, isLate as late } from './plan.ts';
import { familyOf } from './sizes.ts';

export interface Row { label: string; value: string; tone?: 'ok' | 'warn' | 'bad'; title?: string; testid?: string; whole?: boolean }

/** Where a way leads; `params` are those of the address of the list, or the name of the object. */
export interface Way { id: 'sheet' | 'lag' | 'members' | 'alert' | 'table' | 'topic'; params?: Record<string, string> }

export interface Said {
  icon: Picto;
  title: string;
  rows: Row[];
  ways: Way[];
  /** The consumer groups behind the object, each one chosen with a click. */
  names?: string[];
}

export interface DetailInput {
  lu: string;
  /** Those the filters keep. */
  rows: BoardRow[];
  /** Those of the axis of `lu`, empty when the board was read by another one. */
  values: NonNullable<Board['values']>;
  nets: NetRow[];
  /** The rows behind each folded line of the drawing. */
  folded: { late: BoardRow[]; calm: BoardRow[] };
  /** At a past date there is no « Alert here ». */
  past: boolean;
  /** May write alert rules. */
  mayAlert: boolean;
  words: { t: typeof t; tn: typeof tn };
  /** The verdict of a group and its colour, as the drawing says them. */
  state: (r: BoardRow) => { word: string; tone: 'ok' | 'warn' | 'bad' | 'unk' };
  icon: (r: BoardRow) => Picto;
}

const NAMES = 10;
const AXIS_ICON: Record<string, Picto> = { host: 'machine', subnet: 'subnet', broker: 'broker', topic: 'messages' };
const worn = (age: number) => (lateLevel(age) === 'bad' ? ('bad' as const) : ('warn' as const));
const oldestOf = (rows: BoardRow[]) => Math.max(0, ...rows.map((r) => r.behind?.age ?? 0));
const sum = (rows: BoardRow[], of: (r: BoardRow) => number | undefined) => rows.reduce((a, r) => a + (of(r) ?? 0), 0);
const speed = (n: number) => (n < 100 ? per(n) : kilo(n));

export function detailOf(i: DetailInput): Said | null {
  const { t, tn } = i.words;
  const at = i.lu.indexOf(':');
  if (at < 0) return null;
  const kind = i.lu.slice(0, at), value = i.lu.slice(at + 1);
  const line = (testid: string, label: string, v: string, more: Partial<Row> = {}): Row => ({ testid: `groups-detail-${testid}`, label, value: v, ...more });
  const label = (k: string) => t(`gboard.detail.${k}` as Parameters<typeof t>[0]);
  const table = (params: Record<string, string>): Way => ({ id: 'table', params: { as: 'table', ...params } });

  if (kind === 'group') {
    const r = i.rows.find((x) => x.name === value);
    if (!r) return null;
    const manual = r.coordination === 'manual', isLate = late(r), state = i.state(r);
    const reads = manual || r.members !== 0;
    const tone = isLate ? worn(r.behind!.age!) : undefined;
    const hosts = r.late_hosts ?? [];
    const msg = (n: number | undefined) => (n === undefined ? DASH : t('gboard.detail.rate', { v: speed(n) }));
    const rows: Row[] = [
      line('state', label('state'), state.word, { whole: true, tone: state.tone === 'unk' ? undefined : state.tone }),
      manual
        ? line('members', label('members'), t('gboard.row.manual'), { whole: true })
        : line('members', label('members'), r.members === undefined ? DASH : count(r.members), { tone: r.members === 0 ? 'bad' : undefined, title: r.members === undefined ? t('gboard.row.unknownMembers') : undefined }),
      ...(r.coordinator_unreachable ? [line('coordinator', t('group.roles.coordinator'), t('group.roles.unreachable', { id: r.coordinator ?? DASH }), { tone: 'bad', whole: true })] : []),
      line('topics', label('topics'), count(r.topics), { title: r.topics_by_lag?.map((x) => `${x.topic} : ${x.lag === undefined ? DASH : count(x.lag)}`).join('\n') }),
      line('lag', label('lag'), r.lag === undefined ? DASH : count(r.lag), { tone, title: r.lag === undefined ? t('gboard.row.lagUnknown') : undefined }),
      line('age', label('age'), isLate ? span(r.behind!.age! / 1000) : r.commits_refused ? t('gboard.row.refused') : calmKind(r) === 'unknown' ? t('gboard.row.ageUnknown') : t('gboard.row.upToDate'), { tone }),
      ...(reads ? [line('read', label('read'), msg(r.read)), line('produced', label('produced'), msg(r.produced))] : []),
      ...(hosts.length ? [line('machine', label(hosts.length > 1 ? 'machines' : 'machine'), hosts.map((h) => h.host).join(', '), { tone: 'bad', whole: true })] : []),
      ...(r.team ? [line('team', t('team.label'), r.team)] : []),
    ];
    const ways: Way[] = [{ id: 'sheet' }, { id: 'lag' }, ...(manual ? [] : [{ id: 'members' } as const]), ...(!i.past && i.mayAlert ? [{ id: 'alert' } as const] : [])];
    return { icon: i.icon(r), title: r.name, rows, ways };
  }

  if (kind === 'fold') {
    const list = value === 'late' ? i.folded.late : i.folded.calm;
    if (!list.length) return null;
    const oldest = oldestOf(list);
    return {
      icon: 'people',
      title: tn(value === 'late' ? 'gboard.fold.late' : 'gboard.fold.others', list.length),
      rows: [line('count', label('groups'), count(list.length)), ...(value === 'late' ? [line('age', label('age'), span(oldest / 1000), { tone: worn(oldest) })] : [])],
      ways: [table({ sort: 'behind', dir: 'desc' })],
      names: list.slice(0, NAMES).map((r) => r.name),
    };
  }

  if (kind === 'family') {
    const list = i.rows.filter((r) => familyOf(r) === value);
    if (!list.length) return null;
    const n = list.filter(late).length;
    return {
      icon: 'people',
      title: value,
      rows: [
        line('count', label('groups'), count(list.length)),
        line('late', label('late'), count(n), { tone: n ? worn(oldestOf(list)) : undefined }),
        line('partitions', label('partitions'), count(sum(list, (r) => r.partitions))),
        line('lag', label('lag'), list.some((r) => r.lag !== undefined) ? count(sum(list, (r) => r.lag)) : DASH),
      ],
      ways: [table({ family: value })],
    };
  }

  const icon = AXIS_ICON[kind];
  if (!icon) return null;
  const mine = i.values.filter((v) => v.value === value);
  const groups = [...new Set(mine.flatMap((v) => v.groups.map((g) => g.name)))];

  // No member, or an assignment of their own: what is known of it is who is there.
  if (!value) {
    return { icon, title: t(`gboard.chain.none.${kind}` as Parameters<typeof t>[0]), rows: [line('count', label('groups'), count(groups.length))], ways: [], names: groups.slice(0, NAMES) };
  }

  if (kind === 'subnet') {
    const net = i.nets.find((n) => n.net === value);
    return {
      icon,
      title: value,
      rows: [
        ...(net ? [line('machines', label('hosts'), count(net.hosts)), line('members', label('members'), count(net.members)), line('count', label('groups'), count(net.groups))] : []),
        line('late', label('late'), count(groups.length), { tone: groups.length ? 'bad' : undefined }),
      ],
      ways: [table({ net: value })],
    };
  }

  if (kind === 'topic') {
    const v = mine[0];
    const rows = v
      ? [
          line('partitions', label('partitions'), count(v.partitions)),
          ...(v.late === undefined ? [] : [line('late', label('late'), count(v.late), { tone: v.late ? ('bad' as const) : undefined })]),
          ...(v.lag === undefined ? [] : [line('lag', label('lag'), count(v.lag))]),
          ...(v.read === undefined || !v.produced ? [] : [line('read', label('readOf'), `${part(v.read, v.produced)}`)]),
        ]
      : [];
    return { icon, title: value, rows, ways: [{ id: 'topic' }, table({ topic: value })], names: groups.slice(0, NAMES) };
  }

  return null;
}
