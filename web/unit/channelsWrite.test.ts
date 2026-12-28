// What the screen of the channels writes in the settings: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ChannelSetting } from '../src/lib/api/alerts.ts';
import { goDuration, setChannel } from '../src/pages/alerts/channels/write.ts';

const value = () => ({
  min_duration: '2m',
  notify: {
    public_url: 'https://k.example.org',
    channels: [
      { channel: 'webhook', min_severity: 'info', reminder: '1h', type: 'template', template: '{}', max_per_hour: 20 },
      { channel: 'mail', min_severity: 'warn' },
    ],
  },
});
const setting = { channel: 'webhook', min_severity: 'info', reminder_ms: 3_600_000 } as ChannelSetting;

const api = (refuse?: Error) => {
  const saved: unknown[] = [];
  return {
    saved,
    section: async () => ({ section: {} as never, text: '', base_version: 7, value: value() }),
    save: async (key: string, body: unknown) => {
      if (refuse) throw refuse;
      saved.push([key, body]);
      return {} as never;
    },
  };
};

test('a gravity changed keeps the type, the template and the cap, on the version read', async () => {
  const a = api();
  assert.deepEqual(await setChannel(a, setting, { min_severity: 'severe' }), { ok: true });
  const want = value();
  want.notify.channels = [want.notify.channels[1], { ...want.notify.channels[0], min_severity: 'severe' }];
  assert.deepEqual(a.saved, [['alerts', { value: want, base_version: 7 }]]);
});

test('a refusal is said and nothing is saved', async () => {
  const no = new Error('refused');
  const a = api(no);
  assert.deepEqual(await setChannel(a, setting, { max_per_hour: 10 }), { ok: false, error: no });
  assert.deepEqual(a.saved, []);
});

test('the intervals', () => assert.deepEqual([0, 300_000, 3_600_000, 14_400_000].map(goDuration), ['0', '5m', '1h', '4h']));
