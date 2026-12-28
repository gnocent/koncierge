// What the right column says of a machine or of a member of a consumer group: the same lines, in the same order, in its six tabs. Pure: the
// words are given, no Svelte, no DOM. A figure that is not measured is a dash that says why, never 0. Times are in seconds.
import { keepsUp, lateLevel } from './groupFacts.ts';
import { pastOnly, shareOfLag, type GroupModel, type Machine, type Member, type Row } from './groupModel.ts';
import { shortTime } from './format.ts';
import { count, DASH, kilo, list, part, per, span } from './groupSay.ts';
import type { t as T } from './i18n';

export type HolderId = 'machine' | 'rack' | 'members' | 'partitions' | 'late' | 'read' | 'produced' | 'lag' | 'oldest' | 'shareLoad' | 'shareLag';
export interface HolderLine { id: HolderId; label: string; value: string; tone?: 'warn' | 'bad'; title?: string; testid?: string; whole?: boolean }

/** Past this many partitions, or over several topics, they are counted and the bubble names them. */
const NAMED = 5;
const LISTED = 60;
const TOPICS = 8;

/** The ink of what is late: amber under 5 minutes, red from there on; none when nothing is. */
export const lateTone = (of: { late: number | boolean; behind: number | null }): 'warn' | 'bad' | undefined =>
  !of.late ? undefined : lateLevel((of.behind ?? 0) * 1000) === 'warn' ? 'warn' : 'bad';

function named(rows: Row[], whole: number): { value: string; title?: string } {
  const by = new Map<string, string[]>();
  for (const r of rows) by.set(r.topic, [...(by.get(r.topic) ?? []), `p${r.partition}`]);
  if (rows.length < whole || !rows.length || rows.length > LISTED || by.size > TOPICS) return { value: count(whole) };
  if (by.size === 1 && rows.length <= NAMED) return { value: list([...by.values()][0]) };
  return { value: count(whole), title: by.size === 1 ? [...by.values()][0].join(', ') : [...by].map(([topic, l]) => `${topic}: ${l.join(', ')}`).join('\n') };
}

export function holderLines(of: Machine | Member, model: GroupModel, { t }: { t: typeof T }): HolderLine[] {
  const machine = 'members' in of ? of : null;
  const member = machine ? null : (of as Member);
  const tone = lateTone(of);
  const line = (id: HolderId, label: string, value: string, more: Partial<HolderLine> = {}): HolderLine => ({ id, label, value, ...more });
  const figure = (id: HolderId, label: string, v: number | null, say: (v: number) => string, more: Partial<HolderLine> = {}): HolderLine =>
    v === null ? line(id, label, DASH, { title: t('gfilter.d.unmeasured') }) : line(id, label, say(v), more);
  const rate = (v: number) => t('gfilter.rate', { v: per(v) });
  const several = (machine ? model.machines : model.members).length > 1;
  const held = named(of.rows, of.partitions);
  const late = named(of.rows.filter((r) => r.late), of.late);
  return [
    ...(member ? [line('machine', t('gfilter.d.machine'), member.host || DASH, { whole: true })] : []),
    line('rack', t('gfilter.d.rack'), of.rack ?? DASH),
    ...(machine ? [line('members', t('gfilter.d.members'), count(machine.members.length))] : []),
    line('partitions', t('gfilter.d.partitions'), held.value, { title: held.title, whole: true }),
    ...(of.late ? [line('late', t('gfilter.d.late'), of.late === of.partitions && of.late > 1 ? t('gfilter.d.all') : late.value, { title: of.late === of.partitions ? undefined : late.title, tone, whole: true })] : []),
    figure('read', t('gfilter.d.reads'), of.read, rate, { tone: keepsUp(of.read, of.produced) === false ? tone : undefined, title: model.turned === undefined ? undefined : t('gfilter.d.turned', { time: shortTime(model.turned * 1000) }) }),
    figure('produced', t(machine ? 'gfilter.d.forMachine' : 'gfilter.d.forMember'), of.produced, rate),
    pastOnly(of) ? line('lag', t('gfilter.d.lag'), t('glag.top.pastEnd'), { tone: 'bad' }) : figure('lag', t('gfilter.d.lag'), of.lag, kilo, { tone, title: of.lag !== null && kilo(of.lag) !== count(of.lag) ? count(of.lag) : undefined }),
    ...(of.late && of.behind !== null ? [line('oldest', t('gfilter.d.oldest'), of.open ? t('gfilter.worst.open', { d: span(of.behind) }) : span(of.behind), { tone })] : []),
    // The drawing of a large group says the shares in the box of the machine.
    ...(model.crowd || !several || !model.total.produced ? [] : [figure('shareLoad', t('gfilter.d.shareLoad'), of.produced, (v) => part(v, model.total.produced))]),
    ...(model.crowd || !several || !of.late ? [] : [figure('shareLag', t('gfilter.d.shareLag'), shareOfLag(of, model.total), (v) => part(v, 1), { tone })]),
  ];
}
