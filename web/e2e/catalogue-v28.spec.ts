import { test, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { mkdirSync, readFileSync, readdirSync, renameSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { noTour, scenario } from './helpers';
import { baseURL } from './ports';
import { claimer, followShortcuts, runChecks } from './catalogue-checks';
import { HEIGHTS, THEMES, WIDTHS, screens, selected, type Constat, type Screen, type Who } from './catalogue-screens';

// The catalogue of the screens (v28, lot 7, step 1): one test a screen, taken at 1280, 1920, 2560 and 3840 px, in the light and the
// dark theme, the whole page each time, in captures/catalogue/<width>-<theme>/<name>.png at the root of the worktree (out of git).
// captures/catalogue/constats.json lists what the controls of catalogue-checks.ts found.
//
//   KONCIERGE_CATALOGUE=1               the pass runs (skipped otherwise: it is long and writes files)
//   KONCIERGE_CATALOGUE_ONLY=<pattern>  only the screens whose name matches (a pattern, case ignored)
//
// `make catalogue` builds the front and runs it. The tests only read: the pass may run in parallel (--workers).

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const out = join(root, 'captures', 'catalogue');
// What each test found, one file a screen, so that workers that run apart do not write the same file.
const parts = join(out, '.constats');

const names = new Set<string>();
for (const s of screens) {
  if (names.has(s.name)) throw new Error(`catalogue: the name "${s.name}" is used twice`);
  names.add(s.name);
}
const wanted = selected();

// The ↗ links are followed once over the whole pass, at 1920 px in the light theme: the first test that meets an address takes it.
let claim: (href: string) => boolean;

type State = Awaited<ReturnType<BrowserContext['storageState']>>;
const states = new Map<Who, Promise<State | undefined>>();

/**
 * Signs in, as `login` does, but waits and tries again when the server throttles the attempts (the workers all sign in at the start and
 * the wrong password of `login-error` counts too: the limiter counts the attempts in flight, five free ones per address).
 */
async function signIn(page: Page, who: Exclude<Who, 'anon'>) {
  await noTour(page);
  for (let wait = 3_000; ; wait *= 2) {
    await page.goto('/');
    await page.getByLabel('Utilisateur').fill(who);
    await page.getByLabel('Mot de passe').fill(process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '');
    await page.getByRole('button', { name: 'Se connecter' }).click();
    const heading = page.getByRole('heading', { name: 'Clusters', level: 1 });
    const refused = page.locator('[role="alert"]');
    await heading.or(refused).first().waitFor({ timeout: 30_000 });
    if (await heading.isVisible()) return;
    if (wait > 60_000) throw new Error(`sign-in of ${who} refused: ${await refused.first().innerText()}`);
    await page.waitForTimeout(wait);
  }
}

/** The session of someone, signed in once per worker. `anon` has none. */
function session(browser: Browser, who: Who): Promise<State | undefined> {
  let held = states.get(who);
  if (!held) {
    held = (async () => {
      if (who === 'anon') return undefined;
      const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
      try {
        await signIn(await context.newPage(), who);
        return await context.storageState();
      } finally {
        await context.close();
      }
    })();
    held.catch(() => states.delete(who));
    states.set(who, held);
  }
  return held;
}

/** The screen has loaded: its own sign, then no chart still drawing and no "Chargement…" left; a moment for the last transitions. */
async function loaded(page: Page, screen: Screen): Promise<string | null> {
  try {
    if (typeof screen.ready === 'function') await screen.ready(page);
    else await page.locator(screen.ready ?? 'main').first().waitFor({ state: 'visible', timeout: 20_000 });
  } catch (e) {
    return `ready: ${String(e).split('\n')[0]}`;
  }
  const settled = await page
    .waitForFunction(() => !document.querySelector('[aria-busy="true"]') && !document.body.innerText.split('\n').some((l) => l.trim() === 'Chargement…'), undefined, { timeout: 20_000 })
    .then(() => true)
    .catch(() => false);
  await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
  await page.waitForTimeout(700);
  return settled ? null : 'a chart or a "Chargement…" is still there after 20 s';
}

test.describe.configure({ mode: 'parallel' });

test.skip(!process.env.KONCIERGE_CATALOGUE, 'the catalogue runs with KONCIERGE_CATALOGUE=1');

test.beforeAll(() => {
  mkdirSync(parts, { recursive: true });
  claim = claimer(parts);
});

for (const screen of wanted) {
  test(screen.name, async ({ browser }) => {
    test.setTimeout(screen.timeout ?? 240_000);
    const who = screen.who ?? 'admin';
    const state = await session(browser, who);
    const found: Constat[] = [];
    const failures: string[] = [];
    let path = '';

    for (const theme of THEMES) {
      const context = await browser.newContext({ baseURL, locale: 'fr-FR', storageState: state, viewport: { width: WIDTHS[0], height: HEIGHTS[WIDTHS[0]] } });
      // The theme is the preference of the account in the browser: set before the page starts, so that what is drawn on a canvas
      // is drawn in it (a switch afterwards would leave the map and the curves in the other one).
      await context.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
      const page = await context.newPage();
      try {
        if (!path) {
          if (typeof screen.path === 'function') {
            // The dates of the scenario of `demo`: read once, on a signed-in page.
            await page.goto('/');
            path = screen.path(await scenario(page));
          } else path = screen.path;
        }
        for (const width of screen.widths ?? WIDTHS) {
          const label = `${width}-${theme}`;
          await page.setViewportSize({ width, height: HEIGHTS[width] });
          await page.goto(path);
          await page.evaluate((th) => (document.documentElement.dataset.theme = th), theme);
          if (screen.act) await screen.act(page);
          const problem = await loaded(page, screen);
          if (problem) {
            failures.push(`${label}: ${problem}`);
            found.push({ screen: screen.name, width, theme, control: 'loading', severity: 'bloquant', message: problem });
          }
          // The controls of catalogue-checks.ts, on every page taken, once it has loaded and before its capture.
          for (const c of await runChecks(page, { name: screen.name, width, theme })) found.push({ screen: screen.name, width, theme, ...c });
          const file = join(out, label, `${screen.name}.png`);
          mkdirSync(dirname(file), { recursive: true });
          await page.screenshot({ path: file, fullPage: true });
          if (width === 1920 && theme === 'light') {
            for (const c of await followShortcuts(page, context, claim)) found.push({ screen: screen.name, width, theme, ...c });
          }
        }
        if (screen.done && theme === THEMES[THEMES.length - 1]) await screen.done(page);
      } finally {
        await context.close();
      }
    }

    writeFileSync(join(parts, `${screen.name}.json`), JSON.stringify(found));
    // The blocking controls fail the test, once everything is taken (the captures are there to look at).
    for (const c of found) {
      if (c.severity === 'bloquant' && c.control !== 'loading') failures.push(`${c.width}-${c.theme}: ${c.control}${c.target ? ` ${c.target}` : ''}: ${c.message}`);
    }
    if (failures.length) throw new Error(`${screen.name} (${path}) did not pass:\n${failures.join('\n')}`);
  });
}

// At the end of the pass, what the tests found is put together, in the order of the catalogue. Every worker does it when it stops:
// the last one sees them all, and the file is renamed into place so that none is ever read half written.
test.afterAll(() => {
  if (!process.env.KONCIERGE_CATALOGUE) return;
  const all: Constat[] = [];
  const there = new Set(readdirSync(parts));
  for (const s of wanted) {
    if (there.has(`${s.name}.json`)) all.push(...(JSON.parse(readFileSync(join(parts, `${s.name}.json`), 'utf8')) as Constat[]));
  }
  const tmp = join(out, `constats.${process.pid}.tmp`);
  writeFileSync(tmp, JSON.stringify(all, null, 2) + '\n');
  renameSync(tmp, join(out, 'constats.json'));
});
