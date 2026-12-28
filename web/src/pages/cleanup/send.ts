// The sending of the Clean-up screen: one request of approval per object, one after the other. Pure: no rune, no DOM, the calls are
// given. The page holds it, so that nothing done on the screen (another view, another delay) stops it.
import type { ApprovalRequest } from '../../lib/api/actions';
import type { ACL } from '../../lib/api/security';
import { submitEach, type Outcome, type Picked } from '../../lib/menage.ts';
import { readPending, type List } from '../approvals/reading.ts';
import type { PollStatus } from '../../lib/poll.svelte';
import { objectKey } from './address.ts';

export interface SendApi {
  actionPlan(cluster: string, body: Body): Promise<{ fingerprint: string; destructive?: boolean; confirm?: string; execution_token?: string }>;
  actionRun(cluster: string, body: Body, fingerprint: string, confirm: string | undefined, more: { require_approval: true }, reason: string, token: string | undefined): Promise<{ approval?: { id: number } }>;
}

export type Body = { kind: 'topic.delete'; topic: string } | { kind: 'group.delete'; group: string } | { kind: 'acl.delete'; acls: ACL[] };

/** Asks for the deletion of one object. Nothing is deleted from here: without `require_approval` the call is never made. */
export async function request(api: SendApi, cluster: string, i: Picked, reason: string): Promise<number> {
  // A rule goes whole, never by its name; without it nothing is asked.
  if (i.kind === 'acl' && !i.acl) throw new Error('no rule to delete');
  const body: Body = i.kind === 'topic' ? { kind: 'topic.delete', topic: i.name } : i.kind === 'group' ? { kind: 'group.delete', group: i.name } : { kind: 'acl.delete', acls: [i.acl!] };
  const plan = await api.actionPlan(cluster, body);
  // The name that a destructive action waits for is filled in: nothing runs before a second operator approves.
  const confirm = plan.destructive ? (plan.confirm ?? i.name) : undefined;
  // The reason of a request is 200 characters at most.
  const r = await api.actionRun(cluster, body, plan.fingerprint, confirm, { require_approval: true }, reason.slice(0, 200), plan.execution_token);
  if (!r.approval) throw new Error('no request was created');
  return r.approval.id;
}

export interface AskedApi {
  approvals(cluster: string, state: string, signal: AbortSignal | undefined, before?: number): Promise<List>;
  approval(cluster: string, id: number, signal: AbortSignal | undefined, stored: true): Promise<{ preview?: { after?: unknown } }>;
}

const DELETIONS: Record<string, 'topic' | 'group' | 'acl'> = { 'topic.delete': 'topic', 'group.delete': 'group', 'acl.delete': 'acl' };

/** The key that holds every rule of an account: a request on it could not be opened. */
export const accountKey = (principal: string): string => `account:${principal}`;

/** The key that holds every rule of every account: the target of the request that could not be opened names several (« User:a (+2) »). */
const ANY_ACCOUNT = accountKey('*');

const KEPT = 200;

/** The objects a deletion already waits for, by their key, with the number of the request. `kept`: the rules of the requests already
 *  opened (their preview never changes). */
export async function readAsked(api: AskedApi, cluster: string, signal?: AbortSignal, kept = new Map<number, ACL[]>()): Promise<Map<string, number>> {
  const { items, partial } = await readPending((before) => api.approvals(cluster, 'pending', signal, before));
  if (partial) throw new Error('not all the waiting requests are read');
  const pending = new Set(items.map((r) => r.id));
  for (const id of kept.keys()) if (!pending.has(id)) kept.delete(id);
  const keys = async (r: ApprovalRequest): Promise<[string, number][]> => {
    const kind = DELETIONS[r.kind];
    if (!kind) return [];
    if (kind !== 'acl') return [[objectKey({ kind, name: r.target }), r.id]];
    // The target of a rule is its account only: the rules are in the preview that the request keeps.
    let rules = kept.get(r.id);
    if (!rules) {
      try {
        rules = ((await api.approval(cluster, r.id, signal, true)).preview?.after as { bindings?: ACL[] } | undefined)?.bindings ?? [];
      } catch {
        return [[/ \(\+\d+\)$/.test(r.target) ? ANY_ACCOUNT : accountKey(r.target), r.id]];
      }
      if (kept.size < KEPT) kept.set(r.id, rules);
    }
    return rules.map((acl) => [objectKey({ kind, name: r.target, acl }), r.id]);
  };
  return new Map((await Promise.all(items.map(keys))).flat());
}

