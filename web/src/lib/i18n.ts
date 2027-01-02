// UI catalogues. French is the reference; the English catalogue is typed on
// its keys, so a missing translation does not compile.
import { dateWords } from './dateWords';
import { held } from './boldNames';
import { num } from './format';
import { prefs } from './prefs.svelte';
import * as common from './i18n/common';
import * as home from './i18n/home';
import * as topics from './i18n/topics';
import * as groups from './i18n/groups';
import * as messages from './i18n/messages';
import * as messagesRead from './i18n/messagesRead';
import * as messagesProduce from './i18n/messagesProduce';
import * as compare from './i18n/compare';
import * as alerts from './i18n/alerts';
import * as alertsNow from './i18n/alertsNow';
import * as alertsPast from './i18n/alertsPast';
import * as alertChannels from './i18n/alertChannels';
import * as dashboard from './i18n/dashboard';
import * as ecosystem from './i18n/ecosystem';
import * as schemas from './i18n/schemas';
import * as actions from './i18n/actions';
import * as placement from './i18n/placement';
import * as moves from './i18n/moves';
import * as chrono from './i18n/chrono';
import * as approvals from './i18n/approvals';
import * as security from './i18n/security';
import * as securityAcl from './i18n/securityAcl';
import * as securityAccounts from './i18n/securityAccounts';
import * as securityCertificate from './i18n/securityCertificate';
import * as securityQuotas from './i18n/securityQuotas';
import * as flow from './i18n/flow';
import * as platform from './i18n/platform';
import * as settings from './i18n/settings';
import * as settingsForms from './i18n/settingsForms';
import * as settingsDefaults from './i18n/settingsDefaults';
import * as settingsFrame from './i18n/settingsFrame';
import * as settingsPast from './i18n/settingsPast';
import * as settingsLimits from './i18n/settingsLimits';
import * as wizard from './i18n/wizard';
import * as operations from './i18n/operations';
import * as operationsBoard from './i18n/operationsBoard';
import * as remedies from './i18n/remedies';
import * as refusals from './i18n/refusals';
import * as compose from './i18n/compose';
import * as zones from './i18n/zones';
import * as checks from './i18n/checks';
import * as checksBoard from './i18n/checksBoard';
import * as rightsBoard from './i18n/rightsBoard';
import * as mailsBoard from './i18n/mailsBoard';
import * as frame from './i18n/frame';
import * as bricks from './i18n/bricks';
import * as donnees from './i18n/donnees';
import * as physique from './i18n/physique';
import * as sujets from './i18n/sujets';
import * as menage from './i18n/menage';
import * as groupDraw from './i18n/groupDraw';
import * as lanes from './i18n/lanes';
import * as eventsBoard from './i18n/eventsBoard';
import * as journalBoard from './i18n/journalBoard';
import * as auditBoard from './i18n/auditBoard';
import * as groupActivity from './i18n/groupActivity';
import * as groupDescription from './i18n/groupDescription';
import * as topicAbout from './i18n/topicAbout';
import * as topicLive from './i18n/topicLive';
import * as groupLag from './i18n/groupLag';
import * as health from './i18n/health';
import * as kocBoard from './i18n/kocBoard';
import * as healthBroker from './i18n/healthBroker';
import * as through from './i18n/through';
import * as readout from './i18n/readout';
import * as groupShare from './i18n/groupShare';
import * as brokerReplicas from './i18n/brokerReplicas';
import * as brokerDescription from './i18n/brokerDescription';
import * as brokerRestarts from './i18n/brokerRestarts';
import * as brokerPast from './i18n/brokerPast';
import * as brokerSettings from './i18n/brokerSettings';
import * as connectSay from './i18n/connectSay';
import * as connectList from './i18n/connectList';
import * as connectorSheet from './i18n/connectorSheet';
import * as objectAdvice from './i18n/objectAdvice';
import * as connectorFlow from './i18n/connectorFlow';
import * as schemaView from './i18n/schemaView';
import * as groupMembers from './i18n/groupMembers';
import * as groupMembersTab from './i18n/groupMembersTab';
import * as groupSettings from './i18n/groupSettings';
import * as rulesBoard from './i18n/rulesBoard';
import * as groupHistory from './i18n/groupHistory';
import * as groupHistoryTab from './i18n/groupHistoryTab';
import * as groupFacts from './i18n/groupFacts';
import * as groupFilter from './i18n/groupFilter';
import * as topicParts from './i18n/topicParts';
import * as topicSettings from './i18n/topicSettings';
import * as topicReaders from './i18n/topicReaders';
import * as topicPast from './i18n/topicPast';
import * as groupsBoard from './i18n/groupsBoard';
import * as placeBoard from './i18n/placeBoard';
import * as writes from './i18n/writes';
import * as spreadScreen from './i18n/spreadScreen';
import * as versionsScreen from './i18n/versionsScreen';
import * as streamsDraw from './i18n/streamsDraw';
import * as streamsList from './i18n/streamsList';
import * as streamApp from './i18n/streamApp';
import * as topicsBoard from './i18n/topicsBoard';
import * as familiesBoard from './i18n/familiesBoard';
import * as flowPage from './i18n/flowPage';
import * as movesScreen from './i18n/movesScreen';
import * as compareScreen from './i18n/compareScreen';
import * as replaysScreen from './i18n/replaysScreen';
import * as approvalsScreen from './i18n/approvalsScreen';
import * as cleanupScreen from './i18n/cleanupScreen';
import * as teamsBoard from './i18n/teamsBoard';
import * as notesBoard from './i18n/notesBoard';
import * as fleetBoard from './i18n/fleetBoard';
import * as ways from './i18n/ways';
import * as aide from './i18n/aide';

