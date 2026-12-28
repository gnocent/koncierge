import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The channels of the notifications of v33 (lot D3c). `serve.sh` has no channel and gains none (roles.spec.ts and events.spec.ts depend
// on that): the list of the channels and the section alerts are posed by the page, as alerts-v29.spec.ts does. What the engine does with a
// type or a cap is proved in Go (internal/alerts, internal/store).

// A click on a channel of the drawing opens it in the column on the right.
async function choose(page: Page, channel: string) {
  await page.locator(`[data-testid="alert-channel"][data-channel="${channel}"]`).click();
  await expect(page).toHaveURL(new RegExp(`[?&]ch=${channel}`));
  return page.getByTestId('object-detail');
}

type Entry = { channel: string; min_severity?: string; reminder?: string; type?: string; max_per_hour?: number };

test.describe('canaux', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  const settings = [
    { channel: 'webhook', kind: 'webhook', destination: 'itsm.exemple.local', min_severity: 'warn', reminder_ms: 900_000, type: 'teams', max_per_hour: 20, header_names: ['Authorization'] },
    { channel: 'mail', kind: 'mail', destination: 'exploitation@exemple.local', min_severity: 'info', reminder_ms: 0, type: 'generic', max_per_hour: 0, header_names: [] },
  ];
  const poseList = (page: Page) =>
    page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({ json: { items: [], silences: [], channels: ['webhook', 'mail'], min_duration_ms: 120_000, public_url: 'https://k.exemple.local', channel_settings: settings } });
    });

  test('the type is chosen in blocks on a webhook, not on a mail; a reader reads it', async ({ page }) => {
    await login(page);
    await poseList(page);
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-tab-channels').click();
    const hook = await choose(page, 'webhook');
    await expect(hook.getByTestId('channel-type-read')).toHaveText('Teams');
    const mail = await choose(page, 'mail');
    await expect(mail.getByTestId('channel-dest')).toContainText('exploitation@exemple.local');
    await expect(mail.getByTestId('channel-type-read')).toHaveCount(0);
  });

  test('a super administrator changes the type, and a change of severity keeps the type and the cap', async ({ page }) => {
    await login(page, 'supa');
    await poseList(page);
    let current: { channels: Entry[] } = { channels: [{ channel: 'webhook', min_severity: 'warn', reminder: '15m', type: 'teams', max_per_hour: 20 }] };
    let saved: { channels: Entry[] } | undefined;
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() === 'PUT') {
        saved = JSON.parse(route.request().postData() ?? '{}').value.notify;
        current = saved!;
        return route.fulfill({ json: { status: 'saved' } });
      }
      await route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 3, value: { notify: current } } });
    });
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-tab-channels').click();
    const hook = await choose(page, 'webhook');
    await expect(hook.getByTestId('channel-type-webhook-teams')).toHaveAttribute('aria-pressed', 'true');
    await hook.getByTestId('channel-type-webhook-mattermost').click();
    await expect(page.getByTestId('alert-channels-saved')).toBeVisible();
    expect(saved?.channels).toEqual([{ channel: 'webhook', min_severity: 'warn', reminder: '15m', type: 'mattermost', max_per_hour: 20 }]);
    await page.getByTestId('channel-min-webhook-severe').click();
    await expect.poll(() => saved?.channels[0].min_severity).toBe('severe');
    expect(saved?.channels).toEqual([{ channel: 'webhook', min_severity: 'severe', reminder: '15m', type: 'mattermost', max_per_hour: 20 }]);
  });
});

