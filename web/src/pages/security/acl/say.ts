// The sentence of the verdict in the words of the page, said by the line of figures and by the pill of the header.
import { num } from '../../../lib/format';
import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
import { accountName, type PillNote } from './model';
import type { Verdict } from './verdict';

const hosts = (list: string[]) => (list.length > 1 ? t('securityAcl.hosts.other', { n: list.length }) : list[0]);

/** What a right is told with: the part, the refusal, the machines. */
export function noteWords(n: PillNote | undefined): string | undefined {
  if (!n) return undefined;
  if (n.kind !== 'from' && n.kind !== 'except') return t(`securityAcl.note.${n.kind}` as Key);
  return t(`securityAcl.note.${n.kind}`, { hosts: hosts(n.hosts) });
}

/** "on 3 of the 12 topics", or "in part" when they were not read. */
export const partWords = (topics: number | undefined, all: number | undefined): string =>
  topics === undefined || all === undefined ? t('securityAcl.note.partial') : tn('securityAcl.line.part', topics, { all });

function machines(from: Verdict['from']): string {
  if (!from) return '';
  if (from.by_host) return `, ${t('securityAcl.note.by_host')}`;
  if (from.only_from) return `, ${t('securityAcl.note.from', { hosts: hosts(from.only_from) })}`;
  return `, ${t('securityAcl.note.except', { hosts: hosts(from.except_from!) })}`;
}

export function aclSentence(v: Verdict): string {
  const name = v.principal === 'User:*' ? t('securityAcl.everyone') : accountName(v.principal ?? '');
  const key = `securityAcl.verdict.${v.code}`;
  // The count that agrees: the topics refused where they are what is said.
  const count = v.code === 'writes_except' ? v.except! : (v.n ?? 0);
  const said = ['writes_all', 'writes_except', 'everyone_writes', 'everyone_reads'].includes(v.code) ? tn(key as PluralKey, count, { name, n: num(count) }) : t(key as Key, { name, n: num(count) });
  return said.charAt(0).toUpperCase() + said.slice(1) + machines(v.from);
}
