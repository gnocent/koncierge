// The recorder of the dictation: microphone -> 16 kHz mono WAV -> assistant/transcribe -> text.
// No interface here: the button of the assistant drives start() and stop(); in hands-free mode a SilenceWatch ends the recording.
import { sendBlob } from './api';
import { prefs } from './prefs.svelte';
import { SilenceWatch, TARGET_RATE, encodeWav, isSilent, resample, type DictationEnd } from './wav';

export type DictationState = 'idle' | 'recording' | 'transcribing' | 'error';
export type DictationError = 'denied' | 'insecure' | 'unreachable' | 'silent' | 'unsupported' | 'nomic';

/** A recording stops by itself after this many seconds. */
export const MAX_SECONDS = 60;
/** A hands-free dictation is sent this many seconds after its text is shown. */
export const SEND_DELAY_SECONDS = 3;

export const dictation = $state({
  state: 'idle' as DictationState,
  /** Seconds recorded so far. */
  elapsed: 0,
  /** Level of the last block, 0 to 1. */
  level: 0,
  error: null as DictationError | null,
  /** True from the click to the first sound: the permission is being asked, a second start is refused. */
  starting: false,
  /** Hands-free: enough sound was heard, the silence that ends the recording can now count. */
  heard: false,
  /** Hands-free: 0 to 1, progress of the silence that ends the recording. */
  quiet: 0,
  /** Hands-free: the recording is long and still no silence, the background noise is too loud. */
  noisy: false,
});

/** Receives the text of a transcription, whoever asked for it (the click, or the stop at MAX_SECONDS). */
let sink: ((text: string, ended: DictationEnd) => void) | null = null;
export function setDictationSink(fn: ((text: string, ended: DictationEnd) => void) | null) {
  sink = fn;
}
let aborted = false;

let ctx: AudioContext | null = null;
let stream: MediaStream | null = null;
let node: AudioWorkletNode | null = null;
let chunks: Float32Array[] = [];
let frames = 0;
let rate = 48000;
let autoStop: ((why: DictationEnd) => void) | null = null;
let watch: SilenceWatch | null = null;

function resetWatch() {
  watch = null;
  dictation.heard = false;
  dictation.quiet = 0;
  dictation.noisy = false;
}

function fail(e: DictationError) {
  dictation.state = 'error';
  dictation.error = e;
}

function release() {
  node?.disconnect();
  node = null;
  stream?.getTracks().forEach((tr) => tr.stop());
  stream = null;
  void ctx?.close();
  ctx = null;
}

/** Starts recording; call it from the gesture of the click (Safari wants the AudioContext created there). */
export async function start(opts: { handsFree?: boolean } = {}): Promise<void> {
  if (dictation.starting || dictation.state === 'recording' || dictation.state === 'transcribing') return;
  dictation.starting = true;
  aborted = false;
  try {
    await begin(opts);
  } finally {
    dictation.starting = false;
  }
}

async function begin(opts: { handsFree?: boolean }): Promise<void> {
  resetWatch();
  dictation.error = null;
  dictation.elapsed = 0;
  dictation.level = 0;
  if (!window.isSecureContext) return fail('insecure');
  if (!navigator.mediaDevices?.getUserMedia || typeof AudioContext === 'undefined' || !('audioWorklet' in AudioContext.prototype)) return fail('unsupported');
  try {
    ctx = new AudioContext();
    rate = ctx.sampleRate;
    watch = opts.handsFree ? new SilenceWatch(rate) : null;
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    if (aborted) { release(); return; }
    await ctx.audioWorklet.addModule('/dictation-worklet.js');
    if (aborted) { release(); return; }
    chunks = [];
    frames = 0;
    node = new AudioWorkletNode(ctx, 'dictation-processor', { numberOfOutputs: 0 });
    node.port.onmessage = (ev: MessageEvent<{ samples: Float32Array; level: number }>) => {
      chunks.push(ev.data.samples);
      frames += ev.data.samples.length;
      dictation.level = ev.data.level;
      dictation.elapsed = frames / rate;
      if (watch) {
        watch.push(ev.data.samples);
        dictation.heard = watch.heard;
        dictation.quiet = watch.quiet;
        dictation.noisy = watch.noisy;
        if (watch.done) autoStop?.('silence');
      }
      if (dictation.elapsed >= MAX_SECONDS) autoStop?.('cap');
    };
    ctx.createMediaStreamSource(stream).connect(node);
    dictation.state = 'recording';
    autoStop = (why) => void stop(why);
  } catch (e) {
    const name = e instanceof DOMException ? e.name : '';
    console.warn('dictation: start failed', e instanceof Error ? `${e.name}: ${e.message}` : e);
    release();
    if (aborted) return;
    fail(name === 'NotAllowedError' || name === 'SecurityError' ? 'denied' : name === 'NotFoundError' ? 'nomic' : 'unsupported');
  }
}

/** Stops recording and transcribes: returns the text, or '' when nothing came out (see dictation.error). */
export async function stop(ended: DictationEnd = 'click'): Promise<string> {
  if (dictation.state !== 'recording') return '';
  autoStop = null;
  release();
  resetWatch();
  dictation.state = 'transcribing';
  dictation.level = 0;
  const all = new Float32Array(frames);
  let o = 0;
  for (const c of chunks) { all.set(c, o); o += c.length; }
  chunks = [];
  const mono = resample(all, rate, TARGET_RATE);
  if (isSilent(mono, TARGET_RATE)) { fail('silent'); return ''; }
  try {
    const res = await sendBlob<{ text: string }>('/assistant/transcribe', encodeWav(mono, TARGET_RATE), 'audio/wav', { lang: prefs.lang });
    const text = (res.text ?? '').trim();
    if (!text) { fail('silent'); return ''; }
    dictation.state = 'idle';
    sink?.(text, ended);
    return text;
  } catch {
    fail('unreachable');
    return '';
  }
}

/** Gives up the recording without sending anything. */
export function cancel() {
  if (dictation.starting) aborted = true;
  autoStop = null;
  release();
  resetWatch();
  chunks = [];
  dictation.state = 'idle';
  dictation.error = null;
  dictation.level = 0;
}
