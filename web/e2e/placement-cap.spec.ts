import { test, expect, type Page, type Request } from '@playwright/test';
import { actionCall, login } from './helpers';
import { prefs } from './frame-helpers';
import { brokerAct } from './physique-helpers';

// The ceilings of CPU and network of a rebalance and of a drain (step 5a of the v10). Only previews: nothing
// is run. `thresholds` reads the simulated agents (the CPU of broker 4 is over 40 %, the others under) and is
// open to actions for these previews; `atelier` has no agent, so its ceilings are inactive.
const MIB = 1024 * 1024;

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Load {
  items: { broker: number; cpu?: { value: number }; net?: { value: number } }[];
}

/** The agents of `thresholds` have a fresh measure of the CPU and of the network. */
async function measured(page: Page): Promise<Load> {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/thresholds/load');
        if (!r.ok()) return false;
        const { items } = (await r.json()) as Load;
        return items.some((l) => l.cpu && l.net);
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe(true);
  return (await (await page.request.get('/api/v1/clusters/thresholds/load')).json()) as Load;
}

const isPlan = (r: Request) => r.url().endsWith('/actions/plan');
const preview = (page: Page) => page.getByTestId('action-preview');

async function rebalance(page: Page, cluster: string) {
  await page.goto(`/c/${cluster}`);
  await page.getByTestId('cluster-rebalance-action').click();
  await expect(page.getByTestId('action-panel')).toContainText('Rééquilibrer le cluster');
}

/** A ceiling of CPU typed behind its slider, in percent. */
async function cpuCeiling(page: Page, percent: string) {
  await page.getByTestId('cap-cpu-exact-open').click();
  await page.getByTestId('cap-cpu-exact').fill(percent);
}

test('the sliders start from what the agents measure, above it, and the request carries them', async ({ page }) => {
  test.setTimeout(150_000);
  const load = await measured(page);
  const maxNet = Math.max(...load.items.flatMap((l) => (l.net ? [l.net.value] : [])));
  await rebalance(page, 'thresholds');
  await expect(page.getByTestId('cap-cpu')).toHaveAttribute('aria-valuenow', '80');
  const net = Number(await page.getByTestId('cap-net').getAttribute('aria-valuenow'));
  expect(net).toBeGreaterThan(0);
  expect(net * MIB).toBeGreaterThanOrEqual(maxNet);
  await expect(page.getByTestId('cap-inactive')).toHaveCount(0);
  await expect(page.getByTestId('cap-cpu-words')).toHaveText('80 % de CPU');

  const asked = page.waitForRequest(isPlan);
  await page.getByTestId('action-preview-button').click();
  const sent = (await asked).postDataJSON();
  expect(sent).toMatchObject({ kind: 'placement.rebalance', cap_cpu: 0.8, cap_net: net * MIB });
  await expect(preview(page)).toBeVisible();
  // Nobody is over: nothing is left out, and the preview says nothing of it.
  await expect(page.getByTestId('plan-capped')).toHaveCount(0);
  await expect(page.getByTestId('action-warning-cap_excluded')).toHaveCount(0);
});

