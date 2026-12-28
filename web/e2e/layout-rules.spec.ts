import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { ecrans } from '../src/lib/tree';
import { screenPaths } from './frame-helpers';
import { login } from './helpers';

// Four rules of the charter of the screens, measured on every screen and every pane of the table:
//   hauteur  at 1440 x 900, the page is not taller than the window;
//   choix    at 1440 x 900, the groups of toggle buttons of the content, outside tables, drawings, drawers and the chips that filter a card,
//            stand on one row: the line of choices, the axis on the left and the view on the right;
//   chiffres at 1440 x 900, five figures at most beside the verdict, five tiles of indicators at most on the pages that keep them;
//   largeur  at 390 x 844, the page is not wider than the window.
// The screens that do not hold a rule yet are listed in layout-off.txt, a ratchet: a gap off the list is red, a line of a screen that
// does not exist is red, a line that holds again is red (`hauteur`: only said, the data of the simulator move the height).
// KONCIERGE_LAYOUT=<domain> measures the screens of one domain only. No delay nor threshold of time: each measure waits for the network
// to rest, then for the same figures on two frames in a row.

const RULES = ['hauteur', 'largeur', 'choix', 'chiffres'] as const;
type Rule = (typeof RULES)[number];

// The test identifier of a pane is its prefix and its name in the table (frame-volets.spec.ts).
const PANE_PREFIX: Record<string, string> = {
  topic: 'topic-tab-',
  broker: 'broker-tab-',
  groupe: 'group-view-',
  croisement: 'group-view-',
  stream: 'stream-tab-',
  connecteur: 'connector-tab-',
  operations: 'operations-block-',
  alertes: 'alerts-tab-',
  courriers: 'compose-tab-',
  rack: 'rack-pane-',
  machine: 'machine-pane-',
  reglages: 'settings-view-',
  securite: 'security-tab-',
  bricks: 'bricks-pane-',
};

// The panes whose test identifier is not the prefix and the name.
const PANE_TESTID: Record<string, string> = { 'alertes/now': 'alerts-back', 'alertes/rules': 'alerts-rules-link' };

// One address per screen (the other examples of `screenPaths` are the same screens on other clusters), then one per pane.
const TARGETS = screenPaths()
  .filter((p) => !p.exemple)
  .flatMap((p) => {
    const panes = ecrans.find((e) => e.id === p.id)!.volets;
    return panes.length === 0 ? [{ p, key: p.id, pane: undefined }] : panes.map((v) => ({ p, key: `${p.id}/${v}`, pane: PANE_TESTID[`${p.id}/${v}`] ?? `${PANE_PREFIX[p.id]}${v}` }));
  });

const LINES = readFileSync(new URL('./layout-off.txt', import.meta.url), 'utf8')
  .split('\n')
  .filter((l) => l.trim() && !l.startsWith('#'));
const OFF = new Set(LINES);

/** What a measure reads: the excess of the page over the window, the rows of choices, the tiles; `nodes` only tells a page still being drawn. */
async function read(page: Page) {
  return page.evaluate(() => {
    const root = document.scrollingElement!;
    // The page that adds a cluster fills the window, without the frame of a screen.
    const content = document.querySelector('[data-testid="screen"] .contenu') ?? document.querySelector('main')!;
    const seen = (e: Element) => e.getClientRects().length > 0 && getComputedStyle(e).visibility === 'visible';
    // Toggles that are marks of a drawing, lines of a table, filters of a card (`.filtres` of Card.svelte), the period of a screen
    // out of a cluster (the band of the time says it everywhere else) or the boxes of the shipped rules, not choices of the screen.
    const DRAWING = 'table, svg, [role="grid"], [role="dialog"], .cell, .tile, .part, .node, .reader, .filtres, .spans, [data-testid^="sent-span"], [data-testid="rules-family"]';
    const groups = new Map<Element, DOMRect[]>();
    for (const b of content.querySelectorAll('button[aria-pressed]')) {
      if (b.closest(DRAWING) || !seen(b)) continue;
      // A block switched off stands in a `host` of its own (Blocks.svelte): its group is the one around.
      const g = b.closest('[role="group"]:not(.host)') ?? b.parentElement!;
      groups.set(g, [...(groups.get(g) ?? []), b.getBoundingClientRect()]);
    }
    // A lone toggle is not a choice.
    const rects = [...groups.values()].filter((r) => r.length > 1).flat().sort((a, b) => a.top - b.top);
    let rows = 0;
    let bottom = -Infinity;
    for (const r of rects) {
      if (r.top >= bottom - 2) rows++;
      bottom = Math.max(bottom, r.bottom);
    }
    const tiles = [...content.querySelectorAll('.band:not(.compact) > *, nav.indicateurs.bare > a, nav.joined > :not(.verdict)')].filter(seen).length;
    return { high: root.scrollHeight - window.innerHeight, wide: root.scrollWidth - window.innerWidth, rows, tiles, nodes: content.querySelectorAll('*').length };
  });
}

