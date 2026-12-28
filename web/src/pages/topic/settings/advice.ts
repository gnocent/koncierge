// « Que faire ? » of the Configuration tab of a topic: only what is its own, the advice of the topic being the server's (lib/objectAdvice.ts). Pure: the
// words are given, no Svelte, no DOM.
// The component hides the gesture from who cannot write.
import { span } from '../../../lib/groupSay.ts';
import type { SettingsFacts } from './facts.ts';
import { settingSay, valueSay } from './say.ts';
import type { Words } from './top.ts';

export type Gesture =
  | { kind: 'link'; to: 'koncierge' | 'rights' }
  | { kind: 'propose'; bytes: number; label: string };

export interface Advice {
  texte: string;
  gesture?: Gesture;
  /** Kept from the screen it was said on before. */
  testid?: string;
}

export function advice({ reader, ...input }: Input & { reader?: boolean }): Advice[] {
  const said = judged(input);
  // Who only reads is told so on the screen, not only in the bubble of « Modifier ».
  return reader ? [{ texte: `${input.words.t('config.readerOnly.title')}. ${input.words.t('config.readerOnly.body')}`, testid: 'config-reader-only' }, ...said] : said;
}

interface Input {
  facts: SettingsFacts;
  stale?: number;
  words: Words;
}

function judged({ facts, stale, words }: Input): Advice[] {
  const { t, tn } = words;
  const lasts = (ms: number) => span(ms / 1000);
  const { eaten, erased, early, setMs, low, proposal } = facts;
  if (stale !== undefined) return [{ texte: t('tset.advice.unreachable'), gesture: { kind: 'link', to: 'koncierge' } }];
  const out: Advice[] = [];
  if (facts.denied) out.push({ texte: t('tset.advice.refused'), gesture: { kind: 'link', to: 'rights' } });
  // The limit is raised only when a proposal says by how much.
  const propose = proposal === null ? undefined : ({ kind: 'propose', bytes: proposal, label: t('tset.advice.propose') } as const);
  const sized = early > 0 && setMs !== null && setMs > 0;
  const blocked = facts.settings.find((s) => s.key === 'min.insync.replicas' && s.effect?.code === 'none_may_stop');

  // Who the retention catches up with is said by the common advice; how little a partition keeps is said here.
  if ((erased || eaten) && early && low !== null) {
    const short = facts.partitions.filter((p) => p.verdict === 'size' && p.kept_ms !== undefined && setMs !== null && p.kept_ms < setMs);
    out.push({ texte: short.length === 1 ? t('tset.advice.oneKeeps', { p: short[0].partition, d: lasts(low) }) : t('tset.advice.shortest', { d: lasts(low) }) });
  }
  const rf = facts.replication;
  if (facts.refusing) {
    const vars = { v: facts.minIsr!, rf: rf!, n: rf! - 1 };
    out.push({ texte: t(rf! >= 3 ? 'tset.advice.refusingLower' : 'tset.advice.refusingAdd', vars) });
  } else if (facts.unreachable) {
    out.push({ texte: t(rf! >= 3 ? 'tset.advice.minUnheldLower' : 'tset.advice.minUnheldAdd', { v: facts.minIsr!, rf: rf!, n: rf! - 1 }) });
  } else if (blocked) {
    // Below three copies, bringing the minimum down to 1 would trade a stop of the writes for lost messages.
    out.push({ texte: rf !== null && rf >= 3 ? t('tset.advice.minIsr', { n: rf - 1, v: blocked.value }) : t('tset.advice.thirdCopy') });
  }
  if (sized) {
    const said = tn('tset.advice.sized', early, { d: lasts(setMs) });
    out.push({ texte: facts.readerless ? `${said} ${t('tset.advice.noReader')}` : said, ...(propose ? { gesture: propose } : {}) });
  }
  // Each other setting at fault is named: nothing is then « nothing to do ».
  const covered = [facts.refusing || facts.unreachable || blocked ? 'min.insync.replicas' : '', sized ? 'retention.bytes' : '', erased || eaten ? 'retention.ms' : ''];
  for (const s of facts.settings) {
    if (!s.level || covered.includes(s.key)) continue;
    const said = settingSay(s, facts, words).says;
    out.push({ texte: t('tset.advice.review', { key: s.key, v: valueSay(s, s.key, words), says: said.charAt(0).toLowerCase() + said.slice(1) }) });
  }
  if (out.length) return out;
  if (facts.state === 'unread') return [{ texte: t('tset.advice.unread') }];
  if (facts.soon) return [{ texte: t('tset.advice.soon', { d: lasts(facts.soon.inMs) }), ...(propose ? { gesture: propose } : {}) }];
  return [];
}
