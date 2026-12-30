// « Que faire ? » on the axis Write, for the map, a rack and a machine: the advice of the cause with the broker in bold, the button that
// goes with it (to prepare the move of the copies, or to copy the command), or the calm when Kafka slows nothing.
import type { Snippet } from 'svelte';
import type { Writes } from '../../../lib/api/writes';
import { adviceCommand } from '../../../lib/writes/command';
import { hour } from '../../../lib/groupSay';
import { brokerNames, writeTodo, type WriteTop, type WriteWords } from '../../../lib/writes/said';

export interface WriteEtat {
  conseils: { texte: string; gras: string[]; action?: { texte: string; run: () => void }; suite?: Snippet; testid: string; texteTestid: string; href?: string; voir?: { more: string } }[];
  /** The calm, said where there is no advice. */
  rien?: string;
  /** The calm and its way to the topics by batches, given where the caller knows the address: shown in the place of `rien`, only if nothing else is advised. */
  calme?: WriteEtat['conseils'][number];
  /** The command of the advice, when it changes a setting. */
  command: string | null;
}

/** `move` gives the way to prepare the move of the copies of a broker, when it can be done here (none: no button). `short`: the advice without what to do meanwhile, which has its button elsewhere. */
export function writeEtat(w: Writes, words: WriteWords, ids: readonly number[], move: (broker: number) => (() => void) | undefined, suite: Snippet, how: { short?: boolean; batches?: string } = {}): WriteEtat | null {
  const todo = writeTodo(w, words, ids, how);
  if (!todo) return null;
  if (todo.calm) {
    const calme = how.batches ? { texte: todo.text, gras: [], href: how.batches, voir: { more: words.t('wr.calm.batches') }, testid: 'write-batches', texteTestid: 'write-calm' } : undefined;
    return { conseils: [], rien: todo.text, command: null, ...(calme ? { calme } : {}) };
  }
  const command = todo.advice ? adviceCommand(todo.advice) : null;
  const run = todo.advice?.code === 'follower' && todo.broker !== undefined ? move(todo.broker) : undefined;
  return {
    conseils: [{ texte: todo.text, gras: brokerNames(todo.broker), ...(run ? { action: { texte: words.t('wr.move'), run } } : {}), ...(command ? { suite } : {}), testid: 'write-move', texteTestid: 'write-advice' }],
    command,
  };
}

/**
 * The head of the axis Write when the last reading of the durations failed, said as the rates not read again are: the hour of the figures before
 * the verdict, amber at most. With no reading kept, it says so (and that another try follows); the head is then `null` and the tiles stay « – ».
 */
export function writeOld(top: WriteTop | null, failed: boolean, at: number | null, words: WriteWords): WriteTop | null {
  if (!failed) return top;
  const { t } = words;
  if (!top) return { verdict: { niveau: 'mute', nom: t('wr.verdict.unread'), texte: t('wr.verdict.unread.text') }, items: [] };
  const { verdict } = top;
  if (at === null || (verdict.niveau !== 'warn' && verdict.niveau !== 'ok' && verdict.niveau !== 'note')) return top;
  const texte = `${t('pb.ratesOf', { time: hour(at / 1000) })} ; ${verdict.texte}`;
  return { ...top, verdict: verdict.niveau === 'warn' ? { ...verdict, texte } : { niveau: 'warn', nom: t('wr.verdict.old'), texte } };
}