/** Waits for two frames in a row to give the same figures, then answers them. */
async function settled(page: Page) {
  let last!: Awaited<ReturnType<typeof read>>;
  await expect(async () => {
    const a = await read(page);
    await page.evaluate(() => new Promise<void>((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
    last = await read(page);
    expect(last).toEqual(a);
  }).toPass({ timeout: 15_000 });
  return last;
}

/** Loads an address and waits for its content and for the network to rest: a page still empty would pass for a page that holds the rules. */
async function open(page: Page, url: string) {
  await page.goto(url, { waitUntil: 'networkidle' });
  await page.locator('[data-testid="screen"] .contenu > *, main > :not(:has([data-testid="screen"]))').first().waitFor({ state: 'attached' });
}

test('layout-off.txt: sorted lines « screen[/pane] rule » of screens that exist', () => {
  const known = new Set(TARGETS.flatMap((x) => RULES.map((r) => `${x.key} ${r}`)));
  expect(LINES.filter((l) => !known.has(l)), 'lines of no screen, pane or rule').toEqual([]);
  expect(LINES, 'sorted, without a line twice').toEqual([...OFF].sort());
  expect(TARGETS.filter((x) => x.pane?.startsWith('undefined')).map((x) => x.key), 'screens with panes without a prefix').toEqual([]);
});

test.describe('the rules of the charter on every screen', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  const domain = process.env.KONCIERGE_LAYOUT;
  for (const { p, key, pane } of TARGETS.filter((x) => !domain || x.p.domaine === domain)) {
    test(`${key} (${p.path})`, async ({ page }) => {
      await login(page, p.compte);
      await open(page, p.path);
      if (pane) {
        // A pane that is a link is loaded from its address (the network rests after a load only); the others (bricks) are pressed.
        const href = await page.getByTestId(pane).getAttribute('href');
        if (href) await open(page, href);
        else await page.getByTestId(pane).click();
        await expect(page.locator(`[data-testid="${pane}"]:is([aria-current="page"], [aria-pressed="true"])`), 'the pane is the one shown').toHaveCount(1);
      }
      const big = await settled(page);
      await page.setViewportSize({ width: 390, height: 844 });
      const small = await settled(page);
      const broken: Record<Rule, boolean> = { hauteur: big.high > 1, largeur: small.wide > 1, choix: big.rows > 1, chiffres: big.tiles > 5 };
      const said = `${big.high} px too high, ${small.wide} px too wide, ${big.rows} rows of choices, ${big.tiles} tiles`;
      for (const rule of RULES) {
        const line = `${key} ${rule}`;
        if (broken[rule]) console.log(`layout: ${line}`);
        if (broken[rule]) expect.soft(OFF.has(line), `« ${line} » is broken and not in layout-off.txt (${said})`).toBe(true);
        else if (OFF.has(line)) {
          if (rule === 'hauteur') console.log(`layout: « ${line} » holds, remove it from layout-off.txt`);
          else expect.soft(false, `« ${line} » holds now: remove it from layout-off.txt`).toBe(true);
        }
      }
    });
  }
});