// The processor is that of the process of a broker: broker 4 is over by its own, brokers 2 (no CPU metric) and 3 (agent silent) by their host.
test('a CPU ceiling under broker 4 leaves it out of the destinations, and those of its machine that are not measured, and the preview says what was measured', async ({ page }) => {
  test.setTimeout(150_000);
  await measured(page);
  await rebalance(page, 'thresholds');
  await cpuCeiling(page, '40');
  await expect(page.getByTestId('cap-cpu-words')).toHaveText('40 % de CPU');
  const asked = page.waitForRequest(isPlan);
  const answered = page.waitForResponse((r) => isPlan(r.request()));
  await page.getByTestId('action-preview-button').click();
  expect((await asked).postDataJSON()).toMatchObject({ cap_cpu: 0.4 });
  const plan = await (await answered).json();
  expect(plan.warnings).toContainEqual({ code: 'cap_excluded', detail: '2, 3, 4' });
  expect(plan.after.capped).toEqual([
    expect.objectContaining({ broker: 2, metric: 'host.cpu_busy', cap: 0.4 }),
    expect.objectContaining({ broker: 3, metric: 'host.cpu_busy', cap: 0.4 }),
    expect.objectContaining({ broker: 4, metric: 'process_cpu', cap: 0.4 }),
  ]);

  await expect(page.getByTestId('plan-capped')).toHaveAttribute('data-brokers', '2,3,4');
  await expect(page.getByTestId('plan-capped-note')).toContainText('3 brokers écartés des destinations par le plafond');
  await expect(page.getByTestId('plan-capped-note')).toContainText('le plan se contente des');
  // One line for the process of broker 4, one for the host that brokers 2 and 3 fall back on.
  await expect(page.getByTestId('plan-capped-row')).toHaveCount(2);
  const row = page.locator('[data-testid="plan-capped-row"][data-brokers="4"]');
  await expect(row).toContainText('CPU du processus');
  await expect(row).toContainText('40 %');
  await expect(page.locator('[data-testid="plan-capped-row"][data-brokers="2,3"]')).toContainText('CPU de la machine');
  await expect(page.getByTestId('action-warning-cap_excluded')).toContainText('4');
  // Hatched on the map, and receiving nothing.
  const tile = page.getByTestId('preview-broker-4');
  await expect(tile).toHaveAttribute('data-capped', 'true');
  await expect(tile).toHaveAttribute('data-in', '0');
  await expect(tile).toContainText('écarté');
  await expect(page.locator('[data-testid^="preview-broker-"][data-capped="true"]')).toHaveCount(3);
  expect(await tile.evaluate((el) => getComputedStyle(el).backgroundImage)).toContain('repeating-linear-gradient');
});

test('a drain takes the same ceilings, and a ceiling of the network is read on the host', async ({ page }) => {
  test.setTimeout(150_000);
  const load = await measured(page);
  await page.goto('/c/thresholds/b/1');
  await brokerAct(page, 'broker-drain-action');
  await expect(page.getByTestId('cap-cpu')).toHaveAttribute('aria-valuenow', '80');
  await cpuCeiling(page, '40');
  // A network ceiling under what the hosts move, typed in MiB/s: every broker with a measure is over it.
  const minNet = Math.min(...load.items.flatMap((l) => (l.net ? [l.net.value] : [])));
  await page.getByTestId('cap-net-exact-open').click();
  await page.getByTestId('cap-net-exact').fill(String(Math.max(0.001, minNet / MIB / 2)));
  const answered = page.waitForResponse((r) => isPlan(r.request()));
  await page.getByTestId('action-preview-button').click();
  const plan = await (await answered).json();
  expect(plan.kind).toBe('placement.drain');
  const capped = (plan.after.capped as { broker: number; metric: string }[]) ?? [];
  expect(capped.some((c) => c.broker === 4 && c.metric === 'process_cpu')).toBe(true);
  expect(capped.some((c) => c.metric === 'host.net_bytes')).toBe(true);
  // The broker emptied is never listed as left out, whatever it measures.
  expect(capped.some((c) => c.broker === 1)).toBe(false);
  await expect(page.getByTestId('plan-capped')).toBeVisible();
  const text = await page.getByTestId('plan-capped').innerText();
  expect(text).toContain('réseau de la machine');
  expect(text).toContain('CPU du processus');
  await expect(page.getByTestId('preview-broker-4')).toHaveAttribute('data-capped', 'true');
  await expect(page.getByTestId('preview-broker-4')).toHaveAttribute('data-in', '0');
});

