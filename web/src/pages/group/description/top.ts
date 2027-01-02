// The answer and the figures at the head of the Description tab: the first case that applies. Pure: the words are given, no Svelte, no DOM,
// no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { GroupDetail } from '../../../lib/api/groups';
import type { ResourceAccess } from '../../../lib/api/security';
import { duration } from '../../../lib/format.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';
import { count, DASH, list, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { MemberShare } from '../../../lib/memberShare.ts';
import { manualSaid } from '../activity/top.ts';
import { unreadTopics } from '../activity/facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href'>;

/** What the slow reading says of a topic; an absent figure is not known. */
export interface TopicInfo { producers?: number; meanSize?: number; retentionMs?: number }

/** Beyond this, the partitions that wait are counted, not named. */
const NAMED = 3;

export function topline({ model, share, group, access, accessDeclared = false, at, narrow, phone = false, words }: {
  model: GroupModel;
  share: MemberShare;
  group: GroupDetail;
  /** undefined or null: not read. */
  access?: ResourceAccess | null;
  /** What happens without an ACL comes from a declaration: the brokers do not say it. */
  accessDeclared?: boolean;
  /** By name of topic; no figure of the head comes from it, the boxes of the topics do. */
  topics?: Record<string, TopicInfo>;
  /** The date of the view, ms; undefined: live. */
  at?: number;
  narrow: boolean;
  /** A tile of half a phone: the commit interval is cut short. */
  phone?: boolean;
  words: Words;
}): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const n = model.members.length;
  const partitions = model.total.partitions;
  const lost = !n && !!group.coord_lost;
  const past = at !== undefined;

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id,
    testid: `group-description-${id}`,
    libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true } : {}),
  });
  const many = tn('gdescription.top.partitions', partitions, { count: count(partitions) });

  const protocol = (): TopItem => {
    const s = group.summary;
    const type = s.type ?? group.group.type ?? s.protocol_type ?? null;
    if (model.manual) return tile('protocol', type ? t('gdescription.top.manual', { type }) : null, t('gdescription.top.picks'), { testid: 'group-description-protocol' });
    const strategy = s.protocol || null;
    const epoch = share.epoch;
    const testid = epoch === null ? 'group-description-protocol' : 'group-identity-epoch';
    if (narrow && strategy && type) return tile('protocol', strategy, t('gdescription.top.strategy', { type }), { testid });
    const label = epoch !== null ? t('gdescription.top.epoch', { epoch }) : t(strategy ? 'gdescription.top.protocol' : type ? 'gdescription.top.noStrategy' : 'gdescription.top.noProtocol');
    return tile('protocol', type && strategy ? `${type}, ${strategy}` : (type ?? strategy), label, { testid });
  };

  const session = (): TopItem[] => {
    const declared = Object.values(group.timeouts ?? {});
    const known = (l: (number | undefined)[]) => l.filter((v): v is number => v !== undefined);
    let sessions = known(declared.map((d) => d.session_ms));
    if (!sessions.length) sessions = Object.values(group.session_timeouts ?? {});
    if (!sessions.length) return [];
    const [a, b] = [duration(Math.min(...sessions)), duration(Math.max(...sessions))];
    // « 10 à 45 s »: the unit is written once when both have the same.
    const unit = / (\S+)$/.exec(b)?.[1];
    const said = a === b ? a : t('gdescription.top.range', { a: unit && a.split(' ').length === 2 && a.endsWith(` ${unit}`) ? a.slice(0, -unit.length - 1) : a, b });
    const rebalances = known(declared.map((d) => d.rebalance_ms));
    const bubble = [declared.some((d) => d.session_high) ? t('gdescription.top.sessionHigh') : '', declared.some((d) => d.rebalance_high) ? t('gdescription.top.rebalanceHigh') : ''].filter(Boolean).join(' ');
    return [tile('session', t('gdescription.top.session', { d: said }), rebalances.length ? t('gdescription.top.rebalance', { d: duration(Math.max(...rebalances)) }) : t('gdescription.top.noRebalance'), bubble ? { bulle: bubble } : {})];
  };

  const reprocess = (): TopItem => {
    const testid = 'group-reprocess';
    // A manual group has no member to time: when a position last moved says more.
    if (model.manual && n) {
      const moved = model.rows.map((x) => x.lastAdvance).filter((v): v is number => v !== null);
      return tile('reprocess', moved.length ? when(Math.max(...moved), model.now) : null, t('gdescription.top.position'), { testid });
    }
    if (past) return tile('reprocess', null, t('gdescription.top.live'), { testid, bulle: t('gdescription.top.live') });
    const r = group.summary.reprocess;
    if (r) {
      const label = r.messages ? tn(narrow ? 'gdescription.top.againShort' : 'gdescription.top.again', r.messages, { count: count(r.messages) }) : t(narrow ? 'gdescription.top.noneAgainShort' : 'gdescription.top.noneAgain');
      return tile('reprocess', t(phone ? 'gdescription.top.everyShort' : 'gdescription.top.every', { d: duration(r.every_ms) }), label, { testid });
    }
    const reason = group.summary.reprocess_reason;
    const why = reason ? t(`group.reprocess.why.${reason}` as 'group.reprocess.why.idle') : undefined;
    const advances = model.rows.map((x) => x.lastAdvance).filter((v): v is number => v !== null);
    // It reads nothing: since when it has not read says more than the window it does not have.
    // Quiet with nothing unread is no fault: red only without any member, or with messages waiting.
    const waiting = model.total.lag;
    const niveau = !n || (waiting ?? 0) > 0 ? 'bad' : undefined;
    if ((!n || reason === 'idle') && advances.length) return tile('reprocess', t('gdescription.top.since', { time: when(Math.max(...advances), model.now) }), t(n && waiting === 0 ? 'gdescription.top.readNothing' : 'gdescription.top.lastRead'), { testid, ...(niveau ? { niveau } : {}), ...(why ? { bulle: why } : {}) });
    return tile('reprocess', null, t(reason === 'idle' ? 'gdescription.top.validation' : 'gdescription.top.againUnknown'), { testid, ...(why ? { bulle: why } : {}) });
  };

  const team = (): TopItem => {
    const name = group.summary.team;
    return tile('team', name ? t('gdescription.top.team', { team: name }) : t('gdescription.top.noTeam'), t(narrow ? 'gdescription.top.teamShort' : 'gdescription.top.teamLabel'), { testid: 'group-desc-team' });
  };

  const accounts = (): TopItem => {
    const testid = 'group-desc-access';
    if (past) return tile('access', null, t('gdescription.top.live'), { testid, bulle: t('gdescription.top.live') });
    if (!access) return tile('access', null, t('gdescription.top.accountsLabel'), { testid, bulle: t('gdescription.top.accountsUnread') });
    const who = access.principals ?? [];
    if (access.no_acl && !who.length) {
      const open = t(`gdescription.top.noAcl.${access.fallback ?? 'unknown'}`);
      return tile('access', t('gdescription.top.noAcl'), accessDeclared ? t('gdescription.top.noAcl.declared', { value: open }) : open, { testid, ...(accessDeclared ? { bulle: t('gdescription.top.noAcl.declaredHelp') } : {}) });
    }
    const can = who.filter((p) => p.rights.some((r) => r.operation === 'Read' && r.effect === 'allow')).length;
    const label = !can ? t('gdescription.top.noneRead') : can < who.length ? tn('gdescription.top.someRead', can, { can, total: who.length }) : tn('gdescription.top.allRead', can);
    return tile('access', tn('gdescription.top.accounts', who.length, { count: count(who.length) }), label, { testid });
  };

  // Of a group whose coordinator is lost, Kafka tells no member: that is not "no member".
  if (lost) return { verdict: { niveau: 'mute', nom: t('gdescription.top.unknown'), texte: t('gdescription.top.coordLost') }, items: [tile('members', t('gdescription.top.membersUnknown'), t('gdescription.top.membersWord')), protocol(), team(), accounts()] };

  const items = () => [protocol(), ...(model.manual ? [] : session()), reprocess(), team(), accounts()];
  // Judged stopped, a manual group reads like any group nobody reads; else its reader is not known.
  if (model.manual && n) {
    const s = group.summary;
    const read = t('gdescription.top.read', { topics: tn('gdescription.top.topics', model.topics.length, { count: model.topics.length }), partitions: many });
    const bulle = manualSaid(s, at, words);
    return { verdict: { niveau: s.active === 'active' ? 'note' : 'mute', nom: t('gd.undeclared'), texte: read, ...(bulle ? { bulle } : {}) }, items: items() };
  }
  if (!n) return { verdict: { niveau: 'bad', nom: t('gdescription.top.noMember'), texte: tn('gdescription.top.nobody', partitions, { partitions: many }) }, items: items() };

  const crew = t(narrow ? 'gdescription.top.crewShort' : 'gdescription.top.crew', { members: tn('gdescription.top.members', n), machines: tn('gdescription.top.machines', model.machines.length) });
  const say = (niveau: Verdict['niveau'], nom: string, texte: string) => ({ verdict: { niveau, nom, texte }, items: items() });

  // At a date long past the partitions are not kept: 0 would read as « it reads nothing ».
  if (past && !partitions) return say('note', crew, t('gdescription.top.notKept'));

  const free = model.rows.filter((r) => r.member === null);
  if (free.length) return say('warn', free.length > NAMED ? tn('gdescription.top.waitsMany', free.length, { count: count(free.length) }) : tn('gdescription.top.waits', free.length, { list: list(free.map((r) => `p${r.partition}`)) }), crew);

  const dead = unreadTopics(model).length;
  if (dead) return say('bad', dead === model.topics.length ? t('gdescription.top.noTopic') : tn('gdescription.top.dead', dead, { total: model.topics.length }), crew);

  // Members that hold nothing while there are partitions enough for all: the share is at fault.
  const idle = partitions >= n ? model.members.filter((m) => !m.partitions).length : 0;
  if (idle) return say('warn', tn(narrow ? 'gdescription.top.idleShort' : 'gdescription.top.idle', idle, { idle, total: n }), tn('gdescription.top.others', n - idle, { count: count(partitions) }));

  if (model.total.undated) return say('mute', tn('gdescription.top.undated', model.total.undated), crew);

  // A large group says its topics in the head of its drawing: its line has no room for them.
  const read = model.crowd ? many : t('gdescription.top.read', { topics: tn('gdescription.top.topics', model.topics.length, { count: model.topics.length }), partitions: many });
  return say('note', crew, group.group.state === 'Stable' && !model.restless ? t('gdescription.top.stable', { read }) : read);
}