// The cap: the answers are posed by the page, with a clock of the page fixed; the real count, the holding and the digest are computed in Go
// (internal/alerts, steps 18 to 28) and are not proved here.
test.describe('plafond', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  // 10:00 in the zone of the suite (the node of the tests lives in it): the digest is the same day as the page's clock whatever the hour the pass started.
  const until = new Date(2026, 10, 30, 10, 0, 0).getTime();
  const settings = [
    { channel: 'webhook', kind: 'webhook', destination: 'itsm.exemple.local', min_severity: 'warn', reminder_ms: 0, type: 'teams', max_per_hour: 20, header_names: ['Authorization'], header_files: { Authorization: '/run/secrets/itsm-token' }, capped: { n: 37, until } },
    { channel: 'mail', kind: 'mail', destination: 'exploitation@exemple.local', min_severity: 'info', reminder_ms: 0, type: 'generic', max_per_hour: 0, header_names: [] },
  ];
  const pose = async (page: Page) => {
    await page.clock.setFixedTime(new Date(until - 1_800_000));
    await page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({ json: { items: [], silences: [], channels: ['webhook', 'mail'], min_duration_ms: 120_000, public_url: '', channel_settings: settings } });
    });
  };

  test('a reader reads the cap, the names of the headers and what is held until the digest', async ({ page }) => {
    await login(page);
    await pose(page);
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-tab-channels').click();
    const hook = await choose(page, 'webhook');
    await expect(hook.getByTestId('channel-cap-read')).toHaveText('20');
    await expect(hook.getByTestId('channel-headers')).toContainText('Authorization');
    await expect(hook.getByTestId('channel-header-file')).toHaveCount(0);
    await expect(hook.getByTestId('channel-headers')).not.toContainText('/run/secrets');
    await expect(hook.getByTestId('channel-capped')).toHaveText(/^37\smessages retenus, synthèse à\s\d\d:\d\d$/);
    const mail = await choose(page, 'mail');
    await expect(mail.getByTestId('channel-dest')).toContainText('exploitation@exemple.local');
    await expect(mail.getByTestId('channel-capped')).toHaveCount(0);
    await expect(mail.getByTestId('channel-headers')).toHaveCount(0);
  });

  test('a super administrator sets the cap in blocks or types it, within 0 and 1000, and the entry is kept', async ({ page }) => {
    await login(page, 'supa');
    await pose(page);
    let current: { channels: Entry[] } = { channels: [{ channel: 'webhook', min_severity: 'warn', reminder: '0', type: 'teams', max_per_hour: 20 }] };
    let saved: { channels: Entry[] } | undefined;
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() === 'PUT') {
        saved = JSON.parse(route.request().postData() ?? '{}').value.notify;
        current = saved!;
        return route.fulfill({ json: { status: 'saved' } });
      }
      await route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 3, value: { notify: current } } });
    });
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-tab-channels').click();
    const hook = await choose(page, 'webhook');
    await expect(hook.getByTestId('channel-header-file')).toHaveText('Authorization lu dans le fichier /run/secrets/itsm-token');
    await hook.getByTestId('channel-cap-webhook-50').click();
    await expect.poll(() => saved?.channels[0].max_per_hour).toBe(50);
    expect(saved?.channels[0].type).toBe('teams');
    await hook.getByTestId('channel-cap-webhook--1').click();
    await hook.getByTestId('channel-cap-input').fill('1001');
    await expect(hook.getByTestId('channel-cap-set')).toBeDisabled();
    await hook.getByTestId('channel-cap-input').fill('');
    await expect(hook.getByTestId('channel-cap-set')).toBeDisabled();
    await expect(hook.getByTestId('channel-cap-empty')).toContainText('choisissez Aucun');
    await hook.getByTestId('channel-cap-input').press('Enter');
    expect(saved?.channels[0].max_per_hour).toBe(50);
    await hook.getByTestId('channel-cap-input').fill('35');
    await hook.getByTestId('channel-cap-set').click();
    await expect.poll(() => saved?.channels[0].max_per_hour).toBe(35);
    await hook.getByTestId('channel-cap-webhook-0').click();
    await expect.poll(() => saved?.channels[0].max_per_hour).toBe(0);
    expect(saved?.channels).toEqual([{ channel: 'webhook', min_severity: 'warn', reminder: '0', type: 'teams', max_per_hour: 0 }]);
  });
});

