// The « Que faire ? » of the sections at their default, of the bootstrap and of a section read as text.
import type { Piste } from './advice';

/** What one of these panels shows, said by the panel itself. */
export type Shown = { kind: 'default'; key: string } | { kind: 'file'; tls: boolean } | { kind: 'yaml'; line: number };
/** Set by the page: the panel open now. */
export const shown: { now: () => Shown | null } = { now: () => null };

export const defaultsAdvice: Piste = (_, say) => {
  const s = shown.now();
  if (!s) return null;
  const one = (nom: Parameters<typeof say>[0], texte: string, niveau: 'ok' | 'bad' = 'ok', params?: Record<string, number>) => ({ niveau, nom: say(nom, params), conseils: [{ texte }] });
  const applied = 'settingsFrame.verdict.applied';
  const word = (key: string, params?: Record<string, number>) => say(key as Parameters<typeof say>[0], params);
  if (s.kind === 'default') return one(applied, word(`settingsDefaults.${s.key}.todo`));
  if (s.kind === 'file') return one(applied, word(s.tls ? 'settingsDefaults.file.todo.tls' : 'settingsDefaults.file.todo.plain'));
  return s.line ? one('settingsDefaults.yaml.verdict', word('settingsDefaults.yaml.todo.error', { n: s.line }), 'bad', { n: s.line }) : one(applied, word('settingsDefaults.yaml.todo'));
};
