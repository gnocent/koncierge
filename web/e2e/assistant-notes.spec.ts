import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The assistant cites the notes of the organization: the guide finds the
// notes the person may read, the answer links each one, and the link opens it in the tab Fiches.
// Accounts of e2e/serve.sh: `admin` operates everything, `alice` reads `demo` and `atelier`, operates
// `banc` and has no role on `wide`. The scripted endpoint of fake-llm.mjs asks the guide for « rotaz6c ».

const headers = async (page: Page) => ({ 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string | undefined) ?? '' });

async function write(page: Page, body: Record<string, unknown>) {
  const r = await page.request.post('/api/v1/notes', { data: { keywords: ['rotaz6c'], body: '', ...body }, headers: await headers(page) });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()).id as number;
}

async function remove(page: Page, ...ids: number[]) {
  for (const id of ids) await page.request.delete(`/api/v1/notes/${id}`, { data: {}, headers: await headers(page) });
}

async function ask(page: Page) {
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Que dit la fiche de rotation ?');
  await page.getByTestId('assistant-input').press('Enter');
  const answer = page.getByTestId('assistant-assistant').last();
  await expect(answer).toContainText('Une fiche de l’organisation en parle');
  await expect(answer.locator('.step')).toHaveText(['guide']);
  return answer;
}

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
});

test('an answer cites a note with its link, which opens the note', async ({ page }) => {
  await login(page);
  const id = await write(page, { title: 'Rotation d’astreinte rotaz6c', body: '# Qui appeler\n\nLe **15** avant tout.' });
  try {
    await page.goto('/c/banc');
    const answer = await ask(page);
    const link = answer.getByRole('link', { name: 'Rotation d’astreinte rotaz6c' });
    await expect(link).toHaveCount(1);
    await expect(link).toHaveAttribute('href', new RegExp(String.raw`^/c/[\w-]+/org\?tab=notes&note=${id}$`));
    // The one link of the answer is opened by the panel itself.
    await expect(page).toHaveURL(new RegExp(String.raw`/org\?tab=notes&note=${id}$`));
    await expect(page.getByTestId('note-heading')).toHaveText('Rotation d’astreinte rotaz6c');
    await expect(page.getByTestId('note-text')).toContainText('Le 15 avant tout.');

    // Back elsewhere, the click on the link of the answer opens it again.
    await page.goto('/c/banc');
    await expect(page.getByTestId('assistant-assistant').last()).toContainText('Une fiche de l’organisation en parle');
    await page.getByTestId('assistant-assistant').last().getByRole('link', { name: 'Rotation d’astreinte rotaz6c' }).click();
    await expect(page).toHaveURL(new RegExp(String.raw`/org\?tab=notes&note=${id}$`));
    await expect(page.getByTestId('note-heading')).toHaveText('Rotation d’astreinte rotaz6c');
  } finally {
    await remove(page, id);
  }
});

test('a note of a cluster the person has no role on is never cited to them', async ({ page, browser }) => {
  await login(page);
  const open = await write(page, { title: 'Rotation générale rotaz6c' });
  const secret = await write(page, { title: 'Secret de wide rotaz6c', cluster: 'wide' });
  const other = await browser.newContext({ locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
  try {
    const alice = await other.newPage();
    await login(alice, 'alice');
    await alice.goto('/c/banc');
    const answer = await ask(alice);
    await expect(answer).toContainText('Rotation générale rotaz6c');
    await expect(answer).not.toContainText('Secret');
    await expect(answer.getByRole('link')).toHaveCount(1);
    // The same question put by the one who operates wide cites both.
    await page.goto('/c/banc');
    await expect(await ask(page)).toContainText('Secret de wide rotaz6c');
  } finally {
    await other.close();
    await remove(page, open, secret);
  }
});
