// « Que faire ? » of the Schemas screen. Pure: the words are given, no Svelte, no DOM. A sentence comes in parts, so that the names it
// holds can be written strong.
import type { SchemaCompat, SchemaPage, SchemaSubject } from '../../lib/api/ecosystem';
import type { SchemaDiffOut, SchemaOrder, SchemaRow, SchemaUsage } from '../../lib/api/schemas';
import { count } from '../../lib/groupSay.ts';
import { held, topicOf, typeWord } from './fields.ts';
import type { Words } from './top.ts';

export interface Part { text: string; strong?: boolean; href?: string }

const ACTIONS_MAX = 2;
const plain = (text: string): Part[] => [{ text }];

/** The phrase of `key` with the places of `vars` filled: a name is strong, a list of parts is set as it is. */
function fill({ t }: Words, key: Parameters<Words['t']>[0], vars: Record<string, string | number | Part[]> = {}): Part[] {
  return t(key).split(/\{(\w+)\}/).flatMap((piece, i): Part[] => {
    if (i % 2 === 0) return piece ? [{ text: piece }] : [];
    const v = vars[piece];
    return Array.isArray(v) ? v : [{ text: String(v), strong: true }];
  });
}

const capital = (parts: Part[]): Part[] => parts.map((p, i) => (i ? p : { ...p, text: p.text.charAt(0).toUpperCase() + p.text.slice(1) }));

const nameOf = (r: SchemaRow) => (r.new ?? r.old)!.path;

/** What would lift the causes of the directions the level holds to; none for the causes that no single gesture lifts. */
function actions(diff: SchemaDiffOut | undefined, level: string, words: Words): Part[] | undefined {
  const sides = held(level);
  const done = new Map<string, Part[]>();
  const add = (key: Parameters<Words['t']>[0], x: string, more: Record<string, string> = {}) => done.set(`${key} ${x}`, fill(words, key, { x, ...more }));
  for (const row of diff?.fields ?? []) {
    for (const side of sides) {
      for (const why of row.why ?? []) {
        if (!why.startsWith(`${side}:`)) continue;
        const reason = why.slice(side.length + 1);
        // A field the older reader expects cannot be given a default after the fact: it has to stay.
        if (reason === 'field_without_default') add(row.state === 'removed' ? 'sch.todo.restore' : 'sch.todo.default', nameOf(row));
        else if (reason === 'type_not_readable' && row.old) add('sch.todo.keep', nameOf(row), { a: typeWord(row.old, words) });
        else if (reason === 'symbol_unknown') {
          for (const c of row.changes ?? []) {
            if (side === 'backward' && c.kind === 'symbols_removed' && c.old) add('sch.todo.restore', c.old);
            if (side === 'forward' && c.kind === 'symbols_added' && c.new) add('sch.todo.withdraw', c.new);
          }
        }
      }
    }
  }
  const all = [...done.values()];
  if (!all.length) return undefined;
  const shown = all.slice(0, ACTIONS_MAX);
  const over = all.length - shown.length;
  if (over) shown.push(plain(words.tn('sch.todo.others', over, { n: count(over) })));
  return shown.flatMap((a, i) => (i === 0 ? a : [{ text: words.t(i === shown.length - 1 ? 'sch.todo.and' : 'sch.todo.comma') }, ...a]));
}

/** The registry does not answer: where to look. */
function down(addresses: string[] | undefined, words: Words): Part[] {
  const first = addresses?.[0];
  if (!first) return plain(words.t('sch.todo.downNoAddress'));
  let host = first, port = '';
  try {
    const url = new URL(first);
    host = url.hostname;
    port = url.port || (url.protocol === 'https:' ? '443' : '80');
  } catch { /* shown as it is */ }
  return port ? fill(words, 'sch.todo.down', { host, port }) : fill(words, 'sch.todo.downHost', { host });
}

