import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The link "Droits de Koncierge" leads to a page only a super administrator opens: it is shown to `supa`, not to `admin`
// (an operator), the sentence next to it staying for both (v34, R34 A12 to A15).

test.beforeEach(() => {
  test.setTimeout(150_000);
});

for (const [user, shown] of [['supa', true], ['admin', false]] as const) {
  test(`the rights link of the configuration of a topic and of the leader of a group, seen by ${user}`, async ({ page }) => {
    await login(page, user);
    await page.route('**/api/v1/clusters/topics30/topics/paiements.transactions/config', (route) =>
      route.fulfill({ json: { items: [{ key: 'retention.ms', value: '604800000', source: 'DYNAMIC_TOPIC_CONFIG', readable: { kind: 'duration', value: 604800000 } }], stale_at: Date.now() - 60_000, reason: 'denied', right: 'DescribeConfigs' } }),
    );
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await expect(page.getByTestId('config-refused')).toContainText('DescribeConfigs');
    await expect(page.getByTestId('config-denied-rights')).toHaveCount(shown ? 1 : 0);
    if (shown) await expect(page.getByTestId('config-denied-rights')).toHaveAttribute('href', /\/koncierge\/rights$/);

    await page.route(/\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      delete body.roles.leader;
      body.roles.leader_reason = 'no_stream';
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topologie/g/orders-enricher?view=description');
    await expect(page.getByTestId('group-leader-unknown')).toHaveText('leader inconnu');
    await expect(page.getByTestId('group-leader-note')).toContainText('__consumer_offsets');
    await expect(page.getByTestId('group-leader-rights')).toHaveCount(shown ? 1 : 0);
  });
}

// The remedy that leads to the rights of Koncierge keeps its sentence for all and its link for a super administrator. The problem and its
// remedies are forced into the answers of the cluster `demo`: the entries are those of the catalog (internal/remedy/catalog.go, `rights`).
for (const [user, shown] of [['supa', true], ['admin', false]] as const) {
  test(`the rights link of a remedy, seen by ${user}`, async ({ page }) => {
    test.setTimeout(150_000);
    await login(page, user);
    await page.route('**/api/v1/clusters/demo/issues*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, items: [{ focus: {}, counts: {}, id: 'quorum_unreadable', kind: 'quorum_unreadable', severity: 'warn', subject: 'cluster', items: [], total: 1, since: body.at - 600_000 }] } });
    });
    await page.route(/\/api\/v1\/clusters\/demo\/remedies\?/, (route) =>
      route.fulfill({
        json: {
          issue: 'quorum_unreadable', kind: 'quorum_unreadable', class: 'problem', unseen: true, procedures: [], can_act: false,
          entries: [{ code: 'quorum_unreadable.rights', layer: 'check', link: 'rights' }, { code: 'quorum_unreadable.fix', layer: 'fix', link: 'health' }],
        },
      }),
    );
    await page.goto('/c/demo');
    // The column shows the broker chosen: the problems are behind « Ailleurs », and the remedy is asked for on the problem chosen.
    await page.getByTestId('board-elsewhere').click();
    await page.getByTestId('issue-quorum_unreadable').click();
    await page.getByTestId('issue-ask').click();
    const box = page.getByTestId('remedy-box');
    await expect(box.getByTestId('remedy-entry')).toHaveCount(2);
    await expect(box.locator('[data-link="rights"]')).toHaveCount(shown ? 1 : 0);
    await expect(box.locator('[data-link="health"]')).toHaveCount(1);
  });
}
