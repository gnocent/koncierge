import { test, expect } from '@playwright/test';
import { NOTE_REF_MAX, NOTE_TEXT_MAX, faultOf, newDraft, noteBody, refusalOf, scopeOfKind, withScope } from '../src/lib/annotations';

// The draft of an annotation (v33, lot D4a), outside the browser: annotations.ts imports types only.
test.describe('the draft of an annotation', () => {
  test('opened from an object, it takes its scope and name; any other page gives the cluster', () => {
    expect(newDraft({ kind: 'topic', name: 'payments.orders' })).toMatchObject({ scope: 'topic', name: 'payments.orders', nature: 'note' });
    expect(newDraft({ kind: 'group', name: 'billing' }).scope).toBe('group');
    expect(newDraft({ kind: 'connector', name: 'c/sink' })).toMatchObject({ scope: 'cluster', name: '' });
    expect(newDraft()).toMatchObject({ scope: 'cluster', name: '' });
    expect(scopeOfKind('broker')).toBe('broker');
  });

  test('changing the scope drops the name of the previous one, keeping it when the scope stays', () => {
    const d = { ...newDraft({ kind: 'topic', name: 'a' }), text: 'x' };
    expect(withScope(d, 'group')).toMatchObject({ scope: 'group', name: '', text: 'x' });
    expect(withScope(d, 'topic')).toBe(d);
  });

  test('a draft needs an object (but for the cluster), a broker number, a text of 500 characters at most and a short reference', () => {
    const ok = { ...newDraft({ kind: 'topic', name: 'a' }), text: 'Déploiement' };
    expect(faultOf(ok)).toBeNull();
    expect(faultOf({ ...ok, name: '  ' })).toBe('name');
    expect(faultOf({ ...ok, scope: 'broker', name: 'b1' })).toBe('name');
    expect(faultOf({ ...ok, scope: 'broker', name: '3' })).toBeNull();
    expect(faultOf({ ...ok, scope: 'cluster', name: '' })).toBeNull();
    expect(faultOf({ ...ok, text: '   ' })).toBe('text');
    expect(faultOf({ ...ok, text: 'é'.repeat(NOTE_TEXT_MAX) })).toBeNull();
    expect(faultOf({ ...ok, text: 'é'.repeat(NOTE_TEXT_MAX + 1) })).toBe('text');
    expect(faultOf({ ...ok, ref: 'r'.repeat(NOTE_REF_MAX) })).toBeNull();
    expect(faultOf({ ...ok, ref: 'r'.repeat(NOTE_REF_MAX + 1) })).toBe('ref');
  });

  test('the body is trimmed, has no name for the cluster, and carries the stamp read only for a change', () => {
    const d = { nature: 'change' as const, scope: 'group' as const, name: ' g ', text: ' t ', ref: ' CHG1 ' };
    expect(noteBody(d, 100, 200)).toEqual({ nature: 'change', scope: 'group', name: 'g', from: 100, to: 200, text: 't', ref: 'CHG1' });
    expect(noteBody(d, 100, 0, 7).updated).toBe(7);
    expect(noteBody({ ...d, scope: 'cluster', name: 'stale' }, 100).name).toBe('');
  });
});

// What the server refuses, said in the words of the dictionary (v33, lot D4a, step 25).
test.describe('the refusals of the server', () => {
  test('each code it knows has its own sentence, any other the general one', () => {
    expect(refusalOf(403, 'x').key).toBe('note.forbidden');
    expect(refusalOf(404, 'x').key).toBe('note.gone.one');
    expect(refusalOf(409, 'x').key).toBe('note.conflict');
    expect(refusalOf(400, 'a date, and an end that is not before it (or none)').key).toBe('note.err.until');
    expect(refusalOf(400, 'the text of an annotation is 500 characters at most')).toEqual({ key: 'note.err.text', n: NOTE_TEXT_MAX });
    expect(refusalOf(400, 'a reference is one line of 64 characters at most')).toEqual({ key: 'note.err.ref', n: NOTE_REF_MAX });
    expect(refusalOf(400, 'a broker is a number').key).toBe('note.err.name');
    expect(refusalOf(400, 'nature is note or change').key).toBe('note.failed');
    expect(refusalOf(500, 'boom').key).toBe('note.failed');
  });
});
