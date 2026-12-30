// The words that name a mark in its bubble and in the lines of Activity: the label of the event, of the alert, of the action of the journal.
// A code the dictionaries do not know is not written as it comes: the name of the kind is. An operation is named by its kind, a job by the action it carries out.
import { eventLabel } from './events';
import { t, tk, type Key } from './i18n';
import { leadersAway } from './actions';
import { gestureOf, type MarkKind } from './marks';

export function markTitle(kind: MarkKind, code: string | undefined, details?: Record<string, unknown>): string {
  const type = code ?? '';
  const own = t(`marks.kind.${kind}` as Key);
  switch (kind) {
    case 'change':
      return eventLabel(type);
    case 'alert':
      return tk(`alerts.kind.${type.split(':')[0]}`, {}, own);
    case 'gesture': {
      const g = gestureOf(type);
      const label = leadersAway(g.kind, details) ? t('journal.action.placement.leadersAway') : tk(`journal.action.${g.kind}`, {}, own);
      // A failed or partial gesture that Kafka did not answer (`unsure`): it may have been done.
      const outcome = (g.outcome === 'failed' || g.outcome === 'partial') && details?.unsure ? 'unknown' : g.outcome;
      return outcome ? `${label} (${t(`marks.outcome.${outcome}` as Key)})` : label;
    }
    case 'operation':
      return tk(`operation.kind.${type}`, {}, own);
    case 'job': {
      const g = gestureOf(type);
      return tk(`journal.action.${g.kind}`, {}, own);
    }
    default:
      return own;
  }
}

/** What an ACL covers, in words: the server gives « topic orders » or « topic ord* (prefixed) ». */
export function aclWords(covers: string): string {
  const m = /^(\S+) (.+?)( \(prefixed\))?$/.exec(covers);
  if (!m) return covers;
  const type = tk(`cover.type.${m[1]}`, {}, t('cover.type.other'));
  return m[3] ? t('cover.aclPrefix', { type, name: m[2].replace(/\*$/, '') }) : t('cover.acl', { type, name: m[2] });
}
