// What the bubble of a curve says under the pointer (keys prefixed `readout.`). See web/src/lib/i18n.ts, which assembles them. French is
// the reference.

export const fr = {
  'readout.unmeasured': 'pas mesuré',
  'readout.others.one': 'et {n} autre',
  'readout.others.other': 'et {n} autres',
  'readout.range': ', de {lo} à {hi}',
  'readout.to': 'à',
  'readout.at': '{day} à {time}',
  'readout.gap': 'aucune mesure du {a} au {b}',
  'readout.made': 'produit',
  'readout.read': 'lu',
};

export const en: Record<keyof typeof fr, string> = {
  'readout.unmeasured': 'not measured',
  'readout.others.one': 'and {n} other',
  'readout.others.other': 'and {n} others',
  'readout.range': ', from {lo} to {hi}',
  'readout.to': 'to',
  'readout.at': '{day} at {time}',
  'readout.gap': 'no measure from {a} to {b}',
  'readout.made': 'produced',
  'readout.read': 'read',
};
