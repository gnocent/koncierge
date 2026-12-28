// Coverage of the register of the zones (v34): walks the main screens with ?zones=1, then lists the zones with a selector that the overlay
// never found (the overlay keeps the ids seen in sessionStorage). Off by default: KONCIERGE_ZONES_COVERAGE=1 turns it on. The list goes to
// test-results/zones-coverage.txt.
import { mkdirSync, readdirSync, writeFileSync } from 'node:fs';
import { test } from '@playwright/test';
import { login } from './helpers';

test.skip(process.env.KONCIERGE_ZONES_COVERAGE !== '1', 'set KONCIERGE_ZONES_COVERAGE=1 to measure the coverage of the zones');
test.setTimeout(600_000);

const A = '/c/atelier';
const S = '/c/streams';
const D = '/c/demo';
const F = '/c/flotte';
const M = '/c/meta';
const topicTabs = ['placement', 'consumers', 'messages', 'partitions', 'curves', 'config', 'history', 'access', 'activity', 'schemas', 'masking'];
const groupViews = ['flow', 'topics', 'members', 'history', 'rebalances', 'retention', 'access', 'activity'];
const crossViews = ['flow', 'partitions', 'members', 'history', 'rebalances', 'timeline', 'retention', 'access'];

const screens: string[] = [
  '/',
  A, `${A}?map=evolution&measure=replicas`, `${A}?map=spread`, `${A}?win=1h`, `${D}`, `${F}`, `${M}`,
  `${A}/b/1`, `${A}/b/1?win=1h`, `${A}/b/4?win=1h`, `${D}/b/1`, `${A}/m/kafka-b?win=1h`, `${A}/rack/dc-a`,
  `${F}/moves`, `${F}/moves?job=7`, `${A}/moves`,
  ...['families', 'topics', 'groups', 'notes', 'teams'].flatMap((t) => [`${A}/org?tab=${t}`, `${A}/org?tab=${t}&as=table`]),
  `${A}/org?tab=groups&by=host`, `${A}/org?tab=groups&by=broker`, `${A}/org?tab=groups&by=size`, `${A}/org?tab=topics&as=time`, `${A}/org?tab=topics&as=split`, `${A}/org?tab=families&as=time`,
  `${A}/org?tab=groups&as=table&type=share`, `${A}/org`,
  ...topicTabs.map((t) => `${A}/t/orders?tab=${t}${t === 'curves' ? '&win=1h' : ''}`),
  ...['partitions', 'config', 'curves'].map((t) => `${A}/t/clickstream?tab=${t}`),
  `${A}/t/orders?tab=messages&partition=0&offset=0`,
  `${A}/messages`, `${A}/messages?mode=produce&topic=orders`,
  `${A}/schemas`, `${A}/schemas?subject=orders-value`, `${A}/schemas?subject=orders-value&view=text`, `${A}/schemas?subject=orders-value&view=diff`, `${A}/schemas?subject=orders-value&view=full`,
  ...groupViews.map((v) => `${A}/g/billing?view=${v}`), `${A}/g/billing/t/orders`, ...crossViews.map((v) => `${A}/g/billing/t/orders?view=${v}`),
  `${A}/g/analytics`, `${A}/g/checkout-api?view=messages`,
  `${A}/flow`, `${A}/flow?level=topics`, `${A}/flow?view=physical`, `${A}/flow?topic=orders`, `${A}/flow?topic=orders&members=1`, `${A}/flow?family=sales.orders`,
  `${S}/streams`, `${S}/streams?as=table`, `${S}/streams/orders-enricher`, `${S}/streams/orders-enricher?view=summary`, `${S}/streams/fraud-scoring-stream`, `${S}/streams/legacy-billing-sync`,
  `${A}/connect`, `${A}/connect?connect=main`, `${A}/connect?connect=main&health=main`, `${A}/connect?connect=main&peek=warehouse-sink`, `${A}/connect/main/warehouse-sink`,
  `${A}/alerts`, `${A}/alerts?view=rules`, `${A}/alerts?view=rules&new=1`, `${A}/alerts?view=history`, `/c/thresholds/alerts?view=rules`, `/c/agents/alerts`,
  `${A}/events`, `${A}/events?win=1h`, `${M}/events`, `${M}/journal`, `${A}/journal`, `${A}/journal?show=changes&period=all`,
  `${A}/operations`, `${A}/operations?win=24h`, `${A}/operations?block=versions`, `/c/rolling/operations`,
  `${A}/replays`, `${A}/approvals`, `/c/approvals/approvals`, `${A}/compare`,
  `${A}/security`, ...['acls', 'users', 'quotas', 'principal'].map((t) => `${A}/security?tab=${t}`),
  '/settings', '/settings?section=platform', '/settings?section=alerts', '/settings?section=clusters', '/settings?view=versions', '/settings?view=exchange',
  '/koncierge/health', '/koncierge/rights', '/audit', '/courriers', '/courriers?tab=sent',
  '/c/agents', '/c/agents/b/3', '/c/jbod/b/1', '/c/timeline', '/c/saturation', '/c/mute', '/c/partial',
];

test('coverage of the zones', async ({ page }) => {
  await login(page);
  const visited: string[] = [];
  for (const [i, path] of screens.entries()) {
    const sep = path.includes('?') ? '&' : '?';
    await page.goto(i === 0 ? `${path}${sep}zones=1` : path).catch(() => undefined);
    await page.waitForTimeout(1200);
    for (let k = 0; k < 10; k++) {
      const more = await page.evaluate(() => {
        const els = [document.scrollingElement, ...document.querySelectorAll('main, .main, [data-scroll]')].filter(Boolean) as Element[];
        let moved = false;
        for (const el of els) {
          if (el.scrollTop + el.clientHeight < el.scrollHeight - 2) {
            el.scrollTop += Math.round(innerHeight * 0.8);
            moved = true;
          }
        }
        return moved;
      });
      await page.waitForTimeout(350);
      if (!more) break;
    }
    visited.push(path);
  }
  const seen: string[] = await page.evaluate(() => {
    try {
      return JSON.parse(sessionStorage.getItem('koncierge.zones.seen') ?? '[]');
    } catch {
      return [];
    }
  });
  const dir = new URL('../src/lib/zones/', import.meta.url);
  const zones: { id: string; name: string; sel: string[]; to: { domain: string; screen: string; view?: string } }[] = [];
  for (const f of readdirSync(dir).filter((x) => x.endsWith('.zones.ts')).sort()) zones.push(...(await import(new URL(f, dir).href)).zones);
  const withSel = zones.filter((z) => z.sel.length > 0);
  const lost = withSel.filter((z) => !seen.includes(z.id));
  const rate = (100 * (withSel.length - lost.length)) / withSel.length;
  const lines = [
    `zones with a selector: ${withSel.length}; found: ${withSel.length - lost.length} (${rate.toFixed(1)} %); never found: ${lost.length}`,
    ...lost.map((z) => `${z.id}\t${z.name}\t${[z.to.domain, z.to.screen, z.to.view].filter(Boolean).join(' > ')}\t${z.sel.join(' | ')}`),
  ];
  mkdirSync('test-results', { recursive: true });
  writeFileSync('test-results/zones-coverage.txt', lines.join('\n') + '\n');
});
