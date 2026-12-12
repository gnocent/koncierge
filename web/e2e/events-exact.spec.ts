import { test, expect, type Page } from '@playwright/test';
import { login, shownTime } from './helpers';
import { prefs } from './frame-helpers';
import { eventsList } from './exploitation-helpers';

// The journal of the cluster `meta` (web/e2e/seed/meta.go): eighteen minutes of events written as a collection
// that reads the log of metadata of the controllers would have written them. The events that the log dated are
// exact (ts_lo = ts_hi) and say so; the others stay bounded by the captures; a gap of the log is a note.

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Event {
  ts_lo: number;
  ts_hi: number;
  type: string;
  subject: string;
  details: Record<string, unknown>;
}

async function journal(page: Page): Promise<Event[]> {
  const now = Date.now();
  const r = await page.request.get(`/api/v1/clusters/meta/events?from=${now - 3_600_000}&to=${now}&limit=500`);
  expect(r.ok()).toBe(true);
  return ((await r.json()).items ?? []) as Event[];
}

// The exact time of a line carries its full date (dd/mm/yyyy), so the time alone is contained in it at any hour; the note of a gap
// (timeOfDay) carries the day when it is not today (the suite may run just after midnight): gapTime says it as the screen does.
const hms = (ms: number, lang = 'fr-FR') => new Date(ms).toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const gapTime = (ms: number, lang = 'fr-FR') => shownTime(ms, true, lang);
const withMs = (ms: number, lang = 'fr-FR') => `${hms(ms, lang)}.${String(ms % 1000).padStart(3, '0')}`;

const line = (page: Page, type: string, subject?: string) => {
  const l = page.locator(`[data-testid="events-line"][data-type="${type}"]`);
  return subject ? l.filter({ hasText: subject }) : l;
};

async function open(page: Page) {
  await page.goto('/c/meta/events?win=1h');
  await eventsList(page);
  await expect(page.getByTestId('events')).toBeVisible();
}

test('the events that the log dated are exact, to the millisecond; the others stay bounded', async ({ page }) => {
  const events = await journal(page);
  const one = (type: string, subject: string) => {
    const e = events.find((v) => v.type === type && v.subject === subject);
    expect(e, `${type} ${subject}`).toBeTruthy();
    return e as Event;
  };
  const created = one('topic_created', 'payments.orders.retry');
  const config = one('topic_config_changed', 'payments.orders');
  const left = one('broker_left', '7');
  for (const e of [created, config, left]) expect(e.ts_lo).toBe(e.ts_hi);
  await open(page);

  // Created: the mark and the time to the millisecond, the name alone as its target.
  const retry = line(page, 'topic_created', 'payments.orders.retry');
  await expect(retry.getByTestId('events-exact')).toHaveText('exact');
  await expect(retry.locator('.when')).toContainText(withMs(created.ts_hi));
  await expect(retry.locator('.when')).not.toHaveAttribute('title', /.+/);
  await expect(retry).not.toContainText('enregistré par le contrôleur');

  // The configuration keeps its own target: what changed.
  const orders = line(page, 'topic_config_changed', 'payments.orders');
  await expect(orders.getByTestId('events-exact')).toBeVisible();
  await expect(orders.locator('.when')).toContainText(withMs(config.ts_hi));
  await expect(orders.locator('td').last()).toContainText('retention.ms : 604800000 → 259200000');
  await expect(orders).not.toContainText('enregistré par le contrôleur');

  // A broker is a bare number: the line says where its date comes from.
  const gone = line(page, 'broker_left');
  await expect(gone).toHaveCount(1);
  await expect(gone.getByTestId('events-exact')).toBeVisible();
  await expect(gone.locator('.when')).toContainText(withMs(left.ts_hi));
  await expect(gone.locator('td').last()).toContainText('enregistré par le contrôleur');
  await expect(gone.getByRole('link', { name: '7', exact: true })).toBeVisible();

  // Bounded: no mark, no millisecond, the two dates in the tooltip as before.
  const long = line(page, 'topic_created', 'logistics.parcel-tracking');
  await expect(long).toHaveCount(1);
  await expect(long.getByTestId('events-exact')).toHaveCount(0);
  await expect(long.locator('.when')).toHaveAttribute('title', /^Entre .+ et .+/);
  await expect(long.locator('.when')).not.toContainText(/:\d\d\.\d{3}/);
  await expect(long).not.toContainText('enregistré par le contrôleur');
  const moved = line(page, 'reassignment_finished', 'payments.orders/12');
  await expect(moved).toHaveCount(1);
  await expect(moved.getByTestId('events-exact')).toHaveCount(0);
  await expect(moved.locator('.when')).toHaveAttribute('title', /^Entre /);
  await expect(moved.getByTestId('events-diff')).toBeVisible();

  // The mark is on those lines and on no other.
  const marked = (events.filter((e) => e.ts_lo === e.ts_hi && e.type !== 'metadata_log_gap')).length;
  await expect(page.getByTestId('events-exact')).toHaveCount(marked);
});

