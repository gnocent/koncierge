import type { Page } from '@playwright/test';
import { act, after, during, type Scenario } from './helpers';
import { openFilters, groupUrl, crossingUrl, connectorUrl } from './conso-helpers';
import { openFold, topicAct } from './donnees-helpers';
import { jobView, brokerAct } from './physique-helpers';

// The catalogue of the screens (v28, lot 7, step 1): every screen of the interface, on the simulated cluster of serve.sh that
// shows it best, once each. catalogue-v28.spec.ts takes each one at four widths and in both themes; the controls of the next
// steps run on every page it takes. Nothing here forces an answer (no page.route): what a screen shows is what the server says.
//
// States that get in the way come from the simulator, never from a made-up answer: empty (`noposition`, a topic nobody reads,
// a cluster without agents or without a Schema Registry), long (`kafka4-replay` and the names of its rules), error (`closed`,
// the machine kafka-b that `demo` loses). `large` and `dense` are here for a few screens of density only.

/** Who looks: `anon` before signing in, `supa` for the settings (a super administrator), `lecteur` for a screen refused to a reader, `dpo` for one that the masking spares, `admin` elsewhere. */
export type Who = 'admin' | 'supa' | 'lecteur' | 'dpo' | 'anon';

export interface Screen {
  /** Short and stable: the file of its captures, and what KONCIERGE_CATALOGUE_ONLY filters on. Unique. */
  name: string;
  /** The cluster the screen is taken on ('-' for a screen that belongs to none). */
  cluster: string;
  /** The address; a function of the scenario of `demo` for a screen that needs a date. */
  path: string | ((s: Scenario) => string);
  who?: Who;
  /**
   * What says the screen has loaded, beyond the common wait (no chart still drawing, no "Chargement…"): a selector that must be
   * visible, or an action that waits. A screen that never has it is reported as failing to load.
   */
  ready?: string | ((page: Page) => Promise<void>);
  /** An action done once the screen has loaded, before the capture (a click that opens a state). */
  act?: (page: Page) => Promise<void>;
  /** What is done once, after the last capture of the screen (a job that `act` started and that nothing else needs is cancelled). */
  done?: (page: Page) => Promise<void>;
  /** Milliseconds for the four widths and both themes together (the default suits a small cluster). */
  timeout?: number;
  /** The widths to take instead of all of them (a screen of a lot asks for 1280 and 1500 only). */
  widths?: readonly number[];
}

export const WIDTHS = [1280, 1920, 2560, 3840] as const;
export const THEMES = ['light', 'dark'] as const;
/** The height of the window at each width (the capture is of the whole page; the window only sets what "full height" means). */
export const HEIGHTS: Record<number, number> = { 1280: 800, 1500: 900, 1920: 1080, 2560: 1440, 3840: 2160 };

/** The seriousness of a finding: `bloquant` fails the test of the screen (catalogue-checks.ts), `à trier` is only listed for the correction step. */
export type Gravite = 'bloquant' | 'à trier';

/** What a control finds on a page (the controls are in catalogue-checks.ts). */
export interface Constat {
  screen: string;
  width: number;
  theme: string;
  control: string;
  severity: Gravite;
  /** A short selector or the text concerned (absent when the finding is about the whole page). */
  target?: string;
  /** The detail: what is wrong, with the figures. */
  message: string;
}

const map = '[data-testid="cluster-map"]';
const testid = (id: string) => `[data-testid="${id}"]`;
/** The alerts of a cluster are drawn: a card in sight or, past eight alerts, the line of the grouped page (its cards are folded by type). */
/** The column Coordinateur of the table of the groups is in the page; it folds away under 1400 px (OrgList, `fold`), so it is not asked in sight. */
const COORDINATOR_COLUMN = async (page: Page) => void (await page.getByTestId('org-group-coordinator').first().waitFor({ state: 'attached', timeout: 20_000 }));
const ALERTS_SHOWN = '[data-testid="alert"]:visible, [data-testid="alerts-compressed"]';

/** Starts a draft without a model (no cluster is needed) and waits for its page. */
async function startFreeDraft(page: Page): Promise<void> {
  // The draft of the first capture is still there at the next ones: the page then opens on it, and there is nothing to start.
  if (await page.getByTestId('tpl-free').isVisible()) {
    await page.getByTestId('tpl-free').click();
    await page.getByTestId('tpl-start').click();
  }
  await page.getByTestId('compose-work').waitFor();
}

/** Erases the draft the screen made, so that the next screen starts from none. */
async function eraseDraft(page: Page): Promise<void> {
  await page.getByTestId('compose-erase').click();
  await page.getByTestId('compose-erase-yes').click();
  await page.getByTestId('compose-erase-ask').waitFor({ state: 'detached' });
}
const D = 'demo';
const SLOW = 480_000;
/** The topic of 180 characters of the preset topics30 (internal/sim/topics30.go). */
const Topics30LongTopic =
  'entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.environnement-production.region-europe-ouest.version-2026-11-majeure.partition-logiques';

/** The tabs of the page of a topic, one screen each. */
// The screens of the tabs of v33 keep their names; their addresses are those of v34 (decision 1 of the plan of lot D): [query, pane that shows it].
const topicTabs: Record<string, [string, string]> = {
  placement: ['tab=partitions', 'partitions'],
  history: ['tab=activity&view=history', 'activity'],
  partitions: ['tab=partitions&view=table', 'partitions'],
  messages: ['tab=messages&partition=2&offset=100', 'messages'],
  curves: ['tab=activity&view=curves', 'activity'],
  consumers: ['tab=consumers', 'consumers'],
  config: ['tab=config', 'config'],
  access: ['tab=config&view=access', 'config'],
  masking: ['tab=config&view=masking', 'config'],
};
/** The views of the page of a group, then the sub-views of the topics read and of the members. */
/** The views of the reading of one topic by one group. */
const crossingViews = ['flow', 'partitions', 'members', 'history', 'rebalances', 'timeline', 'retention', 'access'] as const;
/** The mark of each place of the crossing in the page of the group: the tab of its pane, and its sub-view's tab when it has one. */
const crossingReady: Record<(typeof crossingViews)[number], string> = {
  flow: 'crossing-sub-flow',
  partitions: 'group-sub-messages',
  members: 'group-view-members',
  history: 'group-sub-curves',
  rebalances: 'group-view-activity',
  timeline: 'group-sub-time',
  retention: 'group-sub-retention',
  access: 'group-view-access',
};

