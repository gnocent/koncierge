import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { dites } from '../src/lib/aide/oreille';
import { morceaux } from '../src/lib/aide/phrases';

// The voice of the browser (0.60 e8). `speechSynthesis` is simulated: a sentence starts after 20 ms and ends after 150 ms; what is
// said is kept in window.__dit. The voices come late (`voiceschanged`), as in a real browser.
const PATH = '/c/demo/flow?view=path';
const bubble = (page: Page) => page.getByTestId('aide-bulle');

type Mode = 'local' | 'online' | 'mute';

async function simulate(page: Page, mode: Mode, on = true, ms = 150) {
  await page.addInitScript(
    ([m, voix, longueur]) => {
      if (voix) localStorage.setItem('koncierge.voix', '1');
      const dit: string[] = [];
      const w = window as unknown as { __cancels: number };
      w.__cancels = 0;
      (window as unknown as { __dit: string[] }).__dit = dit;
      const timers: number[] = [];
      let current: { onend?: () => void } | null = null;
      const listeners: (() => void)[] = [];
      const all = [{ name: 'Local', localService: m === 'local', lang: 'fr-FR' }];
      let voices: unknown[] = [];
      setTimeout(() => {
        voices = m === 'mute' ? all.map((v) => ({ ...v, localService: true })) : all;
        listeners.forEach((f) => f());
      }, 150);
      (window as unknown as { SpeechSynthesisUtterance: unknown }).SpeechSynthesisUtterance = class {
        text: string;
        voice: unknown = null;
        lang = '';
        onstart?: () => void;
        onend?: () => void;
        onerror?: () => void;
        constructor(text: string) {
          this.text = text;
        }
      };
      Object.defineProperty(window, 'speechSynthesis', {
        value: {
          getVoices: () => voices,
          addEventListener: (_: string, f: () => void) => listeners.push(f),
          speak(u: { text: string; onstart?: () => void; onend?: () => void }) {
            if (m === 'mute') return;
            dit.push(u.text);
            current = u;
            timers.push(window.setTimeout(() => u.onstart?.(), 20), window.setTimeout(() => u.onend?.(), longueur));
          },
          cancel() {
            w.__cancels++;
            timers.splice(0).forEach(clearTimeout);
            const c = current;
            current = null;
            c?.onend?.(); // a cancelled sentence ends too, late: the token of the reading must make it harmless
          },
        },
      });
    },
    [mode, on, ms] as [Mode, boolean, number],
  );
}

const dit = (page: Page) => page.evaluate(() => (window as unknown as { __dit: string[] }).__dit);

async function open(page: Page, hl = 'resume') {
  await page.setViewportSize({ width: 1440, height: 900 });
  await login(page);
  await page.goto(`${PATH}&hl=${hl}`);
  await expect(bubble(page)).toBeVisible({ timeout: 30_000 });
}