const fr = {
  ...common.fr,
  ...home.fr,
  ...topics.fr,
  ...groups.fr,
  ...messages.fr,
  ...messagesRead.fr,
  ...messagesProduce.fr,
  ...compare.fr,
  ...alerts.fr,
  ...alertsNow.fr,
  ...alertsPast.fr,
  ...alertChannels.fr,
  ...dashboard.fr,
  ...ecosystem.fr,
  ...schemas.fr,
  ...actions.fr,
  ...placement.fr,
  ...moves.fr,
  ...chrono.fr,
  ...approvals.fr,
  ...security.fr,
  ...securityAcl.fr,
  ...securityAccounts.fr,
  ...securityCertificate.fr,
  ...securityQuotas.fr,
  ...flow.fr,
  ...platform.fr,
  ...settings.fr,
  ...settingsForms.fr,
  ...settingsFrame.fr,
  ...settingsPast.fr,
  ...settingsLimits.fr,
  ...settingsDefaults.fr,
  ...wizard.fr,
  ...operations.fr,
  ...operationsBoard.fr,
  ...remedies.fr,
  ...refusals.fr,
  ...compose.fr,
  ...zones.fr,
  ...checks.fr,
  ...checksBoard.fr,
  ...rightsBoard.fr,
  ...mailsBoard.fr,
  ...frame.fr,
  ...bricks.fr,
  ...donnees.fr,
  ...physique.fr,
  ...sujets.fr,
  ...menage.fr,
  ...groupDraw.fr,
  ...lanes.fr,
  ...eventsBoard.fr,
  ...journalBoard.fr,
  ...auditBoard.fr,
  ...groupActivity.fr,
  ...groupDescription.fr,
  ...topicAbout.fr,
  ...topicLive.fr,
  ...groupLag.fr,
  ...health.fr,
  ...kocBoard.fr,
  ...healthBroker.fr,
  ...through.fr,
  ...readout.fr,
  ...groupShare.fr,
  ...brokerReplicas.fr,
  ...brokerDescription.fr,
  ...brokerRestarts.fr,
  ...brokerPast.fr,
  ...brokerSettings.fr,
  ...connectSay.fr,
  ...connectList.fr,
  ...connectorSheet.fr,
  ...objectAdvice.fr,
  ...connectorFlow.fr,
  ...schemaView.fr,
  ...groupMembers.fr,
  ...groupMembersTab.fr,
  ...groupSettings.fr,
  ...rulesBoard.fr,
  ...groupHistory.fr,
  ...groupHistoryTab.fr,
  ...groupFacts.fr,
  ...groupFilter.fr,
  ...topicParts.fr,
  ...topicSettings.fr,
  ...topicReaders.fr,
  ...topicPast.fr,
  ...groupsBoard.fr,
  ...placeBoard.fr,
  ...writes.fr,
  ...spreadScreen.fr,
  ...versionsScreen.fr,
  ...streamsDraw.fr,
  ...streamsList.fr,
  ...streamApp.fr,
  ...topicsBoard.fr,
  ...familiesBoard.fr,
  ...flowPage.fr,
  ...movesScreen.fr,
  ...compareScreen.fr,
  ...replaysScreen.fr,
  ...approvalsScreen.fr,
  ...cleanupScreen.fr,
  ...teamsBoard.fr,
  ...notesBoard.fr,
  ...fleetBoard.fr,
  ...ways.fr,
  ...aide.fr,
};

type Key = keyof typeof fr;

/** A word with its two forms in the catalogues: key.one and key.other. */
type Stem<K> = K extends `${infer S}.one` ? S : never;
export type PluralKey = Stem<Key>;