/** `red`: the first subject in red, with its level and its difference once read. */
export function listTodo({ page, red, brokenHref, words }: { page: SchemaPage; red?: { subject: string; level: string; diff?: SchemaDiffOut }; /** The list of the subjects that no longer read. */ brokenHref: string; words: Words }): Part[] {
  if (page.stale_since !== undefined) return down(page.addresses, words);
  if (red) {
    const todo = actions(red.diff, red.level, words);
    return todo ? fill(words, 'sch.todo.in', { s: red.subject, actions: todo }) : fill(words, 'sch.todo.open', { s: red.subject });
  }
  const s = page.summary;
  // Counted over the registry, and none of them among the subjects loaded.
  if (s?.broken) return [...plain(`${words.tn('sch.todo.brokenElsewhere', s.broken, { n: count(s.broken) })} `), { text: words.t('sch.detail.seeThese'), href: brokenHref }];
  const none = s?.no_control ?? 0;
  if (none) return fill(words, none > 1 ? 'sch.todo.levels.other' : 'sch.todo.levels.one', { n: count(none) });
  if (s?.changed === 0) return plain(words.t('sch.todo.nothingChanged'));
  if (s?.unjudged) return plain(words.tn('sch.todo.unjudged', s.unjudged, { n: count(s.unjudged) }));
  return plain(words.t(s?.unjudged === undefined || s.broken === undefined ? 'sch.todo.unknown' : 'sch.todo.nothing'));
}

const ORDERS: Record<SchemaOrder, Parameters<Words['t']>[0]> = { consumers_first: 'sch.todo.consumersFirst', producers_first: 'sch.todo.producersFirst', any: 'sch.todo.any', none: 'sch.todo.noOrder' };

/** Under a registry that takes no write, « Nothing » after the sentence that says so would answer nothing: it is left out. */
export function besideShut(parts: Part[], readonly: boolean, { t }: Words): Part[] {
  return readonly && parts.length === 1 && parts[0].text === t('sch.todo.nothing') ? [] : parts;
}

/** The order the level asks, for a format whose content is not judged. */
export function orderOfLevel(level: string): SchemaOrder | undefined {
  const l = level.replace('_TRANSITIVE', '');
  return l === 'BACKWARD' ? 'consumers_first' : l === 'FORWARD' ? 'producers_first' : l === 'FULL' ? 'any' : undefined;
}

export function subjectTodo({ subject, diff, usage, draft, words }: { subject: SchemaSubject; diff?: SchemaDiffOut; usage?: SchemaUsage; draft?: SchemaCompat; words: Words }): Part[] {
  const nothing = plain(words.t('sch.todo.nothing'));
  if (draft) {
    if (draft.compatible) return nothing;
    const todo = actions(draft.diff, draft.level, words);
    return todo ? [...capital(todo), { text: '.' }] : plain(words.t('sch.todo.fixDraft'));
  }
  if (subject.stale_since !== undefined) return down(subject.addresses, words);
  if (subject.unread || subject.deleted) return nothing;
  const level = subject.level.effective;
  const v = diff?.verdict;
  const judged = !!diff?.comparable && diff.judged && v?.backward !== undefined && v.forward !== undefined;
  const failing = judged && held(level).some((side) => !v![side]);
  // Others may refer to the subject: said beside the order, never in its place.
  const referred = !failing && !!usage?.referenced_by?.length;
  const also = (parts: Part[]): Part[] => (referred ? [...parts, { text: ` ${words.t('sch.todo.alsoReferenced')}` }] : parts);
  if (failing) {
    // A version is registered after the last one: a failing pair of older ones asks for nothing of the kind.
    if (diff!.to !== subject.version) return fill(words, 'sch.todo.oldPair', { n: subject.version });
    const todo = actions(diff, level, words);
    if (todo) return fill(words, 'sch.todo.register', { n: Math.max(...subject.versions, ...(subject.deleted_versions ?? [])) + 1, actions: todo });
  }
  // No deletion is offered: others may refer to the subject, and its topic may live on another cluster of the same registry.
  if (!failing && usage?.no_topic === 'topic_absent') return also(fill(words, 'sch.todo.gone', { topic: topicOf(subject.subject) }));
  if (!diff) return referred ? plain(words.t('sch.todo.referenced')) : nothing;
  if (judged) return also(plain(words.t(ORDERS[diff.order ?? 'none'])));
  const order = orderOfLevel(level);
  if (order) return also([...plain(words.t(ORDERS[order])), { text: ` ${words.t('sch.todo.fromLevel')}` }]);
  return referred ? plain(words.t('sch.todo.referenced')) : nothing;
}