export const screens: Screen[] = [
  // --- before and outside any cluster ---------------------------------------------------------------------------------
  { name: 'login', cluster: '-', path: '/', who: 'anon', ready: 'form' },
  {
    name: 'login-error',
    cluster: '-',
    path: '/',
    who: 'anon',
    ready: 'form',
    act: async (page) => {
      await page.getByLabel('Utilisateur').fill('admin');
      await page.getByLabel('Mot de passe').fill('not-the-password');
      await page.getByRole('button', { name: 'Se connecter' }).click();
      await page.locator('[role="alert"]').first().waitFor({ state: 'visible' });
    },
  },
  { name: 'clusters', cluster: '-', path: '/', ready: '[data-testid="fleet-ctl-tile"]' },
  { name: 'clusters-dense', cluster: '-', path: '/?dense=1', ready: '[data-testid^="fleet-block-"]' },
  { name: 'clusters-table', cluster: '-', path: '/?as=table', ready: testid('fleet-table') },
  { name: 'clusters-detail-flotte', cluster: '-', path: '/?cluster=flotte', ready: testid('fleet-detail-flotte') },
  { name: 'settings', cluster: '-', path: '/settings', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-clusters', cluster: '-', path: '/settings?section=clusters', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-teams', cluster: '-', path: '/settings?section=teams', who: 'supa', ready: testid('settings-sections') },
  // --- Koncierge: health and rights (a super administrator sees the action bar, the second line and the rights page) -------------
  { name: 'koncierge-health-demo', cluster: '-', path: '/koncierge/health', who: 'supa', ready: testid('health-grid-block'), widths: [1280, 1500] },
  { name: 'koncierge-health-detail-demo', cluster: '-', path: '/koncierge/health?cluster=demo&source=metadata', who: 'supa', ready: testid('health-grid-block'), widths: [1280, 1500] },
  { name: 'koncierge-rights-demo', cluster: '-', path: '/koncierge/rights', who: 'supa', ready: testid('rights-counts'), widths: [1280, 1500] },
  { name: 'koncierge-diagnostic-demo', cluster: '-', path: '/koncierge/health', who: 'supa', ready: testid('health-grid-block'), act: async (p) => { await p.getByTestId('diagnostic-open').click(); await p.getByTestId('diagnostic-total').waitFor(); }, widths: [1280, 1500] },
  { name: 'settings-masking', cluster: '-', path: '/settings?section=masking', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-alerts', cluster: '-', path: '/settings?section=alerts', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-assistant', cluster: '-', path: '/settings?section=assistant', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-export', cluster: '-', path: '/settings?section=export', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-yaml', cluster: '-', path: '/settings?section=alerts&tab=yaml', who: 'supa', ready: testid('settings-sections') },
  { name: 'settings-versions', cluster: '-', path: '/settings?view=versions', who: 'supa' },
  { name: 'settings-exchange', cluster: '-', path: '/settings?view=exchange', who: 'supa' },
  // Without ?platform= (the link of a platform access, which the simulator has none of) the page says what it is for.
  { name: 'audit', cluster: '-', path: '/audit?as=table', ready: '[data-testid="audit"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]' },
  { name: 'audit-platform', cluster: '-', path: '/audit?platform=agent-support', ready: 'main h1' },
  { name: 'audit-mine', cluster: '-', path: '/audit?mine=1&as=table', ready: '[data-testid="audit"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]' },
  { name: 'audit-frieze', cluster: '-', path: '/audit', ready: '[data-testid="audit-lanes"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]' },
  { name: 'audit-mine-frieze', cluster: '-', path: '/audit?mine=1', ready: '[data-testid="audit-lanes"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]' },
  // v34 (E4b.16): the drawer of « Filtrer » open (free fields, period, cluster) in both views, the journal refused to a reader (the bar keeps « Mes actions »).
  { name: 'audit-drawer-frieze', cluster: '-', path: '/audit', ready: '[data-testid="audit-lanes"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]', act: openFilters },
  { name: 'audit-drawer', cluster: '-', path: '/audit?as=table', ready: '[data-testid="audit"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]', act: openFilters },
  { name: 'journal-denied-atelier', cluster: 'atelier', path: '/c/atelier/journal', who: 'lecteur', ready: testid('journal-denied') },

  // --- the overview of a cluster: map, brokers over time, the places of the map ------------------------------------------
  { name: 'overview-demo', cluster: D, path: '/c/demo', ready: map },
  { name: 'overview-evolution-demo', cluster: D, path: '/c/demo?map=evolution', ready: testid('evolution') },
  { name: 'overview-lost-demo', cluster: D, path: (s) => `/c/demo?at=${during(s)}`, ready: map },
  { name: 'overview-rack-demo', cluster: D, path: '/c/demo/rack/dc-a', ready: map },
  { name: 'overview-machine-demo', cluster: D, path: '/c/demo/m/kafka-a', ready: map },
  { name: 'rack-activity-demo', cluster: D, path: '/c/demo/rack/dc-a?pane=activity', ready: testid('place-fil-flux') },
  { name: 'machine-activity-demo', cluster: D, path: '/c/demo/m/kafka-a?pane=activity', ready: testid('place-fil-flux') },
  { name: 'machine-lost-demo', cluster: D, path: (s) => `/c/demo/m/kafka-b?at=${during(s)}`, ready: map },
  { name: 'broker-summary-demo', cluster: D, path: '/c/demo/b/1?tab=summary', ready: testid('broker-fil') },
  { name: 'broker-description-demo', cluster: D, path: '/c/demo/b/1?tab=description&flow=1', ready: testid('broker-flow-block') },
  { name: 'broker-demo', cluster: D, path: '/c/demo/b/1?tab=health', ready: testid('broker-curves') },
  { name: 'overview-agents', cluster: 'agents', path: '/c/agents', ready: map },
  { name: 'overview-evolution-agents', cluster: 'agents', path: '/c/agents?map=evolution', ready: testid('evolution') },
  { name: 'broker-agents', cluster: 'agents', path: '/c/agents/b/4?tab=health&win=1h', ready: testid('broker-curves') },
  { name: 'broker-agents-silent', cluster: 'agents', path: '/c/agents/b/3?tab=health&win=1h', ready: testid('broker-curves') },
  // The broker seen from the inside (v31, lot A2): its ranking, its comparison, its view in time, and the impact of a broker that is lost.
  { name: 'broker-inside-agents', cluster: 'agents', path: '/c/agents/b/1?tab=replicas&win=1h', ready: testid('broker-inside'), act: async (page) => void (await page.getByTestId('inside-measure-disk').click()) },
  { name: 'broker-inside-compare-agents', cluster: 'agents', path: '/c/agents/b/1?tab=replicas&win=1h', ready: testid('broker-inside-compare'), act: async (page) => void (await page.getByTestId('inside-view-compare').click()) },
  { name: 'broker-inside-time-agents', cluster: 'agents', path: '/c/agents/b/1?tab=replicas&win=1h', ready: testid('inside-time'), act: async (page) => void (await page.getByTestId('inside-view-time').click()) },
  { name: 'broker-lost-demo', cluster: D, path: (s) => `/c/demo/b/5?tab=restarts&at=${during(s)}`, ready: testid('broker-impact') },
  // v34, lot P3a: the Santé pane of a broker, one block per gauge (the four views), and Redémarrages (the impact as a sankey, then as the table of its groups).
  { name: 'broker-health-disk-agents', cluster: 'agents', path: '/c/agents/b/1?tab=health&view=disk&win=1h', ready: testid('broker-gauges') },
  { name: 'broker-health-rate-agents', cluster: 'agents', path: '/c/agents/b/1?tab=health&view=rate&win=1h', ready: testid('broker-curves') },
  { name: 'broker-health-sat-agents', cluster: 'agents', path: '/c/agents/b/1?tab=health&view=sat&win=1h', ready: testid('agent-metrics') },
  { name: 'broker-health-repl-agents', cluster: 'agents', path: '/c/agents/b/1?tab=health&view=repl&win=1h', ready: testid('broker-replication') },
  { name: 'broker-restarts-flow-demo', cluster: D, path: (s) => `/c/demo/b/5?tab=restarts&at=${during(s)}`, ready: testid('impact-view-flow') },
  { name: 'broker-restarts-table-demo', cluster: D, path: (s) => `/c/demo/b/5?tab=restarts&as=table&at=${during(s)}`, ready: testid('impact-view-table') },
  // v34, lot P3b: Réglages (the gaps to the peers, then the whole list, read from the cluster only when it opens) and Activité.
  { name: 'broker-config-gaps-demo', cluster: D, path: '/c/demo/b/1?tab=config', ready: testid('peer-gaps') },
  { name: 'broker-config-all-demo', cluster: D, path: '/c/demo/b/1?tab=config&view=all', ready: testid('config-entry-broker.rack') },
  { name: 'broker-activity-chronique', cluster: 'chronique', path: '/c/chronique/b/1?tab=activity&win=1h', ready: testid('broker-activity') },
  { name: 'machine-agents', cluster: 'agents', path: '/c/agents/m/kafka-b?win=1h', ready: map },
  { name: 'machine-activity-agents', cluster: 'agents', path: '/c/agents/m/kafka-b?pane=activity&win=1h', ready: testid('place-fil-flux') },
  { name: 'overview-atelier', cluster: 'atelier', path: '/c/atelier', ready: map },
  { name: 'overview-wide', cluster: 'wide', path: '/c/wide', ready: map },
  { name: 'overview-closed', cluster: 'closed', path: '/c/closed' },
  { name: 'overview-noposition', cluster: 'noposition', path: '/c/noposition?focus=group_no_position', ready: testid('issue-group_no_position'), timeout: 240_000 },
  { name: 'overview-dense', cluster: 'dense', path: '/c/dense', ready: map, timeout: SLOW },
  { name: 'overview-large', cluster: 'large', path: '/c/large', ready: map, timeout: SLOW },
  // v34 P1: the views, the layer and the health pane of the physical home that the lines above do not reach.
  { name: 'overview-flow-demo', cluster: D, path: '/c/demo?map=flow', ready: testid('rack-flow') },
  { name: 'overview-table-demo', cluster: D, path: '/c/demo?map=table', ready: testid('brokers-table') },
  { name: 'overview-layer-disk-demo', cluster: D, path: '/c/demo?layer=disk', ready: '[data-testid^="tile-layer-"][data-layer="disk"]' },
  { name: 'machine-health-agents', cluster: 'agents', path: '/c/agents/m/kafka-b?pane=health&win=1h', ready: testid('agent-metrics') },

  // --- the flow: logical, physical, a family, the detail of the consumers -----------------------------------------------
  { name: 'flow-logical-demo', cluster: D, path: '/c/demo/flow', ready: testid('flow') },
  { name: 'flow-physical-demo', cluster: D, path: '/c/demo/flow?view=physical', ready: testid('flow') },
  { name: 'flow-topics-demo', cluster: D, path: '/c/demo/flow?level=topics', ready: testid('flow') },
  { name: 'flow-family-demo', cluster: D, path: '/c/demo/flow?family=orders', ready: testid('flow') },
  { name: 'flow-groupfamily-demo', cluster: D, path: '/c/demo/flow?group_family=clickstream', ready: testid('flow') },
  { name: 'flow-topic-demo', cluster: D, path: '/c/demo/flow?topic=orders', ready: testid('flow') },
  { name: 'flow-members-demo', cluster: D, path: '/c/demo/flow?group=billing&members=1', ready: testid('flow') },
  { name: 'flow-lagtime-demo', cluster: D, path: '/c/demo/flow?lag=time', ready: testid('flow') },
  // v34 L2.13: the flow of the lag at 1280 px (the names of the nodes are read whole), and the card of a node at the hover.
  { name: 'flow-retard-1280', cluster: 'retard', path: '/c/retard/flow', ready: testid('flow'), widths: [1280] },
  { name: 'flow-node-tip', cluster: D, path: '/c/demo/flow?topic=orders', ready: testid('flow'), act: async (p) => { await p.locator('[data-testid^="flow-node-"] .name').first().hover(); await p.getByTestId('flow-node-tip').waitFor(); }, widths: [1280, 1500] },
  { name: 'flow-physical-large', cluster: 'large', path: '/c/large/flow?view=physical', ready: testid('flow'), timeout: SLOW },
  { name: 'flow-family-large', cluster: 'large', path: '/c/large/flow?family=sales.orders', ready: testid('flow'), timeout: SLOW },
  { name: 'flow-group-wide', cluster: 'wide', path: '/c/wide/flow?group=audit', ready: testid('flow'), timeout: SLOW },
  // v30, lot H0: the filter « En difficulté », and the comparison of two dates of the history (the machine lost, then healed).
  { name: 'flux-difficulte', cluster: D, path: '/c/demo/flow?level=topics&trouble=1', ready: testid('flow') },
  { name: 'flux-comparaison', cluster: D, path: (s) => `/c/demo/flow?level=topics&at=${after(s)}&vs=${during(s)}`, ready: testid('flow-compare-row') },
  // v34 (lot C1): « Liste » (the table of the rule 12), and the detail of a node in the column on the right.
  { name: 'flux-liste', cluster: D, path: '/c/demo/flow?level=topics&as=table', ready: testid('flow') },
  {
    name: 'flux-detail',
    cluster: D,
    path: '/c/demo/flow?level=topics',
    ready: testid('flow'),
    act: async (page) => {
      await page.locator('[data-testid^="flow-node-"]').first().locator('.name').first().click();
      await page.getByTestId('flow-panel').waitFor();
    },
  },

  // --- Families, Topics, Groups (Blocks, Time, Table), Teams, Notes --------------------------------------------------------
  // v34 (lot D1): Topics and Families open on the map (`as=map` is implicit); Time, Split and Table by `as`. Groups keep the v33 views.
  { name: 'org-families-blocks-demo', cluster: D, path: '/c/demo/org?tab=families', ready: '[data-testid="family-tile"]' },
  { name: 'org-families-time-demo', cluster: D, path: '/c/demo/org?tab=families&as=time', ready: testid('org-time') },
  { name: 'org-families-table-demo', cluster: D, path: '/c/demo/org?tab=families&as=table', ready: testid('org-families') },
  { name: 'org-topics-blocks-demo', cluster: D, path: '/c/demo/org?tab=topics', ready: '[data-testid^="org-topic-"], [data-testid="topics-map-family"]' },
  { name: 'org-topics-time-demo', cluster: D, path: '/c/demo/org?tab=topics&as=time', ready: testid('org-time') },
  { name: 'org-topics-table-demo', cluster: D, path: '/c/demo/org?tab=topics&as=table', ready: testid('org-topics') },
  ...(['groups'] as const).flatMap((tab) => [
    { name: `org-${tab}-blocks-demo`, cluster: D, path: `/c/demo/org?tab=${tab}`, ready: testid('org') },
    { name: `org-${tab}-time-demo`, cluster: D, path: `/c/demo/org?tab=${tab}&as=time`, ready: testid('org') },
    { name: `org-${tab}-table-demo`, cluster: D, path: `/c/demo/org?tab=${tab}&as=table`, ready: testid('org') },
    // v34 (C2.17): the fourth view of the groups, and the drawer of their filters open.
    { name: `org-${tab}-topology-demo`, cluster: D, path: `/c/demo/org?tab=${tab}&as=topology`, ready: '[data-testid="topo-nets"], [data-testid^="topo-empty"]' },
    { name: `org-${tab}-drawer-demo`, cluster: D, path: `/c/demo/org?tab=${tab}`, ready: testid('org-blocks'), act: openFilters },
  ] satisfies Screen[]),
  // v34 (a28): the map with the measure « produit », the table, the map of the families, the block of the orphan sheets unfolded.
  { name: 'topics-map-demo', cluster: D, path: '/c/demo/org?tab=topics&by=produced', ready: '[data-testid^="org-topic-"], [data-testid="topics-map-family"]' },
  { name: 'topics-table-demo', cluster: D, path: '/c/demo/org?tab=topics&as=table', ready: testid('org-topics') },
  { name: 'families-map-demo', cluster: D, path: '/c/demo/org?tab=families&as=map', ready: '[data-testid="family-tile"]' },
  // The cluster demo refuses actions, so the orphan sheet is made on atelier (topic created, sheet written, topic deleted).
  { name: 'topics-orphans-atelier', cluster: 'atelier', path: '/c/atelier/org?tab=topics', ready: testid('catalog-orphans'), act: seedOrphan },
  { name: 'org-teams-demo', cluster: D, path: '/c/demo/org?tab=teams&as=objects', ready: testid('org') },
  { name: 'org-teams-objects-demo', cluster: D, path: '/c/demo/org?tab=teams&as=objects&type=topic', ready: testid('org'), widths: [1280, 1500] },
  // v34 (O3.26): the flow of the teams (the view of office, a team picked with its sheet) and the portfolios.
  { name: 'org-teams-flow-demo', cluster: D, path: '/c/demo/org?tab=teams&open=team:sales', ready: testid('sankey3'), widths: [1280, 1500] },
  { name: 'org-teams-portfolios-demo', cluster: D, path: '/c/demo/org?tab=teams&as=portfolios', ready: testid('team-portfolios'), widths: [1280, 1500] },
  { name: 'org-notes-demo', cluster: D, path: '/c/demo/org?tab=notes', ready: `${testid('note-first')}, ${testid('notes-keywords')}` },
  // v34 (O4.23): the three views of Fiches. The sheets are written through the API of the product (the simulator holds none), once.
  { name: 'org-notes-keywords-demo', cluster: D, path: '/c/demo/org?tab=notes', act: seedNotes, ready: testid('notes-keywords'), widths: [1280, 1500] },
  { name: 'org-notes-subjects-demo', cluster: D, path: '/c/demo/org?tab=notes&as=subjects', act: seedNotes, ready: testid('notes-subjects'), widths: [1280, 1500] },
  { name: 'org-notes-list-demo', cluster: D, path: '/c/demo/org?tab=notes&as=list', act: seedNotes, ready: testid('notes-view-list'), widths: [1280, 1500] },
  { name: 'org-topics-nomatch-demo', cluster: D, path: '/c/demo/org?tab=topics&q=zzzzzzzz', ready: testid('topics-map-empty') },
  { name: 'org-families-time-agents', cluster: 'agents', path: '/c/agents/org?tab=families&as=time', ready: testid('org') },
  { name: 'org-topics-table-wide', cluster: 'wide', path: '/c/wide/org?tab=topics&as=table', ready: testid('org'), timeout: SLOW },
  // v31 (lot C3a): the distribution and the verdict on the partitions, the view Découpage, on the preset split31.
  { name: 'topic-partitions-heavy-split31', cluster: 'split31', path: '/c/split31/t/commandes.validees?tab=partitions&view=balance', ready: testid('dist-say') },
  { name: 'topic-partitions-band-split31', cluster: 'split31', path: '/c/split31/t/gros.volume?tab=partitions&view=balance', ready: testid('dist-band') },
  { name: 'topic-partitions-under-split31', cluster: 'split31', path: '/c/split31/t/clics.web?tab=partitions&view=balance', ready: testid('topic-split') },
  { name: 'topic-partitions-over-split31', cluster: 'split31', path: '/c/split31/t/audit.connexions?tab=partitions&view=balance', ready: testid('split-steps') },
  { name: 'org-topics-split-split31', cluster: 'split31', path: '/c/split31/org?tab=topics&as=split', ready: testid('osplit-tiles') },
  { name: 'org-topics-time-wide', cluster: 'wide', path: '/c/wide/org?tab=topics&as=time&win=1h', ready: testid('org'), timeout: SLOW },
  { name: 'org-groups-table-large', cluster: 'large', path: '/c/large/org?tab=groups&as=table', ready: testid('org'), timeout: SLOW },

  // --- the page of a topic: every tab -----------------------------------------------------------------------------------
  ...Object.entries(topicTabs).map(([tab, [query, pane]]): Screen => ({
    name: `topic-${tab}-demo`,
    cluster: D,
    path: `/c/demo/t/orders?${query}`,
    ready: testid(`topic-tab-${pane}`),
  })),
  { name: 'topic-activity-demo', cluster: D, path: '/c/demo/t/orders', ready: async (p) => { await p.getByTestId('topic-fil').waitFor(); await p.getByTestId('topic-partitions-figure').waitFor(); } },
  { name: 'topic-description-demo', cluster: D, path: '/c/demo/t/orders?tab=description', ready: async (p) => { await p.getByTestId('topic-description').waitFor(); await p.getByTestId('topic-desc-placement').waitFor(); } },
  { name: 'topic-schemas-atelier', cluster: 'atelier', path: '/c/atelier/t/orders?tab=config&view=schemas', ready: testid('topic-tab-config') },
  { name: 'topic-messages-table-demo', cluster: D, path: '/c/demo/t/orders?tab=messages&partition=2&offset=100&view=table', ready: testid('topic-tab-messages') },
  { name: 'topic-messages-raw-demo', cluster: D, path: '/c/demo/t/orders?tab=messages&partition=2&offset=100&view=raw', ready: testid('topic-tab-messages') },
  { name: 'topic-placement-noreader-demo', cluster: D, path: '/c/demo/t/audit-log?tab=partitions', ready: testid('topic-tab-placement') },
  { name: 'topic-consumers-noreader-demo', cluster: D, path: '/c/demo/t/audit-log?tab=consumers&view=table', ready: testid('topic-tab-consumers') },
  { name: 'topic-curves-long-replay', cluster: 'kafka4-replay', path: '/c/kafka4-replay/t/prod.paiements.ordres-v2?tab=activity&view=curves&win=24h', ready: testid('topic-tab-curves') },
  { name: 'topic-partitions-timeline', cluster: 'timeline', path: '/c/timeline/t/wide.events?tab=partitions', ready: testid('topic-tab-partitions'), timeout: SLOW },

  // --- the page of a group: its seven tabs and the sub-views of Topics and Members ------------------------------------------
  { name: 'group-flow-demo', cluster: D, path: '/c/demo/g/billing', ready: testid('group-sankey') },
  { name: 'group-flow-partitions-demo', cluster: D, path: '/c/demo/g/billing', ready: async (p) => { await p.getByTestId('group-flow-block-partitions').click(); await p.getByTestId('group-flowchart').waitFor(); } },
  { name: 'group-lag-partitions-demo', cluster: D, path: '/c/demo/g/billing?view=topics', ready: testid('group-pgrids') },
  { name: 'group-lag-time-demo', cluster: D, path: '/c/demo/g/billing?view=topics&sub=time', ready: testid('group-time') },
  { name: 'group-lag-retention-demo', cluster: D, path: '/c/demo/g/billing?view=topics&sub=retention', ready: testid('group-retention') },
  { name: 'group-lag-table-demo', cluster: D, path: '/c/demo/g/billing?view=topics&sub=messages', ready: testid('group-lag-table'), widths: [1280, 1500] },
  { name: 'group-lag-one-topic', cluster: D, path: '/c/demo/g/billing?view=topics', ready: testid('group-pgrids'), widths: [1280, 1500] },
  // v34 human pass: the Cartographie of a group that reads 2 000 topics (30 frames, then the others gathered).
  { name: 'group-map-wide', cluster: 'wide', path: '/c/wide/g/archive?view=topics', ready: testid('group-map'), timeout: SLOW, widths: [1280, 1500] },
  { name: 'group-members-map-demo', cluster: D, path: '/c/demo/g/billing?view=members&sub=treemap', ready: testid('group-treemap') },
  { name: 'group-members-balance-demo', cluster: D, path: '/c/demo/g/billing?view=members&sub=balance', ready: testid('group-balance'), widths: [1280, 1500] },
  { name: 'group-members-machines-demo', cluster: D, path: '/c/demo/g/billing?view=members&sub=machines', ready: testid('group-machines') },
  { name: 'group-members-time-demo', cluster: D, path: '/c/demo/g/billing?view=members&sub=time', ready: testid('group-members-time') },
  { name: 'group-members-table-demo', cluster: D, path: '/c/demo/g/billing?view=members&sub=messages', ready: testid('group-member') },
  { name: 'group-activity-demo', cluster: D, path: '/c/demo/g/billing?view=activity', ready: testid('group-activity-block'), widths: [1280, 1500] },
  { name: 'group-lag-curves-demo', cluster: D, path: '/c/demo/g/billing?view=topics&sub=curves', ready: testid('group-curves'), widths: [1280, 1500] },
  { name: 'group-lag-heatmap-demo', cluster: D, path: '/c/demo/g/billing?view=topics&sub=heatmap', ready: testid('group-heat'), widths: [1280, 1500] },
  // v34 (lot C4a): Settings in dots (by default) and in a table, the Activity as a ribbon (by default) and as a table, the commits as a table, the sheet of a member.
  { name: 'group-settings-dots-demo', cluster: D, path: '/c/demo/g/billing?view=access', ready: testid('access-view-dots'), widths: [1280, 1500] },
  { name: 'group-settings-table-demo', cluster: D, path: '/c/demo/g/billing?view=access', ready: testid('access-view-table'), act: async (p) => { await p.getByTestId('access-view-table').click(); await p.getByTestId('access-table').waitFor(); }, widths: [1280, 1500] },
  { name: 'group-activity-ribbon-storm', cluster: 'storm', path: '/c/storm/g/stock-reservations?view=activity', ready: testid('group-rebalances-view-ribbon'), timeout: SLOW, widths: [1280, 1500] },
  { name: 'group-activity-table-storm', cluster: 'storm', path: '/c/storm/g/stock-reservations?view=activity', ready: testid('group-rebalances-view-table'), act: async (p) => { await p.getByTestId('group-rebalances-view-table').click(); }, timeout: SLOW, widths: [1280, 1500] },
  { name: 'group-commits-table-offsets', cluster: 'offsets', path: '/c/offsets/g/billing?view=activity', ready: testid('group-commits-view-table'), act: async (p) => { await p.getByTestId('group-commits-view-table').click(); await p.getByTestId('group-commit-row').first().waitFor(); }, timeout: SLOW, widths: [1280, 1500] },
  { name: 'group-member-sheet-demo', cluster: D, path: '/c/demo/g/billing?view=members&sub=messages', ready: testid('group-member'), act: async (p) => { await p.getByTestId('group-member-pick').first().click(); await p.getByTestId('group-member-sheet').waitFor(); }, widths: [1280, 1500] },
  { name: 'group-access-demo', cluster: D, path: '/c/demo/g/billing?view=access', ready: 'main h1' },
  { name: 'group-share-lag-kafka4', cluster: 'kafka4', path: '/c/kafka4/g/notifications-mail-dispatch?view=topics', ready: testid('group-share-row'), timeout: SLOW },
  { name: 'group-share-access-kafka4', cluster: 'kafka4', path: '/c/kafka4/g/notifications-mail-dispatch?view=access', ready: 'main h1', timeout: SLOW },
  { name: 'group-share-activity-kafka4', cluster: 'kafka4', path: '/c/kafka4/g/notifications-mail-dispatch?view=activity', ready: 'main h1', timeout: SLOW },
  { name: 'group-flow-stopped-demo', cluster: D, path: '/c/demo/g/analytics', ready: 'main h1' },
  { name: 'group-activity-curves-stopped-demo', cluster: D, path: '/c/demo/g/analytics?view=activity&sub=curves', ready: 'main h1' },
  { name: 'group-activity-storm', cluster: 'storm', path: '/c/storm/g/stock-reservations?view=activity', ready: 'main h1', timeout: SLOW },
  { name: 'group-activity-curves-storm', cluster: 'storm', path: '/c/storm/g/stock-reservations?view=activity&sub=curves', ready: 'main h1' },
  { name: 'group-members-manual', cluster: 'manual', path: '/c/manual/g/ledger-sink?view=members', ready: 'main h1' },
  { name: 'group-activity-curves-wide', cluster: 'wide', path: '/c/wide/g/archive?view=activity&sub=curves', ready: 'main h1', timeout: SLOW },
  { name: 'group-lag-retention-wide', cluster: 'wide', path: '/c/wide/g/archive?view=topics&sub=retention', ready: testid('group-retention'), timeout: SLOW },
  { name: 'group-topics-wide', cluster: 'wide', path: '/c/wide/g/archive?view=topics', ready: testid('group-pgrids'), timeout: SLOW },

  // --- the reading of one topic by one group (the crossing): its eight views ------------------------------------------------
  ...crossingViews.map((v): Screen => ({ name: `crossing-${v}-demo`, cluster: D, path: crossingUrl('demo', 'billing', 'orders', v), ready: testid(crossingReady[v]) })),
  { name: 'crossing-partitions-stopped-demo', cluster: D, path: crossingUrl('demo', 'analytics', 'orders', 'partitions'), ready: testid('group-sub-messages') },
  // An open topic with several partitions: its Table, its Flow and its Time places (the sub-views of the pane Lag).
  { name: 'crossing-tableau-demo', cluster: D, path: crossingUrl('demo', 'clickstream-agg', 'clickstream', 'partitions'), ready: testid('group-sub-messages') },
  { name: 'crossing-flux-demo', cluster: D, path: crossingUrl('demo', 'clickstream-agg', 'clickstream', 'flow'), ready: testid('crossing-sub-flow') },
  { name: 'crossing-temps-demo', cluster: D, path: crossingUrl('demo', 'clickstream-agg', 'clickstream', 'timeline'), ready: testid('group-sub-time') },

  // --- Streams -------------------------------------------------------------------------------------------------------------
  { name: 'streams-list-streams', cluster: 'streams', path: '/c/streams/streams', ready: testid('stream-row') },
  { name: 'streams-probable-streams', cluster: 'streams', path: '/c/streams/streams?conf=probable', ready: testid('stream-row') },
  { name: 'streams-none-demo', cluster: D, path: '/c/demo/streams', ready: testid('streams-empty') },
  { name: 'stream-app-streams', cluster: 'streams', path: '/c/streams/streams/orders-enricher', ready: testid('stream-back') },
  { name: 'stream-app-probable-streams', cluster: 'streams', path: '/c/streams/streams/legacy-billing-sync', ready: testid('stream-back') },
  // v34 (lot C1): the list in cards (office) and in a table, the application by pane, the detail of a node on the right.
  { name: 'streams-cards-streams', cluster: 'streams', path: '/c/streams/streams', ready: testid('streams-cards') },
  { name: 'streams-table-streams', cluster: 'streams', path: '/c/streams/streams?as=table', ready: testid('streams-table') },
  { name: 'stream-app-summary-streams', cluster: 'streams', path: '/c/streams/streams/orders-enricher', ready: testid('stream-drawing') },
  { name: 'stream-app-members-streams', cluster: 'streams', path: '/c/streams/streams/orders-enricher?view=members', ready: testid('stream-band') },
  { name: 'stream-presence-streams', cluster: 'streams', path: '/c/streams/streams/orders-enricher?view=members', ready: testid('streams-presence'), widths: [1280, 1500] },
  { name: 'stream-app-activity-streams', cluster: 'streams', path: '/c/streams/streams/orders-enricher?view=activity', ready: testid('stream-life') },
  {
    name: 'stream-node-streams',
    cluster: 'streams',
    path: '/c/streams/streams/orders-enricher',
    ready: testid('stream-drawing'),
    act: async (page) => {
      await page.locator('[data-testid="stream-source"]').first().click();
      await page.getByTestId('stream-node-panel').waitFor();
    },
  },
  { name: 'group-flow-app-streams', cluster: 'streams', path: '/c/streams/g/orders-enricher', ready: 'main h1' },
  { name: 'streams-list-streams33', cluster: 'streams33', path: '/c/streams33/streams', ready: testid('stream-row') },
  { name: 'stream-app-streams33', cluster: 'streams33', path: '/c/streams33/streams/orders-enricher', ready: testid('stream-back') },

  // --- Messages (the tab of the cluster), events, comparison, journal, alerts -----------------------------------------------
  // The form of a reading of messages (v29, C1): each mode, the filters as blocks, the follow. Nothing is read: the form is what is taken.
  { name: 'topic-messages-form-demo', cluster: D, path: '/c/demo/t/orders?tab=messages', ready: testid('messages-how') },
  {
    name: 'topic-messages-date-demo',
    cluster: D,
    path: '/c/demo/t/orders?tab=messages',
    ready: testid('messages-how'),
    act: async (page) => {
      await page.getByTestId('messages-how-date').click();
      await page.getByTestId('messages-window-hour').click();
    },
  },
  // The analysis of the keys and the saved readings (v33, C4a): the gesture before the click (nothing is read), then its result.
  {
    name: 'topic-messages-keys-demo',
    cluster: D,
    path: '/c/demo/t/orders?tab=messages',
    ready: testid('keys-ask'),
    act: async (page) => {
      await openFold(page, 'keys-ask');
    },
  },
  {
    name: 'topic-messages-keys-result-demo',
    cluster: D,
    path: '/c/demo/t/orders?tab=messages',
    ready: testid('keys-ask'),
    act: async (page) => {
      await openFold(page, 'keys-ask');
      await page.getByTestId('keys-run').click();
      await page.getByTestId('keys-result').waitFor({ state: 'visible', timeout: 20_000 });
    },
  },
  {
    name: 'topic-messages-saved-demo',
    cluster: D,
    path: '/c/demo/t/orders?tab=messages&partition=2',
    ready: testid('saved-reads'),
    act: async (page) => {
      await openFold(page, 'saved-reads');
    },
  },
  { name: 'topic-messages-offset-demo', cluster: D, path: '/c/demo/t/orders?tab=messages&partition=2&around=100', ready: testid('messages-how') },
  { name: 'topic-messages-tail-demo', cluster: D, path: '/c/demo/t/orders?tab=messages&tail=1&partition=2', ready: testid('messages-how') },
  {
    name: 'topic-messages-filters-demo',
    cluster: D,
    path: `/c/demo/t/orders?tab=messages&partition=2&value=paid&where=${encodeURIComponent(JSON.stringify({ and: [{ on: 'field', name: 'amount.total', op: 'gt', value: '1000' }, { on: 'message', op: 'size_ge', value: '16384' }], or: [{ on: 'key', op: 'null' }, { on: 'message', op: 'undecodable' }] }))}`,
    ready: testid('messages-fb-plain'),
  },
  // The result of a reading and the unfolded message (v30, C1b): the columns, the counts of sizes and schemas, the selection, the last readings, the metadata.
  { name: 'topic-messages-result-demo', cluster: D, path: '/c/demo/t/orders?tab=messages&partition=2&offset=100', ready: testid('read-stats') },
  {
    name: 'topic-messages-detail-demo',
    cluster: D,
    path: '/c/demo/t/orders?tab=messages&partition=2&offset=100',
    ready: testid('read-stats'),
    act: async (page) => {
      await page.getByTestId('message-100').getByRole('button').first().click();
      await page.getByTestId('message-meta').waitFor();
    },
  },
  { name: 'messages-demo', cluster: D, path: '/c/demo/messages', ready: testid('messages-screen') },
  { name: 'messages-topic-demo', cluster: D, path: '/c/demo/messages?topic=orders', ready: testid('messages-how') },
  // v34, A4 (M3): the picker with a letter typed, with no result, with a family, with names of 120 characters, with many topics (« 8 premiers sur N »).
  { name: 'messages-picker-letter-demo', cluster: D, path: '/c/demo/messages', ready: testid('messages-topic-panel'), widths: [1280, 1500], act: async (page) => { await page.getByTestId('messages-topic-search').fill('o'); await page.getByTestId('messages-topic-found').waitFor(); } },
  { name: 'messages-picker-none-demo', cluster: D, path: '/c/demo/messages', ready: testid('messages-topic-panel'), widths: [1280, 1500], act: async (page) => { await page.getByTestId('messages-topic-search').fill('zzq'); await page.getByTestId('messages-topic-none').waitFor(); } },
  { name: 'messages-picker-family-demo', cluster: D, path: '/c/demo/messages', ready: testid('messages-topic-panel'), widths: [1280, 1500], act: async (page) => { const fam = page.locator('[data-testid^="messages-topic-family-"]:not([data-testid$="-drop"])').first(); await fam.waitFor({ timeout: 10_000 }).catch(() => { throw new Error('messages-picker-family-demo: the cluster demo shows no family, the capture would not show the family filter'); }); await fam.click(); await page.getByTestId('messages-topic-found').waitFor(); } },
  { name: 'messages-picker-long-topics30', cluster: 'topics30', path: '/c/topics30/messages', ready: testid('messages-topic-panel'), widths: [1280, 1500], act: async (page) => { await page.getByTestId('messages-topic-search').fill('entreprise'); await page.getByTestId('messages-topic-found').waitFor(); } },
  { name: 'messages-picker-many-topics32', cluster: 'topics32', path: '/c/topics32/messages', ready: testid('messages-topic-panel'), widths: [1280, 1500], act: async (page) => { await page.getByTestId('messages-topic-search').fill('a'); await page.getByTestId('messages-topic-found').waitFor(); } },
  // v34, R34c (figure 7): « Lire comme > Interne à Kafka » on __consumer_offsets of the preset cycle, whose groups write the records. The key is aimed at by a
  // rule of the masking (serve.sh): the account `admin` has the block off, `dpo` chooses it, and reads the decoding after « Lire ».
  { name: 'messages-internal-masked-rebut', cluster: 'rebut', path: '/c/rebut/messages?topic=__consumer_offsets', timeout: 300_000, ready: testid('messages-how'), act: readInternal },
  { name: 'messages-internal-choice-rebut', cluster: 'rebut', who: 'dpo', path: '/c/rebut/messages?topic=__consumer_offsets', timeout: 300_000, ready: testid('messages-how'), act: async (page) => { await readInternal(page); await page.getByTestId('messages-readas-kafka').click(); } },
  { name: 'messages-internal-decoded-rebut', cluster: 'rebut', who: 'dpo', path: '/c/rebut/messages?topic=__consumer_offsets', timeout: 300_000, ready: testid('messages-how'), act: async (page) => { await readInternal(page); await page.getByTestId('messages-readas-kafka').click(); await page.getByTestId('messages-reread-as-go').click(); await page.locator('li.message').first().waitFor(); } },
  { name: 'messages-produce-atelier', cluster: 'atelier', path: '/c/atelier/messages?topic=orders&mode=produce', ready: testid('messages-screen') },
  // The composed message (v33, lot J1a, step 40): the choice of a model, a draft, its sheet (the catalogue has no relay: the sheet says so), the sends.
  // The draft the screens make is erased once they are taken.
  { name: 'courriers-modeles-demo', cluster: D, path: '/courriers?tpl=new', ready: testid('compose-templates'), widths: [1280, 1500] },
  { name: 'courriers-brouillon-demo', cluster: D, path: '/courriers?tpl=new', ready: `${testid('compose-templates')}, ${testid('compose-work')}`, widths: [1280, 1500], act: startFreeDraft, done: eraseDraft },
  {
    name: 'courriers-feuille-demo',
    cluster: D,
    path: '/courriers?tpl=new',
    ready: `${testid('compose-templates')}, ${testid('compose-work')}`,
    widths: [1280, 1500],
    act: async (page) => {
      await startFreeDraft(page);
      await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
      await page.getByTestId('sheet-norelay').waitFor();
    },
    done: eraseDraft,
  },
  { name: 'courriers-envoyes-demo', cluster: D, path: '/courriers?tab=sent', ready: testid('sent-empty'), widths: [1280, 1500] },
  { name: 'events-demo', cluster: D, path: (s) => `/c/demo/events?at=${after(s)}&win=1h`, ready: testid('events-frieze') },
  // The events in their list (v34, lot E2: the frieze is the default view, `as=list` the table of the groups).
  { name: 'events-list-chronique', cluster: 'chronique', path: '/c/chronique/events?win=1h&as=list', ready: testid('events-view-list') },
  { name: 'events-before-chronique', cluster: 'chronique', path: () => `/c/chronique/events?win=1h&subject=payments.orders&of=topic&before=${Date.now() - 60_000}`, ready: testid('just-before') },
  // The three steps of « just before » (v33, lot D4a, steps 34 to 36): in the detail of an alert, as three counts under a problem, and at a point of a curve.
  {
    name: 'alert-before-banc',
    cluster: 'banc',
    path: '/c/banc/alerts',
    ready: testid('alert'),
    timeout: 240_000,
    act: async (page) => {
      await page.getByTestId('alert-detail-toggle').first().click();
      await page.getByTestId('just-before').first().waitFor();
    },
  },
  {
    name: 'issues-before-retard',
    cluster: 'retard',
    path: '/c/retard',
    ready: testid('issue-growing_lag'),
    timeout: 240_000,
    act: async (page) => {
      await page.getByTestId('issue-before').first().click();
      await page.getByTestId('jb-counts').first().waitFor();
    },
  },
  {
    name: 'curve-acts-chronique',
    cluster: 'chronique',
    path: '/c/chronique/t/payments.orders?tab=activity&view=curves&win=1h',
    ready: testid('curve-topic_end'),
    act: async (page) => {
      const curve = page.getByTestId('curve-topic_end');
      await page.waitForFunction(() => Number(document.querySelector('[data-testid="curve-topic_end"]')?.getAttribute('data-points')) > 1, undefined, { timeout: 60_000 });
      await curve.locator('svg[role="img"]').click();
      await page.getByTestId('curve-acts').first().waitFor();
    },
  },
  { name: 'events-annotate-chronique', cluster: 'chronique', path: '/c/chronique/events?win=1h&annotate=1&nature=change&scope=broker&name=2&from=1796000000000&text=Montée%20de%20version%20préparée&ref=CHG-9', ready: testid('note-panel') },
  { name: 'events-empty-banc', cluster: 'banc', path: '/c/banc/events?win=1h', ready: testid('events-empty') },
  { name: 'compare-demo', cluster: D, path: (s) => `/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}`, ready: testid('compare-figures') },
  { name: 'compare-flux-demo', cluster: D, path: (s) => `/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}&view=flux`, ready: testid('compare-moves') },
  { name: 'compare-table-demo', cluster: D, path: (s) => `/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}&view=table`, ready: '[data-testid="compare-partitions"], [data-testid="compare-partitions-none"]' },
  { name: 'compare-sheet-demo', cluster: D, path: (s) => `/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}&open=b1`, ready: testid('compare-sheet') },
  { name: 'journal-atelier', cluster: 'atelier', path: '/c/atelier/journal?as=table', ready: '[data-testid="journal"], [data-testid="journal-none-shown"], [data-testid="journal-empty"]' },
  { name: 'journal-reads-atelier', cluster: 'atelier', path: '/c/atelier/journal?show=reads&as=table', ready: '[data-testid="journal"], [data-testid="journal-none-shown"], [data-testid="journal-empty"]' },
  { name: 'journal-frieze-atelier', cluster: 'atelier', path: '/c/atelier/journal', ready: '[data-testid="audit-lanes"], [data-testid="audit-none-shown"], [data-testid="audit-empty"]' },
  { name: 'alerts-demo', cluster: D, path: '/c/demo/alerts' },
  // Past eight alerts the page groups them by type (v29, D1): a card in sight, or the line that says the page is grouped.
  { name: 'alerts-thresholds', cluster: 'thresholds', path: '/c/thresholds/alerts', ready: ALERTS_SHOWN, timeout: 240_000 },
  // The alerts linked to their root (v32, lot D3b): the rack dc-b is lost, the alerts that coincide are listed under it; the home and the history say it too.
  { name: 'alerts-racine', cluster: 'racine', path: '/c/racine/alerts', ready: '[data-testid="alert"][data-linked]', timeout: 240_000 },
  { name: 'home-racine', cluster: 'racine', path: '/c/racine', ready: testid('issue-linked-list'), timeout: 240_000 },
  { name: 'alerts-long-replay', cluster: 'kafka4-replay', path: '/c/kafka4-replay/alerts' },
  // The page of the alerts of v29: the rules are a view of their own, a detail opened, the history as a table, the panel of the channels.
  { name: 'alerts-rules-view', cluster: 'kafka4-replay', path: '/c/kafka4-replay/alerts?view=rules', ready: testid('rules-section') },
  // The rules in the database (v30, lot D2): the shipped problems, the settings of one, the editor (new, existing, a long name) and the group that says what watches it.
  { name: 'rules-shipped-banc', cluster: 'banc', path: '/c/banc/alerts?view=rules', who: 'supa', ready: testid('shipped-section') },
  {
    name: 'rules-shipped-panel-banc',
    cluster: 'banc',
    path: '/c/banc/alerts?view=rules',
    who: 'supa',
    ready: testid('shipped-section'),
    act: async (page) => {
      await page.getByTestId('shipped-more').click();
      await page.locator('[data-testid="shipped-rule"][data-kind="retention_risk"]').click();
      await page.getByTestId('shipped-panel').waitFor();
    },
  },
  { name: 'rules-editor-new-thresholds', cluster: 'thresholds', path: '/c/thresholds/alerts?view=rules&new=1&model=lag', who: 'supa', ready: testid('rule-sentence') },
  { name: 'rules-editor-edit-thresholds', cluster: 'thresholds', path: '/c/thresholds/alerts?view=rules&edit=late-click', who: 'supa', ready: testid('rule-sentence') },
  { name: 'rules-editor-reader-thresholds', cluster: 'thresholds', path: '/c/thresholds/alerts?view=rules&edit=late-click', ready: testid('rule-readonly') },
  {
    name: 'rules-editor-long-name',
    cluster: 'kafka4-replay',
    path: '/c/kafka4-replay/alerts?view=rules&edit=reseau-entrant-des-machines-kafka-par-rapport-aux-heures-ouvrees-du-site-principal',
    who: 'supa',
    ready: testid('rule-sentence'),
  },
  // The rules, second part (v31, lot D2b): a shipped threshold that is not measured everywhere (its panel), the editor of a rule on events (existing, reader, new).
  {
    name: 'rules-shipped-threshold-thresholds',
    cluster: 'thresholds',
    path: '/c/thresholds/alerts?view=rules',
    who: 'supa',
    ready: testid('shipped-section'),
    act: async (page) => {
      await page.locator('[data-testid="shipped-rule"][data-kind="produce_failures"]').click();
      await page.getByTestId('shipped-panel').waitFor();
    },
  },
  { name: 'rules-editor-events-replay', cluster: 'kafka4-replay', path: '/c/kafka4-replay/alerts?view=rules&edit=topics-prod-recrees', who: 'supa', ready: testid('rule-sentence') },
  { name: 'rules-editor-events-reader', cluster: 'offsets', path: '/c/offsets/alerts?view=rules&edit=machine-perdue', ready: testid('rule-readonly') },
  {
    name: 'rules-editor-events-new',
    cluster: 'offsets',
    path: '/c/offsets/alerts?view=rules&new=1',
    who: 'supa',
    ready: testid('rule-sentence'),
    act: async (page) => {
      await page.getByTestId('rule-scope-events').click();
      await page.getByTestId('event-fields').waitFor();
    },
  },
  { name: 'rules-group-thresholds', cluster: 'thresholds', path: '/c/thresholds/g/clickstream-agg?view=access', who: 'supa', ready: testid('group-alerts') },
  {
    name: 'alerts-detail-thresholds',
    cluster: 'thresholds',
    path: '/c/thresholds/alerts',
    ready: ALERTS_SHOWN,
    timeout: 240_000,
    act: async (page) => {
      // Grouped, the first card is in a folded group: unfold them all first.
      const all = page.getByTestId('alerts-expand-all');
      if (await all.isVisible()) await all.click();
      await page.getByTestId('alert-detail-toggle').first().click();
      await page.getByTestId('alert-detail').first().waitFor();
    },
  },
  {
    name: 'alerts-history-table-banc',
    cluster: 'banc',
    path: '/c/banc/alerts?view=history',
    ready: testid('alert-history'),
    act: async (page) => {
      await page.getByTestId('alerts-view-table').click();
      await page.getByTestId('alert-history-table').waitFor();
    },
  },
  // The alerts of v34 (lot E1): the table of the alerts in progress, the sheet of an alert in the right column, the replay of a rule as a table.
  { name: 'alerts-table-banc', cluster: 'banc', path: '/c/banc/alerts?as=table', ready: testid('alerts-table'), timeout: 240_000 },
  {
    name: 'alerts-sheet-banc',
    cluster: 'banc',
    path: '/c/banc/alerts',
    ready: testid('alert'),
    timeout: 240_000,
    act: async (page) => {
      await page.getByTestId('alert-detail-toggle').first().click();
      await page.getByTestId('alert-sheet').waitFor();
    },
  },
  {
    name: 'rules-replay-table-thresholds',
    cluster: 'thresholds',
    path: '/c/thresholds/alerts?view=rules&new=1&model=lag',
    who: 'supa',
    ready: testid('rule-sentence'),
    act: async (page) => {
      // The switch is there once the replay has episodes: without one the screen is the replay that says so.
      await page.getByTestId('rule-replay').waitFor({ timeout: 90_000 });
      const table = page.getByTestId('replay-view-table');
      if ((await table.count()) === 0) return;
      await table.click();
      await page.getByTestId('replay-objects').waitFor();
    },
  },
  {
    name: 'alerts-channels-banc',
    cluster: 'banc',
    path: '/c/banc/alerts?view=channels',
    ready: testid('alert-channels-panel'),
  },

  // The channels of v33 (lot D3c): the detail of a channel unfolded (type, headers, cap, preview), at 1280 and 1500 px, on the real state of the
  // server. `banc` holds no channel: the panel then shows its real empty state, and nothing is posed to make it fuller.
  {
    name: 'alerts-channels-detail-banc',
    cluster: 'banc',
    path: '/c/banc/alerts?view=channels',
    who: 'supa',
    widths: [1280, 1500],
    ready: testid('alert-channels-panel'),
    act: async (page) => {
      for (const d of await page.getByTestId('channel-detail').all()) await d.locator('summary').click();
    },
  },

  // --- Moves, Replays, Approvals, Security, Schemas, Connect ---------------------------------------------------------------
  { name: 'moves-atelier', cluster: 'atelier', path: '/c/atelier/moves' },
  // v34, P4a: the jobs block as a table (the office of the list), the timeline being the default.
  { name: 'moves-table-atelier', cluster: 'atelier', path: '/c/atelier/moves?as=table', ready: testid('moves-jobs'), timeout: 240_000, act: startSlowJob, done: cancelJobs, widths: [1280, 1500] },
  // v34, P4b: the partitions of the job as a list (the flow is the default), and its balance sheet.
  { name: 'moves-list-atelier', cluster: 'atelier', path: '/c/atelier/moves?view=list', ready: testid('move-items'), timeout: 240_000, act: startSlowJob, done: cancelJobs, widths: [1280, 1500] },
  { name: 'moves-bilan-atelier', cluster: 'atelier', path: '/c/atelier/moves', ready: testid('move-bilan'), timeout: 240_000, act: cancelledJob, widths: [1280, 1500] },
  // v30, F1: the entry « New reassignment », and the preview of a rebalance of a part of the cluster (a real plan: a topic named).
  {
    name: 'moves-new-atelier',
    cluster: 'atelier',
    path: '/c/atelier/moves',
    // The five gestures are in the action bar whatever the state of the page (v34, P4c): « Rééquilibrer… » opens the form of the rebalance.
    ready: testid('move-new-button'),
    act: async (page) => {
      await page.getByTestId('move-new-button').click();
      await page.getByTestId('new-move-rebalance').click();
      await page.getByTestId('scope-topics').click();
    },
  },
  // v34, P4c: the bar of the five gestures, the empty state, a reader (no gesture, told why) and a cluster closed to actions (five closed buttons).
  { name: 'moves-bar-atelier', cluster: 'atelier', path: '/c/atelier/moves', ready: testid('move-new-button'), widths: [1280, 1500] },
  { name: 'moves-empty-maintenance', cluster: 'maintenance', path: '/c/maintenance/moves', ready: testid('moves-empty'), widths: [1280, 1500] },
  { name: 'moves-reader-atelier', cluster: 'atelier', path: '/c/atelier/moves', who: 'lecteur', ready: testid('action-bar'), widths: [1280, 1500] },
  { name: 'moves-closed-demo', cluster: 'demo', path: '/c/demo/moves', ready: testid('move-new-button'), widths: [1280, 1500] },
  {
    name: 'moves-scope-preview-atelier',
    cluster: 'atelier',
    path: '/c/atelier',
    ready: testid('cluster-rebalance-action'),
    act: async (page) => {
      await page.getByTestId('cluster-rebalance-action').click();
      await page.getByTestId('scope-topics').click();
      await page.getByTestId('parts-add').click();
      await page.getByTestId('parts-add-search').fill('orders');
      await page.getByTestId('parts-add-orders').click();
      await page.getByTestId('action-preview-button').click();
      await page.getByTestId('plan-scope').waitFor();
    },
  },
  // v34 (E3a): Flux is the view of office; Advance and Table are the other two views. The sheet of a replay (`job=`) has no entry:
  // the suite makes no replay without a gesture (replay.spec.ts and replays-v34.spec.ts start theirs), so nothing here is to open.
  { name: 'replays-atelier', cluster: 'atelier', path: '/c/atelier/replays', ready: testid('replays-view-flow') },
  { name: 'replays-advance-atelier', cluster: 'atelier', path: '/c/atelier/replays?as=advance', ready: testid('replays-view-advance') },
  { name: 'replays-table-atelier', cluster: 'atelier', path: '/c/atelier/replays?as=table', ready: testid('replays-view-table') },
  // v34 (E3b): Deadlines is the view of office; By kind and Table are the other two. The sheet of a request has no entry:
  // the `approvals` cluster of the suite holds no request without a gesture (seen empty on the captures), so nothing here is to open.
  { name: 'approvals-approvals', cluster: 'approvals', path: '/c/approvals/approvals', ready: testid('approvals-view-due') },
  { name: 'approvals-all-approvals', cluster: 'approvals', path: '/c/approvals/approvals?state=all', ready: testid('approvals-view-due') },
  { name: 'approvals-kinds-approvals', cluster: 'approvals', path: '/c/approvals/approvals?as=kinds', ready: testid('approvals-view-kinds') },
  { name: 'approvals-table-approvals', cluster: 'approvals', path: '/c/approvals/approvals?as=table', ready: testid('approvals-view-table') },
  { name: 'security-acls-atelier', cluster: 'atelier', path: '/c/atelier/security?as=table', ready: testid('acl-row') },
  { name: 'security-users-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=users&as=table' },
  { name: 'security-quotas-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=quotas' },
  { name: 'security-principal-atelier', cluster: 'atelier', path: '/c/atelier/security?open=p:User:contractor&as=table' },
  { name: 'security-acls-large', cluster: 'large', path: '/c/large/security', timeout: SLOW },
  // v34 (O1): the three drawings of the Security screen (Flow is the view of office), the card of a principal in the column, the settings.
  { name: 'security-flow-atelier', cluster: 'atelier', path: '/c/atelier/security' },
  { name: 'security-accounts-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=users' },
  { name: 'security-accounts-table-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=users&as=table', widths: [1280, 1500] },
  { name: 'security-principal-card-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=users&open=p:User:contractor' },
  { name: 'security-settings-atelier', cluster: 'atelier', path: '/c/atelier/security?open=settings' },
  // v34 (O2): the forms that the gestures of the bar open, and the sheet of a principal with its "Touche ≈".
  { name: 'security-acl-form-atelier', cluster: 'atelier', path: '/c/atelier/security', ready: testid('acl-new'), act: async (p) => { await p.getByTestId('acl-new').click(); await p.getByTestId('acl-new-producer').waitFor(); }, widths: [1280, 1500] },
  { name: 'security-account-form-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=users', ready: testid('user-new'), act: async (p) => { await p.getByTestId('user-new').click(); await p.getByTestId('scram-user').waitFor(); }, widths: [1280, 1500] },
  { name: 'security-quota-form-atelier', cluster: 'atelier', path: '/c/atelier/security?tab=quotas', ready: testid('quota-new'), act: async (p) => { await p.getByTestId('quota-new').click(); await p.getByTestId('quota-name-user').waitFor(); }, widths: [1280, 1500] },
  { name: 'security-principal-touches-atelier', cluster: 'atelier', path: '/c/atelier/security?open=p:User:contractor', ready: testid('principal-touches'), widths: [1280, 1500] },
  // v34 (A5): the menu of the objects, shown open: « Autres actions ▾ » of the card of a principal (the right click is withdrawn since the human pass of 10/12).
  { name: 'security-principal-menu-atelier', cluster: 'atelier', path: '/c/atelier/security?open=p:User:contractor', ready: testid('principal-sheet-menu-more'), act: async (p) => { await p.getByTestId('principal-sheet-menu-more').click(); await p.locator('[role="menu"]:popover-open').waitFor(); }, widths: [1280, 1500] },
  { name: 'schemas-atelier', cluster: 'atelier', path: '/c/atelier/schemas', ready: testid('schemas-blocks') },
  { name: 'schemas-table-atelier', cluster: 'atelier', path: '/c/atelier/schemas?as=table', ready: testid('schemas-table') },
  { name: 'schemas-subject-atelier', cluster: 'atelier', path: '/c/atelier/schemas?subject=orders-value', ready: testid('schema-detail') },
  { name: 'schemas-none-banc', cluster: 'banc', path: '/c/banc/schemas' },
  // v30 (lot E2): `schemas30` keeps the history of its registry in _schemas; the sub-views of a subject, on a subject that has two versions.
  { name: 'schemas-history-schemas30', cluster: 'schemas30', path: '/c/schemas30/schemas?subject=orders-value', ready: testid('schema-timeline') },
  { name: 'schemas-version-schemas30', cluster: 'schemas30', path: '/c/schemas30/schemas?subject=orders-value&view=version&v=2', ready: testid('schema-text') },
  { name: 'schemas-diff-schemas30', cluster: 'schemas30', path: '/c/schemas30/schemas?subject=orders-value&view=diff&v=2&with=1', ready: testid('schema-verdict') },
  { name: 'schemas-usage-schemas30', cluster: 'schemas30', path: '/c/schemas30/schemas?subject=orders-value&view=usage', ready: testid('schema-usage-topic') },
  { name: 'schemas-usage-none-schemas30', cluster: 'schemas30', path: '/c/schemas30/schemas?subject=common-money&view=usage', ready: testid('schema-usage-none') },
  { name: 'connect-atelier', cluster: 'atelier', path: '/c/atelier/connect?as=table', ready: testid('connector-row') },
  { name: 'connect-failed-atelier', cluster: 'atelier', path: '/c/atelier/connect?connect=main&peek=warehouse-sink&as=table', ready: testid('connector-side-name') },
  { name: 'connect-none-banc', cluster: 'banc', path: '/c/banc/connect' },
  // The v34 (lot C4b): the three views of the list, the health of a Connect cluster in the right column, the drawer of the filters open.
  { name: 'connect-tiles-atelier', cluster: 'atelier', path: '/c/atelier/connect', ready: testid('connector-tile') },
  { name: 'connect-workers-atelier', cluster: 'atelier', path: '/c/atelier/connect?as=workers', ready: testid('connect-workers') },
  { name: 'connect-table-atelier', cluster: 'atelier', path: '/c/atelier/connect?as=table', ready: testid('connector-row') },
  { name: 'connect-health-right-atelier', cluster: 'atelier', path: '/c/atelier/connect?health=main', ready: testid('connect-health') },
  { name: 'connect-drawer-atelier', cluster: 'atelier', path: '/c/atelier/connect', ready: testid('connector-tile'), act: openFilters },
  // The v30 (lot E1): the history of a connector, on `histoire`, whose past is written by web/e2e/seed.
  { name: 'connect-history-histoire', cluster: 'histoire', path: '/c/histoire/connect/main/audit-sink?view=history&win=15d', ready: testid('connector-timeline') },
  { name: 'connect-history-warehouse-histoire', cluster: 'histoire', path: '/c/histoire/connect/main/warehouse-sink?view=history&win=7d', ready: testid('connector-timeline') },
  { name: 'connect-history-deleted-histoire', cluster: 'histoire', path: '/c/histoire/connect/main/tmp-export?view=history&win=15d', ready: testid('connector-history') },
  // The v31 (lot E3a): a failed sink with its causes and its group, a source with its offsets, the bar of the gestures in bulk, on `pilote`.
  // The v34 (lot C5): the sheet of a connector, its four panes, a source and a sink, one that failed, one that a repository drives, and the list with its summary.
  { name: 'connector-summary-pilote', cluster: 'pilote', path: '/c/pilote/connect/main/audit-sink', ready: testid('connector-sheet-band') },
  { name: 'connector-flow-sink-pilote', cluster: 'pilote', path: '/c/pilote/connect/main/audit-sink?view=flow', ready: testid('connector-sankey') },
  { name: 'connector-flow-source-pilote', cluster: 'pilote', path: '/c/pilote/connect/main/orders-source?view=flow', ready: testid('connector-sankey') },
  { name: 'connector-config-pilote', cluster: 'pilote', path: '/c/pilote/connect/main/audit-sink?view=config', ready: testid('connector-config-readable') },
  { name: 'connector-history-histoire', cluster: 'histoire', path: '/c/histoire/connect/main/audit-sink?view=history&win=15d', ready: testid('connector-timeline') },
  { name: 'connector-failed-atelier', cluster: 'atelier', path: '/c/atelier/connect/main/warehouse-sink', ready: testid('connector-sheet-band') },
  { name: 'connector-managed-depot', cluster: 'pilote-depot', path: '/c/pilote-depot/connect/main/clickstream-archive', ready: testid('connector-managed') },
  { name: 'connect-peek-atelier', cluster: 'atelier', path: '/c/atelier/connect?as=table&peek=audit-sink', ready: testid('connector-side-name') },
  { name: 'connect-causes-pilote', cluster: 'pilote', path: '/c/pilote/connect/main/audit-sink', ready: testid('connector-causes') },
  { name: 'connect-offsets-pilote', cluster: 'pilote', path: '/c/pilote/connect/main/orders-source?view=config', ready: testid('connector-action-offsets') },
  { name: 'connect-bulk-pilote', cluster: 'pilote', path: '/c/pilote/connect?connect=main&as=table', ready: testid('bulk-count') },
  // The lag of v30 (lot B1), on `retard`: the table by priority with its slope, drain time, deadline and classes; the blocks coloured by slope; a
  // slope chosen in the filters; the consumers of a topic; the alert of a lag that grows with what the live problem says of each group.
  { name: 'groups-retard-table', cluster: 'retard', path: '/c/retard/org?tab=groups&as=table&sort=priority', ready: testid('org-group-trend') },
  { name: 'groups-retard-blocks-trend', cluster: 'retard', path: '/c/retard/org?tab=groups&color=trend', ready: testid('org-group-ledger-writer') },
  { name: 'groups-retard-filtered', cluster: 'retard', path: '/c/retard/org?tab=groups&as=table&trend=rising', ready: testid('org-group-trend') },
  { name: 'topic-consumers-retard', cluster: 'retard', path: '/c/retard/t/retard.orders?tab=consumers&view=table', ready: testid('consumers') },
  // Since v34 (E1.13) the ledger of the lag per object is in the sheet of the alert, not on its card: the sheet of the first alert is opened.
  {
    name: 'alerts-retard',
    cluster: 'retard',
    path: '/c/retard/alerts',
    ready: ALERTS_SHOWN,
    timeout: 240_000,
    act: async (page) => {
      const all = page.getByTestId('alerts-expand-all');
      if (await all.isVisible()) await all.click();
      // The ledger of the lag is in the sheet of the alert that carries one: the server says which.
      const list = (await (await page.request.get('/api/v1/alerts?cluster=retard')).json()) as { items?: { id: string; lag?: unknown[] }[] };
      const id = (list.items ?? []).find((a) => a.lag?.length)?.id;
      if (!id) throw new Error('alerts-retard: no alert carries a ledger of the lag');
      await page.locator(`[data-testid="alert"][data-id="${id}"]`).getByTestId('alert-detail-toggle').click({ timeout: 90_000 });
      await page.getByTestId('alert-lag-object').first().waitFor({ timeout: 90_000 });
    },
  },

  // --- v30, lot C2: the configuration and the retention of a topic, the technical topics of the list (the preset topics30) ------
  { name: 'topic-config-topics30', cluster: 'topics30', path: '/c/topics30/t/paiements.transactions?tab=config', ready: testid('retention-effective') },
  { name: 'topic-config-96-topics30', cluster: 'topics30', path: '/c/topics30/t/clics.web.bruts?tab=config', ready: testid('retention-band') },
  { name: 'topic-config-compacted-topics30', cluster: 'topics30', path: '/c/topics30/t/audit-log?tab=config', ready: testid('retention-effective') },
  { name: 'topic-config-long-topics30', cluster: 'topics30', path: `/c/topics30/t/${encodeURIComponent(Topics30LongTopic)}?tab=config&view=list`, ready: testid('config-list') },
  { name: 'org-topics-table-topics30', cluster: 'topics30', path: '/c/topics30/org?tab=topics&as=table', ready: testid('org-filters') },
  { name: 'org-topics-streams-topics30', cluster: 'topics30', path: '/c/topics30/org?tab=topics&as=table&nature=streams', ready: testid('org-filters') },
  // --- v31, lot F1b: the view by broker of a job, the objective of filling, the changes of replicas of the journal --------------
  // The pause explained (the partitions that caused it, the health back) needs a cluster that loses its brokers while it is open to
  // actions, which the simulator does not give: the specs of moves-v31 set its answers. Here the job is a real one, started once
  // (the capture goes through four widths and two themes) at a throttle of 1 KiB/s so that it lasts.
  {
    name: 'moves-brokers-atelier',
    cluster: 'atelier',
    path: '/c/atelier/moves',
    ready: testid('move-job'),
    timeout: 240_000,
    act: async (page) => {
      await startSlowJob(page);
      await jobView(page, 'brokers');
      await page.locator(testid('move-broker')).first().waitFor({ timeout: 90_000 });
    },
    // The job lasts at 1 KiB/s: left running it would hold the cluster for the screens and the specs that follow.
    done: cancelJobs,
  },
  { name: 'settings-alerts-objective', cluster: '-', path: '/settings?section=alerts', who: 'supa', ready: '[data-testid^="settings-target:"]' },
  { name: 'journal-changes-atelier', cluster: 'atelier', path: '/c/atelier/journal?show=changes&period=all&as=table', ready: '[data-testid="journal"], [data-testid="journal-none-shown"], [data-testid="journal-empty"]' },
  // v50: the cleanup screen on the preset `cleanup` (replayed over 40 days), at the default delay of 30 days: the map, once its history is long enough to judge.
  { name: 'menage-cleanup', cluster: 'cleanup', path: '/c/cleanup/cleanup', ready: '[data-testid="menage-map"]' },
  // --- v31, F2a: the operations declared on a cluster (the cluster maintenance plays a rolling restart of its six machines) ---------
  { name: 'operations-maintenance', cluster: 'maintenance', path: '/c/maintenance/operations', ready: testid('operation-launch-elect') },
  // The form to declare, with its preview (unit by unit, the topic whose minimum equals its factor).
  { name: 'operations-declare-maintenance', cluster: 'maintenance', path: '/c/maintenance/operations?declare=1', ready: testid('operation-preview-sum') },
  // A cluster closed to actions: the page, with the election greyed out.
  { name: 'operations-demo', cluster: 'demo', path: '/c/demo/operations', ready: testid('operation-launch-elect') },
  // The tabs of the screen (v34, lot E2): the declared operations as cards, the history as a table (the frieze is `operations-frieze-maintenance`).
  { name: 'operations-declared-maintenance', cluster: 'maintenance', path: '/c/maintenance/operations?block=declared', ready: testid('operations-declared') },
  { name: 'operations-table-maintenance', cluster: 'maintenance', path: '/c/maintenance/operations?block=history&as=table&win=24h', ready: testid('operations-view-table') },
  // --- v33, F3a: the versions of the brokers (the climb of `upgrade`: the map, the history) and the leaders removed from the brokers ---------------
  { name: 'operations-versions-upgrade', cluster: 'upgrade', path: '/c/upgrade/versions', ready: testid('versions-map') },
  // The v34 (lot P5a): the versions have their own screen; the history and the table are views, the card of a broker opens in the column, a cluster that does not answer says so.
  { name: 'versions-history-upgrade', cluster: 'upgrade', path: '/c/upgrade/versions?view=history', ready: testid('versions-timeline') },
  { name: 'versions-table-upgrade', cluster: 'upgrade', path: '/c/upgrade/versions?view=table', ready: testid('versions-table') },
  { name: 'versions-sheet-upgrade', cluster: 'upgrade', path: '/c/upgrade/versions?b=1', ready: testid('version-sheet') },
  // The v34 (lot P5b): the block of the features of Kafka under the views, as levels (the default) and as the table of the v33.
  { name: 'versions-features-kafka4', cluster: 'kafka4', path: '/c/kafka4/versions', ready: testid('versions-features') },
  { name: 'versions-features-table-kafka4', cluster: 'kafka4', path: '/c/kafka4/versions?features=table', ready: testid('versions-features') },
  // The band of the leaders removed: the cluster `demote` (its own, written by demote-v33.spec.ts) gets one removal from the screen's own plan if none is there
  // (a broker that the answer « ready? » gives as ready and that leads something), then the band is waited for.
  {
    name: 'operations-demote',
    cluster: 'demote',
    path: '/c/demote/operations',
    timeout: 240_000,
    ready: async (page) => {
      const call = async (p: 'plan' | 'execute', body: unknown) => {
        const { csrf } = await (await page.request.get('/api/v1/session')).json();
        return page.request.post(`/api/v1/clusters/demote/actions/${p}`, { data: body, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
      };
      const has = async () => ((await (await page.request.get('/api/v1/clusters/demote/leadership-away')).json()).demotions ?? []).length > 0;
      if (!(await has())) {
        for (let id = 1; id <= 12; id++) {
          const r = await (await page.request.get(`/api/v1/clusters/demote/restart-ready?broker=${id}`)).json();
          if (!((r.ready?.verdict === 'yes' || r.ready?.verdict === 'yes_but') && (r.ready.counts?.leaders ?? 0) > 0)) continue;
          const body = { kind: 'placement.leaders', away: [id] };
          const plan = await (await call('plan', body)).json();
          await call('execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token });
          break;
        }
      }
      await page.reload();
      await page.locator(testid('leadership-away')).waitFor({ state: 'visible', timeout: 120_000 });
    },
  },
  // --- v32, F2b: the frieze with what was seen without declaration, and the bands of the work on the curves -----------------------
  { name: 'operations-frieze-maintenance', cluster: 'maintenance', path: '/c/maintenance/operations?block=history&win=24h', ready: testid('operation-frieze') },
  // --- v52: the screen Exploitation > Contrôles, one drawing per check (the grid of the brokers, the axis of the families, the triads) and the all-clear sentence ---
  { name: 'checks-brokers', cluster: 'drift', path: '/c/drift/checks?control=broker_config_differs', ready: testid('checks-broker-grid') },
  { name: 'checks-families', cluster: 'dense', path: '/c/dense/checks?control=family_outlier', ready: testid('checks-family-axis') },
  { name: 'checks-triads', cluster: 'suite', path: '/c/suite/checks?control=min_isr_one', ready: testid('checks-triad') },
  { name: 'checks-clear', cluster: 'wide', path: '/c/wide/checks', ready: testid('checks-clear') },
  { name: 'evolution-bands-maintenance', cluster: 'maintenance', path: '/c/maintenance?map=evolution&measure=replicas', ready: testid('evolution') },

  // --- v32, E3b: Kafka Connect, the sequel (rebut: the preset cycle with the simulated Connect; histoire: fifteen days of the journal) ---
  { name: 'connect-workers-rebut', cluster: 'rebut', path: '/c/rebut/connect?connect=main&health=main', ready: testid('connect-health') },
  // The form of a temporary level of log (the return is automatic, 24 h at most, written in the audit trail before the write).
  { name: 'connect-levels-rebut', cluster: 'rebut', path: '/c/rebut/connect?connect=main&health=main', timeout: 300_000, ready: testid('connect-log-logger-input'), act: async (page) => { await page.locator('[data-testid="connect-log-open"]:not([disabled])').click({ timeout: 90_000 }); await page.getByTestId('connect-log-logger-input').waitFor(); } },
  { name: 'connect-plugins-parc', cluster: 'parc', path: '/c/parc/connect?connect=main&health=main', timeout: 300_000, ready: testid('connect-inventory-plugins'), act: async (page) => { await page.getByTestId('connect-inventory-plugins-toggle').click(); await page.getByTestId('connect-plugin').first().waitFor(); } },
  { name: 'connect-inventory-rebut', cluster: 'rebut', path: '/c/rebut/connect?connect=main&health=main', ready: testid('connect-inventory-internal'), act: async (page) => { await page.getByTestId('connect-inventory-internal-toggle').click(); await page.getByTestId('connect-inventory-risks-toggle').click(); } },
  // The queue of rejects of a sink, counted from the series of its topic (the sink is made behind the interface, once).
  {
    name: 'connect-dlq-rebut', cluster: 'rebut', path: '/c/rebut/connect/main/catalogue-dlq', timeout: 300_000,
    ready: async (page) => {
      const SINK = 'org.apache.kafka.connect.file.FileStreamSinkConnector';
      try { await act(page, { kind: 'connector.create', connect: 'main', plugin: SINK, connector: 'catalogue-dlq', settings: { topics: 'orders', file: '/tmp/e2e-out.txt', 'errors.deadletterqueue.topic.name': 'dlq.shop' } }, 'rebut'); } catch { /* already made by a previous width */ }
      await page.goto('/c/rebut/connect/main/catalogue-dlq');
      await page.locator('[data-testid="dlq-counts"][data-in24h]:not([data-in24h="0"])').waitFor({ timeout: 90_000 });
    },
  },
  { name: 'connect-recurrence-histoire', cluster: 'histoire', path: '/c/histoire/connect/main/audit-sink?view=history&win=15d', ready: testid('recurrence-map') },

  // --- v31, lot B3: the topology of the consumers, the coordinator and the leader, the share between the members (the preset topologie) ---
  { name: 'topology-machines-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=topology', ready: testid('topo-nets') },
  { name: 'topology-machine-panel-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=topology&pick=10.20.2.99', ready: testid('topo-panel') },
  // --- v33, lot B3c: the clients new or gone, the new addresses, "held since" (the preset clients: ten days of readings, seeded) ---
  { name: 'clients-topology-clients', cluster: 'clients', path: '/c/clients/org?tab=groups&as=topology', ready: testid('topo-nets') },
  { name: 'clients-members-new-clients', cluster: 'clients', path: '/c/clients/g/checkout-api', ready: testid('group-clients') },
  { name: 'clients-members-gone-clients', cluster: 'clients', path: '/c/clients/g/report-builder', ready: testid('group-clients') },
  { name: 'clients-history-clients', cluster: 'clients', path: '/c/clients/g/checkout-api?view=activity&sub=curves&win=7d', ready: testid('group-moments') },
  { name: 'topology-machines-16-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=topology&group_by=16&tsort=members', ready: testid('topo-nets') },
  { name: 'topology-brokers-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=topology&side=brokers', ready: testid('topo-racks') },
  { name: 'topology-broker-panel-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=topology&side=brokers&pick=7', ready: testid('topo-panel') },
  { name: 'topology-empty-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=topology&type=share&balance=unbalanced', ready: testid('topo-empty-filtered') },
  { name: 'groups-coordinator-table-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=table', ready: COORDINATOR_COLUMN },
  { name: 'groups-coordinated-topologie', cluster: 'topologie', path: '/c/topologie/org?tab=groups&as=table&coordinator=7', ready: testid('org-chip-coordinator') },
  { name: 'group-roles-unbalanced-topologie', cluster: 'topologie', path: groupUrl('topologie', 'orders-enricher', 'members'), ready: testid('group-balance-banner') },
  { name: 'group-roles-idle-topologie', cluster: 'topologie', path: groupUrl('topologie', 'notifications-dispatcher', 'members'), ready: testid('group-balance-idle') },
  { name: 'group-roles-consumer-topologie', cluster: 'topologie', path: '/c/topologie/g/inventory-sync', ready: testid('group-leader-none') },
  { name: 'group-members-convergence', cluster: 'convergence', path: groupUrl('convergence', 'orders-enrichment', 'members', { sub: 'messages' }), ready: async (p) => { await p.getByTestId('group-member-target').nth(3).waitFor(); await p.locator('[data-testid="group-target-cell"][data-kind="give"]').first().waitFor(); await p.getByTestId('group-epoch-rail-since').waitFor(); } },
  { name: 'group-members-delays-topologie', cluster: 'topologie', path: '/c/topologie/g/report-builder?view=members&sub=messages', ready: testid('group-member-rebalance') },
  { name: 'flow-physical-roles-topologie', cluster: 'topologie', path: '/c/topologie/flow?group=orders-enricher&view=physical&members=1', ready: '[data-testid^="flow-coordinator-"]' },
  // --- v32, lot B3b: the zoom on a rack and its groups, the shortcut of the page of a broker, the page of a group with its brokers (the preset suite) ---
  { name: 'zoom-groups-rack-suite', cluster: 'suite', path: '/c/suite/rack/dc-a', ready: testid('zoom-groups-sentence') },
  { name: 'zoom-groups-machine-suite', cluster: 'suite', path: '/c/suite/m/kafka-a', ready: testid('zoom-groups-sentence') },
  { name: 'broker-to-topology-suite', cluster: 'suite', path: '/c/suite/b/1', ready: testid('broker-to-topology') },
  { name: 'group-brokers-suite', cluster: 'suite', path: groupUrl('suite', 'invoice-batcher', 'members'), ready: testid('group-brokers-phrase') },

  // --- v32, lot A2b: the broker, the sequel (cluster jbod): runs, directories, the view Spread, the usual of the bytes ---------------
  { name: 'broker-runs-jbod', cluster: 'jbod', path: '/c/jbod/b/2?tab=restarts', ready: testid('broker-runs') },
  { name: 'broker-disks-jbod', cluster: 'jbod', path: '/c/jbod/b/1?tab=health&view=disk', ready: testid('broker-disks') },
  { name: 'overview-spread-jbod', cluster: 'jbod', path: '/c/jbod/spread', ready: testid('spread') },
  // The v34 (lot P5c): the screen of the gaps: the bars by rack, the table, the card of a broker in the column, a cluster with no agent.
  { name: 'spread-rack-jbod', cluster: 'jbod', path: '/c/jbod/spread?by=rack', ready: testid('spread') },
  { name: 'spread-table-jbod', cluster: 'jbod', path: '/c/jbod/spread?as=table', ready: testid('spread-table') },
  { name: 'spread-sheet-jbod', cluster: 'jbod', path: '/c/jbod/spread?b=1', ready: testid('broker-sheet') },
  { name: 'spread-noagent-atelier', cluster: 'atelier', path: '/c/atelier/spread?measure=cpu', ready: testid('spread-noagent') },
  // The v34 (lot P5d): the section of the settings that differ (a shortcut to the checks, whatever the cluster's collect read) and the mixed versions of the climb.
  { name: 'spread-configs-jbod', cluster: 'jbod', path: '/c/jbod/spread', ready: testid('spread-configs') },
  { name: 'spread-configs-upgrade', cluster: 'upgrade', path: '/c/upgrade/spread', ready: testid('spread-configs') },
  { name: 'spread-versions-upgrade', cluster: 'upgrade', path: '/c/upgrade/spread', ready: testid('spread-versions-line') },
  { name: 'broker-latency-band-agents', cluster: 'agents', path: '/c/agents/b/1?tab=health&win=24h&spread=1&mean=1&view=sat', ready: testid('curve-spread'), timeout: 480_000 },
  { name: 'broker-usual-band-agents', cluster: 'agents', path: '/c/agents/b/4?tab=health&win=1h&usual=band', ready: testid('broker-curves') },
  // --- v31, lot D3a: "What to do" under a problem, the gesture it opens, on an alert; the trail of a crossing; the links of the team --------
  { name: 'remedy-box-retard', cluster: 'retard', path: '/c/retard', ready: testid('issue-growing_lag'), act: async (p) => { await p.locator('li', { has: p.getByTestId('issue-growing_lag') }).getByTestId('issue-ask').click(); await p.getByTestId('remedy-layer').first().waitFor(); }, timeout: 240_000 },
  { name: 'remedy-gesture-gestes', cluster: 'gestes', path: '/c/gestes/t/legacy-events?remedy=exposed_broker.replication&issue=exposed_broker&item=legacy-events', ready: testid('remedy-origin'), timeout: 240_000 },
  { name: 'remedy-alert-banc', cluster: 'banc', path: '/c/banc/alerts', ready: testid('alert'), act: async (p) => { await p.getByTestId('alert-detail-toggle').first().click(); await p.getByTestId('remedy-layer').first().waitFor(); }, timeout: 240_000 },
  { name: 'crossing-trail-gestes', cluster: 'gestes', path: '/c/gestes/g/billing-sink/t/orders', ready: testid('crossing-trail'), timeout: 240_000 },
  // v32, lot R0: the trend of the 200 partitions of a crossing (a column, a fourth colour of square, a sort).
  { name: 'crossing-trend-gestes', cluster: 'gestes', path: crossingUrl('gestes', 'history-sink', 'orders.history', 'partitions'), ready: testid('crossing-col-trend'), timeout: 240_000 },
  { name: 'settings-procedures', cluster: '-', path: '/settings?section=alerts', who: 'supa', ready: testid('settings-form'), act: async (p) => { await p.getByTestId('settings-group:procedures').locator('summary').click(); await p.getByTestId('settings-procedure-add').click(); } },
  // --- v32, lot F1c: the panel « Outside Koncierge » and the previews of the cancel and of the removal of throttles (the preset flotte) ---
  // Previews only: nothing is launched (the buttons wait for the cluster typed, or for the click that the capture does not do).
  { name: 'moves-outside-flotte', cluster: 'flotte', path: '/c/flotte/moves', ready: testid('moves-outside') },
  { name: 'moves-outside-cancel-flotte', cluster: 'flotte', path: '/c/flotte/moves', ready: testid('outside-cancel'), act: async (p) => { await p.getByTestId('outside-cancel').click(); await p.getByTestId('plan-cancel-sum').waitFor(); }, timeout: 240_000 },
  { name: 'moves-outside-unthrottle-flotte', cluster: 'flotte', path: '/c/flotte/moves', ready: testid('outside-unthrottle'), act: async (p) => { await p.getByTestId('outside-unthrottle').click(); await p.getByTestId('plan-unthrottle').waitFor(); }, timeout: 240_000 },
  // --- v32, lot C3b: the latest timestamp, the message dated in the future, the batches, the profile, the growth (the preset topics32) ---
  // The first reading of the timestamps runs in the background (a slice a minute): the screens that wait for it have a long timeout.
  { name: 'topic-last-message-topics32', cluster: 'topics32', path: '/c/topics32/t/archive-2023', ready: testid('topic-last-message'), timeout: 240_000 },
  { name: 'topic-future-topics32', cluster: 'topics32', path: '/c/topics32/t/paiements.transactions', ready: testid('topic-future'), timeout: 240_000 },
  { name: 'topic-future-purge-topics32', cluster: 'topics32', path: '/c/topics32/t/paiements.transactions', ready: testid('topic-future'), act: async (p) => { await p.getByTestId('topic-future-purge-3').click(); await p.getByTestId('purge-offset').waitFor(); }, timeout: 240_000 },
  { name: 'issue-future-topics32', cluster: 'topics32', path: '/c/topics32', ready: testid('issue-future_timestamp'), timeout: 240_000 },
  { name: 'topic-batches-never-topics32', cluster: 'topics32', path: '/c/topics32/t/ventes.limite?tab=config&view=batches', ready: testid('batches-never') },
  { name: 'topic-profile-topics32', cluster: 'topics32', path: '/c/topics32/t/paiements.transactions?tab=activity&view=curves&win=7d', ready: testid('topic-profile') },
  { name: 'org-growth-topics32', cluster: 'topics32', path: '/c/topics32/org?tab=topics&as=time&by=growth&win=24h', ready: testid('org-time') },
  { name: 'evolution-growth-topics32', cluster: 'topics32', path: '/c/topics32?map=evolution&measure=growth&win=24h', ready: testid('evolution') },
  // The reports of the v32 that no entry showed (v33, lot R33, step 10): the partitions of a topic with a date in the future, the batches once examined,
  // the topics that nobody read for 7 days, the detail and the history of an alert linked to its root (the preset racine).
  { name: 'topic-partitions-topics32', cluster: 'topics32', path: '/c/topics32/t/paiements.transactions?tab=partitions', ready: testid('topic-tab-partitions'), timeout: 240_000 },
  { name: 'topic-batches-examined-topics32', cluster: 'topics32', path: '/c/topics32/t/ventes.limite?tab=config&view=batches', ready: testid('batches-go'), act: async (p) => { await p.getByTestId('batches-go').click(); await p.getByTestId('batches-never').waitFor({ state: 'detached' }); await p.getByTestId('batches-go').filter({ hasNotText: /…|cours/ }).waitFor(); }, timeout: 240_000 },
  { name: 'org-topics-read-idle-topics32', cluster: 'topics32', path: '/c/topics32/org?tab=topics&as=table&read_idle=7d', ready: testid('org') },
  { name: 'alert-history-linked-racine', cluster: 'racine', path: '/c/racine/alerts', ready: testid('alert-history-linked'), act: async (p) => { await p.getByTestId('alerts-tab-history').click(); await p.getByTestId('alerts-view-table').click(); await p.getByTestId('alert-history-linked').first().waitFor(); }, timeout: 240_000 },
  { name: 'alert-detail-linked-racine', cluster: 'racine', path: '/c/racine/alerts', ready: testid('alert-link-mark'), act: async (p) => { await p.getByTestId('alert').filter({ has: p.getByTestId('alert-link-mark') }).first().getByTestId('alert-detail-toggle').click(); await p.getByTestId('alert-detail-link').first().waitFor(); }, timeout: 240_000 },
  // --- v34, lot G, step 5: the preview of a gesture, as a drawing then as a table, for the five families (cases the simulator holds, plans the server computes: nothing is forced) ---
  ...planPreviews(),
];

/** Leaves one sheet of the catalogue for a topic that is gone (the server refuses a sheet for an unknown topic): topic created, sheet written, topic deleted. Then reloads and unfolds the block. */
async function seedOrphan(page: Page): Promise<void> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
  const have = await (await page.request.get('/api/v1/catalog?orphan=true')).json();
  if ((have.items ?? []).length === 0) {
    const topic = `orphan-${Date.now().toString(36)}`;
    await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    const saved = await page.request.put(`/api/v1/clusters/atelier/topics/${topic}/catalog`, { data: { description: 'Provisoire', tags: ['tmp'] }, headers });
    if (!saved.ok()) throw new Error(`catalog put: ${await saved.text()}`);
    await act(page, { kind: 'topic.delete', topic });
  }
  await page.reload();
  await page.getByTestId('catalog-orphans-summary').click();
}

/** Writes a few sheets (general, a team, a cluster) through the product's API when there is none yet, then reloads. */
async function seedNotes(page: Page): Promise<void> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
  const have = await (await page.request.get('/api/v1/notes')).json();
  if ((have.items ?? []).length === 0) {
  const sheets = [
    { title: 'Astreinte: who to call', keywords: ['astreinte', 'runbook'], body: 'The on-call rota is in the wiki.' },
    { title: 'Change freeze of December', keywords: ['gel'], body: 'No change between the 18th and the 2nd.' },
    { title: 'Payments: rebalance order', keywords: ['runbook', 'payments'], team: 'sales', body: 'Move the small topics first.' },
    { title: 'Demo cluster: known lag on orders', keywords: ['lag'], cluster: 'demo', body: 'The consumer of billing lags at night.' },
  ];
  for (const n of sheets) await page.request.post('/api/v1/notes', { data: n, headers });
  }
  // Another worker may have written them since the page loaded: it is read again in any case.
  await page.reload();
}

/** The screens the run covers: all of them, or those whose name matches KONCIERGE_CATALOGUE_ONLY (a pattern, case ignored). */
export function selected(only = process.env.KONCIERGE_CATALOGUE_ONLY): Screen[] {
  if (!only) return screens;
  let re: RegExp;
  try {
    re = new RegExp(only, 'i');
  } catch {
    re = new RegExp(only.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'i');
  }
  return screens.filter((s) => re.test(s.name));
}

/** Reads __consumer_offsets until the groups of the preset have written, and the block « Lire comme » is drawn. */
async function readInternal(page: Page) {
  for (let i = 0; i < 60 && (await page.getByTestId('messages-readas').count()) === 0; i++) {
    await page.getByTestId('messages-read').click();
    await page.waitForTimeout(1000);
  }
  await page.getByTestId('messages-readas').waitFor();
}

// v34, P4b: a real job on `atelier`, started once at a throttle of 1 KiB/s so that it lasts (the screens of the job share it), then cancelled.
async function startSlowJob(page: Page): Promise<void> {
  const moves = async () => ((await (await page.request.get('/api/v1/clusters/atelier/moves')).json()).items ?? []) as { state: string }[];
  if (!(await moves()).some((j) => j.state !== 'done' && j.state !== 'cancelled')) {
    const topic = await (await page.request.get('/api/v1/clusters/atelier/topics/clickstream')).json();
    const { replicas } = topic.partitions[2] as { replicas: number[] };
    const map = await (await page.request.get('/api/v1/clusters/atelier/map')).json();
    const all: number[] = map.racks.flatMap((r: { machines: { brokers: { id: number }[] }[] }) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
    await act(page, { kind: 'placement.move', topic: 'clickstream', partition: 2, from: [replicas[0]], brokers: all.filter((id) => !replicas.includes(id)), rate: 1024 });
    await page.reload();
  }
}

async function cancelJobs(page: Page): Promise<void> {
  const items = ((await (await page.request.get('/api/v1/clusters/atelier/moves')).json()).items ?? []) as { id: number; state: string }[];
  for (const j of items.filter((j) => j.state !== 'done' && j.state !== 'cancelled' && j.state !== 'cancelling')) {
    await page.request.post(`/api/v1/clusters/atelier/moves/${j.id}/cancel`);
  }
}

// The balance sheet of a job is drawn for a job that has ended: a move with no throttle, which the simulator finishes, waited for.
async function cancelledJob(page: Page): Promise<void> {
  const moves = async () => ((await (await page.request.get('/api/v1/clusters/atelier/moves')).json()).items ?? []) as { state: string }[];
  if (!(await moves()).some((j) => j.state === 'done')) {
    const topic = await (await page.request.get('/api/v1/clusters/atelier/topics/clickstream')).json();
    const { replicas } = topic.partitions[2] as { replicas: number[] };
    const map = await (await page.request.get('/api/v1/clusters/atelier/map')).json();
    const all: number[] = map.racks.flatMap((r: { machines: { brokers: { id: number }[] }[] }) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
    await act(page, { kind: 'placement.move', topic: 'clickstream', partition: 2, from: [replicas[0]], brokers: all.filter((id) => !replicas.includes(id)) });
    for (let i = 0; i < 90 && !(await moves()).some((j) => j.state === 'done'); i++) await page.waitForTimeout(1000);
  }
  await page.reload();
}

/** The five families of the preview of a gesture (v34, lot G): each opens its form, asks the server for the plan, and shows it as the drawing or as the table. */
function planPreviews(): Screen[] {
  const opens: { name: string; cluster: string; path: string; open: (p: Page) => Promise<void> }[] = [
    {
      name: 'config',
      cluster: 'atelier',
      path: '/c/atelier/t/orders?tab=config&view=list',
      open: async (p) => {
        // A topic of its own with an override to change (written once on the simulated atelier; the second capture finds it there).
        await act(p, { kind: 'topic.create', topic: 'plan-config-catalogue', partitions: 3, replication: 3, config: { 'retention.ms': '86400000' } }).catch((e: Error) => {
          // Only a topic that is already there is let go; any other failure stops the capture.
          if (!/topic_exists|existe déjà|already exists/i.test(String(e?.message))) throw e;
        });
        await p.goto('/c/atelier/t/plan-config-catalogue?tab=config&view=list');
        await p.getByTestId('config-pen-retention.ms').first().click();
        await p.getByTestId('config-value-0').fill('3600000');
      },
    },
    {
      name: 'transfer',
      cluster: 'atelier',
      path: crossingUrl('atelier', 'analytics', 'orders', 'partitions'),
      open: async (p) => {
        await p.getByTestId('crossing-action-transfer').click();
        await p.getByTestId('transfer-target-filter').fill('analytics-copie');
        await p.getByTestId('transfer-target-new').click();
      },
    },
    {
      name: 'connector',
      cluster: 'atelier',
      path: connectorUrl('atelier', 'main', 'orders-source', 'config', { config: 'raw' }),
      open: async (p) => {
        await p.getByTestId('connector-action-edit').click();
        const editor = p.getByTestId('connector-config-json');
        const start = JSON.parse(await editor.inputValue()) as Record<string, string>;
        const key = Object.keys(start).find((k) => /^\d+$/.test(start[k]));
        const next = { ...start, 'e2e.plan.added': 'yes' } as Record<string, string>;
        if (key) next[key] = String(Number(start[key]) + 2);
        await editor.fill(JSON.stringify(next, null, 2));
      },
    },
    {
      name: 'purge',
      cluster: 'split31',
      path: '/c/split31/t/clics.web',
      open: async (p) => {
        await topicAct(p, 'topic-purge-action');
        await p.getByTestId('purge-keep-exact-open').click();
        await p.getByTestId('purge-keep-exact').fill('1000');
      },
    },
    {
      name: 'placement',
      cluster: 'atelier',
      path: '/c/atelier/b/1',
      open: async (p) => {
        await brokerAct(p, 'broker-drain-action');
      },
    },
  ];
  return opens.flatMap((o) =>
    (['drawing', 'table'] as const).map((v) => ({
      name: `plan-${o.name}-${v}-${o.cluster}`,
      cluster: o.cluster,
      path: o.path,
      ready: 'main',
      act: async (p: Page) => {
        await o.open(p);
        await p.getByTestId('action-preview-button').click();
        await p.getByTestId('action-preview').waitFor();
        await p.getByTestId(`plan-view-${v}`).click();
      },
      timeout: 240_000,
      widths: [1280, 1500] as const,
    })),
  );
}
