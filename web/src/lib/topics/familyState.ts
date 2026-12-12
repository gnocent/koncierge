// v34 D1 a6: the state of the Families list and its advice, pure (no clock, no format, no store). The text comes through `say`.
import type { Etat, Niveau } from '../frame.svelte';
import type { Say } from './state';

/** What the list holds, in names; `mute` is whether the source is silent (the band has no reading of the cluster). */
export interface FamilyFacts {
  total: number;
  /** Families with a partition offline, under-replicated, or a pair of topic and group in trouble. */
  faulty: string[];
  mute: boolean;
}

export const isFaultyFamily = (f: { offline: number; under_replicated: number; trouble: number }): boolean => f.offline > 0 || f.under_replicated > 0 || f.trouble > 0;

export const familyFacts = (rows: { name: string; offline: number; under_replicated: number; trouble: number }[], mute = false): FamilyFacts => ({
  total: rows.length,
  faulty: rows.filter(isFaultyFamily).map((r) => r.name),
  mute,
});

const FIRST = 3;
const names = (l: string[]) => l.slice(0, FIRST).join(', ') + (l.length > FIRST ? ` +${l.length - FIRST}` : '');

/** A silent source first (the rest is then stale), then the families in trouble. */
export function familyState(f: FamilyFacts, say: Say): Etat {
  const conseils: NonNullable<Etat['conseils']> = [];
  if (f.mute) conseils.push({ texte: say('donnees.family.advice.mute'), texteTestid: 'families-advice-mute' });
  if (f.faulty.length) conseils.push({ texte: say('donnees.family.advice.faulty', { names: names(f.faulty), n: f.faulty.length }, f.faulty.length), texteTestid: 'families-advice-faulty' });
  if (!conseils.length) conseils.push({ texte: say('donnees.family.advice.none'), texteTestid: 'families-advice-none' });
  const niveau: Niveau = f.mute ? 'mute' : f.faulty.length ? 'bad' : 'ok';
  const texte = f.mute ? say('donnees.family.state.mute') : f.faulty.length ? say('donnees.family.state.faulty', { n: f.faulty.length }, f.faulty.length) : say('donnees.family.state.ok');
  return { niveau, texte, conseils };
}
