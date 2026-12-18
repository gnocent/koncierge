// Resampling, WAV encoding and silence detection of the dictation. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { encodeWav, isSilent, resample } from '../src/lib/wav.ts';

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
