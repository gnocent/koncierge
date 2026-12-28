// « Give a team »: what it writes, in the address and in the section `teams` of the settings. No rule and no effect is computed here:
// the server proposes the one and says the other. Pure.
import type { Outcome } from '../../lib/ruleSave.ts';
import type { Give } from './address.ts';

/** A team as the settings keep it; every key read is written back. */
export interface TeamValue {
  name: string;
  topics?: string[];
  groups?: string[];
  [key: string]: unknown;
}

/** The section with the rule added to the team, or to a new team placed last (it takes nothing from the others). */
export function withRule(value: unknown, team: string, kind: Give['kind'], pattern: string): TeamValue[] {
  const next = structuredClone(Array.isArray(value) ? (value as TeamValue[]) : []);
  const key = kind === 'topic' ? 'topics' : 'groups';
  const own = next.find((x) => x.name === team);
  if (!own) next.push({ name: team, [key]: [pattern] });
  else if (!own[key]?.includes(pattern)) own[key] = [...(own[key] ?? []), pattern];
  return next;
}

/** The three parameters of the address; null removes them together. */
export const giveSet = (g: Give | null): Record<'give' | 'team' | 'rule', string | null> => ({
  give: g ? `${g.kind}:${g.name}` : null,
  team: g?.team ?? null,
  rule: g?.rule ?? null,
});

/** What the column says of a save. `done`: written, nothing left to save; `reload`: in force, the screen reads again; `again`: the section and the effect are read anew. */
export interface Told {
  key: string;
  vars?: Record<string, string | number>;
  done?: true;
  reload?: true;
  again?: true;
  settings?: true;
}

export function told(o: Outcome): Told {
  switch (o.kind) {
    case 'saved':
      if (o.unchanged) return { key: 'rules.saved.unchanged', done: true, reload: true };
      return o.hot ? { key: 'rules.saved.inForce', vars: { n: o.version! }, done: true, reload: true } : { key: 'rules.saved.restart', vars: { n: o.version! }, done: true };
    case 'not_applied':
      return { key: 'rules.saved.notApplied', vars: { n: o.version! }, done: true, settings: true };
    case 'conflict':
      return { key: 'eq.give.conflict', again: true };
    case 'file':
      return { key: 'eq.give.file' };
    case 'repair':
      return { key: 'rules.refused.repair' };
    case 'forbidden':
      return { key: 'eq.d.adminOnly' };
    default:
      return { key: 'rules.refused.other', vars: { why: o.why } };
  }
}
