// The photo of the list of the connectors: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { connectPhoto } from '../src/lib/photoObjects.ts';
import type { ConnectTotals } from '../src/lib/api/ecosystem.ts';

const totals = { connectors: 3, tasks: 5, tasks_running: 4, failed: { n: 1 } } as ConnectTotals;
const say = (key: string, vars: Record<string, string | number> = {}, n?: number) => `${key}:${Object.values(vars).join('/')}${n ?? ''}`;

test('the photo of the list says its counts, and no lag that no sink gave', () => {
  const p = connectPhoto(totals, 'c1', 7, say, String);
  assert.deepEqual([p.kind, p.title, p.object, p.link], ['screen', 'Connect', 'connect', '/c/c1/connect?at=7']);
  assert.deepEqual(p.lines, ['photoObj.connect:photoObj.connectors:3/1', 'photoObj.connectTasks:4/5']);
  assert.equal(connectPhoto({ ...totals, lag: 12 }, 'c1', 7, say, String).lines?.[2], 'photoObj.lag:12');
});
