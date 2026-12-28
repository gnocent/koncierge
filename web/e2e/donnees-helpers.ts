// Helpers of the specs of the data domain (lists, topic, messages, schemas): they hold before and after the changes of lots D1 to D4,
// so a spec that reads the views, the band, the panes of a topic, its gestures, the modes of a reading or a fold goes through them.
import { expect, type Locator, type Page } from '@playwright/test';
import { expectSummaryBand } from './communs-band';

/** The titles of the views of a subject, in order: the buttons of the group « Présentation » (the row of v33) or « Vues » (`ViewSwitch`, v34), by their text or their `aria-label`. */
export async function asTitles(page: Page): Promise<string[]> {
  const group = page.locator('[role="group"][aria-label="Présentation"], [role="group"][aria-label="Vues"]').first();
  await group.waitFor();
  return group.getByRole('button').evaluateAll((els) => els.map((e) => (e.getAttribute('aria-label') ?? e.textContent ?? '').trim()));
}

/**
 * The band of six indicators (`summary-band` of v33, kept, or the strip `indicators` of the frame): six blocks on one line, then each `checks` entry
 * (the `data-testid` of a block, what it must contain) read. Returns the band.
 */
export async function expectIndicators(page: Page, checks: Record<string, string | RegExp> = {}): Promise<Locator> {
  const band = page.getByTestId('summary-band');
  if ((await band.count()) > 0) await expectSummaryBand(page);
  const strip = band.or(page.getByTestId('indicators')).first();
  await expect(strip).toBeVisible();
  await expect(strip.locator(':scope > *')).toHaveCount(6);
  for (const [id, text] of Object.entries(checks)) await expect(page.getByTestId(id)).toContainText(text);
  return strip;
}

// The pane that holds each view of a topic that is not a pane itself (decision 1 and 2 of the plan of lot D).
const PANE_OF: Record<string, string> = { placement: 'partitions', history: 'activity', curves: 'activity', schemas: 'config', access: 'config', masking: 'config' };

const isCurrent = async (c: Locator): Promise<boolean> => (await c.getAttribute('aria-pressed')) === 'true' || (await c.getAttribute('aria-expanded')) === 'true' || (await c.getAttribute('aria-current')) !== null;

/** The tabs of the topic are drawn (or, off a topic page, the command given); true once the seven panes are there (`topic-tab-summary`), false on the eleven tabs of the v33 and off a topic. */
async function sevenPanes(page: Page, or?: Locator): Promise<boolean> {
  const tabs = page.getByTestId('topic-tab-messages');
  await (or ? tabs.or(or) : tabs).first().waitFor();
  return (await page.getByTestId('topic-tab-summary').count()) > 0;
}

/** Opens a pane or a view of the topic (`placement`, `history`, `curves`, `schemas`, `access`, `masking`, or a pane): with the seven panes, opens the pane that holds a view first; nothing to do if it is already the current one. */
export async function topicTab(page: Page, name: string): Promise<void> {
  // The placement is the drawing of the Partitions tab: no view of its own to press.
  if (name === 'placement') {
    await page.getByTestId('topic-tab-partitions').click();
    return;
  }
  if (PANE_OF[name] && (await sevenPanes(page))) {
    const pane = page.getByTestId(`topic-tab-${PANE_OF[name]}`);
    if (!(await isCurrent(pane))) await pane.click();
  }
  // The History of v0.59 has no tab of its own: it is the drawing of Activity, its lines by partition unfolded.
  if (name === 'history') {
    const back = page.getByTestId('topic-past-curves-back');
    const parts = page.getByTestId('topic-past-parts');
    await back.or(parts).first().waitFor();
    if (await back.count()) await back.click();
    await parts.waitFor();
    if (!(await isCurrent(parts))) await parts.click();
    return;
  }
  const tab = page.getByTestId(`topic-tab-${name}`).first();
  await tab.waitFor({ state: 'visible' });
  if (!(await isCurrent(tab))) await tab.click();
  // A pane whose own view was the tab of the v33 (the feed of Activity, the settings of Réglages): that view, not one of its others.
  const own = OWN_VIEW[name] ? page.getByTestId(OWN_VIEW[name]) : undefined;
  if (own && (await own.count()) > 0 && !(await isCurrent(own))) await own.click();
}

// The view of a pane that the tab of the same name showed in the v33.
const OWN_VIEW: Record<string, string> = { activity: 'activity-view-feed', config: 'config-view-settings' };

