import { test, expect } from '@playwright/test';
import { ecrans, OFFRES } from '../src/lib/tree';
import { domain, hasLine2, screenPaths } from './frame-helpers';
import { login } from './helpers';

// What line 2 shows follows what the cluster offers (`si` of the table), proved in the DOM on every address of the table and every example.
// The oracle is not `menuOf`: the entries of the domain without `si` in the table, and the conditional entries written in the table of the examples.
test.use({ viewport: { width: 1280, height: 900 } });

const menuTestids = new Set(ecrans.filter((e) => e.menu && e.testid).map((e) => e.testid as string));

/** The entries of the menu band that are lines of the table (in the DOM, visible or `hidden`). */
async function entries(page: import('@playwright/test').Page): Promise<string[]> {
  const ids = await page.getByTestId('menu-band').locator('[data-testid]').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid') as string));
  return ids.filter((t) => menuTestids.has(t)).sort();
}

test.describe('the entries of line 2 follow the offer', () => {
  for (const p of screenPaths()) {
    if (p.cluster === null || !hasLine2(p)) continue; // a screen without line 2 (outside a cluster, or outside the domains) has no entries to follow
    test(`${p.path} (${p.id}, ${p.compte}): the entries of its domain are those without \`si\` and the conditional ones of its example`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      await expect(page.getByTestId('menu-band')).toHaveCount(1);
      const wanted = [...ecrans.filter((e) => e.domaine === p.domaine && e.menu && e.si === null && e.testid).map((e) => e.testid as string), ...(p.conditionnelles[p.domaine] ?? [])].sort();
      await expect.poll(() => entries(page)).toEqual(wanted);
    });
  }

  // For each name of the offer: the entry exists on the example that offers it and is absent (count 0, not `hidden`) on the one that does not.
  // `teams` has no example that says « no » (every cluster and every account of the simulator offers it): its side « no » is proved by dT4 alone (S0d-criteres.md, part 5).
  for (const si of OFFRES) {
    const line = ecrans.find((e) => e.si === si && e.menu);
    if (!line?.testid) continue;
    for (const sens of [true, false]) {
      if (si === 'teams' && !sens) continue;
      test(`${si}: the entry ${line.testid} is ${sens ? 'there' : 'absent'} where the cluster ${sens ? 'offers' : 'does not offer'} it`, async ({ page }) => {
        const p = screenPaths().find((q) => q.cluster !== null && q.domaine === line.domaine && q.id !== line.id && q.offre?.[si] === sens);
        expect(p, `no address of ${line.domaine} on an example where ${si} is ${sens}`).toBeTruthy();
        await login(page, p!.compte);
        await page.goto(p!.path);
        await expect(page.getByTestId('menu-band')).toHaveCount(1);
        await expect(page.getByTestId('menu-band').getByTestId(line.testid!)).toHaveCount(sens ? 1 : 0);
      });
    }
  }

  // The journal is read by the operators of a cluster (the API answers 403 to a reader): line 2 offers it to them only, as the v33 menu did.
  test('the journal is an entry of line 2 for an operator, not for a reader', async ({ page }) => {
    await login(page);
    await page.goto('/c/approvals');
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-journal')).toHaveCount(1);
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/approvals');
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-approvals')).toHaveCount(0);
    await expect(page.getByTestId('tab-journal')).toHaveCount(0);
  });
});