// The bounds of a bounded event frame its change: "Avant / après" between them shows it. The end of the
// reassignment of payments.orders-12 drops the replica that left.
test('before / after of a bounded reassignment shows the replicas that changed', async ({ page }) => {
  await open(page);
  await line(page, 'reassignment_finished', 'payments.orders/12').getByTestId('events-diff').click();
  await expect(page.getByTestId('compare-figures')).toBeVisible();
  await expect(page.getByTestId('compare-empty')).toHaveCount(0);
  await expect(page.getByTestId('compare-replicas')).toHaveText('1');
});

test('a flap of the ISR that only the log saw is one line, with its length', async ({ page }) => {
  const events = await journal(page);
  const flap = events.find((e) => e.type === 'isr_shrunk');
  expect(flap, 'isr_shrunk').toBeTruthy();
  expect(flap!.ts_lo).toBe(flap!.ts_hi);
  expect(flap!.details.returned_after_ms).toBe(4100);
  await open(page);

  const isr = line(page, 'isr_shrunk');
  await expect(isr).toHaveCount(1);
  await expect(isr.locator('.what')).toHaveText('ISR : broker 7 sorti puis revenu');
  await expect(isr.getByTestId('events-exact')).toBeVisible();
  await expect(isr.locator('.when')).toContainText(withMs(flap!.ts_hi));
  const target = isr.locator('td').last();
  await expect(target).toContainText(flap!.subject);
  await expect(target).toContainText('4,1 s');
  // Its detail is still one click away.
  await isr.getByTestId('events-open').click();
  await expect(page.getByTestId('events-objects')).toContainText(flap!.subject);
});

test('a gap of the log is a note on the whole width, and says what it costs', async ({ page }) => {
  const gap = (await journal(page)).find((e) => e.type === 'metadata_log_gap');
  expect(gap, 'metadata_log_gap').toBeTruthy();
  await open(page);

  const note = page.getByTestId('events-gap');
  await expect(note).toHaveCount(1);
  await expect(note).toHaveText(
    `Trou dans le journal des métadonnées de ${gapTime(gap!.ts_lo)} à ${gapTime(gap!.ts_hi)} (lecture reprise à la fin) : les événements de ces 2 min 32 ne sont datés que par les captures, donc bornés.`,
  );
  await expect(note.locator('td')).toHaveAttribute('colspan', '5');
  // It is a note, not a line: no mark, no count, no details.
  await expect(note.getByTestId('events-exact')).toHaveCount(0);
  await expect(note.getByTestId('events-open')).toHaveCount(0);
  // The events around it stay lines, the oldest of them being the one it follows.
  const rows = page.locator('table[data-testid="events"] tbody > tr');
  const all = await rows.evaluateAll((trs) => trs.map((r) => r.getAttribute('data-testid') ?? ''));
  const at = all.indexOf('events-gap');
  expect(all[at - 1]).toBe('events-line');
  expect(all[at + 1]).toBe('events-line');
});

