import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openFilters } from './donnees-helpers';
import { baseURL } from './ports';

// The lot C3b of v32: the largest timestamp of a topic, the message dated in the future. `topics32` is the preset topics32 (e2e/serve.sh):
// silent topics whose last timestamp is all that is known (archive-2023, producer clock; journal.audit, broker clock), an empty one, one the
// account may not describe (rh.paie), messages dated ahead (paiements.transactions, capteurs.iot).

// The first reading of the timestamps runs in the background (a slice a minute): the page is read again until it is done.
async function until(page: import('@playwright/test').Page, url: string, check: () => Promise<void>) {
  await expect(async () => {
    await page.goto(url);
    await check();
  }).toPass({ timeout: 120_000, intervals: [3_000] });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('dernier horodatage (K-3)', () => {
  test.describe.configure({ timeout: 180_000 });
  test('a topic silent for months says its latest timestamp and the clock it comes from, never as a write date', async ({ page }) => {
    await until(page, '/c/topics32/t/archive-2023', async () => {
      const head = page.getByTestId('topic-last-message');
      await expect(head).toContainText('dernier horodatage', { timeout: 2_000 });
      await expect(head).toContainText('horloge du producteur', { timeout: 2_000 });
    });
    await until(page, '/c/topics32/t/journal.audit', () => expect(page.getByTestId('topic-last-message')).toContainText('horloge du broker', { timeout: 2_000 }));
  });

  test('a partition written lately says when, not a date of its messages: the latest timestamp is for the open or unknown last write only', async ({ page }) => {
    // The first pass is done on the topic: some partition has a latest timestamp and a last write that is neither open nor unknown.
    type P = { id: number; last_write?: number; last_write_open?: boolean; newest?: { at: number } };
    const active = async () => {
      const r = await page.request.get('/api/v1/clusters/topics32/topics/paiements.transactions');
      const j = (await r.json()) as { partitions: P[] };
      return j.partitions.filter((p) => p.last_write && !p.last_write_open && p.newest && p.newest.at >= 0);
    };
    await expect.poll(async () => (await active()).length, { timeout: 120_000, intervals: [3_000] }).toBeGreaterThan(0);
    const parts = await active();
    await page.goto('/c/topics32/t/paiements.transactions?tab=partitions&view=table');
    for (const p of parts) {
      await expect(page.getByTestId(`partition-lastwrite-${p.id}`)).toHaveText(/^(il y a|plus de) /);
      await expect(page.getByTestId(`partition-lastwrite-${p.id}`)).not.toContainText('horodatage');
    }
  });

  test('an empty topic stays « jamais », with no timestamp', async ({ page }) => {
    await page.goto('/c/topics32/t/essais.vide');
    await expect(page.getByTestId('topic-last-message')).toContainText('jamais');
    await expect(page.getByTestId('topic-last-message')).not.toContainText('dernier horodatage');
  });

  test('a partition that Kafka refuses to read says so, in the table of the partitions', async ({ page }) => {
    await until(page, '/c/topics32/t/rh.paie?tab=partitions&view=table', () => expect(page.getByTestId('partition-lastwrite-0')).toContainText('droit refusé', { timeout: 2_000 }));
  });

  test('the list of the topics carries the latest timestamp in its column « dernière écriture »', async ({ page }) => {
    await until(page, '/c/topics32/org?tab=topics&as=table', () => expect(page.locator('tr', { hasText: 'archive-2023' }).first()).toContainText('dernier horodatage', { timeout: 2_000 }));
  });
});

test.describe('message daté dans le futur (K-2)', () => {
  test.describe.configure({ timeout: 180_000 });
  test('one partition holds the topic back: the sentence, the two preparations, the purge set on that partition and the next position', async ({ page }) => {
    await until(page, '/c/topics32/t/paiements.transactions', () => expect(page.getByTestId('topic-future')).toBeVisible({ timeout: 2_000 }));
    const box = page.getByTestId('side-todo');
    await expect(box).toContainText('retient la partition 3');
    await expect(box).toContainText('ne seront pas effacés par la durée');
    await expect(page.getByTestId('topic-future-limit')).toBeVisible();
    await expect(page.getByTestId('topic-future-read-3')).toBeVisible();
    await page.getByTestId('topic-future-purge-3').click();
    // The purge is set up to the position that follows the message: the offset the server read there, plus one.
    const held = ((await (await page.request.get('/api/v1/clusters/topics32/topics/paiements.transactions')).json()) as { partitions: { id: number; newest?: { offset: number } }[] }).partitions.find((p) => p.id === 3)!;
    expect(held.newest!.offset).toBeGreaterThanOrEqual(0);
    await expect(page.getByTestId('purge-offset')).toHaveValue(String(held.newest!.offset + 1));
    await expect(page.getByTestId('purge-parts-picked')).toContainText('1');
  });

  test('the sentences of the banner: the title in the singular, the retention in force, the hour and the clock of the reading, the limit not set', async ({ page }) => {
    await until(page, '/c/topics32/t/paiements.transactions', () => expect(page.getByTestId('topic-future')).toBeVisible({ timeout: 2_000 }));
    const box = page.getByTestId('side-todo');
    const j = (await (await page.request.get('/api/v1/clusters/topics32/topics/paiements.transactions')).json()) as { partitions: { id: number; newest?: { read_at?: number } }[] };
    const readAt = j.partitions.find((p) => p.id === 3)!.newest!.read_at!;
    expect(readAt).toBeGreaterThan(0);
    const hm = new Date(readAt).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' });
    await expect(box).toContainText('Un message daté dans le futur retient la partition 3');
    await expect(page.getByTestId('topic-future-3')).toContainText(`Lu à ${hm} (horloge du producteur).`);
    // retention.ms of the preset: 7 days.
    await expect(box).toContainText('(retention.ms : 7 j 0 h)');
    await expect(box).toContainText('Le topic n’a pas de limite d’avance posée (message.timestamp.after.max.ms)');
  });

  test('a reader of the messages sees the link to read, an account that may not read does not, nor the preparations', async ({ browser, page }) => {
    await until(page, '/c/topics32/t/paiements.transactions', () => expect(page.getByTestId('topic-future')).toBeVisible({ timeout: 2_000 }));
    await expect(page.getByTestId('topic-future-read-3')).toBeVisible();
    const lecteur = await (await browser.newContext()).newPage();
    await login(lecteur, 'lecteur');
    await lecteur.goto('/c/topics32/t/paiements.transactions');
    await expect(lecteur.getByTestId('topic-future')).toBeVisible({ timeout: 60_000 });
    await expect(lecteur.getByTestId('topic-future-read-3')).toHaveCount(0);
    await expect(lecteur.getByTestId('topic-future-limit')).toHaveCount(0);
    await expect(lecteur.getByTestId('topic-future-purge-3')).toHaveCount(0);
    await lecteur.context().close();
  });

  test('the link to read the future message places the reading and waits for « Lire »', async ({ page }) => {
    await until(page, '/c/topics32/t/paiements.transactions', () => expect(page.getByTestId('topic-future')).toBeVisible({ timeout: 2_000 }));
    await expect(page.getByTestId('topic-future-read-3')).toHaveAttribute('href', /[?&]wait=1(&|$)/);
  });

  test('two partitions give two buttons, each opening the form on its partition alone', async ({ page }) => {
    await until(page, '/c/topics32/t/capteurs.iot', () => expect(page.getByTestId('topic-future')).toBeVisible({ timeout: 2_000 }));
    await expect(page.getByTestId('topic-future')).toContainText('Des messages datés dans le futur retiennent les partitions 0, 7');
    await expect(page.getByTestId('topic-future-purge-0')).toContainText('partition 0');
    await expect(page.getByTestId('topic-future-purge-7')).toContainText('partition 7');
    await page.getByTestId('topic-future-purge-7').click();
    await expect(page.getByTestId('purge-parts-picked')).toContainText('1');
    await expect(page.getByTestId('purge-parts-7')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('purge-parts-0')).toHaveAttribute('aria-pressed', 'false');
  });

  test('a topic only compacted holds nothing back: no banner', async ({ page }) => {
    // The first pass of the timestamps has read the partition dated ahead: only then does the absence of the banner mean something.
    const read = async () => {
      const j = (await (await page.request.get('/api/v1/clusters/topics32/topics/referentiel.compact')).json()) as { partitions: { id: number; newest?: { at: number } }[] };
      return j.partitions.find((p) => p.id === 1)?.newest?.at ?? -1;
    };
    await expect.poll(read, { timeout: 120_000, intervals: [3_000] }).toBeGreaterThan(Date.now());
    await page.goto('/c/topics32/t/referentiel.compact?tab=placement&view=table');
    await expect(page.getByTestId('topic-strip').or(page.locator('h1')).first()).toBeVisible();
    await expect(page.getByTestId('partition-row-1').or(page.getByTestId('topic-last-message')).first()).toBeVisible();
    await expect(page.getByTestId('topic-future')).toHaveCount(0);
  });
});

test.describe('tour des horodatages (K-3)', () => {
  test('the end of the first pass is a time of day, the answer\'s plus the duration the server gives', async ({ page }) => {
    // The real answer of the topic, to which the server adds the tour of the first reading: 10 minutes to go (a duration, in ms).
    await page.route(/\/topics\/paiements\.transactions(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const json = await res.json();
      await route.fulfill({ response: res, json: { ...json, tour: { read: 10, total: 100, eta: 600_000 } } });
    });
    await page.goto('/c/topics32/t/paiements.transactions');
    const banner = page.getByTestId('topic-tour');
    await expect(banner).toContainText('10 partitions lues sur 100');
    const hm = (d: number) => new Date(Date.now() + d).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' });
    const ok = new RegExp(`vers (${[hm(600_000), hm(660_000), hm(540_000)].join('|')})`);
    await expect(banner).toHaveText(ok);
  });
});

test.describe('problème future_timestamp (K-2)', () => {
  test.describe.configure({ timeout: 180_000 });
  test('the panel names the problem, the partitions and the date until which the purge is held, and the remedy its four steps', async ({ page }) => {
    await until(page, '/c/topics32', () => expect(page.getByTestId('issue-future_timestamp')).toBeVisible({ timeout: 2_000 }));
    const row = page.getByTestId('issue-future_timestamp');
    // The title counts the partitions (1 of paiements.transactions, 2 of capteurs.iot), not the topics.
    await expect(row).toContainText('3 partitions contiennent un message daté dans le futur');
    await row.click();
    const lines = page.getByTestId('issue-future-line');
    // The numbers of the partitions and the date of the message are on the line.
    await expect(lines.filter({ hasText: 'partition 3 · message daté du' })).toHaveCount(1);
    await expect(lines.filter({ hasText: '2 partitions (0, 7) · message daté du' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'retenu jusqu’au' }).first()).toBeVisible();
  });
});

test.describe('seuil de l’avance admise (K-2, Réglages, Alertes)', () => {
  test('the threshold is a field of the form: under a minute or not a duration is refused, a duration is summarised, nothing is saved', async ({ browser }) => {
    // The beforeEach logged in as admin: the settings are for a super administrator, in a browser of their own.
    const page = await (await browser.newContext({ baseURL, locale: 'fr-FR' })).newPage();
    await login(page, 'supa');
    await page.goto('/settings?section=alerts');
    await expect(page.getByTestId('settings-form')).toBeVisible();
    const group = page.getByTestId('settings-group:future');
    await expect(group).toContainText('Messages datés dans le futur');
    await group.locator('summary').click();
    const field = page.getByTestId('settings-field:future_timestamp.ahead');
    await field.fill('30s');
    await expect(group).toContainText('Au moins une minute.');
    await field.fill('abc');
    await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
    await field.fill('2h');
    await expect(group).toContainText('avance admise 2h');
    await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
    await page.context().close();
  });
});

// K-33: the batches really written. The result is kept by the server per topic (memory), so each case has its own topic.
test.describe('lots (K-33)', () => {
  test.describe.configure({ timeout: 180_000 });
  const posts = (page: import('@playwright/test').Page) => {
    const seen: string[] = [];
    page.on('request', (r) => {
      if (r.method() === 'POST' && /\/batches/.test(r.url())) seen.push(r.url());
    });
    return seen;
  };

  test('opening a topic never examined reads nothing: the cost is told, the gesture is offered', async ({ page }) => {
    const seen = posts(page);
    await page.goto('/c/topics32/t/ventes.limite?tab=config&view=batches');
    await expect(page.getByTestId('batches-never')).toBeVisible();
    await expect(page.getByTestId('batches-cost')).toBeVisible();
    await expect(page.getByTestId('batches-go')).toBeVisible();
    await page.waitForTimeout(500);
    expect(seen).toEqual([]);
  });

  test('the gesture reads, and the result gives the codecs, the four bars of the spread and the gain of compression of its uncompressed batches', async ({ page }) => {
    await page.goto('/c/topics32/t/capteurs.iot?tab=config&view=batches');
    await page.getByTestId('batches-go').click();
    await expect(page.getByTestId('batches-says')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('batches-when')).toBeVisible();
    await expect(page.getByTestId('batches-codecs')).toBeVisible();
    for (const k of ['one', 'few', 'many', 'huge']) await expect(page.getByTestId(`batches-spread-${k}`)).toBeVisible();
    await expect(page.getByTestId('batches-go')).toContainText('Examiner de nouveau');
    const text = (await page.getByTestId('topic-batches').innerText()).toLowerCase();
    expect(text).not.toMatch(/économ|gagn|économis/);
    await expect(page.getByTestId('batches-gain')).toBeVisible();
    await expect(page.getByTestId('batches-gain-says')).toContainText('fois moins de place');
    for (const k of ['now', 'lz4', 'zstd']) await expect(page.getByTestId(`batches-gain-${k}`)).toBeVisible();
    await expect(page.getByTestId('batches-gain-zstd')).toContainText('−');
    // Reopened: the last result is given back with no new reading.
    const seen = posts(page);
    await page.goto('/c/topics32/t/capteurs.iot?tab=config&view=batches');
    await expect(page.getByTestId('batches-says')).toBeVisible();
    await page.waitForTimeout(400);
    expect(seen).toEqual([]);
  });

  test('a reader may not examine: the gesture is not offered and the reason is told', async ({ browser }) => {
    const page = await (await browser.newContext()).newPage();
    await login(page, 'lecteur');
    const seen = posts(page);
    await page.goto('/c/topics32/t/journal.audit?tab=config&view=batches');
    await expect(page.getByTestId('topic-batches')).toBeVisible();
    await expect(page.getByTestId('batches-denied')).toBeVisible();
    await expect(page.getByTestId('batches-go')).toHaveCount(0);
    expect(seen).toEqual([]);
  });

  test('masking rules not in force: the reading is refused, said, and nothing is shown as a result', async ({ page }) => {
    await page.route('**/topics/*/batches', (route) =>
      route.request().method() === 'POST' ? route.fulfill({ status: 503, json: { error: 'the masking rules are not in force', code: 'masking_unavailable' } }) : route.fallback(),
    );
    await page.goto('/c/topics32/t/archive-2023?tab=config&view=batches');
    await page.getByTestId('batches-go').click();
    await expect(page.getByTestId('batches-masking')).toBeVisible();
    await expect(page.getByTestId('batches-says')).toHaveCount(0);
  });

  test('a partition that answers nothing leaves a partial result, said, on the others', async ({ page }) => {
    await page.goto('/c/topics32/t/paiements.transactions?tab=config&view=batches');
    await page.getByTestId('batches-go').click();
    await expect(page.getByTestId('batches-says')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('batches-partial')).toHaveText(/^\s*1 partition sur 6 n’a pas répondu ou n’a pas pu être lue\. Résultat sur les autres\./);
  });
});

// TOP-14: the profile of a topic by day, at the head of the tab of the curves.
test.describe('profil (TOP-14)', () => {
  test.describe.configure({ timeout: 180_000 });
  test('five figures and a bar by day over seven days, the day in progress apart from the median', async ({ page }) => {
    await page.goto('/c/topics32/t/paiements.transactions?tab=curves&win=7d');
    const profile = page.getByTestId('topic-profile');
    await expect(profile).toBeVisible();
    await expect(page.getByTestId('profile-span')).toContainText('jours complets');
    // The period is said in the days of the period, not read as milliseconds (it was January 1970).
    await expect(page.getByTestId('profile-span')).toContainText(/du \d\d\/\d\d\/20[2-9]\d au \d\d\/\d\d\/20[2-9]\d/);
    for (const id of ['median', 'peak', 'mean', 'age', 'fill']) await expect(page.getByTestId(`profile-${id}`)).toBeVisible();
    await expect(page.getByTestId('profile-median').locator('.n')).not.toHaveText('—');
    await expect(page.getByTestId('profile-peak').locator('.n')).not.toHaveText('—');
    const days = page.getByTestId('profile-day');
    expect(await days.count()).toBeGreaterThanOrEqual(7);
    await expect(page.locator('[data-testid="profile-day"][data-open="1"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="profile-day"][data-open="1"]')).toContainText('en cours');
  });

  test('a period under two whole days gives no median and says so', async ({ page }) => {
    await page.goto('/c/topics32/t/paiements.transactions?tab=curves&win=1h');
    await expect(page.getByTestId('profile-short')).toContainText('Moins de deux jours complets');
    await expect(page.getByTestId('profile-median').locator('.n')).toHaveText('—');
  });

  test('a compacted topic says « compacté » for the mean size and the retention filled', async ({ page }) => {
    await page.goto('/c/topics32/t/referentiel.compact?tab=curves&win=7d');
    await expect(page.getByTestId('profile-mean')).toContainText('compacté');
    await expect(page.getByTestId('profile-fill')).toContainText('compacté');
    await expect(page.getByTestId('profile-compacted')).toBeVisible();
  });

  test('a refusal of the route is told, the curves stay', async ({ page }) => {
    await page.route('**/topics/*/profile*', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/topics32/t/paiements.transactions?tab=curves');
    await expect(page.getByTestId('profile-error')).toContainText('Profil indisponible');
    await expect(page.getByTestId('topic-curves')).toBeVisible();
  });

  test('an unreachable cluster says since when, the profile of the last collection stays', async ({ page }) => {
    await page.route(/\/api\/v1\/fleet\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const c of body.items ?? []) if (c.id === 'topics32') Object.assign(c, { state: 'unreachable', last_contact: Date.UTC(2026, 10, 28, 10, 31) });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topics32/t/paiements.transactions?tab=curves&win=7d');
    await expect(page.getByTestId('profile-unreachable')).toContainText('Cluster injoignable depuis');
    await expect(page.getByTestId('profile-unreachable')).toContainText('Profil de la dernière collecte.');
    await expect(page.getByTestId('profile-median')).toBeVisible();
  });
});

test.describe('liens de la table des partitions (TOP-7, U-81)', () => {
  test('Début et Fin ouvrent les Messages remplis sans rien lire, la case du leader ouvre son broker, la partition encadrée', async ({ page }) => {
    const reads: string[] = [];
    page.on('request', (r) => {
      if (/\/topics\/[^/]+\/(messages\?|messages\/export|tail)/.test(r.url())) reads.push(r.url());
    });
    await page.goto('/c/split31/t/commandes.validees?tab=partitions&view=table');
    const end = page.getByTestId('partition-end-0');
    await expect(end).toBeVisible();
    await expect(page.getByTestId('partition-start-0')).toHaveAttribute('href', /tab=messages.*partition=0.*offset=\d+.*wait=1/);
    await expect(end).toHaveAttribute('href', /tab=messages.*partition=0.*offset=\d+.*wait=1/);
    // « Fin » opens the last message (end − 1), not the position after it, which holds none.
    const shown = async (id: string) => Number((await page.getByTestId(id).innerText()).replace(/\D/g, ''));
    const offsetOf = async (id: string) => new URL((await page.getByTestId(id).getAttribute('href'))!, 'http://x').searchParams.get('offset');
    expect(await offsetOf('partition-end-0')).toBe(String((await shown('partition-end-0')) - 1));
    expect(await offsetOf('partition-start-0')).toBe(String(await shown('partition-start-0')));
    const leader = page.getByTestId('partition-row-0').locator('a.part[data-role="leader"]');
    await expect(leader).toHaveAttribute('href', /\/b\/\d+\?.*focus=commandes\.validees(%2F|\/)0/);
    expect(reads).toEqual([]);
    await end.click();
    await expect(page).toHaveURL(/wait=1/);
    await expect(page.getByTestId('partition-end-0')).toHaveCount(0);
    expect(reads).toEqual([]);
    await page.goBack();
    await page.getByTestId('partition-row-0').locator('a.part[data-role="leader"]').click();
    await expect(page.getByTestId('replica-focus')).toBeVisible();
  });

  test('the axis by broker of the repartition carries the frame too', async ({ page }) => {
    await page.goto('/c/split31/t/rapprochement.lots?tab=partitions&view=balance');
    await page.getByTestId('dist-axis-replicas_by_broker').click();
    await expect(page.getByTestId('dist-go-broker')).toHaveAttribute('href', /\/b\/\d+\?.*focus=rapprochement\.lots(%2F|\/)\d+/);
  });

  test('an empty partition has no link on Début and Fin', async ({ page }) => {
    await page.goto('/c/topics32/t/essais.vide?tab=partitions&view=table');
    await expect(page.getByTestId('partition-row-0')).toBeVisible();
    await expect(page.getByTestId('partition-start-0')).toHaveCount(0);
    await expect(page.getByTestId('partition-end-0')).toHaveCount(0);
  });
});

test.describe('marques du placement (TOP-6, TOP-17)', () => {
  test('the partitions off the rule of the racks say so, with the ring of the map and its legend; the others say nothing', async ({ page }) => {
    await page.goto('/c/split31/t/hors-regle.demandes?tab=partitions&view=table');
    await expect(page.getByTestId('partition-rule-0')).toContainText('règle des racks');
    await expect(page.getByTestId('partition-row-0').locator('a.part.rb').first()).toBeVisible();
    await page.goto('/c/split31/t/commandes.validees?tab=partitions&view=table');
    await expect(page.getByTestId('partition-row-0')).toBeVisible();
    await expect(page.locator('[data-testid^="partition-rule-"]')).toHaveCount(0);
    await expect(page.locator('[data-testid^="partition-notpreferred-"]')).toHaveCount(0);
    await page.goto('/c/split31/t/hors-regle.demandes?tab=placement');
    await expect(page.getByTestId('map-legend-rule')).toBeVisible();
    await expect(page.getByTestId('topic-grid-row-0').locator('a.part.rb').first()).toBeVisible();
  });
});

test.describe('leader non préféré, sans leader, partition vide (TOP-6, TOP-7)', () => {
  test.describe.configure({ timeout: 240_000 });
  test('a partition led away from its preferred replica says which one, and the ring is drawn', async ({ page }) => {
    // `flotte` restarts a broker in its replay: the leaders come back off their preferred replica with the second pass of the memo.
    type P = { id: number; preferred?: number };
    let found: { name: string; p: P } | undefined;
    await expect
      .poll(
        async () => {
          const l = (await (await page.request.get('/api/v1/clusters/flotte/topics?limit=500')).json()) as { items: { name: string }[] };
          for (const x of l.items) {
            const d = (await (await page.request.get(`/api/v1/clusters/flotte/topics/${encodeURIComponent(x.name)}`)).json()) as { partitions: P[] };
            const p = d.partitions.find((q) => q.preferred !== undefined);
            if (p) {
              found = { name: x.name, p };
              return true;
            }
          }
          return false;
        },
        { timeout: 150_000, intervals: [5_000] },
      )
      .toBe(true);
    await page.goto(`/c/flotte/t/${encodeURIComponent(found!.name)}?tab=partitions&view=table`);
    await expect(page.getByTestId(`partition-notpreferred-${found!.p.id}`)).toHaveText(`leader non préféré · préféré : ${found!.p.preferred}`);
    await expect(page.getByTestId(`partition-row-${found!.p.id}`).locator('a.part.np').first()).toBeVisible();
    await expect(page.getByTestId('legend-np')).toBeVisible();
    // The grid says it too: the ring on the copy of its row, and its legend.
    await page.goto(`/c/flotte/t/${encodeURIComponent(found!.name)}?tab=partitions`);
    await expect(page.getByTestId(`topic-grid-row-${found!.p.id}`).locator('a.part.np').first()).toBeVisible();
    await expect(page.getByTestId('map-legend-np')).toBeVisible();
  });

  test('partitions without a leader are named in a banner, in the plural', async ({ page }) => {
    await page.goto('/c/kafka4/t/prod.paiements.ordres-v2');
    await expect(page.getByTestId('topic-leaderless')).toHaveText(/^Partitions 2, 3, 4 : sans leader\. Elles passent en fin de file et seront relues à leur retour\.$/);
  });

  test('an empty partition says « (vide) », and the others do not; the link to its broker keeps the partition in frame', async ({ page }) => {
    await page.goto('/c/topics32/t/essais.vide?tab=partitions&view=table');
    await expect(page.getByTestId('partition-empty-0')).toHaveText('(vide)');
    await expect(page.getByTestId('partition-empty-1')).toHaveText('(vide)');
    await page.goto('/c/split31/t/commandes.validees?tab=partitions&view=table');
    await expect(page.getByTestId('partition-row-0')).toBeVisible();
    await expect(page.locator('[data-testid^="partition-empty-"]')).toHaveCount(0);
    const inbroker = page.getByTestId('partition-inbroker-0');
    await expect(inbroker).toHaveText(/^Dans le broker \d+ ↗$/);
    await expect(inbroker).toHaveAttribute('href', /\/b\/\d+\?.*focus=commandes\.validees(%2F|\/)0/);
    await inbroker.click();
    await expect(page.getByTestId('replica-focus')).toBeVisible();
  });
});

test.describe('liste (TPL-6)', () => {
  test.describe.configure({ timeout: 180_000 });
  test('the table has « Messages ≈ » and « Dernière lecture »; a topic no group reads says « aucun groupe »', async ({ page }) => {
    await page.goto('/c/topics32/org?tab=topics&as=table');
    const table = page.getByTestId('org-topics');
    await expect(table.locator('tbody tr').first()).toBeVisible();
    const heads = (await table.locator('th').allInnerTexts()).map((h) => h.trim());
    const col = (label: string) => heads.findIndex((h) => h.startsWith(label));
    expect(col('Messages ≈')).toBeGreaterThan(0);
    expect(col('Dernière lecture')).toBeGreaterThan(0);
    const reads = await table.locator('tbody tr').evaluateAll((rows, i) => rows.map((r) => (r.querySelectorAll('td')[i]?.textContent ?? '').trim()), col('Dernière lecture'));
    expect(reads.length).toBeGreaterThan(0);
    for (const r of reads) expect(r).toMatch(/^(il y a |aucun consumer group|—)/);
    await expect(table.locator('tbody tr').first().locator('td').nth(col('Messages ≈'))).toHaveText(/^(—|≈ )/);
  });

  test('a read older than the data says « plus de » the age of the data, not a fixed 15 days', async ({ page }) => {
    // The preset has no series of commits: the real list is answered with one topic read before the data, whose start is 3 hours ago.
    await page.route(/\/api\/v1\/clusters\/topics32\/topics\?/, async (route) => {
      const res = await route.fetch();
      const j = await res.json();
      const o = j.items?.find((x: { name: string }) => x.name === 'orders');
      if (o) {
        o.last_read = Date.now() - 3 * 3_600_000;
        o.last_read_open = true;
      }
      await route.fulfill({ response: res, json: j });
    });
    await page.goto('/c/topics32/org?tab=topics&as=table');
    const table = page.getByTestId('org-topics');
    const heads = (await table.locator('th').allInnerTexts()).map((h) => h.trim());
    const i = heads.findIndex((h) => h.startsWith('Dernière lecture'));
    const cell = table.locator('tbody tr', { hasText: 'orders' }).first().locator('td').nth(i);
    await expect(cell).toContainText(/^il y a plus de [23] h/);
    await expect(cell).not.toContainText('15 j');
  });

  // kafka4-replay: its three days of history hold topics whose last read is older than the data (more than 24 h); no preset has a read older than 7 days.
  test('the blocks of the last read count the topics, filter by the address and leave a chip', async ({ page }) => {
    await page.goto('/c/kafka4-replay/org?tab=topics&as=table');
    await openFilters(page);
    const block = (id: string) => page.getByTestId(`org-read-idle-${id}`);
    for (const id of ['24h', '7d', '15d']) await expect(block(id)).toContainText(/\(\d+\)/);
    await block('24h').click();
    await expect(page).toHaveURL(/read_idle=24h/);
    await expect(block('24h')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('filter-line')).toContainText('Plus de 24 h');
    const table = page.getByTestId('org-topics');
    const heads = (await table.locator('th').allInnerTexts()).map((h) => h.trim());
    const i = heads.findIndex((h) => h.startsWith('Dernière lecture'));
    const reads = await table.locator('tbody tr').evaluateAll((rows, k) => rows.map((r) => (r.querySelectorAll('td')[k]?.textContent ?? '').trim()), i);
    // The filter keeps topics (a list that came back empty would pass the loop below for nothing), and the count of the block is theirs.
    expect(reads.length).toBeGreaterThan(0);
    await expect(block('24h')).toContainText(`(${reads.length})`);
    for (const r of reads) expect(r).not.toMatch(/aucun consumer group|^il y a \d+ (s|min|h)/);
    await block('24h').click();
    await expect(page).not.toHaveURL(/read_idle/);
  });

  test('a past date says what the last read is, and the filter counts from it', async ({ page }) => {
    await page.goto('/c/topics32/org?tab=topics&as=table');
    const at = Date.now() - 2 * 3600_000;
    await page.goto(`/c/topics32/org?tab=topics&as=table&at=${at}`);
    await expect(page.getByTestId('org-read-idle-past')).toContainText('À une date passée');
  });

  test('a read older than the data at a past date says « avant le » the start of the data, not an age counted from the clock', async ({ page }) => {
    // kafka4-replay has three days of history and a topic (audit-log) whose last read is open: older than the data (the simulator gives it, nothing is made up).
    const list = (await (await page.request.get('/api/v1/clusters/kafka4-replay/topics?limit=500')).json()) as { items: { name: string; last_read?: number; last_read_open?: boolean }[] };
    const old = list.items.find((x) => x.name === 'audit-log')!;
    expect(old.last_read_open).toBe(true);
    const d = new Date(old.last_read!);
    const p2 = (n: number) => String(n).padStart(2, '0');
    const want = `avant le ${p2(d.getDate())}/${p2(d.getMonth() + 1)} ${p2(d.getHours())}:${p2(d.getMinutes())}`;
    const at = Date.now() - 24 * 3600_000;
    await page.goto(`/c/kafka4-replay/org?tab=topics&as=table&at=${at}`);
    const table = page.getByTestId('org-topics');
    await expect(table.locator('tbody tr').first()).toBeVisible();
    const i = (await table.locator('th').allInnerTexts()).findIndex((h) => h.trim().startsWith('Dernière lecture'));
    const cell = table.locator('tbody tr', { hasText: 'audit-log' }).first().locator('td').nth(i);
    await expect(cell).toHaveText(want);
    await expect(cell).not.toContainText('il y a');
  });
});

// The growth (U-72): the replay has three days of sizes (serve.sh).
const REPLAY = 'kafka4-replay';

async function replayed(page: import('@playwright/test').Page) {
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${REPLAY}/curve?kind=topic_end&key=prod.commandes&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points ?? []).length : 0;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
}

type Cells = (number | null)[];
const sum = (c: Cells) => c.reduce<number>((n, v) => n + (v ?? 0), 0);

/** The levels of the cells of a row, against the sign of their value: a gain is on the red side (bu), a fall on the blue side (bd), nothing is neutral. */
async function signsAgree(row: import('@playwright/test').Locator) {
  const cells = await row.getByTestId('heat-cell').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-v')), e.getAttribute('data-level') ?? ''] as const));
  expect(cells.length).toBeGreaterThan(0);
  for (const [v, level] of cells) expect(level.slice(0, 2)).toBe(v > 0 ? 'bu' : v < 0 ? 'bd' : 'bn');
}

test.describe('croissance topics (U-72)', () => {
  test.describe.configure({ timeout: 300_000 });
  test('the measure « Croissance » is the answer of the server: signed rows, the folded row between the growths and the falls, one symmetric scale', async ({ page }) => {
    await replayed(page);
    const asked = page.waitForRequest((r) => r.url().includes('/org-heat?'));
    await page.goto(`/c/${REPLAY}/org?tab=topics&as=time&by=growth&win=24h`);
    const q = new URL((await asked).url()).searchParams;
    expect([q.get('of'), q.get('by'), q.get('cols')]).toEqual(['topics', 'growth', '96']);
    const answer = (await (await page.request.get(`/api/v1/clusters/${REPLAY}/org-heat?${q.toString()}`)).json()) as {
      rows: { name: string; cells: Cells; mean: number; share?: number }[];
      rest?: { count: number; cells: Cells; after?: number; share?: number };
    };
    expect(answer.rows.length).toBeGreaterThan(1);
    await expect(page.getByTestId('org-by-growth')).toHaveAttribute('aria-pressed', 'true');
    const heat = page.getByTestId('heat-org');
    await expect(heat).toBeVisible();
    await expect(heat).toHaveAttribute('data-scale', 'growth');
    const rows = heat.getByTestId('heat-row');
    await expect(rows).toHaveCount(answer.rows.length + (answer.rest ? 1 : 0));
    // Each figure at the right is the growth of the period of its row, signed; the cells are those of the API, coloured by their sign.
    const at = answer.rest ? Math.min(answer.rest.after ?? answer.rows.length, answer.rows.length) : -1;
    for (let k = 0; k < answer.rows.length; k++) {
      const i = at >= 0 && k >= at ? k + 1 : k;
      const r = answer.rows[k];
      const want = Math.round(r.mean) === 0 ? /^0|^[+−] /u : r.mean > 0 ? /^\+ / : /^− /u;
      await expect(rows.nth(i).getByTestId('heat-value')).toHaveText(want);
      if (k < 3) await signsAgree(rows.nth(i));
      // The part is a percentage of the growth of the rows that grew (the server gives 0..1), and a row that did not grow has none.
      const part = r.mean > 0 && r.share ? (r.share < 0.005 ? '<1' : String(Math.round(r.share * 100))) : null;
      if (part) await expect(rows.nth(i).getByTestId('heat-value')).toContainText(`· ${part} %`);
      else await expect(rows.nth(i).getByTestId('heat-value')).not.toContainText('%');
    }
    expect(answer.rows.some((r) => r.mean > 0 && r.share && r.share < 1)).toBe(true);
    expect(Math.abs(sum(answer.rows[0].cells) - answer.rows[0].mean)).toBeLessThan(1);
    if (answer.rest) {
      await expect(rows.nth(at)).toContainText('somme signée');
      await expect(page.getByTestId('org-time-said')).toContainText('somme signée des');
    }
    // The legend is symmetric around «0».
    const legend = page.getByTestId('heat-legend');
    await expect(legend).toContainText('0');
    await expect(legend).toContainText('+ ');
    await expect(legend).toContainText('− ');
  });

  test('the measure is offered for the topics and the families, not for the groups, and in the view Temporel only', async ({ page }) => {
    for (const tab of ['topics', 'families']) {
      await page.goto(`/c/${REPLAY}/org?tab=${tab}&as=time`);
      await expect(page.getByTestId('org-by-growth')).toBeVisible();
      await expect(page.locator('[data-testid^="org-by-"]')).toHaveText(['Taille', 'Croissance', 'Débit produit', 'Débit lu', 'Retard']);
    }
    await page.goto(`/c/${REPLAY}/org?tab=groups&as=time`);
    await expect(page.getByTestId('org-by-size')).toBeVisible();
    await expect(page.getByTestId('org-by-growth')).toHaveCount(0);
    await page.goto(`/c/${REPLAY}/org?tab=topics`);
    await expect(page.getByTestId('org-by-size')).toBeVisible();
    await expect(page.getByTestId('org-by-growth')).toHaveCount(0);
  });
});

test.describe('croissance brokers (U-72)', () => {
  test.describe.configure({ timeout: 300_000 });
  test('the tab Évolution has « Croissance » after « Disque »: the grid by growth of the disk, one signed figure a row, the same scale for all', async ({ page }) => {
    await replayed(page);
    const asked = page.waitForRequest((r) => r.url().includes('/grid?') && r.url().includes('by=growth'));
    await page.goto(`/c/${REPLAY}?map=evolution&measure=growth&win=24h`);
    const q = new URL((await asked).url()).searchParams;
    expect([q.get('kind'), q.get('by')]).toEqual(['broker_disk', 'growth']);
    await expect(page.locator('[data-testid^="evo-measure-"]')).toHaveText(['Réplicas', 'Leaders', 'Disque', 'Croissance', 'Produit', 'Lu', 'CPU', 'RAM']);
    await expect(page.getByTestId('evo-measure-growth')).toHaveAttribute('aria-pressed', 'true');
    const heat = page.getByTestId('evo-heat');
    await expect(heat).toBeVisible();
    await expect(heat).toHaveAttribute('data-scale', 'growth');
    const answer = (await (await page.request.get(`/api/v1/clusters/${REPLAY}/grid?${q.toString()}`)).json()) as { rows: { key: string; cells: Cells }[] };
    const rows = heat.getByTestId('heat-row');
    const n = await rows.count();
    expect(n).toBeGreaterThan(1);
    for (let i = 0; i < n; i++) {
      const row = rows.nth(i);
      const id = (await row.getAttribute('data-key'))!.slice(1);
      const cells = answer.rows.find((r) => r.key === id)?.cells;
      if (!cells || !cells.some((v) => v !== null)) continue;
      const total = sum(cells);
      await expect(row.getByTestId('heat-value')).toHaveText(Math.round(total) === 0 ? /^0|^[+−] / : total > 0 ? /^\+ / : /^− /);
      await signsAgree(row);
    }
    await expect(page.getByTestId('evo-note')).toContainText('gagné');
    await expect(page.getByTestId('heat-legend')).toContainText('− ');
  });
});