test('no ceiling is a request without the fields, and the plan of before', async ({ page }) => {
  test.setTimeout(150_000);
  await measured(page);
  await rebalance(page, 'thresholds');
  await page.getByTestId('cap-cpu-mark-0').click();
  await page.getByTestId('cap-net-mark-0').click();
  await expect(page.getByTestId('cap-cpu-words')).toHaveText('pas de plafond');
  await expect(page.getByTestId('cap-net-words')).toHaveText('pas de plafond');
  const asked = page.waitForRequest(isPlan);
  const answered = page.waitForResponse((r) => isPlan(r.request()));
  await page.getByTestId('action-preview-button').click();
  const sent = (await asked).postDataJSON();
  expect(sent.cap_cpu).toBeUndefined();
  expect(sent.cap_net).toBeUndefined();
  const plan = await (await answered).json();
  expect(plan.after.capped).toBeUndefined();
  expect(plan.warnings.filter((w: { code: string }) => w.code.startsWith('cap_'))).toEqual([]);
  await expect(page.getByTestId('plan-capped')).toHaveCount(0);
  // The same request, sent alone, moves the same copies (the sizes of the simulator drift, the moves do not).
  const alone = await (await actionCall(page, 'plan', { kind: 'placement.rebalance', rate: sent.rate }, 'thresholds')).json();
  const moves = (p: { after: { moves: { topic: string; partition: number; from: number[]; to: number[] }[] } }) => p.after.moves.map((m) => [m.topic, m.partition, m.from, m.to]);
  expect(moves(alone)).toEqual(moves(plan));
  expect(alone.after.partitions).toBe(plan.after.partitions);
});

test('a cluster without agents says its ceilings are inactive, greyed, and sends none', async ({ page }) => {
  await rebalance(page, 'atelier');
  await expect(page.getByTestId('cap-inactive')).toContainText('Plafond inactif : pas de métriques.');
  await expect(page.getByTestId('cap-inactive')).toContainText('metrics');
  await expect(page.getByTestId('cap-cpu-box')).toHaveAttribute('inert', '');
  await expect(page.getByTestId('cap-net-box')).toHaveAttribute('inert', '');
  await expect(page.getByTestId('cap-cpu-words')).toHaveText('inactif');
  await expect(page.getByTestId('cap-cpu')).toHaveAttribute('aria-valuenow', '0');
  const asked = page.waitForRequest(isPlan);
  await page.getByTestId('action-preview-button').click();
  const sent = (await asked).postDataJSON();
  expect(sent.cap_cpu).toBeUndefined();
  expect(sent.cap_net).toBeUndefined();
  await expect(preview(page)).toBeVisible();
  await expect(page.getByTestId('plan-capped')).toHaveCount(0);

  // A drain too.
  await page.goto('/c/atelier/b/1');
  await brokerAct(page, 'broker-drain-action');
  await expect(page.getByTestId('cap-inactive')).toBeVisible();
});

test('the ceilings read in English, and the code of a ceiling that could not be read has words', async ({ page }) => {
  await rebalance(page, 'atelier');
  // A plan the API would give for a ceiling nobody measures: the warning reads in words, not as its code.
  const sent = await (await actionCall(page, 'plan', { kind: 'placement.rebalance', cap_cpu: 0.8, cap_net: 100 * MIB }, 'atelier')).json();
  expect(sent.warnings).toContainEqual({ code: 'cap_inactive', detail: 'cap_cpu,cap_net' });
  await page.route('**/actions/plan', (route) => route.fulfill({ json: sent }));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-cap_inactive')).toContainText('Plafond inactif pour le CPU, le réseau');
  await prefs(page).lang('en');
  await expect(page.getByTestId('cap-inactive')).toContainText('Ceiling inactive: no metrics.');
  await expect(page.getByTestId('cap-cpu-box')).toContainText('CPU ceiling (%)');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-cap_inactive')).toContainText('Ceiling inactive for the CPU, the network');
  await prefs(page).lang('fr');
});

