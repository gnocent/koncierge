// The answer and the figures at the head of the two axes of the Settings tab: the first case that applies. Pure: the words are given, no Svelte,
// no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import { list, span } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { AccessFacts, Operation } from './access.ts';
import { lateWhy, type WatchFacts } from './watch.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export type Said = { verdict: Verdict; items: TopItem[] };

/** Past this many accounts, the others are counted. */
const NAMED = 3;

const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `group-settings-${id}`, valeur, libelle, ...more });

export function toplineAlerts({ facts, words }: { facts: WatchFacts; words: Words }): Said {
  const { t, tn } = words;
  const { ringing, over, watching, covered, idle, unmeasured, off, created } = facts;
  const hot = off.filter((r) => r.true).length;
  const counted = (key: Parameters<typeof tn>[0], l: number, vars: Record<string, string | number> = {}) => tn(key, l, { ...vars, count: l });

  const items = [
    item('watching', `${watching.length}`, idle.length ? tn('gsettings.top.watchingIdle', watching.length, { idle: idle.length }) : tn('gsettings.top.watching', watching.length)),
    item(
      'off',
      `${off.length}`,
      !hot ? tn('gsettings.top.off', off.length) : hot === 1 ? tn('gsettings.top.offOneTrue', off.length) : t('gsettings.top.offTrue', { true: hot }),
      hot ? { niveau: 'warn' } : {},
    ),
    item('created', created.length ? `${created.length}` : t('gsettings.top.none'), tn('gsettings.top.created', created.length)),
    ...(unmeasured.length ? [item('unmeasured', `${unmeasured.length}`, tn('gsettings.top.unmeasured', unmeasured.length))] : []),
  ];
  const said = (niveau: Verdict['niveau'], nom: string, texte: string): Said => ({ verdict: { niveau, nom, texte }, items });

  const first = ringing[0];
  if (first) {
    const afterRead = facts.lastRead !== null && first.since !== null && first.since > facts.lastRead ? first.since - facts.lastRead : null;
    const after = (key: 'gsettings.top.afterBegan' | 'gsettings.top.afterRead', s: number) => t(key, { d: span(Math.round(s / 60) * 60) });
    const text = ringing.every((r) => r.silence)
      ? t('gsettings.top.silenced')
      : facts.wait !== null ? after('gsettings.top.afterBegan', facts.wait) : afterRead !== null ? after('gsettings.top.afterRead', afterRead) : t('gsettings.top.here');
    return said('bad', counted('gsettings.top.ringing', ringing.length), text);
  }
  if (over.length) return said('warn', counted('gsettings.top.over', over.length), t(over[0].started === null ? 'gsettings.top.notRung' : 'gsettings.top.notRungStarted'));
  if (hot) return said(watching.length && !unmeasured.length ? 'ok' : 'mute', t('gsettings.top.quiet'), t('gsettings.top.cutTrue'));
  // Nothing judged is not a calm.
  if (!watching.length && (unmeasured.length || covered.length)) return said('mute', t('gsettings.top.quiet'), t('gsettings.top.notJudged'));
  if (unmeasured.length) return said('mute', t('gsettings.top.quiet'), counted('gsettings.top.unmeasuredSome', unmeasured.length));
  // A late group that nothing rings for says why.
  if (facts.late) {
    const why = lateWhy(facts);
    return said('warn', t('gsettings.top.quiet'), t(`gsettings.top.${why}`));
  }
  return said('ok', t('gsettings.top.quiet'), t('gsettings.top.noAlert'));
}

