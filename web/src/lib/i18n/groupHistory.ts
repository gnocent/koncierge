// UI catalogues of the domain "groupHistory" (the History tab of a consumer group; keys prefixed `ghistory.`). See web/src/lib/i18n.ts, which assembles them.
// French is the reference; the English catalogue is typed on its keys, so a missing translation does not compile.

export const fr = {
  'ghistory.slowed.group': 'Tout le consumer group a ralenti en même temps.',
  'ghistory.slowed.machine': 'La machine {host} a ralenti.',
  'ghistory.slowed.member': 'Le membre {member}, sur la machine {host}, a ralenti.',
  'ghistory.slowed.nobody': 'Aucun membre ni aucune machine n’a ralenti.',
  'ghistory.slowed.unknown': 'La lecture avant et après n’est pas mesurée : impossible de dire qui a ralenti.',
};
export const en: Record<keyof typeof fr, string> = {
  'ghistory.slowed.group': 'The whole consumer group slowed down at once.',
  'ghistory.slowed.machine': 'The machine {host} slowed down.',
  'ghistory.slowed.member': 'The member {member}, on the machine {host}, slowed down.',
  'ghistory.slowed.nobody': 'No member and no machine slowed down.',
  'ghistory.slowed.unknown': 'Reading before and after is not measured: who slowed down cannot be told.',
};
