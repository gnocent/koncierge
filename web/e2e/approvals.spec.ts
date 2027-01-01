import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { domain, screen, view } from './frame-helpers';
import { topicAct } from './donnees-helpers';

// The approvals, on `approvals`: the cluster of the server that submits its destructive and its security
// actions to a second operator (web/e2e/serve.sh). `auteur` asks, `approbateur` decides (7b). Topics are made
// for each test, under names used once.
const cluster = 'approvals';
const base = `/c/${cluster}`;
const url = `/api/v1/clusters/${cluster}`;
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

const confirm = (page: Page) => page.getByTestId('action-confirm');

/** A topic of its own, made behind the interface (a creation is not submitted). */
async function newTopic(page: Page) {
  const topic = unique('appr');
  const body = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const plan = await (await actionCall(page, 'plan', body, cluster)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint }, cluster);
  expect(r.status(), await r.text()).toBe(200);
  return topic;
}

/** Signs in as another account on the same page: the session goes, the next one opens. */
async function as(page: Page, user: string) {
  await page.context().clearCookies();
  await login(page, user);
}

/** Asks, as the account of the page, for the deletion of a topic to be approved: the number of the request. */
async function submit(page: Page, topic: string, reason?: string): Promise<number> {
  const body = { kind: 'topic.delete', topic };
  const plan = await (await actionCall(page, 'plan', body, cluster)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, reason }, cluster);
  expect(r.status(), await r.text()).toBe(202);
  return (await r.json()).approval.id;
}

const topicSize = async (page: Page, name: string) => {
  const r = await page.request.get(`${url}/topics/${name}`);
  return r.ok() ? (await r.json()).summary.partitions : 0;
};

// --- 7a: the panel of an action -----------------------------------------------------------

test.describe('the panel of an action', () => {
  test.beforeEach(async ({ page }) => {
    await login(page, 'auteur');
  });

  test('a destructive action is submitted: the name typed again, a reason, a request, and the topic stays', async ({ page }) => {
    const topic = await newTopic(page);
    await page.goto(`${base}/t/${topic}?tab=placement`);
    await topicAct(page, 'topic-delete-action');
    await expect(page.getByTestId('plan-delete')).toBeVisible();

    // The same preview and the same name to type again; the button says what it does, and the sentence why.
    await expect(page.getByTestId('approval-note')).toContainText('Sur Approvals, les actions destructives et de sécurité demandent l’accord d’un second opérateur.');
    await expect(confirm(page)).toHaveText('Soumettre pour approbation');
    await expect(confirm(page)).toBeDisabled();
    await page.getByTestId('action-typed').fill(topic);
    await expect(confirm(page)).toBeEnabled();
    await expect(page.getByTestId('action-hint')).toContainText('Expire 24 h après la demande.');

    // One line of 200 characters at most.
    const why = page.getByTestId('approval-reason');
    await expect(why).toHaveAttribute('maxlength', '200');
    await why.fill('Remplacé par la version 2');
    await confirm(page).click();

    // The confirmation takes the place of the form, with the link to the request.
    await expect(page.getByTestId('approval-sent')).toContainText('en attente de l’accord d’un second opérateur');
    await expect(page.getByTestId('approval-sent-badge')).toHaveText('soumise');
    await expect(page.getByTestId('action-done')).toHaveCount(0);
    await expect(page.getByTestId('approval-password')).toHaveCount(0);
    const link = page.getByTestId('approval-sent-link');
    await expect(link).toHaveText('Voir la demande');
    await expect(link).toHaveAttribute('href', new RegExp(`^${base}/approvals\\?approval=\\d+$`));

    // Nothing ran: the topic is there, and the request waits with its reason, under the name of the author.
    expect(await topicSize(page, topic)).toBe(3);
    const list = await (await page.request.get(`${url}/approvals`)).json();
    const request = list.items.find((r: { target: string }) => r.target === topic);
    expect(request).toMatchObject({ kind: 'topic.delete', state: 'pending', author: 'auteur', reason: 'Remplacé par la version 2', destructive: true, can_decide: false });
    await expect(link).toHaveAttribute('href', `${base}/approvals?approval=${request.id}`);

    // The panel closes.
    await page.getByTestId('action-cancel').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a reason is optional', async ({ page }) => {
    const topic = await newTopic(page);
    await page.goto(`${base}/t/${topic}`);
    await topicAct(page, 'topic-delete-action');
    await page.getByTestId('action-typed').fill(topic);
    await confirm(page).click();
    await expect(page.getByTestId('approval-sent')).toBeVisible();
    const list = await (await page.request.get(`${url}/approvals`)).json();
    const request = list.items.find((r: { target: string }) => r.target === topic);
    expect(request.state).toBe('pending');
    expect(request.reason).toBeUndefined();
    expect(await topicSize(page, topic)).toBe(3);
  });

  test('an action that is not submitted keeps its own button, and runs', async ({ page }) => {
    // `topics` is not listed, and a change of configuration is not destructive.
    const topic = await newTopic(page);
    await page.goto(`${base}/t/${topic}?tab=config`);
    await page.getByTestId('config-edit').click();
    await page.getByTestId('config-key-0').fill('retention.ms');
    // Leaving the key proposes the value in force: typed over once it is there, or the two would be glued.
    await page.getByTestId('config-key-0').press('Tab');
    await expect(page.getByTestId('config-value-0')).toHaveValue(/^\d+$/);
    await page.getByTestId('config-value-0').fill('7200000');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect(confirm(page)).toHaveText('Appliquer');
    await expect(page.getByTestId('approval-note')).toHaveCount(0);
    await expect(page.getByTestId('approval-reason')).toHaveCount(0);

    await confirm(page).click();
    await expect(page.getByTestId('action-done')).toBeVisible();
    await expect(page.getByTestId('approval-sent')).toHaveCount(0);
    const list = await (await page.request.get(`${url}/approvals?state=all`)).json();
    expect(list.items.filter((r: { target: string }) => r.target === topic)).toHaveLength(0);
  });
});

