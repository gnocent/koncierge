import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';

// A gesture of message.produce runs once (v26, review of 21/11): the connection goes after Kafka acknowledged the messages, the
// screen cannot say what happened, and confirming again must not write them twice. The first call is really executed by the
// server; the answer is dropped on the way back, as a network cut does.
const stamp = Date.now().toString(36);
let serial = 0;

async function newTopic(page: Page) {
  const topic = `once-${stamp}-${serial++}`;
  const body = { kind: 'topic.create', topic, partitions: 1, replication: 3 };
  const plan = await (await actionCall(page, 'plan', body)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm });
  expect(r.ok(), await r.text()).toBe(true);
  return topic;
}

/** How many messages the topic holds. */
async function written(page: Page, topic: string) {
  const log = await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/log`)).json();
  return log.partitions.reduce((n: number, p: { start: number; end: number }) => n + p.end - p.start, 0) as number;
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('an answer lost after the writing takes the confirmation away: read the result again, nothing is written twice', async ({ page }) => {
  const topic = await newTopic(page);
  let executions = 0;
  await page.route('**/actions/execute', async (route) => {
    executions++;
    if (executions === 1) {
      await route.fetch(); // the server runs it...
      await route.abort('connectionreset'); // ...and the answer never comes back
      return;
    }
    await route.continue();
  });
  await page.goto(`/c/atelier/messages?mode=produce&topic=${topic}`);
  await page.getByTestId('produce-value').fill('{"n":1}');
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('produce-continue').click();
  await page.getByTestId('action-confirm').click();

  // The result is unknown: no button writes any more, the screen says so and offers to read it, or to preview again.
  await expect(page.getByTestId('action-unknown')).toContainText('Résultat inconnu');
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  await expect(page.getByTestId('action-unknown-read')).toBeEnabled();
  // It is named for what it does: the same request with the same token, which writes once whatever happened to the first.
  await expect(page.getByTestId('action-unknown-read')).toContainText('Réessayer');
  await expect(page.getByTestId('action-unknown-read')).toContainText('qu’une fois');
  await expect(page.getByTestId('action-unknown-again')).toBeEnabled();
  expect(await written(page, topic)).toBe(1);

  // Reading it again is the second call with the same token: it gives the result of the first.
  await page.getByTestId('action-unknown-read').click();
  await expect(page.getByTestId('action-unknown')).toHaveCount(0);
  expect(executions).toBe(2);
  expect(await written(page, topic)).toBe(1);
  // The result says that it is the one of the first send, read again.
  await expect(page.getByTestId('produce-result-which')).toContainText('premier envoi');
});

// The refusal that Kafka certainly made is the answer of the server (the whole-batch refusal of a missing Write right cannot be made by
// the simulated cluster: only this answer is written by hand, with the fields the server gives, see produce_finished_test.go).
test('a refusal that ends the plan takes the confirmation away and offers a new preview', async ({ page }) => {
  const topic = await newTopic(page);
  let executions = 0;
  await page.route('**/actions/execute', async (route) => {
    executions++;
    await route.fulfill({
      status: 502,
      contentType: 'application/json',
      body: JSON.stringify({ error: 'no message was written, Kafka refused them all: message 0: TOPIC_AUTHORIZATION_FAILED', code: 'action_failed', audit_id: 7, plan_finished: true, replayed: false }),
    });
  });
  await page.goto(`/c/atelier/messages?mode=produce&topic=${topic}`);
  await page.getByTestId('produce-value').fill('{"n":1}');
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('produce-continue').click();
  await page.getByTestId('action-confirm').click();

  await expect(page.getByTestId('action-finished')).toContainText('Plan terminé');
  await expect(page.getByTestId('action-finished-which')).toContainText('Résultat de cet envoi');
  await expect(page.getByTestId('action-error')).toContainText('TOPIC_AUTHORIZATION_FAILED');
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  expect(executions).toBe(1);

  await page.getByTestId('action-finished-again').click();
  await expect(page.getByTestId('action-finished')).toHaveCount(0);
  await page.getByTestId('produce-continue').click();
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
});

test('the only way to write again is a new preview, which is a new decision', async ({ page }) => {
  const topic = await newTopic(page);
  let executions = 0;
  await page.route('**/actions/execute', async (route) => {
    executions++;
    if (executions === 1) {
      await route.fetch();
      await route.abort('connectionreset');
      return;
    }
    await route.continue();
  });
  await page.goto(`/c/atelier/messages?mode=produce&topic=${topic}`);
  await page.getByTestId('produce-value').fill('{"n":1}');
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('produce-continue').click();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-unknown')).toBeVisible();

  await page.getByTestId('action-unknown-again').click();
  await expect(page.getByTestId('action-unknown')).toHaveCount(0);
  await page.getByTestId('produce-continue').click();
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  expect(await written(page, topic)).toBe(2);
});

test('a second call with the token of a gesture that ran gives the recorded result, and writes nothing', async ({ page }) => {
  const topic = await newTopic(page);
  const body = { kind: 'message.produce', topic, partition: 0, messages: [{ key: 'a', value: '1' }, { key: 'b', value: '2' }] };
  const plan = await (await actionCall(page, 'plan', body)).json();
  expect(plan.execution_token).toBeTruthy();
  const run = { ...body, fingerprint: plan.fingerprint, execution_token: plan.execution_token };
  const first = await actionCall(page, 'execute', run);
  expect(first.ok(), await first.text()).toBe(true);
  const second = await actionCall(page, 'execute', run);
  // The same answer, but for `replayed`, which says that this one is the first call read again.
  const [one, two] = [await first.json(), await second.json()];
  expect([one.replayed, two.replayed]).toEqual([false, true]);
  expect({ ...two, replayed: false }).toEqual(one);
  expect(await written(page, topic)).toBe(2);
  // Without the token the gesture does not run.
  const bare = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint });
  expect(bare.status()).toBe(400);
  expect((await bare.json()).code).toBe('execution_token_required');
});