const en: Record<Key, string> = {
  ...common.en,
  ...home.en,
  ...topics.en,
  ...groups.en,
  ...messages.en,
  ...messagesRead.en,
  ...messagesProduce.en,
  ...compare.en,
  ...alerts.en,
  ...alertsNow.en,
  ...alertsPast.en,
  ...alertChannels.en,
  ...dashboard.en,
  ...ecosystem.en,
  ...schemas.en,
  ...actions.en,
  ...placement.en,
  ...moves.en,
  ...chrono.en,
  ...approvals.en,
  ...security.en,
  ...securityAcl.en,
  ...securityAccounts.en,
  ...securityCertificate.en,
  ...securityQuotas.en,
  ...flow.en,
  ...platform.en,
  ...settings.en,
  ...settingsForms.en,
  ...settingsFrame.en,
  ...settingsPast.en,
  ...settingsLimits.en,
  ...settingsDefaults.en,
  ...wizard.en,
  ...operations.en,
  ...operationsBoard.en,
  ...remedies.en,
  ...refusals.en,
  ...compose.en,
  ...zones.en,
  ...checks.en,
  ...checksBoard.en,
  ...rightsBoard.en,
  ...mailsBoard.en,
  ...frame.en,
  ...bricks.en,
  ...donnees.en,
  ...physique.en,
  ...sujets.en,
  ...menage.en,
  ...groupDraw.en,
  ...lanes.en,
  ...eventsBoard.en,
  ...journalBoard.en,
  ...auditBoard.en,
  ...groupActivity.en,
  ...groupDescription.en,
  ...topicAbout.en,
  ...topicLive.en,
  ...groupLag.en,
  ...health.en,
  ...kocBoard.en,
  ...healthBroker.en,
  ...through.en,
  ...readout.en,
  ...groupShare.en,
  ...brokerReplicas.en,
  ...brokerDescription.en,
  ...brokerRestarts.en,
  ...brokerPast.en,
  ...brokerSettings.en,
  ...connectSay.en,
  ...connectList.en,
  ...connectorSheet.en,
  ...objectAdvice.en,
  ...connectorFlow.en,
  ...schemaView.en,
  ...groupMembers.en,
  ...groupMembersTab.en,
  ...groupSettings.en,
  ...rulesBoard.en,
  ...groupHistory.en,
  ...groupHistoryTab.en,
  ...groupFacts.en,
  ...groupFilter.en,
  ...topicParts.en,
  ...topicSettings.en,
  ...topicReaders.en,
  ...topicPast.en,
  ...groupsBoard.en,
  ...placeBoard.en,
  ...writes.en,
  ...spreadScreen.en,
  ...versionsScreen.en,
  ...streamsDraw.en,
  ...streamsList.en,
  ...streamApp.en,
  ...topicsBoard.en,
  ...familiesBoard.en,
  ...flowPage.en,
  ...movesScreen.en,
  ...compareScreen.en,
  ...replaysScreen.en,
  ...approvalsScreen.en,
  ...cleanupScreen.en,
  ...teamsBoard.en,
  ...notesBoard.en,
  ...fleetBoard.en,
  ...ways.en,
  ...aide.en,
};

export type { Key };

// The French model with its marks held (a « : » never starts a line), made once per text and on demand, before it is filled: a name or a message put in {x} is never changed.
const kept: Partial<Record<Key, string>> = {};
const french = (key: Key): string => (kept[key] ??= held(fr[key] ?? key));

/** Translates key, substituting {name} placeholders. A date takes the words its sentence asks for. */
export function t(key: Key, vars: Record<string, string | number> = {}): string {
  let s: string = prefs.lang === 'fr' ? french(key) : (en[key] ?? key);
  for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
  return dateWords(s, vars, prefs.lang);
}

/** A text that does not come from the catalogue alone (joined by hand, read in a file), its marks held as those of the catalogue are. */
export const marks = (text: string): string => (prefs.lang === 'fr' ? held(text) : text);

/** « de » before a name, elided before a vowel (« d’Atelier »); « of » in English, which elides nothing. */
export function de(name: string): string {
  if (prefs.lang !== 'fr') return `of ${name}`;
  return /^[aeiouyàâäéèêëîïôöùûü]/i.test(name) ? `d’${name}` : `de ${name}`;
}

/** Translates a counted word: {n} is the number, formatted. French takes the singular at 0. */
export function tn(key: PluralKey, n: number, vars: Record<string, string | number> = {}): string {
  const one = prefs.lang === 'fr' ? n <= 1 : n === 1;
  return t(`${key}.${one ? 'one' : 'other'}` as Key, { ...vars, n: said(n, vars) });
}

/** The count as the caller writes it (« ≥ 10 », « 12 k », « — » of what is not known), else in full. */
const said = (n: number, vars: Record<string, string | number>): string => (typeof vars.n === 'string' ? vars.n : num(n));

/** A counted word under a key built at run time: the plural form if the catalogue has it, else fallback. */
export function tnk(key: string, n: number, vars: Record<string, string | number> = {}, fallback = ''): string {
  const one = prefs.lang === 'fr' ? n <= 1 : n === 1;
  return tk(`${key}.${one ? 'one' : 'other'}`, { ...vars, n: said(n, vars) }, fallback);
}

/** Translates a key built at run time (e.g. from an API code), or returns fallback. */
export function tk(key: string, vars: Record<string, string | number> = {}, fallback = key): string {
  if (!(key in fr)) return fallback;
  return t(key as Key, vars);
}
