// The shortcuts of a mark (v33, lot D4a): where to see more of it, each with the pictogram of the screen it leads to. A link is a way to look
// further at what stands near a date; none says that one thing caused another.
import type { Picto } from './pictos';
import type { Key } from './i18n';
import { eventLink } from './events';
import { brokerPath, groupPath, topicPath } from './objectPath';
import { enc, href } from './router.svelte';
import type { Mark } from './marks';

/** The Activity tab exists (steps 30 to 33, `before=` included): the links to it are drawn. */
export const ACTIVITY_READY = true;

export interface MarkLink {
  id: 'justBefore' | 'gesture' | 'configuration' | 'object';
  picto: Picto;
  label: Key;
  href: string;
}

/** The screen of an object of the chronicle. */
export function objectPath(cluster: string, kind: string, name: string): string {
  const base = `/c/${enc(cluster)}`;
  switch (kind) {
    case 'topic':
      return topicPath(base, name);
    case 'group':
      return groupPath(base, name);
    case 'broker':
      return brokerPath(base, name);
    case 'connector': {
      const [connect, ...rest] = name.split('/');
      return href(`${base}/connect`, { connect, connector: rest.join('/') });
    }
    default:
      return base;
  }
}

/** The activity of an object: the tab of a topic or of a group, the events for the others. `before` asks what stood just before a date (ms). */
export function activityHref(cluster: string, kind: string, name: string, extra: Record<string, string | number> = {}): string {
  const path = objectPath(cluster, kind, name);
  if (kind === 'topic') return href(path, { tab: 'activity', ...extra });
  if (kind === 'group') return href(path, { view: 'activity', ...extra });
  const base = `/c/${enc(cluster)}`;
  return href(`${base}/events`, { subject: kind === 'cluster' ? undefined : name, of: kind === 'cluster' ? undefined : kind, ...extra });
}

/** The shortcuts of one mark: just before it, the gesture that made it (when the reader may see it), the configuration or the object. */
export function markLinks(m: Mark, cluster: string, gestures: boolean): MarkLink[] {
  const out: MarkLink[] = [];
  const o = m.object;
  if (ACTIVITY_READY) out.push({ id: 'justBefore', picto: 'hourglass', label: 'marks.go.justBefore', href: activityHref(cluster, o.kind, o.name, { before: m.at }) });
  if (gestures && m.gesture) out.push({ id: 'gesture', picto: 'gesture', label: 'marks.go.gesture', href: href(`/c/${enc(cluster)}/journal`, { entry: m.gesture }) });
  if (m.kind === 'change') {
    const l = eventLink(`/c/${enc(cluster)}`, m.type, o.name, m.details);
    const config = m.type.includes('config');
    out.push({ id: config ? 'configuration' : 'object', picto: config ? 'configuration' : 'folder', label: config ? 'marks.go.configuration' : 'marks.go.object', href: href(l.path, { ...l.extra, ...(config && o.kind === 'topic' ? { tab: 'config' } : {}) }) });
  }
  return out;
}
