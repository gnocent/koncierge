// Opens screens of the v34 mock-up, reports console errors and overflow, saves a capture per volet and case.
// Run from web/: node scripts/maquette-capture.mjs <out-dir> <screen> [<screen>…]   (env MAQ_URL, MAQ_W, MAQ_CAS)
import { chromium } from '@playwright/test';
import { mkdirSync } from 'node:fs';

const [out, ...screens] = process.argv.slice(2);
const base = process.env.MAQ_URL || 'http://127.0.0.1:8138/ergonomie-v34/';
const width = Number(process.env.MAQ_W || 1440);
const cases = (process.env.MAQ_CAS || 'normal,calme,muet').split(',');
mkdirSync(out, { recursive: true });
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width, height: 900 } });
const errors = [];
page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
page.on('pageerror', (e) => errors.push(String(e)));
let bad = 0;
for (const id of screens) {
  await page.goto(`${base}#C/${id}//normal`);
  await page.reload();
  const volets = await page.evaluate((i) => window.Maq.getEcr(i).volets.map((v) => v.id), id);
  for (const volet of volets.length ? volets : ['']) for (const cas of cases) {
    errors.length = 0;
    await page.goto(`${base}#C/${id}/${volet}/${cas}`);
    await page.waitForTimeout(150);
    const m = await page.evaluate(() => {
      const c = document.querySelector('[data-contenu]'), a = document.querySelector('.entete');
      if (!c) return { contenu: 0, top: 0, haut: 0, vu: 0, large: document.documentElement.scrollWidth, entete: 0, stub: false };
      return { ...window.MESURES, haut: c.scrollHeight, vu: c.clientHeight, large: document.documentElement.scrollWidth, entete: a ? a.scrollWidth - a.clientWidth : 0, stub: !!document.querySelector('.nonmaq') };
    });
    const file = `${out}/${id}${volet ? '-' + volet : ''}-${cas}-${width}.png`;
    await page.screenshot({ path: file });
    const notes = [];
    if (errors.length) notes.push(`ERREURS ${errors.join(' | ')}`);
    if (m.stub) notes.push('NON MAQUETTÉ');
    if (m.contenu > 35) notes.push(`${m.contenu} commandes (> 35)`);
    if (m.haut > m.vu * 1.5) notes.push(`rouleau ${m.haut}/${m.vu} px`);
    if (m.large > width) notes.push(`déborde en largeur ${m.large}`);
    if (m.entete > 0) notes.push(`barre d'actions déborde de ${m.entete} px`);
    if (notes.length) bad++;
    console.log(`${id}/${volet || '-'}/${cas} : ${m.contenu} commandes, contenu à ${m.top} px, ${m.haut}/${m.vu} px${notes.length ? ' · ' + notes.join(' · ') : ''}`);
  }
}
await browser.close();
console.log(bad ? `${bad} vue(s) à revoir` : 'tout tient');
