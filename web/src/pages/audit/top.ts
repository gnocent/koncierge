// The verdict, the four figures and the advice at the head of the Audit: the first case that applies. Pure: the words are given, no
// Svelte, no DOM, no clock. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { AuditGestures } from '../../lib/api/platform';
import type { t, tn } from '../../lib/i18n';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  /** A duration, a count and an hour of the day, from seconds: those of `groupSay`. */
  about: (seconds: number) => string;
  count: (n: number) => string;
  hour: (seconds: number) => string;
}
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export interface Top {
  verdict: Verdict;
  items: TopItem[];
  advice: string;
  /** The accounts the advice cites. */
  names?: string[];
  /** The words of the pill beside the title. */
  pill: string;
}

/** The days of journal under which nobody is judged. */
const KNOWN_DAYS = 14;

/** Null: nothing but the connections of who reads, the screen says so in the place of the drawing. */
export function topline(data: AuditGestures, { t, tn, about, count, hour }: Words): Top | null {
  const { moment: m, off, logins, rights, natures } = data;
  if (data.total <= data.own_logins) return null;

  const period = about((data.to - data.from) / 1000);
  const denied = natures.denied ?? 0;
  // Not all was read: each count is a floor.
  const floor = (what: string) => (data.partial ? t('aub.atLeast', { what }) : what);
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `audit-figure-${id}`, valeur: more.indisponible ? valeur : floor(valeur), libelle, ...more });
  const items: TopItem[] = [];
  if (m && off?.people) items.push(tile('off', tn('aub.top.accounts', off.people), t('aub.top.off'), { niveau: 'bad' }));
  else if (!m && !off?.entries) items.push(tile('gestures', tn('aub.top.gestures', natures.gesture ?? 0), t('aub.top.period', { span: period })));
  if (rights) items.push(tile('rights', tn('aub.top.rights', rights.total), m?.gives ? t('aub.top.rights.to', { to: m.gives.to }) : t('aub.top.period', { span: period })));
  if (logins) items.push(tile('logins', tn('aub.top.logins', logins.total), tn('aub.top.accounts', logins.people)));
  // Not read is not none: an operator of some clusters is never told the sign-ins nor the roles.
  if (data.scope === 'clusters') for (const id of ['rights', 'logins']) items.push(tile(id, '–', t('aub.top.unread'), { indisponible: true, bulle: t('aub.top.unread.why') }));
  if (denied) items.push(tile('denied', tn('aub.top.denied', denied), t('aub.top.denied.why')));
  const computing = data.habits === 'computing';
  // An operator of some clusters only knows nothing of what an account did on the others.
  const mineOnly = data.scope === 'all' ? '' : '.yours';
  if (computing) items.push(tile('habits', '–', t('aub.top.computing'), { indisponible: true }));

  if (m) {
    const name = !m.entered ? t(`aub.top.first${mineOnly}`, { actor: m.actor }) : m.refused ? tn('aub.top.entered', m.refused, { actor: m.actor }) : t(`aub.top.unused${mineOnly}`, { actor: m.actor });
    const at = t('aub.top.at', { time: hour((m.entered?.at ?? m.from) / 1000) });
    return {
      verdict: { niveau: 'bad', nom: name, texte: m.new ? `${at}, ${t(`aub.top.never${mineOnly}`, { days: data.known_days })}` : at },
      items,
      advice: m.gives ? t('aub.todo.moment.right', { actor: m.actor, to: m.gives.to }) : t('aub.todo.moment', { actor: m.actor }),
      names: m.gives ? [m.actor, m.gives.to] : [m.actor],
      pill: t('aub.pill.bad'),
    };
  }
  if (off?.entries) {
    return {
      verdict: { niveau: 'warn', nom: tn('aub.top.outside', off.people), texte: tn('aub.top.outside.why', off.entries) },
      items,
      advice: t('aub.todo.off'),
      pill: t('aub.pill.warn'),
    };
  }
  if (data.partial) {
    return {
      verdict: { niveau: 'mute', nom: t('aub.top.partial'), texte: t('aub.top.partial.why') },
      items,
      advice: t('aub.todo.partial'),
      pill: t('aub.top.partial'),
    };
  }
  // Only the accounts that could be judged are said to be at their hours.
  const judged = off ? (off.judged ?? data.people) : 0;
  if (computing || !judged) {
    const why = data.known_days < KNOWN_DAYS ? t('aub.top.unjudged.days', { days: data.known_days }) : t('aub.top.unjudged.new');
    return {
      verdict: { niveau: 'mute', nom: t(computing ? 'aub.top.computing' : 'aub.top.unjudged'), texte: computing ? tn('aub.top.accounts', data.people) : why },
      items,
      advice: denied ? t('aub.todo.unjudged.refused') : t('aub.todo.unjudged'),
      pill: t(computing ? 'aub.pill.computing' : 'aub.pill.unjudged'),
    };
  }
  if (judged < data.people) {
    return {
      verdict: { niveau: 'mute', nom: tn('aub.top.some.of', judged, { n: count(judged), total: count(data.people) }), texte: tn('aub.top.calm.hours', judged, { n: count(judged) }) },
      items,
      advice: denied ? t('aub.todo.unjudged.refused') : t('aub.todo.some'),
      pill: t('aub.top.some'),
    };
  }
  return {
    verdict: { niveau: 'ok', nom: t('aub.top.calm'), texte: tn('aub.top.calm.hours', judged, { n: count(judged) }) },
    items,
    advice: denied ? t('aub.todo.refused') : t('aub.todo.fine'),
    pill: t('aub.pill.ok'),
  };
}
