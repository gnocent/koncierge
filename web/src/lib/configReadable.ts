// The readable form of a value of configuration. The server computes it once (`readable`: a kind, a value in
// milliseconds, bytes or percent, a code for a special value); here it is only written, in the language of the person.
import { tk, tn } from './i18n';
import { prefs } from './prefs.svelte';
import { bytes, num } from './format';
import type { Readable } from './api';
import { rawReadable } from './configRaw';

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** A duration in milliseconds, in the units a configuration is written in: 7 j, 2 j 12 h, 90 min, 500 ms. */
export function configDuration(ms: number): string {
  if (ms === 0) return '0 ms';
  const day = prefs.lang === 'fr' ? 'j' : 'd';
  const parts: string[] = [];
  let rest = Math.abs(ms);
  for (const [size, unit] of [
    [DAY, day],
    [HOUR, 'h'],
    [MIN, 'min'],
    [1000, 's'],
    [1, 'ms'],
  ] as const) {
    const n = Math.floor(rest / size);
    if (n > 0) parts.push(`${num(n)} ${unit}`);
    rest -= n * size;
    // Two units at most: « 2 j 12 h », not « 2 j 12 h 3 min 4 s ».
    if (parts.length === 2) break;
  }
  return parts.join(' ');
}

/** The keys whose limit is by partition and not for the whole topic. */
const PER_PARTITION = new Set(['retention.bytes', 'local.retention.bytes']);

/**
 * The readable value written: « 7 j », « 50 GiB par partition », « sans limite », « suppression, compactage ».
 * An empty string when the server gave none (the raw value alone is then shown).
 */
export function readableText(r: Readable | undefined, key = ''): string {
  if (!r) return '';
  if (r.code && r.kind !== 'enum' && r.kind !== 'list') return tk(`config.code.${r.code}`, {}, r.code);
  let text = '';
  switch (r.kind) {
    case 'duration':
      text = r.value === undefined ? '' : configDuration(r.value);
      break;
    case 'bytes':
      text = r.value === undefined ? '' : bytes(r.value);
      break;
    case 'ratio':
      text = r.value === undefined ? '' : `${num(r.value)} %`;
      break;
    case 'count':
      text = r.value === undefined ? '' : num(r.value);
      break;
    case 'bool':
      text = r.code ? tk(`config.code.${r.code}`, {}, r.code) : '';
      break;
    case 'enum':
      text = r.code ? tk(`config.enum.${r.code}`, {}, r.code) : '';
      break;
    case 'list':
      // The throttled replicas are a long list of « partition:broker » pairs: said by their number (« * » is all of them).
      if (key.endsWith('.throttled.replicas') && r.items?.length) {
        text = r.items.includes('*') ? tk('config.throttled.all') : tn('config.throttled', r.items.length);
        break;
      }
      text = (r.items ?? []).map((i) => tk(`config.enum.${i}`, {}, i)).join(', ');
      break;
    default:
      return '';
  }
  return text && PER_PARTITION.has(key) ? `${text} ${tk('config.perPartition')}` : text;
}

/** The readable form of a value typed and not sent yet (`configRaw.ts`), written; empty when the value says nothing more than itself. */
export const rawText = (key: string, raw: string, type = ''): string => readableText(rawReadable(key, raw, type), key);
