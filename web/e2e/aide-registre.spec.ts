import { test, expect, type Page } from '@playwright/test';
import { readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { login, putLang } from './helpers';

// The registry of the explanations (src/lib/aide/*.json) against the real screens (0.60 e3): one test per file. It opens the button of
// the title, walks the zones with Next and fails, naming the file, the anchor and the text, when
//   1. a zone of the registry never comes in the bubble (its anchor is not on the screen);
//   2. the lit zone is under 8 px a side, or the bubble is more than 30 px from it;
//   3. a label quoted between « » (in English between “ ”) is not written on the page, the bubble left out.
// This is the one that says that a text has gone out of date: it reads the screens as they are.
const DIR = fileURLToPath(new URL('../src/lib/aide', import.meta.url));

interface Textes { titre: string; quoi: string; regarder: string; ensuite?: string }
interface Zone { ancre: string; parfois?: boolean; fr: Textes; en: Textes }
interface Explication { id: string; essai: string; zones: Zone[] }

const fichiers = readdirSync(DIR).filter((f) => f.endsWith('.json'));
const norm = (s: string) => s.replace(/[\s\u00a0\u202f]+/g, ' ').trim().toLowerCase();

/** The labels a text quotes. */
const citations = (s: string, lang: 'fr' | 'en') => [...s.matchAll(lang === 'fr' ? /«\s*([^»]+?)\s*»/g : /“\s*([^”]+?)\s*”/g)].map((m) => m[1]);

/** The text of the page, the bubble left out. */
const texteDePage = (page: Page) =>
  page.evaluate(() => {
    const b = document.querySelector<HTMLElement>('[data-testid="aide-bulle"]');
    const avant = b?.style.display ?? '';
    if (b) b.style.display = 'none';
    const texte = document.body.innerText;
    if (b) b.style.display = avant;
    return texte;
  });

const ecart = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) => {
  const dx = Math.max(0, a.x - (b.x + b.width), b.x - (a.x + a.width));
  const dy = Math.max(0, a.y - (b.y + b.height), b.y - (a.y + a.height));
  return Math.hypot(dx, dy);
};

async function parcours(page: Page, e: Explication, lang: 'fr' | 'en') {
  const qui = (ancre: string) => `${e.id}.json, zone « ${ancre} » (${lang})`;
  await page.goto(e.essai);
  const bouton = page.getByTestId('aide-bouton').first();
  await expect(bouton, `${e.id}.json: no button on ${e.essai}`).toBeVisible({ timeout: 45_000 });
  await bouton.click();
  const bulle = page.getByTestId('aide-bulle');
  await expect(bulle, `${e.id}.json: the bubble does not open`).toBeVisible();
  const vues: string[] = [];
  for (let n = 0; n <= e.zones.length; n++) {
    await expect(bulle).toHaveAttribute('data-ancre', /.+/, { timeout: 10_000 });
    const ancre = (await bulle.getAttribute('data-ancre'))!;
    vues.push(ancre);
    const zone = e.zones.find((z) => z.ancre === ancre);
    expect(zone, `${qui(ancre)}: the bubble shows an anchor that the file does not have`).toBeTruthy();
    // 2. size of the lit zone and distance of the bubble (the frame of the veil keeps a margin of 5 px around the zone).
    const cadre = await page.locator('[data-testid="aide-voile"] .cadre').boundingBox();
    if (cadre) {
      expect(Math.min(cadre.width, cadre.height) - 10, `${qui(ancre)}: the lit zone is under 8 px a side`).toBeGreaterThanOrEqual(8);
      const b = await bulle.boundingBox();
      if (b) expect(ecart(b, cadre), `${qui(ancre)}: the bubble is more than 30 px from its zone`).toBeLessThanOrEqual(30 + 5);
    }
    // 3. the labels quoted by the four texts of the zone.
    const t = zone![lang];
    const page_ = norm(await texteDePage(page));
    for (const c of [t.titre, t.quoi, t.regarder, t.ensuite ?? ''].flatMap((s) => citations(s, lang))) {
      expect(page_.includes(norm(c)), `${qui(ancre)}: the label “${c}” is not written on the page ${e.essai}`).toBe(true);
    }
    await page.getByTestId('aide-suivant').click();
    const apres = await page
      .waitForFunction(
        (prev) => {
          const x = document.querySelector('[data-testid="aide-bulle"]');
          return !x || x.getAttribute('data-ancre') !== prev;
        },
        ancre,
        { timeout: 10_000 },
      )
      .then(() => true);
    expect(apres).toBe(true);
    if (!(await bulle.isVisible())) break;
  }
  // 1. every zone of the registry has been in the bubble.
  for (const z of e.zones.filter((z) => !z.parfois)) expect(vues, `${qui(z.ancre)}: never shown, its anchor is not on the screen ${e.essai}`).toContain(z.ancre);
  if (await bulle.isVisible()) await page.keyboard.press('Escape');
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

for (const f of fichiers) {
  const e = JSON.parse(readFileSync(`${DIR}/${f}`, 'utf8')) as Explication;
  test(`${e.id}: the registry matches the screen, in French and in English`, async ({ page }) => {
    test.setTimeout(240_000);
    await parcours(page, e, 'fr');
    await putLang(page, 'en');
    try {
      await page.reload();
      await parcours(page, e, 'en');
    } finally {
      await putLang(page, 'fr');
    }
  });
}