test('an installed voice: the step is read sentence by sentence, the line read is lit, then the next step comes alone', async ({ page }) => {
  await simulate(page, 'local');
  await open(page);
  await expect(page.getByTestId('aide-voix')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThanOrEqual(3);
  const first = await dit(page);
  // The title is a sentence for the ear: it is given its full stop.
  expect(first[0]).toBe(`${await page.getByTestId('aide-titre').innerText()}.`);
  await expect(page.getByTestId('voix-barre')).toBeVisible();
  // After the last sentence of the step and 700 ms, the next zone is explained and read.
  await expect(bubble(page)).not.toHaveAttribute('data-ancre', 'resume', { timeout: 10_000 });
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThan(first.length);
});

test('Previous and Next cut the reading and start it again on the new step', async ({ page }) => {
  await simulate(page, 'local');
  await open(page);
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThanOrEqual(1);
  await page.getByTestId('aide-suivant').click();
  const titre = `${await page.getByTestId('aide-titre').innerText()}.`; // said with its full stop
  await expect.poll(async () => (await dit(page)).includes(titre)).toBe(true);
});

test('Pause keeps the sentence, Resume reads it again; Stop and Escape silence the voice, a second Escape closes', async ({ page }) => {
  await simulate(page, 'local');
  await open(page);
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThanOrEqual(1);
  await page.getByTestId('voix-pause').click();
  await expect(page.getByTestId('voix-pause')).toHaveText(/Reprendre|Resume/);
  const n = (await dit(page)).length;
  await page.waitForTimeout(400);
  expect((await dit(page)).length).toBe(n);
  await page.getByTestId('voix-pause').click();
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThan(n);
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  await expect(bubble(page)).toBeVisible();
  const m = (await dit(page)).length;
  await page.waitForTimeout(1200);
  expect((await dit(page)).length).toBe(m);
  expect(await page.evaluate(() => localStorage.getItem('koncierge.voix'))).toBe('1');
  await page.keyboard.press('Escape');
  await expect(bubble(page)).toHaveCount(0);
});

test('the speaker and the box of the menu are the same setting', async ({ page }) => {
  await simulate(page, 'local', false);
  await open(page);
  const speaker = page.getByTestId('aide-voix');
  await expect(speaker).toHaveAttribute('aria-pressed', 'false');
  await expect.poll(async () => (await dit(page)).length).toBe(0);
  await speaker.click();
  await expect(speaker).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThanOrEqual(1);
  expect(await page.evaluate(() => localStorage.getItem('koncierge.voix'))).toBe('1');
  await page.keyboard.press('Escape');
  await page.keyboard.press('Escape');
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-voix')).toBeChecked();
  await page.getByTestId('menu-voix').uncheck();
  expect(await page.evaluate(() => localStorage.getItem('koncierge.voix'))).toBe('0');
});

test('no installed voice, or only an online one: no setting is offered', async ({ page }) => {
  await simulate(page, 'online');
  await open(page);
  await page.waitForTimeout(400);
  await expect(page.getByTestId('aide-voix')).toHaveCount(0);
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  // The veil lets no click through: the explanation is closed first.
  await page.keyboard.press('Escape');
  await expect(bubble(page)).toHaveCount(0);
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-voix')).toHaveCount(0);
  expect(await dit(page)).toEqual([]);
});

test('a sentence that does not start in 3 s is given up, without a message', async ({ page }) => {
  await simulate(page, 'mute');
  await open(page);
  await expect(page.getByTestId('voix-barre')).toBeVisible();
  await expect(page.getByTestId('voix-barre')).toHaveCount(0, { timeout: 6_000 });
  await expect(bubble(page)).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('under 800 px the bar is absent and the speaker is enough', async ({ page }) => {
  await simulate(page, 'local');
  await open(page);
  await page.setViewportSize({ width: 390, height: 900 });
  await expect(page.getByTestId('aide-voix')).toBeVisible();
  await expect(page.getByTestId('voix-barre')).toBeHidden();
});

test('the assistant: its speaker is there with no message, and an answer is read without Markdown once finished', async ({ page }) => {
  await simulate(page, 'local');
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  await page.getByTestId('assistant-toggle').click();
  await expect(page.getByTestId('assistant-voix')).toBeVisible();
  await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo ?');
  await page.getByTestId('assistant-input').press('Enter');
  await expect(page.getByTestId('assistant-assistant').first()).toBeVisible({ timeout: 30_000 });
  await expect.poll(async () => (await dit(page)).length).toBeGreaterThanOrEqual(1);
  const said = await dit(page);
  expect(said.length).toBeLessThanOrEqual(5);
  expect(said.join(' ')).not.toMatch(/[*#`|]|\[\[/);
});

// The voice of the server (0.60 e11): the session says `speech`, the route /assistant/speech is answered by the test (a short silent
// WAV, which Chromium plays whatever the type says), or fails.
function silence(): Buffer {
  const n = 1600; // 0.1 s at 8 kHz, 8 bits
  const b = Buffer.alloc(44 + n, 128);
  b.write('RIFF', 0);
  b.writeUInt32LE(36 + n, 4);
  b.write('WAVEfmt ', 8);
  b.writeUInt32LE(16, 16);
  b.writeUInt16LE(1, 20);
  b.writeUInt16LE(1, 22);
  b.writeUInt32LE(8000, 24);
  b.writeUInt32LE(8000, 28);
  b.writeUInt16LE(1, 32);
  b.writeUInt16LE(8, 34);
  b.write('data', 36);
  b.writeUInt32LE(n, 40);
  return b;
}

async function serverVoice(page: Page, ok: boolean) {
  const asked: string[] = [];
  await page.route('**/api/v1/session', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.assistant = { panel: false, mcp: false, ...body.assistant, speech: true };
    await route.fulfill({ response: r, json: body });
  });
  await page.route('**/api/v1/assistant/speech', (route) => {
    asked.push(JSON.parse(route.request().postData() ?? '{}').text);
    return ok ? route.fulfill({ status: 200, contentType: 'audio/wav', body: silence() }) : route.fulfill({ status: 502, json: { error: { code: 'speech_failed', message: 'x' } } });
  });
  return asked;
}

test('the voice of the server is taken when there is one, even with no voice in the browser: one call a sentence, the next asked as soon as the one before is there', async ({ page }) => {
  await simulate(page, 'online'); // no installed voice
  const asked = await serverVoice(page, true);
  await open(page);
  await expect(page.getByTestId('aide-voix')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => asked.length).toBeGreaterThanOrEqual(2);
  expect(asked[0]).toBe(`${await page.getByTestId('aide-titre').innerText()}.`); // the title with its full stop
  expect(await dit(page)).toEqual([]); // the browser said nothing
  await expect(page.getByTestId('voix-barre')).toBeVisible();
  // The sound ends, the next sentences follow, then the next step comes alone.
  await expect(bubble(page)).not.toHaveAttribute('data-ancre', 'resume', { timeout: 15_000 });
});

test('the server does not answer: the voice of the browser never takes over, one line says it once, the next step tries again', async ({ page }) => {
  await simulate(page, 'local');
  const asked = await serverVoice(page, false);
  await open(page);
  await expect(page.getByTestId('voix-echec')).toHaveCount(1);
  expect(asked.length).toBeGreaterThanOrEqual(2); // asked, then once more after a short wait
  expect(await dit(page)).toEqual([]);
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  await page.waitForTimeout(1500);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume'); // it does not go on by itself
  const n = asked.length;
  await page.getByTestId('aide-suivant').click();
  await expect.poll(() => asked.length).toBeGreaterThan(n);
  await expect(page.getByTestId('voix-echec')).toHaveCount(1);
  expect(await dit(page)).toEqual([]);
});

test('the server does not answer and the browser has no voice: silence, the explanation stays', async ({ page }) => {
  await simulate(page, 'online');
  await serverVoice(page, false);
  await open(page);
  await expect(page.getByTestId('voix-echec')).toHaveCount(1);
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  await expect(bubble(page)).toBeVisible();
  expect(await dit(page)).toEqual([]);
});

// The sound is driven by the test: `play()` only keeps the element, a sound ends when the test says so (an `ended` event), and the
// clock is the test's. The server answers each text with the valid WAV followed by `rank` null bytes (rank = order of the first ask
// of that text), so the size of the sound that plays says which text plays. No wait on the clock of the machine.
async function driven(page: Page) {
  await page.clock.install({ time: new Date('2026-01-01T00:00:00Z') });
  await page.addInitScript(() => {
    const w = window as unknown as { __sons: HTMLMediaElement[]; __joues: number[]; __tailles: Record<string, number> };
    w.__sons = [];
    w.__joues = [];
    w.__tailles = {};
    const make = URL.createObjectURL.bind(URL);
    URL.createObjectURL = (o: Blob | MediaSource) => {
      const u = make(o);
      w.__tailles[u] = (o as Blob).size;
      return u;
    };
    HTMLMediaElement.prototype.play = function (this: HTMLMediaElement) {
      w.__sons.push(this);
      w.__joues.push(w.__tailles[this.src]);
      return Promise.resolve();
    };
  });
  await serverVoice(page, true);
  const ranks = new Map<string, number>();
  await page.route('**/api/v1/assistant/speech', (route) => {
    const text: string = JSON.parse(route.request().postData() ?? '{}').text;
    if (!ranks.has(text)) ranks.set(text, ranks.size + 1);
    return route.fulfill({ status: 200, contentType: 'audio/wav', body: Buffer.concat([silence(), Buffer.alloc(ranks.get(text) as number)]) });
  });
  return { ranks };
}

const played = (page: Page) => page.evaluate(() => (window as unknown as { __joues: number[] }).__joues);
/** The text that plays: the rank is the size of the sound without the WAV. */
const textOf = (ranks: Map<string, number>, size: number) => [...ranks].find(([, r]) => r === size - silence().length)?.[0];
const endLast = (page: Page) => page.evaluate(() => (window as unknown as { __sons: HTMLMediaElement[] }).__sons.at(-1)?.dispatchEvent(new Event('ended')));

// The displayed sentences of the step (title, what, look at, then), as the voice receives them, and the index of the one that is lit.
const shown = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll('[data-testid="aide-bulle"] h2, [data-testid="aide-bulle"] ul > li')].map((el) => {
      const c = (el.tagName === 'LI' ? (el.querySelector(':scope > span') as HTMLElement) : (el as HTMLElement)).cloneNode(true) as HTMLElement;
      c.querySelectorAll('.sr').forEach((x) => x.remove());
      return (c.textContent ?? '').replace(/[«»“”]/g, '').replace(/\s+/g, ' ').trim();
    }),
  );
const lit = (page: Page) =>
  page.evaluate(() => {
    const all = [...document.querySelectorAll('[data-testid="aide-bulle"] h2, [data-testid="aide-bulle"] ul > li')];
    const l = all.filter((el) => el.classList.contains('lue'));
    return l.length === 1 ? all.indexOf(l[0]) : -1;
  });

test('the server: the line lit is the one of the displayed sentence, even when it gives two texts', async ({ page }) => {
  await simulate(page, 'online');
  const { ranks } = await driven(page);
  await open(page, 'colonne');
  await page.clock.pauseAt(new Date('2026-01-01T00:10:00Z'));
  const lang = (await page.evaluate(() => document.documentElement.lang)).startsWith('en') ? 'en' : 'fr';
  const phrases = await shown(page);
  const attendus = morceaux(phrases.flatMap((p, ligne) => dites(p, lang).map((texte) => ({ ligne, texte }))), lang);
  expect(attendus.length).toBeGreaterThan(phrases.length); // one sentence gives two texts: « Que faire ? » : par où commencer.
  for (let i = 0; i < attendus.length; i++) {
    await expect.poll(async () => (await played(page)).length).toBe(i + 1);
    expect(textOf(ranks, (await played(page))[i])).toBe(attendus[i].texte);
    expect(await lit(page)).toBe(attendus[i].ligne);
    if (i < attendus.length - 1) {
      await endLast(page);
      await page.clock.runFor(400); // the silence after the sound
    }
  }
  expect(new Set(attendus.map((a) => a.ligne)).size).toBeLessThan(attendus.length);
});

test('the server: Pause in the silence after a sound, then Resume, plays the next text and not the one before', async ({ page }) => {
  await simulate(page, 'online');
  const { ranks } = await driven(page);
  await open(page, 'colonne');
  await page.clock.pauseAt(new Date('2026-01-01T00:10:00Z'));
  await expect.poll(async () => (await played(page)).length).toBe(1);
  const premier = (await played(page))[0];
  await endLast(page); // the silence starts, the clock does not move
  await page.getByTestId('voix-pause').click();
  await expect(page.getByTestId('voix-pause')).toHaveText(/Reprendre|Resume/);
  await page.clock.runFor(1000);
  expect((await played(page)).length).toBe(1); // nothing new during the pause
  await page.getByTestId('voix-pause').click();
  await expect.poll(async () => (await played(page)).length).toBe(2);
  await page.clock.runFor(1000);
  const jouees = await played(page);
  expect(jouees.length).toBe(2); // one new sound only
  expect(jouees[1]).not.toBe(premier);
  expect([...ranks.values()].sort((a, b) => a - b).slice(0, 2)).toEqual([1, 2]);
  expect(jouees[1] - silence().length).toBe(2); // the second text asked, not the first
});

test('Escape cuts the sound of the server', async ({ page }) => {
  await simulate(page, 'online');
  const asked = await serverVoice(page, true);
  await open(page);
  await expect.poll(() => asked.length).toBeGreaterThanOrEqual(1);
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  const n = asked.length;
  await page.waitForTimeout(1000);
  expect(asked.length).toBe(n);
});

test('paused while the server fails: the reading stops, nothing is said by the browser', async ({ page }) => {
  await simulate(page, 'local');
  await page.route('**/api/v1/session', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.assistant = { panel: false, mcp: false, ...body.assistant, speech: true };
    await route.fulfill({ response: r, json: body });
  });
  await page.route('**/api/v1/assistant/speech', async (route) => {
    await new Promise((r) => setTimeout(r, 800)); // the failure comes after the pause
    await route.fulfill({ status: 502, json: { error: { code: 'speech_failed', message: 'x' } } });
  });
  await open(page);
  await expect(page.getByTestId('voix-barre')).toBeVisible();
  await page.getByTestId('voix-pause').click();
  await expect(page.getByTestId('voix-echec')).toHaveCount(1, { timeout: 10_000 });
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  expect(await dit(page)).toEqual([]);
  await expect(bubble(page)).toBeVisible();
});

test('the assistant: Escape silences the answer and leaves the panel, « new conversation » empties it', async ({ page }) => {
  // A sentence of one minute: still speaking when Escape comes, however slow the machine. Once it is silent, Escape closes the panel.
  await simulate(page, 'local', true, 60_000);
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo ?');
  await page.getByTestId('assistant-input').press('Enter');
  await expect.poll(async () => (await dit(page)).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
  await page.keyboard.press('Escape');
  const n = (await dit(page)).length;
  await page.waitForTimeout(600);
  expect((await dit(page)).length).toBe(n);
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  await page.getByTestId('assistant-new').click();
  await expect(page.getByTestId('assistant-assistant')).toHaveCount(0);
});

test('the assistant: Escape pressed while the screen of the answer arrives silences the voice, the panel does not fold', async ({ page }) => {
  await simulate(page, 'local', true, 60_000);
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  // The screen that the answer opens is held: the detail of its topic shows up right after the key, as after a click on an object.
  let free = () => {};
  const held = new Promise<void>((r) => (free = r));
  await page.route('**/api/v1/clusters/demo/**', async (route) => {
    if (route.request().url().includes('clickstream')) await held;
    await route.continue();
  });
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo ?');
  await page.getByTestId('assistant-input').press('Enter');
  await expect.poll(async () => (await dit(page)).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
  await expect(page).toHaveURL(/\/c\/demo\/t\/clickstream/);
  await page.keyboard.press('Escape');
  free();
  await expect(page.getByRole('heading', { level: 1, name: 'clickstream' })).toBeVisible();
  await page.waitForTimeout(1500); // the detail has shown up: nothing folds the panel any more
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
});

// 0.60 k7: each way to stop the reading of an answer is proved while the voice speaks (a slow voice: a sentence lasts 3 s, the answer
// has several). Proof: the browser's cancel is called, and no further sentence starts after.
const SLOW = 3000;
const cancels = (page: Page) => page.evaluate(() => (window as unknown as { __cancels: number }).__cancels);

async function answerSpoken(page: Page) {
  await simulate(page, 'local', true, SLOW);
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo, dis-le lentement ?');
  await page.getByTestId('assistant-input').press('Enter');
  await expect.poll(async () => (await dit(page)).length, { timeout: 30_000 }).toBe(1);
  return { n: await cancels(page) };
}

async function silent(page: Page, before: number) {
  await expect.poll(() => cancels(page)).toBeGreaterThan(before);
  const n = (await dit(page)).length;
  await page.waitForTimeout(SLOW + 1000);
  expect((await dit(page)).length).toBe(n);
}

test('0.60 k7: Escape stops the reading of a long answer while it speaks', async ({ page }) => {
  const { n } = await answerSpoken(page);
  await page.keyboard.press('Escape');
  await silent(page, n);
});

test('0.60 k7: « New conversation » stops the reading of a long answer while it speaks', async ({ page }) => {
  const { n } = await answerSpoken(page);
  await page.getByTestId('assistant-new').click();
  await silent(page, n);
});

test('0.60 k7: the end of the session stops the reading of a long answer while it speaks', async ({ page }) => {
  const { n } = await answerSpoken(page);
  await page.locator('header details.user > summary').click();
  await page.getByRole('button', { name: /Se déconnecter|Sign out/ }).click();
  await silent(page, n);
});

test('0.60 k7: under 800 px the voice bar is hidden: Tab turns on the buttons that are shown', async ({ page }) => {
  await simulate(page, 'local');
  await page.setViewportSize({ width: 390, height: 900 });
  await login(page);
  await page.goto(`${PATH}&hl=resume`);
  await expect(bubble(page)).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('aide-voix')).toHaveAttribute('aria-pressed', 'true');
  for (let i = 0; i < 14; i++) {
    await page.keyboard.press('Tab');
    expect(await page.evaluate(() => !!document.activeElement?.closest('[data-testid="aide-bulle"]'))).toBe(true);
  }
  for (let i = 0; i < 14; i++) {
    await page.keyboard.press('Shift+Tab');
    expect(await page.evaluate(() => !!document.activeElement?.closest('[data-testid="aide-bulle"]'))).toBe(true);
  }
});

// 0.60: the voice begins soon. The server holds the sounds until the test lets them go (`release`).
async function held(page: Page) {
  const asked: string[] = [];
  const waiting: (() => void)[] = [];
  let free = 0;
  await page.route('**/api/v1/session', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.assistant = { panel: false, mcp: false, ...body.assistant, speech: true };
    await route.fulfill({ response: r, json: body });
  });
  await page.route('**/api/v1/assistant/speech', async (route) => {
    asked.push(JSON.parse(route.request().postData() ?? '{}').text);
    if (free > 0) free--;
    else await new Promise<void>((ok) => waiting.push(ok));
    await route.fulfill({ status: 200, contentType: 'audio/wav', body: silence() });
  });
  return {
    asked,
    /** Lets go the sounds held, then the next ones: `n` in all (every one by default). */
    release: (n = Infinity) => {
      const now = waiting.splice(0, n);
      free = n - now.length;
      now.forEach((ok) => ok());
    },
  };
}

test('0.60: the second sound is asked once the first is there, not together', async ({ page }) => {
  await simulate(page, 'online');
  const s = await held(page);
  await open(page, 'colonne');
  await expect.poll(() => s.asked.length).toBe(1);
  await page.waitForTimeout(600); // the first is still held: nothing else leaves
  expect(s.asked.length).toBe(1);
  s.release();
  await expect.poll(() => s.asked.length).toBeGreaterThanOrEqual(2);
});

test('0.60: « The voice is coming… » shows while the server has not answered, and goes when the sound starts', async ({ page }) => {
  await simulate(page, 'online');
  const s = await held(page);
  await open(page, 'colonne');
  await expect(page.getByTestId('voix-barre').locator('.etat')).toHaveText(/La voix arrive…|The voice is coming…/);
  s.release();
  await expect(page.getByTestId('voix-barre').locator('.etat')).toHaveText(/Lecture|Reading/);
});

test('0.60: Next keeps the sound that is being computed for the step it opens', async ({ page }) => {
  await simulate(page, 'online');
  const s = await held(page);
  await open(page); // the first zone: a second one follows it
  const lang = (await page.evaluate(() => document.documentElement.lang)).startsWith('en') ? 'en' : 'fr';
  const n = morceaux((await shown(page)).flatMap((p, ligne) => dites(p, lang).map((texte) => ({ ligne, texte }))), lang).length;
  s.release(n); // the sounds of this step come, the first of the next step is held
  await expect.poll(() => s.asked.length).toBe(n + 1);
  await page.getByTestId('aide-suivant').click();
  await expect(bubble(page)).not.toHaveAttribute('data-ancre', 'resume');
  s.release();
  await expect.poll(() => s.asked.length).toBeGreaterThan(n + 1);
  expect(s.asked.filter((x) => x === s.asked[n])).toHaveLength(1); // not asked again
});

test('0.60: the breath between two steps is still a reading: the bar stays, Escape silences and the explanation stays', async ({ page }) => {
  await simulate(page, 'online');
  await driven(page);
  await open(page);
  await page.clock.pauseAt(new Date('2026-01-01T00:10:00Z'));
  const lang = (await page.evaluate(() => document.documentElement.lang)).startsWith('en') ? 'en' : 'fr';
  const n = morceaux((await shown(page)).flatMap((p, ligne) => dites(p, lang).map((texte) => ({ ligne, texte }))), lang).length;
  for (let i = 0; i < n; i++) {
    await expect.poll(async () => (await played(page)).length).toBe(i + 1);
    await endLast(page);
    await page.clock.runFor(400); // the silence after the sound; the breath has begun after the last one
  }
  await expect(page.getByTestId('voix-barre')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('voix-barre')).toHaveCount(0);
  await page.clock.runFor(2000);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume'); // it does not go on by itself
});

test('0.60: the first sentence of an answer being written is asked before the answer is finished', async ({ page }) => {
  await simulate(page, 'online');
  await page.addInitScript(() => {
    const w = window as unknown as { __flux: { send: (o: unknown) => void } };
    const real = window.fetch.bind(window);
    window.fetch = (input: RequestInfo | URL, init?: RequestInit) => {
      if (!String(input).includes('/assistant/chat')) return real(input, init);
      const enc = new TextEncoder();
      const corps = new ReadableStream({ start: (c) => void (w.__flux = { send: (o) => c.enqueue(enc.encode(`${JSON.stringify(o)}\n`)) }) });
      return Promise.resolve(new Response(corps, { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } }));
    };
  });
  const asked = await serverVoice(page, true);
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto('/c/demo/journal');
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo ?');
  await page.getByTestId('assistant-input').press('Enter');
  await page.waitForFunction(() => !!(window as unknown as { __flux?: unknown }).__flux);
  const flux = (o: unknown) => page.evaluate((x) => (window as unknown as { __flux: { send: (o: unknown) => void } }).__flux.send(x), o);
  await flux({ type: 'text', text: 'Le plus gros topic est orders. ' });
  await page.waitForTimeout(500);
  expect(asked.length).toBe(0); // the first sentence may still grow
  await flux({ type: 'text', text: 'Il pèse beaucoup' });
  await expect.poll(() => asked).toContain('Le plus gros topic est orders.');
  await expect(page.getByTestId('assistant-live')).toBeVisible(); // the answer is not finished
});
