// "What to do" about a problem (RemedyBox): the figures of the sentences, the address of a gesture, where a link leads.
// The sentences are in i18n/remedies.ts, by `remedy.<code>`; the entries come in the order to read them (the server orders them).
import type { Issue, RemedyEntry, RemedyPrepared } from './api';
import { bytes, duration, num } from './format';
import { t, tk, type Key } from './i18n';
import { brokerPath, topicPath } from './objectPath';
import { enc, href } from './router.svelte';
import { connectTarget, itemPath } from './issues';
import type { Picto } from './pictos';

/** What the box needs to know of a problem: the panel gives a whole `Issue`, an alert only what it holds of it. */
export type RemedyIssue = Pick<Issue, 'id' | 'kind' | 'subject' | 'total'> & { items?: { name: string }[] };

/** The layers in the order they are shown. */
export const LAYERS = ['check', 'workaround', 'fix'] as const;

/** The query parameters that open a gesture on its page (read by `preparedPlan`, then removed). */
export const GESTURE_PARAMS = ['remedy', 'issue', 'item'] as const;

/** The figures of a sentence: durations and sizes in words, the rest as they come. `item` is the object of the gesture. */
export function remedyVars(params: Record<string, string | number | boolean> | undefined, item = ''): Record<string, string | number> {
  const out: Record<string, string | number> = { item };
  for (const [k, v] of Object.entries(params ?? {})) {
    if (typeof v === 'boolean') continue;
    out[k] = typeof v === 'number' ? (k.endsWith('_ms') ? duration(v) : k.endsWith('_bytes') ? bytes(v) : num(v)) : v;
  }
  // The resource of a right, in words (the operations keep their names, as the Security screen writes them).
  if (typeof params?.resource_type === 'string') {
    const [type, name] = [params.resource_type, String(params.name ?? '')];
    out.resource = type === 'cluster' ? t('remedy.res.cluster') : name === '*' ? t(`remedy.res.${type}.all` as Key) : t(`remedy.res.${type}` as Key, { name });
  }
  return out;
}

/** The sentence of an entry (`remedy.<code>`); the code itself when the catalog of the interface lacks it, so that a gap shows. */
export const remedyText = (code: string): string => tk(`remedy.${code}`, {}, code);

/** The sentence of a gesture alone: `remedy.<code>.do`, or `.do.size` when it lengthens a size (`to_bytes`). */
export function gestureDo(code: string, g: RemedyPrepared): string {
  const vars = remedyVars(g.params, g.item);
  return tk(`remedy.${code}.do${g.params?.to_bytes !== undefined ? '.size' : ''}`, vars, remedyText(code));
}

/**
 * The sentence of a gesture, with its figures (`remedy.<code>.do`), then its caution (`remedy.<code>.note`) when it has one, to which
 * a figure that the pass could give adds its own sentence (`remedy.<code>.note.<figure>`).
 */
export function gestureText(code: string, g: RemedyPrepared): { do: string; note: string } {
  const vars = remedyVars(g.params, g.item);
  const note = [tk(`remedy.${code}.note`, vars, '')];
  for (const k of Object.keys(g.params ?? {})) note.push(tk(`remedy.${code}.note.${k}`, vars, ''));
  return { do: gestureDo(code, g), note: note.filter(Boolean).join(' ') };
}

/** Why a gesture is not prepared yet (`remedy.reason.<reason>`). */
export const reasonText = (reason: string, params?: Record<string, string | number | boolean>): string => t(`remedy.reason.${reason}` as Key, remedyVars(params));

/** The place of an entry that has a gesture for no object, one object or many: the objects to list, five at most. */
export const gestureList = (e: RemedyEntry): RemedyPrepared[] => e.gestures ?? [];

/** The address that opens a gesture: its page, then `?remedy=&issue=&item=`. `cluster` is the id of the cluster. */
export function gestureHref(cluster: string, issue: string, code: string, g: RemedyPrepared): string {
  const page = g.page === 'cluster' || !g.page ? '' : `/${g.page}`;
  return href(`/c/${enc(cluster)}${page}`, { remedy: code, issue, item: g.item });
}

/** The pictogram of the screen a gesture opens on, from its page. */
export function pagePicto(page: string | undefined): Picto {
  const first = (page ?? '').split('/')[0];
  switch (first) {
    case 't':
      return 'cylinder';
    case 'g':
      return 'people';
    case 'b':
      return 'broker';
    case 'org':
      return 'folder';
    case 'security':
      return 'lock';
    case 'flow':
      return 'flow';
    default:
      return 'cluster';
  }
}

/** The pictogram of a screen that an entry points at (its `link`). */
export function linkPicto(link: string | undefined): Picto {
  switch ((link ?? '').split('?')[0]) {
    case 'topic':
      return 'cylinder';
    case 'group':
    case 'crossing':
      return 'people';
    case 'broker':
      return 'broker';
    case 'flow':
      return 'flow';
    case 'events':
      return 'events';
    case 'moves':
      return 'reassign';
    case 'replays':
      return 'replay';
    case 'connect':
      return 'plug';
    case 'rules':
      return 'bell';
    case 'health':
      return 'caution';
    case 'rights':
      return 'lock';
    default:
      return 'cluster';
  }
}

const SCREENS: Record<string, string> = { events: '/events', moves: '/moves', replays: '/replays', connect: '/connect', rules: '/alerts', flow: '/flow' };

/**
 * Where an entry's `link` leads, for a problem: a screen name goes to that screen (an object screen takes the first object of the problem
 * where it fits), an address with `?` is read as it is under the cluster (`connect?gesture=restart_failed`), `health` and `rights` are those of Koncierge.
 */
export function linkHref(base: string, link: string, issue: RemedyIssue): string {
  const [screen, query] = link.split('?');
  if (screen === 'health') return '/koncierge/health';
  if (screen === 'rights') return '/koncierge/rights';
  const first = issue.items?.[0]?.name;
  if (screen in SCREENS) {
    const params = Object.fromEntries(new URLSearchParams(query ?? ''));
    if (screen === 'rules') params.view = 'rules';
    if (screen === 'connect') for (const [k, v] of Object.entries(connectTarget(issue as Issue))) if (v) params[k] = v;
    if (screen === 'flow' && first && issue.kind !== 'producer_silent' && issue.kind !== 'no_reader') params.group = first;
    return href(base + SCREENS[screen], params);
  }
  if (screen === 'cluster' || !first) return base;
  if (screen === 'broker') return issue.subject && issue.kind !== 'log_dir_offline' ? brokerPath(base, issue.subject) : itemPath(issue as Issue, base, first).path;
  if (screen === 'topic' && issue.kind === 'producer_silent') return href(topicPath(base, first), { tab: 'activity', view: 'curves' });
  const p = itemPath(issue as Issue, base, first);
  return href(p.path, p.query);
}
