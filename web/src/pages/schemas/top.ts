// The verdict and the figures at the head of the Schemas screen, for the list and for a subject. Pure: the words are given, no Svelte,
// no DOM, no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { SchemaCompat, SchemaPage, SchemaSubject, SchemaType } from '../../lib/api/ecosystem';
import type { SchemaCollected, SchemaDiffOut, SchemaUsage } from '../../lib/api/schemas';
import { shortTime } from '../../lib/format.ts';
import { count, DASH, date, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export interface Top { verdict: Verdict; items: TopItem[] }

export const TYPE_WORDS: Record<SchemaType, string> = { AVRO: 'Avro', JSON: 'JSON', PROTOBUF: 'Protobuf' };

// Written `testid: '…'`, the form the guard of the identifiers reads.
const TYPE_VALUE = { testid: 'schema-type' };

const tile = (words: Words, { id, testid }: { id: string; testid: string }, valeur: string | null | undefined, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem => ({
  id, testid, libelle,
  valeur: valeur ?? DASH,
  ...more,
  ...(valeur === null || valeur === undefined ? { indisponible: true, bulle: why ?? words.t('sch.top.unmeasured'), niveau: undefined } : {}),
});

/** The registry does not answer: what is shown is the last that was read. */
function down({ stale_since, stale_reason }: SchemaCollected, now: number, { t }: Words): Verdict | undefined {
  if (stale_since === undefined) return undefined;
  return { niveau: 'bad', nom: t('sch.top.down'), texte: t(`sch.top.downWhy.${stale_reason ?? 'error'}`, { time: when(stale_since / 1000, now / 1000) }) };
}

/** `now`: the date of the view, ms. */
export function listTop({ page, now, words }: { page: SchemaPage; now: number; words: Words }): Top {
  const { t, tn } = words;
  const s = page.summary;
  const subjects = page.listed ?? page.total;
  const since = page.changed_since;
  const hours = since === undefined ? 7 * 24 : Math.round(((page.read_at ?? now) - since) / 3_600_000);
  const period = hours >= 48 ? t('sch.top.days', { n: Math.round(hours / 24) }) : t('sch.top.hours', { n: hours });
  const bubble = s && [
    s.unsigned ? tn('sch.top.unsigned', s.unsigned, { n: count(s.unsigned) }) : '',
    s.new ? tn('sch.top.newSubjects', s.new, { n: count(s.new) }) : '',
    s.registered ? tn('sch.top.registered', s.registered, { n: count(s.registered) }) : '',
  ].filter(Boolean).join(' · ');

  const answer = (): Verdict => {
    if (!s || s.changed === undefined) return { niveau: 'mute', nom: t('sch.top.unread'), texte: '' };
    const said = bubble ? { bulle: bubble } : {};
    if (s.broken) return { niveau: 'bad', nom: tn('sch.top.broken', s.broken, { n: count(s.broken) }), texte: tn('sch.top.brokenOf', s.changed, { n: count(s.changed), period }), ...said };
    if (!s.changed) return { niveau: 'ok', nom: t('sch.top.noChange'), texte: t('sch.top.changedIn', { period }), ...said };
    // Without both counts, nothing says that all of them read.
    const nom = tn('sch.top.changed', s.changed, { n: count(s.changed) });
    if (s.broken === undefined || s.unjudged === undefined) return { niveau: 'mute', nom, texte: t('sch.top.changedIn', { period }), ...said };
    if (s.unjudged) return { niveau: 'mute', nom, texte: tn('sch.top.unjudged', s.unjudged, { n: count(s.unjudged), period }), ...said };
    return { niveau: 'ok', nom, texte: tn('sch.top.changedOk', s.changed, { period }), ...said };
  };

  const absent = s?.topic_absent;
  return {
    verdict: down(page, now, words) ?? answer(),
    items: [
      tile(words, { id: 'subjects', testid: 'schemas-ind-subjects' }, count(subjects), tn('sch.top.subjects', subjects, { versions: s ? tn('sch.top.versions', s.versions, { n: count(s.versions) }) : DASH })),
      tile(words, { id: 'global', testid: 'schemas-global' }, page.global_level, tn('sch.top.global', s?.inherited ?? 0, { n: s ? count(s.inherited) : DASH })),
      tile(words, { id: 'topic-absent', testid: 'schemas-ind-topic-absent' }, absent === undefined ? null : count(absent), t('sch.top.noTopic'), absent ? { niveau: 'warn' } : {}),
      tile(words, { id: 'mode', testid: 'schemas-mode' }, page.mode, t('sch.top.mode'), page.mode && page.mode !== 'READWRITE' ? { niveau: 'warn' } : {}),
    ],
  };
}

export interface SubjectInput {
  subject: SchemaSubject;
  /** The two versions compared; absent: not read, or a single version. */
  diff?: SchemaDiffOut;
  usage?: SchemaUsage;
  /** A schema tried against the subject: what is shown is then that one. */
  draft?: SchemaCompat;
  /** The date of the view, ms. */
  now: number;
  words: Words;
}

/** The entries, the exits and the changes between the two versions; null when the server does not lay them side by side. */
function tally(diff: SchemaDiffOut | undefined): { plus: number; minus: number; mod: number } | null {
  if (!diff?.fields) return null;
  const of = (state: string) => diff.fields!.filter((r) => r.state === state).length;
  return { plus: of('added'), minus: of('removed'), mod: of('changed') };
}

/** What stands in the way of one direction: the fields at fault, and the causes that fall on no field. */
function causes(diff: SchemaDiffOut, side: 'backward' | 'forward', { t, tn }: Words): string {
  const on = (l: string[] | undefined) => (l ?? []).filter((w) => w.startsWith(`${side}:`));
  const fields = (diff.fields ?? []).filter((r) => on(r.why).length).length;
  const general = on(diff.general).length;
  const f = fields ? tn('sch.top.causeFields', fields, { n: count(fields) }) : '';
  const g = general ? tn('sch.top.causeGeneral', general, { n: count(general) }) : '';
  return f && g ? t('sch.top.causeBoth', { fields: f, general: g }) : f || g;
}

function subjectVerdict({ subject, diff, draft, now, words }: SubjectInput): Verdict {
  const { t, tn } = words;
  const mute = (nom: string, texte: string): Verdict => ({ niveau: 'mute', nom, texte });
  if (draft) {
    return { niveau: draft.compatible ? 'ok' : 'bad', nom: t(draft.compatible ? 'sch.top.accepted' : 'sch.top.refused'), texte: t('sch.top.against', { v: subject.version }) };
  }
  const lost = down(subject, now, words);
  if (lost) return lost;
  if (subject.unread) return mute(t('sch.top.unread'), t('sch.top.unreadWhy'));
  if (subject.deleted) return mute(t('sch.top.deleted'), t('sch.top.deletedWhy'));
  if (subject.versions.length + (subject.deleted_versions?.length ?? 0) <= 1) return mute(t('sch.top.single'), t('sch.top.singleWhy'));
  if (!diff) return mute(t('sch.top.noDiff'), t('sch.top.noDiffWhy'));
  if (!diff.comparable) return mute(t('sch.top.notComparable'), t(diff.reason === 'format' ? 'sch.top.format' : diff.reason === 'reference' ? 'sch.top.noReference' : 'sch.top.unreadable'));
  const v = diff.verdict;
  if (diff.unjudged === 'reference') return mute(t('sch.top.noReference'), t('sch.top.noReferenceWhy'));
  if (!diff.judged || v?.backward === undefined || v.forward === undefined) {
    const n = tally(diff);
    const all = n ? n.plus + n.minus + n.mod : diff.changes?.length;
    return mute(all === undefined ? t('sch.top.judgedNone') : tn('sch.top.judged', all, { n: count(all) }), t('sch.top.judgedWhy', { type: TYPE_WORDS[diff.type] }));
  }

  const level = subject.level.effective.replace('_TRANSITIVE', '');
  // BACKWARD is the newer version reading what the older wrote. With no level, that direction alone is held to.
  const newerFails = !v.backward && level !== 'FORWARD';
  const olderFails = !v.forward && (level === 'FORWARD' || level === 'FULL');
  if (newerFails) return { niveau: 'bad', nom: t('sch.top.readsNot', { a: diff.to, b: diff.from }), texte: causes(diff, 'backward', words) };
  if (olderFails) return { niveau: 'bad', nom: t('sch.top.readsNot', { a: diff.from, b: diff.to }), texte: causes(diff, 'forward', words) };
  if (v.backward) return { niveau: 'ok', nom: t('sch.top.reads2', { a: diff.to, b: diff.from }), texte: t(v.forward ? 'sch.top.both' : 'sch.top.consumersFirst') };
  if (v.forward) return { niveau: 'ok', nom: t('sch.top.reads2', { a: diff.from, b: diff.to }), texte: t('sch.top.producersFirst') };
  return mute(t('sch.top.readsNot', { a: diff.to, b: diff.from }), causes(diff, 'backward', words));
}

export function subjectTop(input: SubjectInput): Top {
  const { subject, usage, draft, words } = input;
  const { t, tn } = words;
  const diff = draft ? draft.diff : input.diff;
  const n = tally(diff);
  const all = n ? n.plus + n.minus + n.mod : null;
  const parts = n && ([['sch.top.in', n.plus], ['sch.top.out', n.minus], ['sch.top.mod', n.mod]] as const)
    .filter(([, k]) => k)
    .map(([key, k]) => tn(key, k, { n: count(k) }))
    .join(', ');

  const readers = (): TopItem => {
    const make = (valeur: string | null, libelle: string, more?: Partial<TopItem>, why?: string) => tile(words, { id: 'readers', testid: 'schema-groups' }, valeur, libelle, more, why);
    if (usage?.no_topic === 'cluster_not_read') return make(null, t('sch.top.readers'), {}, t('sch.top.clusterUnread'));
    if (!usage) return make(null, t('sch.top.readers'));
    if (usage.no_topic === 'record_name') return make(t('sch.top.unknownTopic'), t('sch.noTopic.byName'));
    if (usage.no_topic || !usage.topics.length) {
      return usage.no_topic === 'topic_absent'
        ? make(t('sch.top.without'), t('sch.top.nobody'), { niveau: 'warn' })
        : make(t('sch.top.without'), t('sch.top.commonType'));
    }
    const groups = new Set(usage.topics.flatMap((x) => x.readers.map((r) => r.group))).size;
    return make(tn('sch.top.groups', groups, { n: count(groups) }), usage.topics.length > 1 ? t('sch.top.readsMany') : tn('sch.top.reads', groups));
  };

  const level = subject.level?.effective;
  return {
    verdict: subjectVerdict(input),
    items: [
      tile(words, { id: 'changes', testid: 'schema-changes-count' }, all === null ? null : tn('sch.top.changes', all, { n: count(all) }), parts || t('sch.top.changesLabel')),
      tile(words, { id: 'level', testid: 'schema-level' }, level || null, t(!level ? 'sch.top.level' : subject.level.subject ? 'sch.top.ownLevel' : 'sch.top.inheritedLevel'), level === 'NONE' ? { niveau: 'warn' } : {}),
      readers(),
      tile(words, { id: 'type', testid: 'schema-id' }, subject.type ? TYPE_WORDS[subject.type] : null, draft ? t('sch.top.like', { v: subject.version }) : subject.id ? t('sch.top.id', { id: subject.id }) : t('sch.top.type'), { valeurTestid: TYPE_VALUE.testid, ...(subject.type === 'JSON' ? { bulle: 'JSON Schema' } : {}) }),
    ],
  };
}

/** When a version was registered: `at` alone is the exact date, or the latest it can be. */
export interface Dated { at: number; lo?: number; bounded: boolean }

/** A date as well as it is known; `short`: the day alone when it is one. */
export function dateSaid({ at, lo, bounded }: Dated, { t }: Words, short = false): string {
  if (!bounded) return short ? date(at / 1000) : `${date(at / 1000)}, ${shortTime(at)}`;
  if (lo === undefined) return t('sreg.when.before', { date: date(at / 1000) });
  const [a, z] = [date(lo / 1000), date(at / 1000)];
  if (a !== z) return t('sreg.when.between', { from: a, to: z });
  return short ? z : `${z}, ${t('sreg.when.between', { from: shortTime(lo), to: shortTime(at) })}`;
}
