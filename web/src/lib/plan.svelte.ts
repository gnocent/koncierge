// A plan that the assistant prepared (?plan=<id>), or a gesture that "what to do" proposes
// (?remedy=<code>&issue=<id>&item=<object>): the page of its object opens the action's form
// filled with it; the person checks, corrects and confirms there. The parameters then leave the address.
import { api, ApiError, type ActionBody } from './api';
import { bytes } from './format';
import { issueTitle } from './issues';
import { router } from './router.svelte';

/** Where the form that is open comes from, when it comes from "what to do": the banner above it says so (RemedyOrigin). */
export interface RemedyOriginState {
  /** The page it opened on: the banner goes with it. */
  path: string;
  /** The title of the problem (empty until read), the object of the gesture. */
  title: string;
  item: string;
  /** The room that Koncierge estimates the gesture takes, in bytes. */
  size?: number;
  /** The problem is no longer in the last reading. */
  closed: boolean;
  /** The gesture is no longer in the last pass, or the problem is closed: the page opened without a form. */
  gone: boolean;
  /** The gesture exists but cannot be prepared now (the reason of the server): the page opened without a form. */
  reason?: string;
}
export const remedyOrigin = $state<{ current: RemedyOriginState | null }>({ current: null });

/** Says where the open form comes from: the title, the room and whether the problem is closed are read after, from the problems and the remedies. */
async function describe(cluster: string, issue: string, code: string, item: string, origin: RemedyOriginState) {
  const [issues, remedies] = await Promise.allSettled([api.issues(cluster), api.remedies(cluster, issue)]);
  if (remedyOrigin.current !== origin) return;
  if (issues.status === 'fulfilled') {
    const found = (issues.value.items ?? []).find((i) => i.id === issue);
    origin.title = found ? issueTitle(found) : '';
    origin.closed = !found;
  }
  if (remedies.status === 'fulfilled') {
    const g = remedies.value.entries.find((e) => e.code === code)?.gestures?.find((x) => (x.item ?? '') === item);
    const extra = g?.params?.extra_bytes;
    if (typeof extra === 'number') origin.size = extra;
  }
}

/** Reads the gesture and offers it to the page. True when the answer is settled (taken, or gone), false when this page does not take it. */
async function openRemedy(cluster: string, issue: string, code: string, item: string, open: (kind: string, body: ActionBody) => boolean): Promise<boolean> {
  // A problem that is no longer there: nothing to prepare, the page opens without a filled form (the problem list that cannot be read does not decide).
  const issues = await api.issues(cluster).catch(() => null);
  if (issues && !(issues.items ?? []).some((i) => i.id === issue)) {
    remedyOrigin.current = { path: router.path, title: '', item, closed: true, gone: true };
    return true;
  }
  let g;
  try {
    g = await api.remedyGesture(cluster, issue, code, item);
  } catch (e) {
    if (!(e instanceof ApiError) || (e.status !== 404 && e.status !== 409)) return false;
    const reason = e.status === 409 && typeof e.body?.reason === 'string' ? e.body.reason : undefined;
    remedyOrigin.current = { path: router.path, title: '', item, closed: false, gone: true, reason: e.status === 409 ? (reason ?? 'not_seen_yet') : undefined };
    return true;
  }
  if (!open(g.kind, g.body)) return false;
  const origin: RemedyOriginState = $state({ path: router.path, title: '', item, closed: false, gone: false });
  remedyOrigin.current = origin;
  void describe(cluster, issue, code, item, origin);
  return true;
}

/** The size of the room, as the banner says it. */
export const originSize = (o: RemedyOriginState): string => (o.size === undefined ? '' : bytes(o.size));

/**
 * Offers the plan of the address, when it belongs to this cluster, to open,
 * which returns whether this page takes it: the one that does removes the
 * parameter. To call while a component starts. `ready`, when given, says that
 * the page has read what `open` needs (its members, its entries): the plan is
 * not offered before, since it is offered once.
 */
export function preparedPlan(cluster: () => string, open: (kind: string, body: ActionBody) => boolean, ready?: () => boolean) {
  // A plan is asked for once per page, whatever else changes in the address.
  const asked = new Set<string>();
  // The plan named, and nothing else of the address: another parameter
  // changing while the plan is on its way must not drop it.
  const wanted = $derived(router.query.get('plan'));
  const remedy = $derived(router.query.get('remedy'));
  const issue = $derived(router.query.get('issue'));
  const item = $derived(router.query.get('item') ?? '');
  $effect(() => {
    const [code, id, obj, c] = [remedy, issue, item, cluster()];
    if (!code || !id || wanted || asked.has(`${c}/r/${code}/${id}/${obj}`)) return;
    if (ready && !ready()) return;
    asked.add(`${c}/r/${code}/${id}/${obj}`);
    let live = true;
    openRemedy(c, id, code, obj, open).then((done) => {
      if (live && done) router.set({ remedy: null, issue: null, item: null });
    });
    return () => {
      live = false;
    };
  });
  $effect(() => {
    const id = wanted;
    const c = cluster();
    if (!id || asked.has(`${c}/${id}`)) return;
    if (ready && !ready()) return;
    asked.add(`${c}/${id}`);
    let live = true;
    api
      .assistantPlan(id)
      .then((p) => {
        if (live && p.cluster === c && open(p.kind, p.body)) router.set({ plan: null });
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  });
}
