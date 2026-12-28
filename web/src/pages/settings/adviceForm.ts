// The « Que faire ? » of the open draft: held back (in conflict, in error, or it weakens a guard), else what saving it will do.
import type { Piste } from './advice';

export const formAdvice: Piste = (_o, say, about) => {
  const d = about?.draft;
  if (!d) return null;
  const held = d.conflict ? 'conflict' : d.errors ? 'errors' : d.weaker ? 'weaker' : null;
  if (held) return { niveau: held === 'conflict' ? 'warn' : 'bad', nom: say(`settingsFrame.draft.${held}`), conseils: [{ texte: say(`settingsFrame.draft.${held}.todo`) }] };
  return { niveau: 'mute', nom: say('settingsFrame.draft'), conseils: [{ texte: say(d.how === 'hot' ? 'settingsFrame.draft.todo.hot' : d.how === 'partial' ? 'settingsFrame.draft.todo.partial' : 'settingsFrame.draft.todo.restart') }] };
};