// Two cases the simulators cannot make: every broker over a ceiling, and a large cluster whose plan does not
// list a broker that a ceiling leaves out. The plan of the API for `atelier` is altered, the page being the one tested.
async function altered(page: Page, change: (plan: any, map: any) => void) {
  const map = await (await page.request.get('/api/v1/clusters/atelier/map')).json();
  const plan = await (await actionCall(page, 'plan', { kind: 'placement.rebalance' }, 'atelier')).json();
  change(plan, map);
  await page.route('**/actions/plan', (route) => route.fulfill({ json: plan }));
  await rebalance(page, 'atelier');
  await page.getByTestId('action-preview-button').click();
  await expect(preview(page)).toBeVisible();
}

const over = (broker: number) => ({ broker, metric: 'process_cpu', value: 0.91, cap: 0.8, age_ms: 38_000 });

test('with every broker over a ceiling, the preview says that no destination is left', async ({ page }) => {
  await altered(page, (plan) => {
    plan.after.capped = plan.after.brokers.map((b: { id: number }) => over(b.id));
    plan.warnings.push({ code: 'cap_excluded', detail: plan.after.brokers.map((b: { id: number }) => b.id).join(', ') });
    plan.blockers.push({ code: 'plan_refused', detail: '2: orders/0 no_broker_keeps_the_rule' });
  });
  await expect(page.getByTestId('plan-capped-nobody')).toContainText('Aucune destination sous le plafond. Relevez le plafond, ou attendez que la charge baisse.');
  await expect(page.getByTestId('action-blocker-plan_refused')).toBeVisible();
  await expect(page.locator('[data-testid^="preview-broker-"][data-capped="true"]')).not.toHaveCount(0);
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
});

test('a broker the plan leaves unlisted but a ceiling leaves out still has its hatched tile, and leaves the count of the unchanged', async ({ page }) => {
  let rack = '';
  await altered(page, (plan, map) => {
    const last = plan.after.brokers.pop();
    rack = map.racks.find((d: { machines: { brokers: { id: number }[] }[] }) => d.machines.some((m) => m.brokers.some((b) => b.id === last.id))).name;
    plan.after.untouched = [{ rack, brokers: 1 }];
    plan.after.capped = [over(last.id)];
  });
  const tile = page.locator('[data-testid^="preview-broker-"][data-capped="true"]');
  await expect(tile).toHaveCount(1);
  // The count of the unchanged brokers held that one only: it has a tile now.
  await expect(page.getByTestId('placement-untouched')).toHaveCount(0);
  await expect(page.getByTestId('plan-capped-note')).toContainText('1 broker écarté');
});

// A host that moves more than the last notch of the network slider (2.5 GiB/s) must not start the slider on that notch,
// which would leave its brokers out of the destinations at once: the sliders start at none until an operator lowers one.
test('a host over the last notch leaves the sliders at none, and the request carries no ceiling', async ({ page }) => {
  const measure = (value: number, metric: string) => ({ value, metric, age_ms: 1000 });
  await page.route('**/api/v1/clusters/atelier/load', (route) =>
    route.fulfill({
      json: {
        fresh_ms: 120_000,
        items: [
          { broker: 1, host: 'kafka-a', cpu: measure(0.3, 'process_cpu'), net: measure(4000 * MIB, 'host.net_bytes') },
          { broker: 2, host: 'kafka-b', cpu: measure(0.2, 'process_cpu'), net: measure(100 * MIB, 'host.net_bytes') },
        ],
      },
    }),
  );
  await rebalance(page, 'atelier');
  // The CPU, under its last notch, starts as before; the network, over it, at none.
  await expect(page.getByTestId('cap-cpu')).toHaveAttribute('aria-valuenow', '80');
  await expect(page.getByTestId('cap-net')).toHaveAttribute('aria-valuenow', '0');
  await expect(page.getByTestId('cap-net-words')).toHaveText('pas de plafond');
  await expect(page.getByTestId('cap-inactive')).toHaveCount(0);
  const asked = page.waitForRequest(isPlan);
  await page.getByTestId('action-preview-button').click();
  const sent = (await asked).postDataJSON();
  expect(sent.cap_cpu).toBe(0.8);
  expect(sent.cap_net).toBeUndefined();
});