/** The request that keeps an object from being asked. `unread`: it could not be opened, so it may hold the rule, no more is known. */
export interface Held {
  id: number;
  unread?: boolean;
}

const heldAccount = (found: ReadonlyMap<string, number>, principal: string) => found.get(accountKey(principal)) ?? found.get(ANY_ACCOUNT);

export function heldBy(waiting: ReadonlyMap<string, number>, mine: ReadonlyMap<string, number>, listed: readonly { key: string; object: { acl?: ACL } }[]): Map<string, Held> {
  const all = new Map<string, Held>([...waiting, ...mine].map(([key, id]) => [key, { id }]));
  for (const i of listed) {
    const id = i.object.acl && heldAccount(waiting, i.object.acl.principal);
    if (id !== undefined && !all.has(i.key)) all.set(i.key, { id, unread: true });
  }
  return all;
}

export const askedWord = (h: Held) => (h.unread ? ('cls.pick.unopened' as const) : ('cls.pick.asked' as const));

/** What was asked here, less what a reading started after the asking (`before`: the keys asked by then) no longer holds. */
export const stillMine = (mine: ReadonlyMap<string, number>, before: ReadonlySet<string>, found: ReadonlyMap<string, number>): Map<string, number> =>
  new Map([...mine].filter(([key]) => !before.has(key) || found.has(key)));

/** Why nothing can be asked yet: a request may wait for an object, and the waiting ones are not read. */
export const askedHold = (asks: boolean, status: PollStatus, read: boolean): 'reading' | 'failed' | undefined =>
  !asks ? undefined : status !== 'ok' && status !== 'idle' ? 'failed' : read ? undefined : 'reading';

/** The waiting requests read once more as the sending starts, and what is said of an object that is not sent. */
export interface Recheck {
  asked: () => Promise<ReadonlyMap<string, number>>;
  unread: string;
  unopened?: (id: number) => string;
  already: (id: number) => string;
}

export interface Sent {
  busy: boolean;
  results: Outcome[];
}

export function outbox(api: SendApi, say: (e: unknown) => string, show: (s: Sent) => void, created: (key: string, id: number) => void) {
  let run = 0;
  let state: Sent = { busy: false, results: [] };
  const set = (s: Sent) => show((state = s));
  return {
    /** Sends to the cluster of the click, never the one the screen shows by the time an object goes. */
    async send(cluster: string, items: Picked[], reasonOf: (i: Picked) => string, check?: Recheck): Promise<void> {
      if (state.busy || !items.length) return;
      const mine = ++run;
      set({ busy: true, results: [] });
      let todo = items;
      if (check) {
        const waits = await check.asked().catch(() => undefined);
        if (mine !== run) return;
        const refused: Outcome[] = [];
        todo = [];
        for (const item of items) {
          const id = waits?.get(item.key);
          const held = item.acl && waits ? heldAccount(waits, item.acl.principal) : undefined;
          if (waits && id === undefined && held === undefined) todo.push(item);
          else refused.push({ item, state: 'refused', message: id !== undefined ? check.already(id) : held !== undefined && check.unopened ? check.unopened(held) : check.unread });
          if (id !== undefined) created(item.key, id);
        }
        set({ busy: true, results: refused });
      }
      await submitEach(todo, (i) => request(api, cluster, i, reasonOf(i)), say, () => mine === run, (o) => {
        if (mine !== run) return;
        set({ busy: true, results: [...state.results, o] });
        if (o.state === 'created') created(o.item.key, o.id);
      });
      if (mine === run) set({ busy: false, results: state.results });
    },
    /** Empties the results; not while objects are still going. */
    close(): void {
      if (!state.busy) set({ busy: false, results: [] });
    },
    /** The page is left or shows another cluster: what is left is not sent. */
    leave(): void {
      run++;
      set({ busy: false, results: [] });
    },
  };
}
