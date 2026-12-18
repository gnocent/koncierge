// Pure audio helpers of the dictation (no DOM): resampling, WAV PCM 16 bits encoding, silence detection.

export const TARGET_RATE = 16000;
/** Level (RMS, 0 to 1) above which a block counts as sound. */
export const SOUND_LEVEL = 0.01;
/** Seconds of sound below which a recording is taken for silence. */
export const MIN_SOUND_SECONDS = 0.5;

/** Resamples mono samples by linear interpolation. */
export function resample(input: Float32Array, from: number, to: number): Float32Array {
  if (from === to) return input;
  const n = Math.floor((input.length * to) / from);
  const out = new Float32Array(n);
  const ratio = from / to;
  for (let i = 0; i < n; i++) {
    const pos = i * ratio;
    const j = Math.floor(pos);
    const a = input[j] ?? 0;
    const b = input[Math.min(j + 1, input.length - 1)] ?? a;
    out[i] = a + (b - a) * (pos - j);
  }
  return out;
}

/** A WAV file: 44-byte RIFF header, then mono PCM 16 bits little-endian. */
export function encodeWav(samples: Float32Array, rate: number): Uint8Array {
  const bytes = 44 + 2 * samples.length;
  const buf = new ArrayBuffer(bytes);
  const v = new DataView(buf);
  const tag = (o: number, s: string) => { for (let i = 0; i < s.length; i++) v.setUint8(o + i, s.charCodeAt(i)); };
  tag(0, 'RIFF');
  v.setUint32(4, bytes - 8, true);
  tag(8, 'WAVE');
  tag(12, 'fmt ');
  v.setUint32(16, 16, true);
  v.setUint16(20, 1, true); // PCM
  v.setUint16(22, 1, true); // mono
  v.setUint32(24, rate, true);
  v.setUint32(28, rate * 2, true);
  v.setUint16(32, 2, true);
  v.setUint16(34, 16, true);
  tag(36, 'data');
  v.setUint32(40, 2 * samples.length, true);
  for (let i = 0; i < samples.length; i++) {
    const s = Math.max(-1, Math.min(1, samples[i]));
    v.setInt16(44 + 2 * i, s < 0 ? Math.round(s * 0x8000) : Math.round(s * 0x7fff), true);
  }
  return new Uint8Array(buf);
}

/** True when less than MIN_SOUND_SECONDS of the recording is above SOUND_LEVEL (measured by blocks of 20 ms). */
export function isSilent(samples: Float32Array, rate: number): boolean {
  const block = Math.max(1, Math.floor(rate / 50));
  let loud = 0;
  for (let i = 0; i < samples.length; i += block) {
    const end = Math.min(i + block, samples.length);
    let sum = 0;
    for (let k = i; k < end; k++) sum += samples[k] * samples[k];
    if (Math.sqrt(sum / (end - i)) >= SOUND_LEVEL) loud += end - i;
  }
  return loud / rate < MIN_SOUND_SECONDS;
}
