// Helpers of the specs of the physical domain (racks and brokers, the broker, reassignments, versions, gaps): they hold before and after the changes
// of lot P, so a spec that reads the map, the table, the tabs of a broker, its gestures, a job or the band of indicators goes through them.
import { expect, type Locator, type Page } from '@playwright/test';
import { expectIndicators as expectBand } from './donnees-helpers';
import { openMenu } from './frame-helpers';

const isCurrent = async (c: Locator): Promise<boolean> => (await c.getAttribute('aria-pressed')) === 'true' || (await c.getAttribute('aria-expanded')) === 'true' || (await c.getAttribute('aria-current')) !== null;

/** Opens a view of the map of the home (`map-view-<name>`: `map`, `evolution`, `spread`, and from lot P `flow`, `table`); nothing to do if it is already the pressed one. */
export async function mapView(page: Page, name: string): Promise<void> {
  const button = page.getByTestId(`map-view-${name}`);
  await button.waitFor({ state: 'visible' });
  if (!(await isCurrent(button))) await button.click();
}

/** Waits until a view of the map of the home is the current one (pressed button in v33, current entry of the view switch from lot P). */
export async function expectMapView(page: Page, name: string): Promise<void> {
  const button = page.getByTestId(`map-view-${name}`);
  await expect.poll(() => isCurrent(button)).toBe(true);
}

/** Opens the Table view when the screen has a view switch with that entry (`<prefix>-view-table`, `map` for the home, `moves` for the reassignments, `compare` for the before / after); no effect when there is none (the v33 screens). Returns whether a switch was found. */
export async function tableView(page: Page, prefix: 'map' | 'moves' | 'compare' = 'map'): Promise<boolean> {
  const button = page.getByTestId(`${prefix}-view-table`);
  // The switch is rendered once the screen is read: an answer of « absent » before that would be wrong.
  if (prefix === 'moves') await button.or(page.getByTestId('moves-list')).or(page.getByTestId('moves-empty')).or(page.getByTestId('move-unknown')).first().waitFor({ state: 'attached' });
  if (prefix === 'compare') await button.or(page.getByTestId('compare-figures')).or(page.getByTestId('compare-empty')).or(page.getByTestId('compare-order')).or(page.getByTestId('no-data')).first().waitFor({ state: 'attached' });
  if ((await button.count()) === 0) return false;
  if (!(await isCurrent(button))) await button.click();
  return true;
}

const BROKER_TABS = ['summary', 'replicas', 'health', 'restarts', 'config', 'activity'];

/** Opens a pane of the broker (`summary`, `replicas`, `health`, `restarts`, `config`, `activity`); no effect on the v33 screen, which has no panes. Returns whether the pane exists. */
export async function brokerTab(page: Page, name: string): Promise<boolean> {
  const tab = page.getByTestId(`broker-tab-${name}`);
  if ((await tab.count()) === 0) return false;
  if (!(await isCurrent(tab))) await tab.click();
  return true;
}

const HEALTH_VIEWS = ['disk', 'rate', 'sat', 'repl'];

/** Opens one block of the pane Santé (`disk`, `rate`, `sat`, `repl`) by the gauge that heads it (`broker-gauge-<view>`); no effect while the screen has no gauge (Santé then shows its blocks together). Returns whether the gauge exists. */
export async function brokerView(page: Page, view: string): Promise<boolean> {
  if (!HEALTH_VIEWS.includes(view)) throw new Error(`unknown block of Santé: ${view}`);
  const gauge = page.getByTestId(`broker-gauge-${view}`);
  if ((await gauge.count()) === 0) return false;
  if (!(await isCurrent(gauge))) await gauge.click();
  return true;
}

/** Clicks a gesture of the broker (its `data-testid`): looked for in the current pane first, then in each pane until it shows (the pane that holds a gesture is not the same in every version of the screen). Returns the command. */
export async function brokerAct(page: Page, testid: string): Promise<Locator> {
  const act = page.getByTestId(testid).first();
  await page.getByTestId('broker-to-topology').waitFor();
  if (!(await act.isVisible())) {
    for (const pane of BROKER_TABS) {
      if (!(await brokerTab(page, pane))) break;
      if (await act.isVisible()) break;
    }
  }
  await act.waitFor({ state: 'visible' });
  await act.click();
  return act;
}

/** Clicks a gesture of the reassignments (its `data-testid`: `move-pause`, `move-resume`, `move-retry`, `move-undo`, `move-cancel`, `move-rate-apply`, `move-conc-*`): opens the job first (the first row of the list) when the gesture is not in view. Returns the command. */
export async function moveAct(page: Page, testid: string): Promise<Locator> {
  const act = page.getByTestId(testid).first();
  const row = page.locator('[data-testid^="move-row-"]').first();
  await act.or(row).or(page.getByTestId('moves-view-table')).first().waitFor({ state: 'attached' });
  if (!(await act.isVisible())) {
    await tableView(page, 'moves');
    if ((await row.count()) > 0 && !(await act.isVisible())) await row.click();
  }
  await act.waitFor({ state: 'visible' });
  await act.click();
  return act;
}

const JOB_BLOCKS = { items: { view: 'moves-view-table', block: 'move-items' }, brokers: { view: 'move-brokers-view-table', block: 'move-brokers' } } as const;

/** Opens the last view of a block of the job (`items`: the list of partitions; `brokers`: the table by broker): waits for the switch or for the block of v33, clicks the switch unless it is already pressed. Returns whether a switch was found. */
export async function jobView(page: Page, name: 'items' | 'brokers'): Promise<boolean> {
  const { view, block } = JOB_BLOCKS[name];
  const button = page.getByTestId(view);
  const table = page.getByTestId('moves-view-table');
  await button.or(page.getByTestId(block)).or(table).first().waitFor({ state: 'attached' });
  if ((await button.count()) > 0) {
    if (!(await isCurrent(button))) await button.click();
    return true;
  }
  if ((await table.count()) === 0) return false;
  // The screen of 0.59: both blocks are in the view Table, the one by broker behind its own button.
  if (!(await isCurrent(table))) await table.click();
  if (name === 'brokers') {
    const by = page.getByTestId('move-by-broker');
    await by.waitFor();
    if (!(await isCurrent(by))) await by.click();
  }
  return true;
}

/** The band of six indicators (the `summary-band` of v33, or the strip `indicators`): six blocks on one line, then each `checks` entry (a block's `data-testid`, what it must contain). Returns the band. */
export const expectIndicators = (page: Page, checks: Record<string, string | RegExp> = {}): Promise<Locator> => expectBand(page, checks);


/** The problems of the cluster, on the map: the column shows the chosen object until « Ailleurs » is asked; the lesser ones are folded. */
export async function problems(page: Page, kind?: string): Promise<void> {
  const panel = page.getByTestId('issues-panel');
  const elsewhere = page.getByTestId('board-elsewhere');
  await expect(panel.or(elsewhere)).toBeVisible({ timeout: 30_000 });
  if (await elsewhere.isVisible()) await elsewhere.click();
  await expect(panel).toBeVisible();
  if (!kind) return;
  const issue = page.getByTestId(`issue-${kind}`);
  await expect(issue).toBeAttached();
  if (!(await issue.isVisible())) await page.getByTestId('issues-lesser').click();
}