// The template (figure 6b) and the awkward states. The answers are posed by the page; what the preview renders and refuses is proved in Go.
test.describe('gabarit', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  const hookOf = (type: string, extra: object = {}) => ({ channel: 'webhook', kind: 'webhook', destination: 'itsm.exemple.local', min_severity: 'warn', reminder_ms: 0, type, max_per_hour: 0, header_names: [], ...extra });
  const poseList = (page: Page, list: object[]) =>
    page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({ json: { items: [], silences: [], channels: ['webhook'], min_duration_ms: 120_000, public_url: '', channel_settings: list } });
    });
  const open = async (page: Page) => {
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-tab-channels').click();
    const hook = await choose(page, 'webhook');
    // The shape of the message is folded, for who writes.
    const shape = hook.locator('details summary');
    if (await shape.count()) await shape.click();
    return hook;
  };

  test('choosing Gabarit with none saved sends nothing; an error is said at its line; a valid template is saved with the type', async ({ page }) => {
    await login(page, 'supa');
    await poseList(page, [hookOf('generic')]);
    let saved: { channels: Entry[] & { template?: string }[] } | undefined;
    let previews = 0;
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() === 'PUT') {
        saved = JSON.parse(route.request().postData() ?? '{}').value.notify;
        return route.fulfill({ json: { status: 'saved' } });
      }
      await route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 3, value: { notify: { channels: [{ channel: 'webhook', min_severity: 'warn', reminder: '0' }] } } } });
    });
    await page.route('**/api/v1/alerts/channels/preview', async (route) => {
      const body = JSON.parse(route.request().postData() ?? '{}');
      // The column shows an example of the webhook as it is set: only the previews of a template are counted.
      if (body.template !== undefined) previews++;
      if (String(body.template).includes('Objets}}'))
        return route.fulfill({ json: { field: 'template', line: 3, code: 'unknown_variable', variable: 'Objets', known: ['Titre', 'Gravite', 'Cluster'] } });
      await route.fulfill({ json: { body: '{"titre": "Rétention proche"}' } });
    });
    const hook = await open(page);
    await hook.getByTestId('channel-type-webhook-template').click();
    await expect(hook.getByTestId('channel-template-text')).toBeVisible();
    await expect(hook.getByTestId('channel-type-webhook-template')).toHaveAttribute('aria-pressed', 'true');
    expect(saved).toBeUndefined();
    expect(previews).toBe(0);
    await hook.getByTestId('channel-template-text').fill('{"titre": "{{.Titre}}",\n "gravite": "{{.Gravite}}",\n "objets": "{{.Objets}}"}');
    await hook.getByTestId('channel-template-save').click();
    await expect(hook.getByTestId('channel-template-error')).toContainText('Ligne 3 : la variable Objets n’existe pas.');
    await expect(hook.getByTestId('channel-template-error')).toContainText('Variables connues : Titre, Gravite, Cluster.');
    await expect(hook.getByTestId('channel-template-badline')).toContainText('"objets"');
    expect(saved).toBeUndefined();
    await hook.getByTestId('channel-template-text').fill('{"titre": "{{.Titre}}"}');
    await hook.getByTestId('channel-template-save').click();
    await expect(page.getByTestId('alert-channels-saved')).toBeVisible();
    expect(saved?.channels).toEqual([{ channel: 'webhook', min_severity: 'warn', reminder: '0', type: 'template', template: '{"titre": "{{.Titre}}"}' }]);
  });

  test('a type Gabarit saved, then another type saved without an error, and read again', async ({ page }) => {
    await login(page, 'supa');
    await poseList(page, [hookOf('generic')]);
    // The server as it checks: a template beside a type other than Gabarit is refused.
    let current: { channels: (Entry & { template?: string })[] } = { channels: [{ channel: 'webhook', min_severity: 'warn', reminder: '0' }] };
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() === 'PUT') {
        const notify = JSON.parse(route.request().postData() ?? '{}').value.notify;
        if (notify.channels.some((c: Entry & { template?: string }) => c.template && c.type !== 'template')) return route.fulfill({ status: 422, json: { error: 'invalid' } });
        current = notify;
        return route.fulfill({ json: { status: 'saved' } });
      }
      await route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 3, value: { notify: current } } });
    });
    await page.route('**/api/v1/alerts/channels/preview', (route) => route.fulfill({ json: { body: '{}' } }));
    const hook = await open(page);
    await hook.getByTestId('channel-type-webhook-template').click();
    await hook.getByTestId('channel-template-text').fill('{"titre": "{{.Titre}}"}');
    await hook.getByTestId('channel-template-save').click();
    await expect.poll(() => current.channels[0].type).toBe('template');
    await hook.getByTestId('channel-type-webhook-mattermost').click();
    await expect.poll(() => current.channels[0].type).toBe('mattermost');
    await expect(page.getByTestId('alert-channels-failed')).toHaveCount(0);
    expect(current.channels).toEqual([{ channel: 'webhook', min_severity: 'warn', reminder: '0', type: 'mattermost' }]);
  });

  test('a reader sees the type and no template, and no editor', async ({ page }) => {
    await login(page);
    await poseList(page, [hookOf('template', { template: undefined })]);
    const hook = await open(page);
    await expect(hook.getByTestId('channel-type-read')).toHaveText('Gabarit');
    await expect(hook.getByTestId('channel-template-read')).toBeVisible();
    await expect(hook.getByTestId('channel-template')).toHaveCount(0);
  });

  test('a channel in failure, with a long name, still previews; a failed preview is said and tried again', async ({ page }) => {
    await login(page, 'supa');
    await poseList(page, [hookOf('teams', { channel: 'webhook', destination: 'itsm-' + 'très-long-'.repeat(12) + 'exemple.local', failing: { since: Date.UTC(2026, 10, 30, 2, 0), reason: 'status', not_reached: 3 } })]);
    await page.route('**/api/v1/settings/sections/alerts', (route) => route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 3, value: { notify: {} } } }));
    // What did not leave is read apart from the settings.
    const failing = { since: Date.UTC(2026, 10, 30, 2, 0), reason: 'timeout', tries: 2, max: 5 };
    await page.route('**/api/v1/messages/outgoing*', (route) => route.fulfill({ json: { channels: [{ id: 'webhook', kind: 'webhook', sent: 0, held: 0, days: [], state: 'failing', failing }], mails: [], reserved: false } }));
    // The first preview asked by the button fails; the example of the column, asked before, does not.
    let fail = false;
    await page.route('**/api/v1/alerts/channels/preview', async (route) => {
      if (fail && !(fail = false)) return route.fulfill({ status: 500, json: { error: 'x' } });
      await route.fulfill({ json: { body: 'Rétention proche · kafka-prod-par1 (grave)' } });
    });
    const hook = await open(page);
    await expect(hook.getByTestId('channel-failing')).toBeVisible();
    fail = true;
    await hook.getByTestId('channel-preview').click();
    await expect(hook.getByTestId('channel-preview-failed')).toBeVisible();
    await hook.getByTestId('channel-preview-failed').getByRole('button').click();
    await expect(hook.getByTestId('channel-preview-body')).toContainText('Rétention proche');
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });
});