/** The pane whose bar holds each gesture of the topic, once the panes are there (lot D, b12); a gesture not listed is looked for in the current pane. */
const PANE_OF_ACT: Record<string, string> = {
  'topic-replay-action': 'messages',
  'topic-copy-action': 'messages',
  'topic-purge-action': 'messages',
  'topic-reassign-action': 'partitions',
  'topic-replication-action': 'partitions',
  'topic-leaders-action': 'partitions',
};

/** A gesture on two panes (the Résumé and its own): looked for in the current pane first, then on the Résumé. */
const SHARED_ACT: Record<string, string> = { 'topic-delete-action': 'summary', 'topic-align-action': 'summary', 'topic-partitions-action': 'summary' };

/** Clicks a gesture of the topic (its `data-testid`). On the eleven tabs of the v33 every gesture is in the header: nothing else is clicked. With the six panes, its pane is opened first. Returns the command. */
export async function topicAct(page: Page, testid: string): Promise<Locator> {
  const act = page.getByTestId(testid).first();
  const six = await sevenPanes(page, act);
  const pane = six ? (PANE_OF_ACT[testid] ?? (SHARED_ACT[testid] && !(await act.isVisible()) ? SHARED_ACT[testid] : undefined)) : undefined;
  if (pane) {
    const tab = page.getByTestId(`topic-tab-${pane}`);
    if (!(await isCurrent(tab))) await tab.click();
  }
  await act.waitFor({ state: 'visible' });
  await act.click();
  return act;
}

/** Takes the mode of a reading of messages (`last`, `date`, `offset`, `where`…): nothing to do if it is already the pressed one. */
export async function msgMode(page: Page, mode: string): Promise<void> {
  const button = page.getByTestId(`messages-how-${mode}`);
  // Since v0.59 the modes are in the panel of the first piece of the sentence.
  const piece = page.getByTestId('messages-say-what');
  await button.or(piece).first().waitFor();
  if (!(await button.count())) await piece.click();
  await button.waitFor();
  if ((await button.getAttribute('aria-pressed')) !== 'true') await button.click();
}

/** Takes the side of the messages, `read` or `produce`: the switch Lire / Produire (`messages-mode`) where it is, else the gesture `produce-action` of the topic's bar. Nothing to do if that side is already taken. */
export async function msgSide(page: Page, side: 'read' | 'produce'): Promise<void> {
  const mode = page.getByTestId('messages-mode');
  const action = page.getByTestId('produce-action');
  await mode.or(action).first().waitFor();
  if ((await mode.count()) > 0) {
    const button = mode.getByRole('button', { name: side === 'produce' ? 'Produire' : 'Lire' });
    if ((await button.getAttribute('aria-pressed')) !== 'true') await button.click();
    return;
  }
  if (((await action.getAttribute('aria-pressed')) === 'true') !== (side === 'produce')) await action.click();
}

/** Unfolds a folded block (a `details`, or a command that says `aria-expanded="false"`, on the block or inside it); nothing to do if it is open. Returns the block. */
export async function openFold(page: Page, testid: string): Promise<Locator> {
  const block = page.getByTestId(testid);
  await block.waitFor();
  if ((await block.evaluate((e) => e.tagName)) === 'DETAILS') {
    if (!(await block.evaluate((e) => (e as HTMLDetailsElement).open))) await block.locator('summary').first().click();
  } else {
    const closed = block.locator('[aria-expanded="false"]').or(block.and(page.locator('[aria-expanded="false"]'))).first();
    if ((await closed.count()) > 0) await closed.click();
  }
  return block;
}

/** Opens the drawer of the filters of a list (the line « Filtrer »); nothing to do if it is open. Returns the drawer. */
export async function openFilters(page: Page): Promise<Locator> {
  const drawer = page.getByTestId('filter-drawer');
  if ((await drawer.count()) === 0) await page.getByTestId('filter-drawer-open').click();
  await drawer.waitFor();
  return drawer;
}

/**
 * One second after the last change the history holds on payments.orders of the cluster `chronique`: whatever the age of the server, something
 * stands just before it.
 */
export async function afterAChange(page: Page): Promise<number> {
  const to = Date.now();
  const real = await (await page.request.get(`/api/v1/clusters/chronique/chronicle?kind=topic&name=payments.orders&from=${to - 86_400_000}&to=${to}`)).json();
  const mine = (real.items as { ts: number; relation?: string }[]).filter((i) => i.relation === 'self' && i.ts > 0);
  expect(mine.length, 'the seeded history holds a change on payments.orders').toBeGreaterThan(0);
  return Math.max(...mine.map((i) => i.ts)) + 1000;
}