test('a cluster that submits nothing keeps its buttons', async ({ page }) => {
  await login(page);
  await page.goto('/c/atelier/org?tab=topics');
  await topicAct(page, 'topic-create-action');
  await page.getByTestId('create-name').fill(unique('sans'));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  await expect(page.getByTestId('approval-note')).toHaveCount(0);
  await expect(page.getByTestId('approval-reason')).toHaveCount(0);
  await expect(confirm(page)).not.toHaveText('Soumettre pour approbation');
});

// --- 7b: the tab of the requests --------------------------------------------------------------

const state = (page: Page) => page.getByTestId('approval-state');
const row = (page: Page, id: number) => page.getByTestId(`approval-row-${id}`);
const open = (page: Page, id: number) => page.goto(`${base}/approvals?approval=${id}`);

test.describe('the tab of the requests', () => {
  test('the author sees their request, can only withdraw it, and the count is not theirs to decide', async ({ page }) => {
    await login(page, 'auteur');
    const topic = await newTopic(page);
    const id = await submit(page, topic, 'Plus utilisé');
    await page.goto(base);
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-approvals')).toBeAttached();
    await expect(page.getByTestId('tab-approvals-count')).toHaveCount(0);

    await screen(page, 'tab-approvals');
    await expect(page).toHaveURL(new RegExp(`${base}/approvals$`));
    await view(page, 'approvals-view-table');
    await expect(page.getByTestId('approval-state-pending')).toHaveAttribute('aria-pressed', 'true');
    const line = row(page, id);
    await expect(line).toContainText('Supprimer un topic');
    await expect(line).toHaveAttribute('data-kind', 'topic.delete');
    await expect(line).toContainText(topic);
    await expect(line).toContainText('auteur');
    await expect(line).toContainText('vous');
    await expect(line).toContainText('Plus utilisé');
    await expect(line).toContainText('En attente');

    await line.getByTestId('approval-open').click();
    await expect(page).toHaveURL(new RegExp(`approval=${id}`));
    await expect(page.getByTestId('approval-title')).toHaveText(`Supprimer un topic · ${topic}`);
    await expect(page.getByTestId('approval-mine')).toBeVisible();
    await expect(page.getByTestId('approval-own')).toContainText('Une autre personne opérateur');
    await expect(page.getByTestId('approval-withdraw')).toBeVisible();
    await expect(page.getByTestId('approval-approve')).toHaveCount(0);
    await expect(page.getByTestId('approval-now')).toHaveCount(0);

    await page.getByTestId('approval-withdraw').click();
    await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'withdrawn');
    await expect(state(page)).toHaveText('Retirée');
    await expect(page.getByTestId('approval-withdraw')).toHaveCount(0);
    expect(await topicSize(page, topic)).toBe(3);

    // The author cannot decide a request through the API either.
    const other = await submit(page, await newTopic(page));
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const refused = await page.request.post(`${url}/approvals/${other}/refuse`, { data: { reason: 'non' }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    expect(refused.status()).toBe(403);
  });

  test('another operator sees the count, the two previews, and approves by typing the name again: the topic goes', async ({ page }) => {
    await login(page, 'auteur');
    const topic = await newTopic(page);
    const id = await submit(page, topic, 'Remplacé par la version 2');
    await as(page, 'approbateur');
    await page.goto(base);
    await domain(page, 'exploitation');
    const count = page.getByTestId('tab-approvals-count');
    await expect(count).toBeAttached();
    const before = Number(await count.textContent());

    await screen(page, 'tab-approvals');
    await view(page, 'approvals-view-table');
    await expect(row(page, id)).toContainText('auteur');
    await expect(row(page, id)).not.toContainText('vous');
    await row(page, id).getByTestId('approval-open').click();

    await expect(page.getByTestId('approval-author')).toHaveText('Auteur : auteur');
    await expect(page.getByTestId('approval-reason')).toContainText('Remplacé par la version 2');
    await expect(page.getByTestId('approval-asked')).toContainText('Aperçu à la demande');
    await expect(page.getByTestId('approval-now')).toContainText('Aperçu maintenant');
    await expect(page.getByTestId('approval-asked').getByTestId('plan-delete')).toBeVisible();
    await expect(page.getByTestId('approval-now').getByTestId('plan-delete')).toBeVisible();
    await expect(page.getByTestId('approval-withdraw')).toHaveCount(0);

    // The name typed again, or nothing runs.
    const approve = page.getByTestId('approval-approve');
    await expect(approve).toBeDisabled();
    await page.getByTestId('approval-typed').fill(`${topic}-x`);
    await expect(approve).toBeDisabled();
    await page.getByTestId('approval-typed').fill(topic);
    await expect(approve).toBeEnabled();
    expect(await topicSize(page, topic)).toBe(3);
    await approve.click();

    await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'executed');
    await expect(state(page)).toHaveText('Exécutée');
    await expect(page.getByTestId('approval-decided')).toContainText('Approuvée par : approbateur');
    await expect(page.getByTestId('approval-approve')).toHaveCount(0);
    expect(await topicSize(page, topic)).toBe(0);

    // The count goes down, and the request is among the executed ones, no longer among the pending.
    if (before > 1) await expect(count).toHaveText(String(before - 1));
    else await expect(count).toHaveCount(0);
    await page.getByTestId('approval-back').click();
    await expect(row(page, id)).toHaveCount(0);
    await page.getByTestId('approval-state-executed').click();
    await expect(row(page, id)).toContainText('Exécutée');
  });

  test('a refusal needs its reason, which the author reads; the topic stays', async ({ page }) => {
    await login(page, 'auteur');
    const topic = await newTopic(page);
    const id = await submit(page, topic);
    await as(page, 'approbateur');
    await open(page, id);
    const refuse = page.getByTestId('approval-refuse');
    await expect(refuse).toBeDisabled();
    await page.getByTestId('approval-refuse-reason').fill('Encore utilisé par le service facturation');
    await refuse.click();
    await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'refused');
    await expect(state(page)).toHaveText('Refusée');
    expect(await topicSize(page, topic)).toBe(3);

    await as(page, 'auteur');
    await open(page, id);
    await expect(state(page)).toHaveText('Refusée');
    await expect(page.getByTestId('approval-refusal')).toContainText('Encore utilisé par le service facturation');
    await expect(page.getByTestId('approval-withdraw')).toHaveCount(0);
  });

  test('a preview that is blocked now forbids the approval, and the refusal stays possible', async ({ page }) => {
    await login(page, 'auteur');
    const topic = await newTopic(page);
    const first = await submit(page, topic);
    const second = await submit(page, topic);
    await as(page, 'approbateur');
    // The first one deletes the topic: the second has nothing left to delete.
    await open(page, first);
    await page.getByTestId('approval-typed').fill(topic);
    await page.getByTestId('approval-approve').click();
    await expect(state(page)).toHaveText('Exécutée');

    await open(page, second);
    await expect(page.getByTestId('approval-blocked')).toContainText('L’aperçu est bloqué');
    await expect(page.getByTestId('approval-approve')).toBeDisabled();
    await page.getByTestId('approval-refuse-reason').fill('Le topic n’existe plus');
    await page.getByTestId('approval-refuse').click();
    await expect(state(page)).toHaveText('Refusée');
  });

  test('a request decided meanwhile is said, and nothing is run', async ({ page }) => {
    await login(page, 'auteur');
    const topic = await newTopic(page);
    const id = await submit(page, topic);
    await as(page, 'approbateur');
    await open(page, id);
    await expect(page.getByTestId('approval-approve')).toBeVisible();
    await page.route(`**${url}/approvals/${id}/approve`, (route) => route.fulfill({ status: 409, json: { code: 'approval_decided', error: 'decided' } }));
    await page.getByTestId('approval-typed').fill(topic);
    await page.getByTestId('approval-approve').click();
    await expect(page.getByTestId('approval-error')).toContainText('vient d’être décidée ou a expiré');
    expect(await topicSize(page, topic)).toBe(3);
  });

  test('a reader has no tab, and the screen and the API say that it is for the operators', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(base);
    await domain(page, 'organisation');
    await expect(page.getByTestId('tab-security')).toBeVisible();
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-approvals')).toHaveCount(0);
    await page.goto(`${base}/approvals`);
    await expect(page.getByTestId('approvals-operators')).toBeVisible();
    expect((await page.request.get(`${url}/approvals`)).status()).toBe(403);
  });

  test('a cluster that submits nothing has no tab', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier');
    await domain(page, 'organisation');
    await expect(page.getByTestId('tab-security')).toBeVisible();
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-approvals')).toHaveCount(0);
  });
});

