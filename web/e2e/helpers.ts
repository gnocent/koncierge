import { expect, type Page } from '@playwright/test';

export const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';

/**
 * `tour: false` leaves the guided tour to be offered (its card would cover the screens of the whole suite otherwise: the browser says
 * "seen" before the page starts).
 */
/** The guided tour is not offered on this page: its card would stand on the screens under test. For a sign-in that does not go through `login`. */
export const noTour = (page: Page) => page.addInitScript(() => localStorage.setItem('koncierge.tour', 'seen'));

export async function login(page: Page, user = 'admin', opts: { tour?: boolean } = {}) {
  if (opts.tour !== false) await noTour(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await page.getByLabel('Utilisateur').fill(user);
  await page.getByLabel('Mot de passe').fill(password);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  // The home in either language (« Parc des clusters », « Cluster fleet »): a test stopped in English must not fail every login after it.
  // A password is slow to check, on purpose: on a loaded machine the five seconds of a page are not enough for it.
  await expect(page.getByRole('heading', { name: /clusters|cluster fleet/i, level: 1 })).toBeVisible({ timeout: 20_000 });
  // The language stays in the account (the profile wins over the localStorage, session.svelte.ts): a test stopped half-way through
  // a switch, or one that wrote English, must not leave the next ones in English. English is already applied in memory: reload.
  if ((await readPrefs(page)).lang === 'en') {
    await putLang(page, 'fr');
    await page.reload();
    await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
  }
}

/** The preferences of the account of the page. */
export async function readPrefs(page: Page): Promise<{ lang?: string; theme?: string }> {
  return (await page.request.get('/api/v1/me/prefs')).json();
}

/** The language of the account, the theme kept as it is. */
export async function putLang(page: Page, lang: 'fr' | 'en') {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const { theme } = await readPrefs(page);
  const r = await page.request.put('/api/v1/me/prefs', { data: { lang, theme }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  expect(r.status()).toBe(204);
}

/**
 * A time of day as the screen writes it (timeOfDay in src/lib/format.ts): the day first (dd/mm) when it is not today, so that the
 * expected text does not depend on the hour the suite starts at. The day is judged now, as the screen does.
 */
export function shownTime(ms: number, withSeconds = false, lang = 'fr-FR', now = Date.now()): string {
  const d = new Date(ms);
  const time = d.toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit', ...(withSeconds ? { second: '2-digit' } : {}) });
  if (d.toDateString() === new Date(now).toDateString()) return time;
  return `${d.toLocaleDateString(lang, { month: '2-digit', day: '2-digit' })} ${time}`;
}

/** A call of the actions of a cluster, behind the interface. */
export async function actionCall(page: Page, path: 'plan' | 'execute', body: unknown, cluster = 'atelier') {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`/api/v1/clusters/${cluster}/actions/${path}`, { data: body, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/** An action run behind the interface, to set a test up. */
export async function act(page: Page, body: Record<string, unknown>, cluster = 'atelier') {
  const plan = await (await actionCall(page, 'plan', body, cluster)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, cluster);
  expect(r.ok(), await r.text()).toBe(true);
}

export interface Scenario {
  /** First capture without the machine kafka-b. */
  lost: number;
  /** First capture with it again. */
  back: number;
  /** First capture with its replicas back in the ISR. */
  healed: number;
  /** Start of the capture where the stopped group `analytics` catches up. */
  caught: number;
}

let known: Scenario | undefined;

// The `demo` cluster replays its scenario at start-up, in about 30 s: the
// dates come from its journal, once the machine has returned. The journal is read over
// 12 hours, not the last one: the whole suite runs for more than an hour, and the scenario
// stays where it was played, 15 minutes before the server started.
export async function scenario(page: Page): Promise<Scenario> {
  if (known) return known;
  const events = async (type: string) => {
    const now = Date.now();
    const r = await page.request.get(`/api/v1/clusters/demo/events?from=${now - 12 * 3_600_000}&to=${now}&types=${type}&limit=500`);
    if (!r.ok()) return [];
    return ((await r.json()).items ?? []) as { ts_lo: number; ts_hi: number }[];
  };
  await expect.poll(async () => (await events('broker_joined')).length, { timeout: 60_000, intervals: [1000] }).toBeGreaterThan(0);
  const back = (await events('broker_joined'))[0].ts_hi;
  await expect.poll(async () => (await events('isr_expanded')).length, { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(0);
  const healed = Math.min(...(await events('isr_expanded')).map((e) => e.ts_hi).filter((t) => t > back));
  // The last step of the scenario: the stopped group catches up.
  await expect.poll(async () => (await events('group_state_changed')).length, { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(0);
  const caught = Math.min(...(await events('group_state_changed')).map((e) => e.ts_lo));
  known = { lost: (await events('broker_left'))[0].ts_hi, back, healed, caught };
  return known;
}

/** The date of the view must leave the band's "Now". */
export const during = (s: Scenario) => s.lost + 60_000;
export const after = (s: Scenario) => s.healed + 20_000;
/**
 * Past the incident `analytics` may read as caught up already: the lag of a date
 * is the last value of its 5-minute slot, even when it is later than the date.
 * This one is behind for sure, whatever the phase of the slots.
 */
export const behind = (s: Scenario) => s.caught - 330_000;

export const tile = (page: Page, id: number) => page.getByTestId(`map-broker-${id}`);
export const issue = (page: Page, kind: string) => page.getByTestId(`issue-${kind}`);

/**
 * Milliseconds from `since` (a Date.now() taken before the page was asked for) until
 * `ready` holds in the page, polled on every frame. The retries of `expect` wait 100, 250,
 * 500, then 1,000 ms: a page ready at 0.9 s is read at 1.9 s, which is no measure to put
 * against a limit of 2 s.
 */
export async function readyIn(page: Page, ready: () => boolean, since: number, timeout = 30_000): Promise<number> {
  await page.waitForFunction(ready, undefined, { polling: 'raf', timeout });
  return Date.now() - since;
}

/**
 * readyIn for the first element of a CSS selector to be there (`attached`) or to be
 * visible too: a box that is not empty, not hidden.
 */
export async function appearsIn(page: Page, selector: string, since: number, { visible = true, timeout = 30_000 } = {}): Promise<number> {
  await page.waitForFunction(
    ([sel, shown]) => {
      const el = document.querySelector(sel as string);
      if (!el) return false;
      if (!shown) return true;
      const box = el.getBoundingClientRect();
      return box.width > 0 && box.height > 0 && getComputedStyle(el).visibility !== 'hidden';
    },
    [selector, visible],
    { polling: 'raf', timeout },
  );
  return Date.now() - since;
}

/** What tells of a screen beside its title: the « ? » of a screen that has no explanation yet, or the Explain button (0.60), with the same words. */
export const titleHelp = (page: Page) => page.locator('[data-testid="screen"] .entete :is(.info, [data-testid="aide-bouton"])').first();
/** The words of it (the button has its own name: they are its description). */
export const titleHelpWords = (page: Page) => titleHelp(page).evaluate((el) => el.getAttribute('aria-description') ?? el.getAttribute('aria-label') ?? '').catch(() => '');
