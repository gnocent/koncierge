// The gesture of messages written by hand (the mode Produire of the screen Messages): the bounds the server holds, what a
// message of the form weighs, and what the form can say of a message before any preview. The server decides in the end.
import type { ActionBody, ActionResult, ProducedMessage, ProducedOutcome, ProducedSchema } from './api';
import { parsePairs } from './actions';

/** A gesture writes 1 to 100 messages and 1 MiB of encoded bytes (keys, values and headers) at most. */
export const MAX_MESSAGES = 100;
export const MAX_BYTES = 1_048_576;

/** How a side of a message is written: its text as it is, JSON checked for its syntax, or encoded by a schema of the registry. */
export type Format = 'text' | 'json' | 'avro' | 'jsonschema' | 'protobuf';

/** One message of the form: what is typed, and whether its card is open. */
export interface Draft {
  id: number;
  key: string;
  value: string;
  /** `name=value`, one per line. */
  headers: string;
  open: boolean;
}

/** What a side of the gesture says: its format, and the schema once its choice is whole. */
export interface Side {
  format: Format;
  schema: ProducedSchema | null;
}

const encoder = new TextEncoder();
export const utf8 = (text: string) => encoder.encode(text).length;

/** What a message weighs as typed: key, value and headers, names and values, in UTF-8. The server counts the encoded bytes. */
export function typedBytes(d: Draft): number {
  const pairs = parsePairs(d.headers) ?? {};
  return utf8(d.key) + utf8(d.value) + Object.entries(pairs).reduce((n, [k, v]) => n + utf8(k) + utf8(v), 0);
}

/** Why a text is not JSON, in the words of the engine; null when it is. */
export function jsonError(text: string): string | null {
  try {
    JSON.parse(text);
    return null;
  } catch (e) {
    return (e as Error).message;
  }
}

/** What is wrong with a message of the form, as a code and a detail; null when nothing is. */
export type Fault = { code: 'headers' } | { code: 'empty' } | { code: 'value_json' | 'key_json'; detail: string };

/** The first thing wrong with a message before any preview: the headers, an empty message, a JSON that is not one. */
export function fault(d: Draft, value: Side, key: Side): Fault | null {
  if (parsePairs(d.headers) === null) return { code: 'headers' };
  if (value.format === 'text' && !d.key && !d.value) return { code: 'empty' };
  if (value.format !== 'text') {
    const e = d.value ? jsonError(d.value) : 'empty';
    if (e) return { code: 'value_json', detail: e === 'empty' ? '' : e };
  }
  if (key.format !== 'text' && d.key) {
    const e = jsonError(d.key);
    if (e) return { code: 'key_json', detail: e };
  }
  return null;
}

/** The message.produce that the form asks for; the partition, the schemas hold for all the messages. */
export function produceBody(topic: string, drafts: Draft[], partition: number | null, value: Side, key: Side): ActionBody {
  const messages: ProducedMessage[] = drafts.map((d) => {
    const headers = parsePairs(d.headers) ?? {};
    return { ...(d.key ? { key: d.key } : {}), value: d.value, ...(Object.keys(headers).length ? { headers } : {}) };
  });
  return {
    kind: 'message.produce',
    topic,
    ...(partition === null ? {} : { partition }),
    ...(value.schema ? { value_schema: value.schema } : {}),
    // A message may go without a key on a topic whose keys have a schema: there is nothing to encode then.
    ...(key.schema && messages.some((m) => m.key !== undefined) ? { key_schema: key.schema } : {}),
    messages,
  };
}

/** What a message.produce of several messages gave back, read from the `result` of its execution; null for any other result. */
export function outcomeOf(result: ActionResult | undefined): ProducedOutcome | null {
  const o = result as unknown as Partial<ProducedOutcome> | undefined;
  return o && (o.status === 'written' || o.status === 'partial') && Array.isArray(o.messages) ? (o as ProducedOutcome) : null;
}
