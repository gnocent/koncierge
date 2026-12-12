// The filters read before, which the up arrow in a field of the form recalls. They are what a person searched for in the messages of a
// topic: kept for this tab only (sessionStorage), under the name of the account, the cluster and the topic, and forgotten at the logout.
// Every access is guarded: the browser may keep nothing (a private window, blocked data), and the arrow then has nothing to recall.
import { sameParams, NO_PARAMS, type Params } from './where';

const PREFIX = 'koncierge.messages.filters';
const KEEP = 20;
const keyOf = (user: string, cluster: string, topic: string) => `${PREFIX}|${encodeURIComponent(user)}|${encodeURIComponent(cluster)}|${encodeURIComponent(topic)}`;

/** The filters read before on this topic by this account, newest first. */
export function recalled(user: string, cluster: string, topic: string): Params[] {
  try {
    const list = JSON.parse(sessionStorage.getItem(keyOf(user, cluster, topic)) ?? '[]');
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

/** A set of filters just read: the newest, once. A reading with no filter keeps nothing. */
export function remember(user: string, cluster: string, topic: string, p: Params) {
  if (sameParams(p, NO_PARAMS)) return;
  const list = [p, ...recalled(user, cluster, topic).filter((x) => !sameParams(x, p))].slice(0, KEEP);
  try {
    sessionStorage.setItem(keyOf(user, cluster, topic), JSON.stringify(list));
  } catch {
    /* the browser keeps nothing: the arrow has nothing to recall */
  }
}

/** The logout (or a session that ended): no account's filters stay in the tab, nor those that an older version kept in the browser. */
export function forgetFilters() {
  try {
    const mine: string[] = [];
    for (let i = 0; i < sessionStorage.length; i++) {
      const k = sessionStorage.key(i);
      if (k?.startsWith(`${PREFIX}|`)) mine.push(k);
    }
    for (const k of mine) sessionStorage.removeItem(k);
  } catch {
    /* nothing to forget */
  }
  try {
    localStorage.removeItem(PREFIX);
  } catch {
    /* idem */
  }
}
