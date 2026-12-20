import { test, expect, type Page } from '@playwright/test';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { login } from './helpers';

// The dictation of the assistant panel: the microphone is the fake device of Chromium (it plays a tone file, not a silence), the
// session and the transcription are answered by the test. The silence is covered by the unit tests of the recorder.

/** The session says what is configured: here it says the dictation on or off; returns the chat requests seen. */
async function setup(page: Page, dictation: boolean, transcribe?: (route: import('@playwright/test').Route) => Promise<void>) {
  const chats: string[] = [];
  await page.route('**/api/v1/session', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    if (body.assistant) body.assistant.dictation = dictation || undefined;
    await route.fulfill({ response: r, json: body });
  });
  if (transcribe) await page.route(/\/api\/v1\/assistant\/transcribe/, transcribe);
  await page.route('**/api/v1/assistant/chat', (route) => {
    chats.push(route.request().url());
    return route.abort();
  });
  // These tests are the dictation with the hands-free mode off (the one of the 0.45); the mode has its own spec.
  await page.addInitScript(() => localStorage.setItem('koncierge.handsfree', '0'));
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  await page.getByTestId('assistant-toggle').click();
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  return chats;
}

const ok = (text: string) => (route: import('@playwright/test').Route) => route.fulfill({ json: { text } });

// The fake device is a launch option, so it is top-level. Without the fake-ui flag, getUserMedia fails with NotSupportedError in
// headless Chromium whatever the permission of the context; the flag grants the prompt, so the refusals are played by the page.
// The sound is a tone file (a second of 440 Hz, played in a loop): the beep of the fake device is too short to pass for speech.
function toneFile(): string {
  const rate = 48000;
  const n = rate;
  const buf = Buffer.alloc(44 + n * 2);
  buf.write('RIFF', 0); buf.writeUInt32LE(36 + n * 2, 4); buf.write('WAVEfmt ', 8);
  buf.writeUInt32LE(16, 16); buf.writeUInt16LE(1, 20); buf.writeUInt16LE(1, 22); buf.writeUInt32LE(rate, 24);
  buf.writeUInt32LE(rate * 2, 28); buf.writeUInt16LE(2, 32); buf.writeUInt16LE(16, 34); buf.write('data', 36); buf.writeUInt32LE(n * 2, 40);
  for (let i = 0; i < n; i++) buf.writeInt16LE(Math.round(Math.sin((2 * Math.PI * 440 * i) / rate) * 9000), 44 + i * 2);
  const file = join(mkdtempSync(join(tmpdir(), 'kc-tone-')), 'tone.wav');
  writeFileSync(file, buf);
  return file;
}
test.use({
  launchOptions: { args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream', `--use-file-for-fake-audio-capture=${toneFile()}`] },
});

/** The page's microphone answers with this error (what a browser says when the user refuses, or when there is no device). */
const failWith = (page: Page, name: string) =>
  page.addInitScript((n) => {
    navigator.mediaDevices.getUserMedia = () => Promise.reject(new DOMException('test', n));
  }, name);

test.describe('dictation with a microphone', () => {
  test.use({ permissions: ['microphone'] });

  test('without a transcription configured there is no microphone', async ({ page }) => {
    await setup(page, false);
    await expect(page.getByTestId('assistant-input')).toBeVisible();
    await expect(page.getByTestId('assistant-mic')).toHaveCount(0);
  });

  test('a click records, a second one puts the text in the field, nothing is sent to the chat', async ({ page }) => {
    const chats = await setup(page, true, ok('quels topics ont du retard'));
    const mic = page.getByTestId('assistant-mic');
    await expect(mic).toHaveAttribute('data-state', 'idle');
    await mic.click();
    await expect(mic).toHaveAttribute('data-state', 'recording');
    const rec = page.getByTestId('assistant-mic-recording');
    await expect(rec).toBeVisible();
    // The clock moves: some sound was heard (the tone is not a silence).
    await expect(rec.locator('b')).not.toHaveText(/^0:00 /);
    await mic.click();
    await expect(page.getByTestId('assistant-input')).toHaveValue('quels topics ont du retard');
    await expect(mic).toHaveAttribute('data-state', 'idle');
    expect(chats).toHaveLength(0);
  });

  test('a server that does not answer says unreachable and leaves the draft', async ({ page }) => {
    await setup(page, true, (route) => route.fulfill({ status: 502, json: { error: 'bad gateway' } }));
    await page.getByTestId('assistant-input').fill('mon brouillon');
    const mic = page.getByTestId('assistant-mic');
    await mic.click();
    await expect(mic).toHaveAttribute('data-state', 'recording');
    await expect(page.getByTestId('assistant-mic-recording').locator('b')).not.toHaveText(/^0:00 /);
    await mic.click();
    await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'unreachable');
    await expect(page.getByTestId('assistant-input')).toHaveValue('mon brouillon');
  });
});

test.describe('dictation, the states and the places of the text', () => {
  test.use({ permissions: ['microphone'] });

  async function record(page: Page) {
    const mic = page.getByTestId('assistant-mic');
    await mic.click();
    await expect(mic).toHaveAttribute('data-state', 'recording');
    await expect(page.getByTestId('assistant-mic-recording').locator('b')).not.toHaveText(/^0:00 /);
    return mic;
  }

  test('during the transcription the field and the microphone wait, then the text arrives', async ({ page }) => {
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    await setup(page, true, async (route) => {
      await gate;
      await route.fulfill({ json: { text: 'texte dicté' } });
    });
    const mic = await record(page);
    await mic.click();
    await expect(mic).toHaveAttribute('data-state', 'transcribing');
    await expect(page.getByTestId('assistant-input')).toBeDisabled();
    release();
    await expect(page.getByTestId('assistant-input')).toHaveValue('texte dicté');
    await expect(mic).toHaveAttribute('data-state', 'idle');
  });

  test('an empty transcription says silent', async ({ page }) => {
    await setup(page, true, ok(''));
    const mic = await record(page);
    await mic.click();
    await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'silent');
  });

  test('closing the panel while recording gives the recording up', async ({ page }) => {
    let calls = 0;
    await setup(page, true, (route) => {
      calls++;
      return route.fulfill({ json: { text: 'jamais' } });
    });
    await record(page);
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-mic')).toHaveAttribute('data-state', 'idle');
    await expect(page.getByTestId('assistant-input')).toHaveValue('');
    expect(calls).toBe(0);
  });

  test('the text lands at the cursor of the draft', async ({ page }) => {
    await setup(page, true, ok('xxx'));
    const input = page.getByTestId('assistant-input');
    await input.fill('aaa bbb');
    await input.evaluate((el: HTMLTextAreaElement) => el.setSelectionRange(3, 3));
    const mic = await record(page);
    await mic.click();
    await expect(input).toHaveValue('aaa xxx bbb');
  });
});

test.describe('dictation without the permission of the microphone', () => {
  test('the refusal is said: denied', async ({ page }) => {
    await failWith(page, 'NotAllowedError');
    await setup(page, true, ok('inutile'));
    await page.getByTestId('assistant-mic').click();
    await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'denied');
  });
});

test.describe('dictation without a microphone', () => {
  test('the absence is said: nomic', async ({ page }) => {
    await failWith(page, 'NotFoundError');
    await setup(page, true, ok('inutile'));
    await page.getByTestId('assistant-mic').click();
    await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'nomic');
  });
});

test.describe('dictation outside a secure context', () => {
  test('the microphone is greyed out', async ({ page }) => {
    await page.addInitScript(() => Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true }));
    await setup(page, true);
    await expect(page.getByTestId('assistant-mic')).toBeDisabled();
  });
});
