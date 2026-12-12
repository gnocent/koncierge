// The decodings that a reading can force on the values (`value_as`), for a registry that does not answer.
import type { ValueFormat } from '../api';

export const VALUE_FORMATS: ValueFormat[] = ['json', 'text', 'base64', 'hex'];

/** The formats of « Lire comme » on an internal topic of Kafka: the decodings above, and the records in Kafka's own format (`value_as=kafka`). */
export const INTERNAL_FORMATS: ValueFormat[] = [...VALUE_FORMATS, 'kafka'];

/** The internal topics whose records have a format of their own. */
export const isInternalTopic = (name: string) => name === '__consumer_offsets' || name === '__transaction_state';
