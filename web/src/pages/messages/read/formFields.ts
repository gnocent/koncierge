// The fields that the messages judged have, how many of them have each and of which type: the panel of the figure « n formes ». Pure: no Svelte.
import type { Message, ShapeGenre, Structure } from '../../../lib/api/messages.ts';

/** The fields written before « n de plus ». */
export const FIELDS_SHOWN = 12;

export interface FormField {
  field: string;
  /** The messages that have it, whatever its type. */
  present: number;
  /** The most frequent type first. */
  types: { genre: ShapeGenre; n: number }[];
}

export interface FormFields {
  /** The messages that have a form. */
  total: number;
  /** Partial fields first, then the order of the messages; the most present first when the documents vary. */
  fields: FormField[];
  /** No form holds half of the messages: documents that vary by nature, where a field that some lack is nothing to look at. */
  varied: boolean;
}

/** The leaf fields of the forms (an object that has fields of its own and the elements of a list are not fields to count). */
export function formFields(items: Message[], structure: Structure | undefined, unreadable: (m: Message) => boolean): FormFields {
  if (!structure) return { total: 0, fields: [], varied: false };
  const shaped = items.filter((m) => m.shape !== undefined && !unreadable(m));
  const by = new Map<string, { present: number; types: Map<ShapeGenre, number> }>();
  for (const m of shaped) {
    for (const i of structure.shapes[m.shape!] ?? []) {
      const f = structure.fields[i];
      if (!f?.path?.length || f.path.includes('[]')) continue;
      const name = f.path.join('.');
      const seen = by.get(name) ?? { present: 0, types: new Map<ShapeGenre, number>() };
      seen.present++;
      seen.types.set(f.genre, (seen.types.get(f.genre) ?? 0) + 1);
      by.set(name, seen);
    }
  }
  const names = [...by.keys()];
  const leaf = names.filter((n) => !names.some((o) => o.startsWith(`${n}.`)));
  const fields = leaf.map((field): FormField => {
    const s = by.get(field)!;
    return { field, present: s.present, types: [...s.types].map(([genre, n]) => ({ genre, n })).sort((a, b) => b.n - a.n || a.genre.localeCompare(b.genre)) };
  });
  const total = shaped.length;
  const per = new Map<number, number>();
  for (const m of shaped) per.set(m.shape!, (per.get(m.shape!) ?? 0) + 1);
  const varied = Math.max(0, ...per.values()) * 2 < total;
  // A stable sort: the order of the first message that has the field stays among the same kind.
  fields.sort((a, b) => (varied ? b.present - a.present : Number(b.present < total) - Number(a.present < total)));
  return { total, fields, varied };
}
