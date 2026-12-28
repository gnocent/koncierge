// UI catalogues of the ways out of the column on the right (lib/ways.ts): the keys `ways.`. See lib/i18n.ts, which assembles them.
// Only the words no menu or tab already says. French is the reference; the English catalogue is typed on its keys.

export const fr = {
  'ways.app': 'Application Streams',
  'ways.alert': 'Alerter',
  'ways.open': 'Ouvrir',
  'ways.betweenRacks': 'entre racks',
  'ways.onTopic': 'sur ce topic',
  'ways.ofAlerts': 'd’alerte',
  'ways.ofMachine': 'de la machine',
  'ways.ofBroker': 'du broker {id}',
  'ways.byHost': 'par machine',
  'ways.byBroker': 'par broker',
};

export const en: Record<keyof typeof fr, string> = {
  'ways.app': 'Streams application',
  'ways.alert': 'Alert',
  'ways.open': 'Open',
  'ways.betweenRacks': 'between racks',
  'ways.onTopic': 'on this topic',
  'ways.ofAlerts': 'for alerts',
  'ways.ofMachine': 'of the machine',
  'ways.ofBroker': 'of broker {id}',
  'ways.byHost': 'by machine',
  'ways.byBroker': 'by broker',
};