export function toplineAccess({ facts, words }: { facts: AccessFacts; words: Words }): Said {
  const { t, tn } = words;
  const { accounts, supers, unread } = facts;

  const unknown = (id: string, libelle: string, bulle: string) => item(id, '–', libelle, { indisponible: true, bulle });
  const superItem = (): TopItem => {
    if (!supers) return unknown('supers', tn('gsettings.top.supersPass', 2), t(`gsettings.top.unread.${unread?.state === 'ok' || !unread ? 'loading' : unread.state}`));
    if (!supers.list) return unknown('supers', tn('gsettings.top.supersPass', 2), t('gsettings.top.supersUnknown'));
    const l = supers.list.length;
    return l ? item('supers', tn('gsettings.top.supers', l, { count: l }), tn(supers.declared ? 'gsettings.top.supersDeclared' : 'gsettings.top.supersPass', l)) : item('supers', t('gsettings.top.supersNone'), t('gsettings.top.supersNobody'));
  };
  const said = (niveau: Verdict['niveau'], nom: string, texte: string, see: TopItem, remove: TopItem): Said => ({ verdict: { niveau, nom, texte }, items: [see, remove, superItem()] });

  if (unread) {
    const why = t(`gsettings.top.unread.${unread.state === 'ok' ? 'loading' : unread.state}`);
    const bulle = unread.message ?? why;
    return said('mute', t('gsettings.top.unread'), why, unknown('see', tn('gsettings.top.see', 1), bulle), unknown('remove', tn('gsettings.top.remove', 1), bulle));
  }
  if (facts.noAcl) {
    if (facts.others === 'allow') return said('warn', t('gsettings.top.allRead'), facts.othersDeclared ? t('gsettings.top.noAclAllowDeclared', { by: facts.othersDeclared.by }) : t('gsettings.top.noAclAllow'), item('see', t('gsettings.top.all'), t('gsettings.top.seeAll')), item('remove', t('gsettings.top.all'), t('gsettings.top.removeAll')));
    if (facts.others === 'deny') return said('warn', t('gsettings.top.noneRead'), facts.othersDeclared ? t('gsettings.top.noAclDenyDeclared', { by: facts.othersDeclared.by }) : t('gsettings.top.noAclDeny'), item('see', t('gsettings.top.aucun'), t('gsettings.top.seeNone')), item('remove', t('gsettings.top.aucun'), t('gsettings.top.removeNone')));
    const why = t('gsettings.top.noAclUnknown');
    return said('mute', t('gsettings.top.readUnknown'), why, unknown('see', tn('gsettings.top.see', 1), why), unknown('remove', tn('gsettings.top.remove', 1), why));
  }

  const can = (op: Operation) => accounts.filter((a) => a.ops[op].state === 'allow' || a.ops[op].state === 'implied');
  /** With accounts left out of the answer, a count is only a least, and none is not known. */
  const some = (id: 'see' | 'remove', l: number): TopItem => {
    const key = `gsettings.top.${id}` as const;
    if (l) return item(id, facts.truncated ? t('gsettings.top.atLeast', { count: l }) : `${l}`, tn(key, l));
    return facts.truncated ? unknown(id, tn(key, 1), t('gsettings.top.atLeast', { count: 0 })) : item(id, t('gsettings.top.aucun'), t(`${key}None`));
  };
  const see = some('see', can('Describe').filter((a) => !can('Read').includes(a)).length);
  const remove = some('remove', can('Delete').length);

  const read = can('Read');
  if (read.some((a) => a.everyone)) return said('warn', t('gsettings.top.allRead'), t('gsettings.top.everyoneAcl'), see, remove);
  if (!read.length && facts.truncated) return said('mute', t('gsettings.top.readUnknown'), tn('gsettings.top.cutList', accounts.length, { count: accounts.length }), see, remove);
  if (!read.length) return said('warn', t('gsettings.top.noneRead'), t('gsettings.top.butSupers'), see, remove);
  const names = read.map((a) => a.principal.replace(/^User:/, ''));
  const text = names.length > NAMED ? tn('gsettings.top.byAclMore', names.length - NAMED, { names: names.slice(0, NAMED).join(', '), count: names.length - NAMED }) : t('gsettings.top.byAcl', { names: list(names) });
  return said('note', tn('gsettings.top.canRead', read.length, { count: facts.truncated ? t('gsettings.top.atLeast', { count: read.length }) : read.length }), text, see, remove);
}
