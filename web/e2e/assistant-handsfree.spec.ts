import { test, expect, type Page, type Route } from '@playwright/test';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { login } from './helpers';

// The hands-free dictation of the assistant panel. The hands-free switch is never set by the tests: the default (on) is what is
// played, and the choice of the menu is made by a click. The microphone is the fake device of Chromium.

async function setup(page: Page, dictation: boolean, transcribe?: (route: Route) => Promise<void>) {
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
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  await page.getByTestId('assistant-toggle').click();
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  return chats;
}

const ok = (text: string) => (route: Route) => route.fulfill({ json: { text } });

// The sound of the fake device: 1.5 s of a 440 Hz tone, then 2.5 s of silence, played in a loop by Chromium.
function soundFile(): string {
  const rate = 48000;
  const n = rate * 4;
  const buf = Buffer.alloc(44 + n * 2);
  buf.write('RIFF', 0); buf.writeUInt32LE(36 + n * 2, 4); buf.write('WAVEfmt ', 8);
  buf.writeUInt32LE(16, 16); buf.writeUInt16LE(1, 20); buf.writeUInt16LE(1, 22); buf.writeUInt32LE(rate, 24);
  buf.writeUInt32LE(rate * 2, 28); buf.writeUInt16LE(2, 32); buf.writeUInt16LE(16, 34); buf.write('data', 36); buf.writeUInt32LE(n * 2, 40);
  for (let i = 0; i < rate * 1.5; i++) buf.writeInt16LE(Math.round(Math.sin((2 * Math.PI * 440 * i) / rate) * 9000), 44 + i * 2);
  const file = join(mkdtempSync(join(tmpdir(), 'kc-hf-')), 'tone-silence.wav');
  writeFileSync(file, buf);
  return file;
}
test.use({
  launchOptions: { args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream', `--use-file-for-fake-audio-capture=${soundFile()}`] },
});

test.describe('hands-free dictation', () => {
  test.use({ permissions: ['microphone'] });

  test('without a transcription configured the menu has no hands-free box', async ({ page }) => {
    await setup(page, false);
    await page.locator('details.user summary').click();
    await expect(page.getByTestId('menu-handsfree')).toHaveCount(0);
  });

  test('the box is ticked by default, and an unticked box stays so after a reload', async ({ page }) => {
    await setup(page, true, ok('x'));
    await page.locator('details.user summary').click();
    const box = page.getByTestId('menu-handsfree');
    await expect(box).toBeChecked();
    await box.click();
    await expect(box).not.toBeChecked();
    await page.reload();
    await page.locator('details.user summary').click();
    await expect(page.getByTestId('menu-handsfree')).not.toBeChecked();
  });

  test('with the box unticked there is no hint, the recording does not stop by itself and nothing is sent', async ({ page }) => {
    await page.clock.install();
    const chats = await setup(page, true, ok('texte manuel'));
    await page.locator('details.user summary').click();
    await page.getByTestId('menu-handsfree').uncheck();
    await page.locator('details.user summary').click();
    const mic = page.getByTestId('assistant-mic');
    await mic.click();
    await expect(mic).toHaveAttribute('data-state', 'recording');
    await expect(page.getByTestId('assistant-mic-hint')).toHaveCount(0);
    await expect(page.getByTestId('assistant-mic-recording').locator('b')).toHaveText(/^0:0[5-9] /, { timeout: 20_000 });
    await expect(mic).toHaveAttribute('data-state', 'recording');
    await mic.click();
    await expect(page.getByTestId('assistant-input')).toHaveValue('texte manuel');
    await expect(page.getByTestId('assistant-mic-countdown')).toHaveCount(0);
    await page.clock.runFor(5000);
    await expect(page.getByTestId('assistant-input')).toHaveValue('texte manuel');
    expect(chats).toHaveLength(0);
  });

  // The delay is played on the clock of the page: it is installed before the page loads, paused once the transcription is asked,
  // and moved by the test. The stop at the silence follows the real audio of the fake device (hence the wide wait).
  const TEXT = 'quels topics ont du retard';

  /** One click on the microphone; the answer of the transcription is held until `release`, the clock is paused meanwhile. */
  async function dictate(page: Page, text = TEXT) {
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    const chats = await setup(page, true, async (route) => {
      await gate;
      await route.fulfill({ json: { text } });
    });
    const mic = page.getByTestId('assistant-mic');
    await mic.click();
    await expect(mic).toHaveAttribute('data-state', 'recording');
    await expect(mic).toHaveAttribute('data-state', 'transcribing', { timeout: 20_000 });
    await page.clock.pauseAt(new Date(Date.now() + 5000));
    return { chats, release, input: page.getByTestId('assistant-input'), countdown: page.getByTestId('assistant-mic-countdown') };
  }

  /** The dictation until the countdown is on screen. */
  async function counting(page: Page) {
    const d = await dictate(page);
    d.release();
    await expect(d.countdown).toContainText('3 s');
    await expect(d.input).toHaveValue(TEXT);
    expect(d.chats).toHaveLength(0);
    return d;
  }

  test.describe('the delay before the sending', () => {
    test.beforeEach(async ({ page }) => {
      await page.clock.install();
    });

    test('one click, the text shows with a countdown, and after the delay the question goes once', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await expect(page.getByTestId('assistant-mic')).toBeDisabled();
      await page.clock.runFor(1000);
      await expect(countdown).toContainText('2 s');
      await page.clock.runFor(2000);
      await expect(input).toHaveValue('');
      await expect.poll(() => chats.length).toBe(1);
      await expect(countdown).toHaveCount(0);
      await page.clock.runFor(5000);
      expect(chats).toHaveLength(1);
    });

    test('Escape keeps the text, says it is cancelled and puts the cursor in the field', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await page.keyboard.press('Escape');
      await expect(countdown).toHaveCount(0);
      await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'cancelled');
      await expect(input).toBeFocused();
      await page.clock.runFor(5000);
      await expect(input).toHaveValue(TEXT);
      expect(chats).toHaveLength(0);
    });

    test('the Fix button keeps the text and puts the cursor in the field', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await page.getByTestId('assistant-mic-fix').click();
      await expect(countdown).toHaveCount(0);
      await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'cancelled');
      await expect(input).toBeFocused();
      await page.clock.runFor(5000);
      await expect(input).toHaveValue(TEXT);
      expect(chats).toHaveLength(0);
    });

    test('a keystroke in the field cancels the sending', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await input.pressSequentially('!');
      await expect(countdown).toHaveCount(0);
      await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'cancelled');
      await page.clock.runFor(5000);
      await expect(input).toHaveValue(TEXT + '!');
      expect(chats).toHaveLength(0);
    });

    test('an arrow key in the field cancels the sending, though it writes nothing', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await input.press('ArrowLeft');
      await expect(countdown).toHaveCount(0);
      await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'cancelled');
      await page.clock.runFor(5000);
      await expect(input).toHaveValue(TEXT);
      expect(chats).toHaveLength(0);
    });

    test('a click in the field cancels the sending', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await input.click();
      await expect(countdown).toHaveCount(0);
      await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'cancelled');
      await page.clock.runFor(5000);
      await expect(input).toHaveValue(TEXT);
      expect(chats).toHaveLength(0);
    });

    test('Send during the delay sends at once, and only once', async ({ page }) => {
      const { chats, input, countdown } = await counting(page);
      await page.getByRole('button', { name: /^(Envoyer|Send)$/ }).click();
      await expect(input).toHaveValue('');
      await expect(countdown).toHaveCount(0);
      await expect.poll(() => chats.length).toBe(1);
      await page.clock.runFor(5000);
      expect(chats).toHaveLength(1);
    });

    test('an empty transcription starts no countdown and says silent', async ({ page }) => {
      await setup(page, true, ok(''));
      const mic = page.getByTestId('assistant-mic');
      await mic.click();
      await expect(page.getByTestId('assistant-mic-state')).toHaveAttribute('data-reason', 'silent', { timeout: 20_000 });
      await expect(page.getByTestId('assistant-mic-countdown')).toHaveCount(0);
    });

    test('a panel closed during the transcription gets the text but never the countdown nor the sending', async ({ page }) => {
      const { chats, release } = await dictate(page);
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
      release();
      // The text is waited for before the clock moves: a delay armed by the closed panel would then send it.
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-input')).toHaveValue(TEXT);
      await expect(page.getByTestId('assistant-mic-countdown')).toHaveCount(0);
      await page.clock.runFor(5000);
      await expect(page.getByTestId('assistant-input')).toHaveValue(TEXT);
      expect(chats).toHaveLength(0);
    });

    test('a panel closed then reopened during the transcription gets the text without countdown nor sending', async ({ page }) => {
      const { chats, release } = await dictate(page);
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-panel')).toBeVisible();
      release();
      await expect(page.getByTestId('assistant-input')).toHaveValue(TEXT);
      await expect(page.getByTestId('assistant-mic-countdown')).toHaveCount(0);
      await page.clock.runFor(5000);
      await expect(page.getByTestId('assistant-input')).toHaveValue(TEXT);
      expect(chats).toHaveLength(0);
    });

    test('a panel closed during the delay sends nothing and keeps the text', async ({ page }) => {
      const { chats } = await counting(page);
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
      await page.clock.runFor(5000);
      expect(chats).toHaveLength(0);
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-input')).toHaveValue(TEXT);
      await expect(page.getByTestId('assistant-mic-countdown')).toHaveCount(0);
    });
  });
});
