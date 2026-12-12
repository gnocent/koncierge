// What the masking rules of a topic hide, from GET .../masking.
import type { MaskingRule, TopicMasking } from './api';

/** The rules that hide something: the method `none` only follows a field. */
export const hiding = (m: TopicMasking | null | undefined): MaskingRule[] => (m?.rules ?? []).filter((r) => r.method !== 'none');

/** The categories of the rules that hide something, sorted, without repeats. */
export const categoriesOf = (rules: MaskingRule[]): string[] => [...new Set(rules.map((r) => r.category))].sort();
