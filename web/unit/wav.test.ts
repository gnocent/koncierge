// Resampling, WAV encoding and silence detection of the dictation. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { SilenceWatch, autoSends, encodeWav, isSilent, resample } from '../src/lib/wav.ts';

const tone = (n: number, rate: number, amp: number) => Float32Array.from({ length: n }, (_, i) => amp * Math.sin((2 * Math.PI * 440 * i) / rate));

test('the WAV header is exact', () => {
  const wav = encodeWav(new Float32Array(10), 16000);
  const v = new DataView(wav.buffer);
  const tag = (o: number) => String.fromCharCode(...wav.slice(o, o + 4));
  assert.equal(tag(0), 'RIFF');
  assert.equal(tag(8), 'WAVE');
  assert.equal(tag(12), 'fmt ');
  assert.equal(tag(36), 'data');
  assert.equal(v.getUint32(4, true), 44 + 20 - 8);
  assert.equal(v.getUint16(20, true), 1);
  assert.equal(v.getUint16(22, true), 1);
  assert.equal(v.getUint32(24, true), 16000);
  assert.equal(v.getUint32(28, true), 32000);
  assert.equal(v.getUint16(34, true), 16);
  assert.equal(v.getUint32(40, true), 20);
});

test('60 seconds at 16 kHz make 1 920 044 bytes', () => {
  assert.equal(encodeWav(new Float32Array(60 * 16000), 16000).length, 1_920_044);
});

test('samples are clamped and scaled to 16 bits', () => {
  const wav = encodeWav(Float32Array.from([1, -1, 2, 0]), 16000);
  const v = new DataView(wav.buffer);
  assert.deepEqual([0, 1, 2, 3].map((i) => v.getInt16(44 + 2 * i, true)), [32767, -32768, 32767, 0]);
});

test('48 kHz resampled to 16 kHz has a third of the samples', () => {
  assert.equal(resample(tone(48000, 48000, 0.5), 48000, 16000).length, 16000);
  assert.equal(resample(tone(480, 48000, 0.5), 48000, 16000).length, 160);
});

test('same rate returns the input as it is', () => {
  const a = new Float32Array(5);
  assert.equal(resample(a, 16000, 16000), a);
});

test('silence is detected, speech is not', () => {
  assert.equal(isSilent(new Float32Array(16000 * 3), 16000), true);
  assert.equal(isSilent(tone(16000 * 3, 16000, 0.002), 16000), true);
  assert.equal(isSilent(tone(16000 * 3, 16000, 0.3), 16000), false);
  const brief = new Float32Array(16000 * 3);
  brief.set(tone(16000 / 10, 16000, 0.3), 1000);
  assert.equal(isSilent(brief, 16000), true);
  const spoken = new Float32Array(16000 * 3);
  spoken.set(tone(16000, 16000, 0.3), 1000);
  assert.equal(isSilent(spoken, 16000), false);
});

// Feeds a watch with blocks of 128 samples, as the worklet does: `sec` seconds of tone or of silence.
const feed = (w: SilenceWatch, rate: number, sec: number, amp: number) => {
  const all = amp > 0 ? tone(Math.round(sec * rate), rate, amp) : new Float32Array(Math.round(sec * rate));
  for (let i = 0; i < all.length; i += 128) w.push(all.subarray(i, i + 128));
};

for (const rate of [48000, 44100]) {
  test(`silence watch at ${rate} Hz: silence alone is never heard`, () => {
    const w = new SilenceWatch(rate);
    feed(w, rate, 3, 0);
    assert.equal(w.heard, false);
    assert.equal(w.done, false);
    assert.equal(w.quiet, 0);
  });

  test(`silence watch at ${rate} Hz: less than 0.5 s of sound is not heard`, () => {
    const w = new SilenceWatch(rate);
    feed(w, rate, 0.4, 0.3);
    feed(w, rate, 2, 0);
    assert.equal(w.heard, false);
    assert.equal(w.done, false);
  });

  test(`silence watch at ${rate} Hz: the sound is cumulated`, () => {
    const w = new SilenceWatch(rate);
    feed(w, rate, 0.3, 0.3);
    feed(w, rate, 0.5, 0);
    feed(w, rate, 0.3, 0.3);
    assert.equal(w.heard, true);
    feed(w, rate, 0.9, 0);
    assert.equal(w.done, false);
    feed(w, rate, 0.2, 0);
    assert.equal(w.done, true);
  });

  test(`silence watch at ${rate} Hz: quiet rises to 1 then done`, () => {
    const w = new SilenceWatch(rate);
    feed(w, rate, 0.6, 0.3);
    feed(w, rate, 0.9, 0);
    assert.equal(w.done, false);
    assert.ok(Math.abs(w.quiet - 0.9) < 0.05, `quiet ${w.quiet}`);
    feed(w, rate, 0.2, 0);
    assert.equal(w.done, true);
    assert.equal(w.quiet, 1);
  });

  test(`silence watch at ${rate} Hz: speech resumes, quiet restarts, done stays`, () => {
    const w = new SilenceWatch(rate);
    feed(w, rate, 0.6, 0.3);
    feed(w, rate, 0.5, 0);
    assert.ok(w.quiet > 0.4);
    feed(w, rate, 0.2, 0.3);
    assert.equal(w.quiet, 0);
    assert.equal(w.done, false);
    feed(w, rate, 1.1, 0);
    assert.equal(w.done, true);
    feed(w, rate, 0.5, 0.3);
    assert.equal(w.done, true);
  });

  test(`silence watch at ${rate} Hz: noise is said at 20 s`, () => {
    const w = new SilenceWatch(rate);
    feed(w, rate, 19, 0.3);
    assert.equal(w.noisy, false);
    feed(w, rate, 1, 0.3);
    assert.equal(w.noisy, true);
    feed(w, rate, 1, 0.3);
    assert.equal(w.noisy, true);
    assert.equal(w.done, false);
    const s = new SilenceWatch(rate);
    feed(s, rate, 21, 0);
    assert.equal(s.noisy, false);
  });

  test(`silence watch at ${rate} Hz: a long sentence with its short pauses is not a noise`, () => {
    const w = new SilenceWatch(rate);
    for (let i = 0; i < 50; i++) {
      feed(w, rate, 0.4, 0.3);
      feed(w, rate, 0.1, 0);
    }
    assert.equal(w.heard, true);
    assert.equal(w.noisy, false);
    assert.equal(w.done, false);
  });
}

test('autoSends: after the silence or the click only, with a text, in hands-free', () => {
  assert.equal(autoSends('silence', 'x', true), true);
  assert.equal(autoSends('click', 'x', true), true);
  assert.equal(autoSends('cap', 'x', true), false);
  assert.equal(autoSends('silence', '', true), false);
  assert.equal(autoSends('silence', '  \n', true), false);
  assert.equal(autoSends('silence', 'x', false), false);
});