// --- after the captures of v14: what the screen of a request says, and to whom -------------------

type Detail = { kind: string; balance?: boolean; can_decide: boolean; can_approve: boolean; preview: { fingerprint: string; before?: Record<string, unknown> }; preview_now?: { fingerprint: string; before?: Record<string, unknown> } };

/** Serves the detail of a request as `change` makes it, from what the server answers. */
async function seen(page: Page, id: number, change: (d: Detail) => void) {
  await page.route(`**${url}/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = (await response.json()) as Detail;
    change(d);
    await route.fulfill({ response, json: d });
  });
}

test.describe('what the screen of a request says', () => {
  test('whoever is not the author and cannot decide has no button to withdraw, and the sentence elides the name', async ({ page }) => {
    await login(page, 'auteur');
    const id = await submit(page, await newTopic(page));
    await as(page, 'approbateur');
    // An operator who reads a request that they cannot decide (a replay onto a cluster that they do not operate).
    await seen(page, id, (d) => {
      d.can_decide = false;
      d.can_approve = false;
      delete d.preview_now;
    });
    await open(page, id);
    await expect(page.getByTestId('approval-own')).toHaveText('Une autre personne opérateur d’Approvals doit l’approuver.');
    await expect(page.getByTestId('approval-mine')).toHaveCount(0);
    await expect(page.getByTestId('approval-withdraw')).toHaveCount(0);
  });

  test('a request to balance the leaders bears its name once opened, not that of an election', async ({ page }) => {
    await login(page, 'auteur');
    const id = await submit(page, await newTopic(page));
    await seen(page, id, (d) => {
      d.kind = 'placement.leaders';
      d.balance = true;
    });
    await open(page, id);
    await expect(page.getByTestId('approval-title')).toContainText('Équilibrer les leaders');
  });

  test('a withdrawal that the server refuses to a non-author says so, not that the screen is for operators', async ({ page }) => {
    await login(page, 'auteur');
    const id = await submit(page, await newTopic(page));
    await open(page, id);
    await page.route(`**${url}/approvals/${id}/withdraw`, (route) => route.fulfill({ status: 403, json: { code: 'approval_not_author', error: 'only the author withdraws a request' } }));
    await page.getByTestId('approval-withdraw').click();
    await expect(page.getByTestId('approval-error')).toHaveText('Seule la personne qui a fait la demande peut la retirer.');
  });

  test('the preview that grew under the same fingerprint is said to the approver, and one that did not is not', async ({ page }) => {
    await login(page, 'auteur');
    const id = await submit(page, await newTopic(page));
    await as(page, 'approbateur');
    // The fingerprint of a replay of the whole log does not move when the log grows: the server compares the content and says it
    // (`plan_moved`, proved by the Go tests TestPlanMoved…).
    await seen(page, id, (d) => {
      d.preview_now!.fingerprint = d.preview.fingerprint;
      (d as { plan_moved?: boolean }).plan_moved = true;
    });
    await open(page, id);
    await expect(page.getByTestId('approval-now')).toBeVisible();
    await expect(page.getByTestId('approval-changed')).toHaveText(/L’aperçu a changé depuis la demande/);

    await page.unroute(`**${url}/approvals/${id}`);
    await seen(page, id, (d) => {
      d.preview_now!.fingerprint = d.preview.fingerprint;
      (d as { plan_moved?: boolean }).plan_moved = false;
    });
    await open(page, id);
    await expect(page.getByTestId('approval-now')).toBeVisible();
    await expect(page.getByTestId('approval-changed')).toHaveCount(0);
  });
});

// --- v20: a request that a stop of Koncierge cut is not said to have failed -----------------------

// The server cannot be made to stop in the middle of a run here, and a request left running has no
// other way into the base. As the neighbours above do, the test takes what the server answers for a
// real request and gives it the state and the result that FailInterrupted writes (the Go test
// TestARequestLeftRunningByAStopFailsAtTheNextSweep proves the server side; the text of the result
// is pinned by TestTheInterruptedResultKeepsItsPrefix).
test.describe('a request cut by a stop', () => {
  const cut = 'interrupted: Koncierge stopped during the run; check the cluster before submitting again';

  test('the list and the detail say it was interrupted, and a failure of the action is still a failure', async ({ page }) => {
    await login(page, 'auteur');
    const id = await submit(page, await newTopic(page));
    const other = await submit(page, await newTopic(page));
    await as(page, 'approbateur');
    const failed = (d: { id?: number; state?: string; result?: string }) => {
      d.state = 'failed';
      d.result = d.id === id ? cut : 'topic does not exist';
    };
    await page.route(new RegExp(`${url}/approvals\\?`), async (route) => {
      const response = await route.fetch();
      const body = (await response.json()) as { items: { id: number; state: string; result?: string }[] };
      for (const r of body.items) if (r.id === id || r.id === other) failed(r);
      await route.fulfill({ response, json: body });
    });
    await seen(page, id, failed as never);
    await page.goto(`${base}/approvals?state=all`);
    await view(page, 'approvals-view-table');
    await expect(page.getByTestId(`approval-row-${id}`)).toContainText('Interrompue, à vérifier sur le cluster');
    await expect(page.getByTestId(`approval-row-${other}`)).toContainText('Échouée');

    await open(page, id);
    await expect(page.getByTestId('approval-state')).toHaveText('Interrompue, à vérifier sur le cluster');
    await expect(page.getByTestId('approval-failure')).toContainText(cut);
    await expect(page.getByTestId('approval-detail')).toContainText('L’exécution a été interrompue');
    await expect(page.getByTestId('approval-detail')).not.toContainText('L’exécution a échoué');
  });
});

// The list says the action in words (APR-2), narrows by kind, requester and text, and sorts by a column (step 14 of the lot R0).
test.describe('a readable list of requests', () => {
  test('words for the action, blocks by kind and requester, a search, a sort', async ({ page }) => {
    await login(page, 'auteur');
    const a = await newTopic(page);
    const b = await newTopic(page);
    const first = await submit(page, a, 'alpha-reason');
    const second = await submit(page, b, 'beta-reason');
    await page.goto(`${base}/approvals`);
    await view(page, 'approvals-view-table');
    await expect(row(page, first)).toContainText('destructif');
    // By kind and by requester: a lane each, its name narrows to it.
    await page.getByRole('button', { name: /^Par genre/ }).click();
    await page.getByTestId('approvals-lane-topic').click();
    await expect(page.getByTestId('approval-genre-topic')).toBeVisible();
    await page.getByRole('button', { name: /^Par demandeur/ }).click();
    await expect(page.getByTestId('approvals-lane-auteur')).toBeVisible();
    await view(page, 'approvals-view-table');
    await expect(row(page, first)).toBeVisible();
    await page.getByTestId('approval-search').fill('beta-reason');
    await expect(row(page, second)).toBeVisible();
    await expect(row(page, first)).toHaveCount(0);
    await page.getByTestId('approval-search').fill('zzz-nothing');
    await expect(page.getByTestId('approvals-nothing')).toBeVisible();
    await page.getByTestId('approval-search').fill('');
    await expect(row(page, first)).toBeVisible();
    await page.getByRole('button', { name: /^Par demandeur/ }).click();
    await page.getByTestId('approvals-lane-auteur').click();
    await expect(page.getByTestId('approval-who-auteur')).toBeVisible();
    await view(page, 'approvals-view-table');
    await expect(row(page, first)).toBeVisible();
    // The newest first; a click on the column reverses it.
    const ids = () => page.locator('[data-testid^="approval-row-"]').evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-id'))));
    expect((await ids()).indexOf(second)).toBeLessThan((await ids()).indexOf(first));
    await page.getByTestId('approval-sort-created').click();
    await expect.poll(async () => (await ids()).indexOf(first) < (await ids()).indexOf(second)).toBe(true);
  });
});