test('the exact events, the flap and the gap come in English too', async ({ page }) => {
  const events = await journal(page);
  const gap = events.find((e) => e.type === 'metadata_log_gap')!;
  const flap = events.find((e) => e.type === 'isr_shrunk')!;
  const left = events.find((e) => e.type === 'broker_left')!;
  await open(page);
  await prefs(page).lang('en');
  try {
    const gone = line(page, 'broker_left');
    await expect(gone.getByTestId('events-exact')).toHaveText('exact');
    await expect(gone.locator('.when')).toContainText(withMs(left.ts_hi, 'en-GB'));
    await expect(gone.locator('td').last()).toContainText('recorded by the controller');

    const isr = line(page, 'isr_shrunk');
    await expect(isr.locator('.what')).toHaveText('ISR: broker 7 out and back');
    await expect(isr.locator('td').last()).toContainText('4.1 s');

    await expect(page.getByTestId('events-gap')).toHaveText(
      `Gap in the log of the metadata from ${gapTime(gap.ts_lo, 'en-GB')} to ${gapTime(gap.ts_hi, 'en-GB')} (reading resumed at the end): the events of those 2 min 32 s are dated by the captures only, so they are bounded.`,
    );
    expect(flap.details.returned_after_ms).toBe(4100);
  } finally {
    // The language stays in the account: back to French for the next tests.
    await prefs(page).lang('fr');
  }
});

// A rack lost is written by the controller over several seconds: the exact events of a second are one line, told by
// the first of them, with the mark and the time to the millisecond like a line of one. It reads no event of its own
// (that is for a line of one), and opens on the events of the whole second that carry their own date.
test('a line of several exact events keeps the mark and the time of its first, and opens on its second', async ({ page }) => {
  const at = Math.floor(Date.now() / 60_000) * 60_000 - 120_000 + 30_412; // 30.412 s of a minute, two minutes ago
  const second = at - 412;
  const group = { ts_lo: at, ts_hi: at, type: 'isr_shrunk', severity: 'warn', count: 33_295, subject: 'orders-17/4' };
  const event = (id: number, lo: number, hi: number, subject: string) => ({ id, ts_lo: lo, ts_hi: hi, type: 'isr_shrunk', severity: 'warn', subject, details: { removed: [7], isr: [5, 9] } });
  const asked: URL[] = [];
  await page.route((url) => url.pathname === '/api/v1/clusters/meta/events/groups', (route) => route.fulfill({ json: { items: [group] } }));
  await page.route((url) => url.pathname === '/api/v1/clusters/meta/events', (route) => {
    asked.push(new URL(route.request().url()));
    route.fulfill({
      json: {
        items: [
          event(3, second + 900, second + 900, 'orders-17/9'),
          event(2, second + 700, second + 800, 'orders-17/5'), // an event of a capture, in the same second: not of this line
          event(1, at, at, 'orders-17/4'),
        ],
      },
    });
  });
  await open(page);

  const many = line(page, 'isr_shrunk');
  await expect(many).toHaveCount(1);
  await expect(many).toHaveAttribute('data-count', '33295');
  await expect(many.getByTestId('events-exact')).toHaveText('exact');
  await expect(many.locator('.when')).toContainText(withMs(at));
  await expect(many.locator('.when')).not.toHaveAttribute('title', /.+/);
  await expect(many.getByTestId('events-open')).toContainText('33');
  expect(asked, 'a line of several reads no event of its own').toHaveLength(0);

  await many.getByTestId('events-open').click();
  await expect(page.getByTestId('events-objects').locator('li')).toHaveCount(2);
  await expect(page.getByTestId('events-objects')).not.toContainText('orders-17/5');
  expect(asked).toHaveLength(1);
  expect(asked[0].searchParams.get('from')).toBe(String(at - 1));
  expect(asked[0].searchParams.get('to')).toBe(String(second + 999));
  expect(asked[0].searchParams.get('types')).toBe('isr_shrunk');
});

// The page as a person sees it, in both themes, left in captures/v11/ by a run with KONCIERGE_SHOTS=1.
for (const theme of ['clair', 'sombre'] as const) {
  test(`capture of the journal of meta, ${theme}`, async ({ page }) => {
    test.skip(!process.env.KONCIERGE_SHOTS, 'KONCIERGE_SHOTS=1 writes captures/v11/journal-exact-*.png');
    await page.emulateMedia({ colorScheme: theme === 'clair' ? 'light' : 'dark' });
    await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme === 'clair' ? 'light' : 'dark');
    await page.setViewportSize({ width: 1280, height: 640 });
    await open(page);
    await expect(page.getByTestId('events-gap')).toBeVisible();
    await expect(page.getByTestId('events-exact').first()).toBeVisible();
    await page.waitForTimeout(600);
    await page.screenshot({ path: `../captures/v11/journal-exact-${theme}.png` });
  });
}
