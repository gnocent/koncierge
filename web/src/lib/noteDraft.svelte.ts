// What a person is writing on an annotation (v33, lot D4a): one entry per annotation being changed, or per object (and date) for a new one.
// A card that is built again (a pile that gains a mark, a page that reads again) finds its text here, and the fact that it was being written.
// Nothing leaves the memory of the page: no browser storage. An entry is cleared at the save and at the abandon; all go at the sign-out.
import { SvelteMap } from 'svelte/reactivity';
import type { NoteDraft } from './annotations';

const drafts = new SvelteMap<string, NoteDraft>();

export const noteKey = {
  /** An annotation that is being changed. */
  of: (cluster: string, id: number) => `note:${cluster}/${id}`,
  /** A new one on an object, at a point of a curve (ms) or from the header of the page (no point). */
  fresh: (cluster: string, kind: string, name: string, at?: number) => `new:${cluster}/${kind}/${name}@${at ?? ''}`,
};

export const noteDraft = {
  /** What is written under this key; undefined when nothing is being written there. */
  get: (key: string): NoteDraft | undefined => drafts.get(key),
  has: (key: string): boolean => drafts.has(key),
  set: (key: string, d: NoteDraft) => void drafts.set(key, d),
  clear: (key: string) => void drafts.delete(key),
  /** Sign-out: nothing written stays for the next person. */
  clearAll: () => drafts.clear(),
  /** Some note is being written. */
  get any(): boolean {
    return drafts.size > 0;
  },
  /** The notes being changed, in this cluster: their numbers. */
  changing: (cluster: string): number[] => [...drafts.keys()].filter((k) => k.startsWith(`note:${cluster}/`)).map((k) => Number(k.slice(`note:${cluster}/`.length))),
};
