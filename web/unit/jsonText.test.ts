// The JSON text of the reader of messages, cut in pieces and laid out without being parsed: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { indented, oneLine, piecesOf, rowsOf, type Piece } from '../src/lib/messages/jsonText.ts';

const said = (p: Piece[]) => p.map((x) => x.text).join('');
const kinds = (text: string) => piecesOf(text).filter((p) => p.kind !== 'space' && p.kind !== 'punct').map((p) => [p.kind, p.text]);

test('keys, texts, numbers and literals are told apart, and a 64-bit integer stays as written', () => {
  assert.deepEqual(kinds('{"id": 9223372036854775807, "a b" : "c: d", "ok":true, "n":null, "x":-1.5e3}'), [
    ['key', '"id"'], ['number', '9223372036854775807'], ['key', '"a b"'], ['string', '"c: d"'], ['key', '"ok"'], ['literal', 'true'],
    ['key', '"n"'], ['literal', 'null'], ['key', '"x"'], ['number', '-1.5e3'],
  ]);
});

test('the pieces give the text back, cut or broken as it may be', () => {
  for (const text of ['{\n  "a": [1, 2],\n  "b": "x\\"y"\n}', '{"a": "cut in the middle of a te', '{"a": "cut on \\', '{"a": hello world,\n}', 'é€ {', '']) {
    assert.equal(said(piecesOf(text)), text);
  }
  assert.equal(said(oneLine(piecesOf('{"a": hello world,\n "b":2 3}'))), '{"a": hello world, "b": 2 3}');
});

test('on one line, then indented by two spaces; empty objects and lists stay closed', () => {
  const p = piecesOf('{\n    "a": {},\n    "b": [ 1,\n {"c":"d"}], "e": []\n}');
  assert.equal(said(oneLine(p)), '{"a": {}, "b": [1, {"c": "d"}], "e": []}');
  assert.equal(said(indented(p)), '{\n  "a": {},\n  "b": [\n    1,\n    {\n      "c": "d"\n    }\n  ],\n  "e": []\n}');
  // A text cut or with a bracket too many is laid out as far as it goes.
  assert.equal(said(indented(piecesOf('{"a": [1, "tw'))), '{\n  "a": [\n    1,\n    "tw');
  assert.equal(said(indented(piecesOf('}}'))), '\n}\n}');
});

test('the rows count the long lines wrapped', () => {
  const p = indented(piecesOf('{"a":"0123456789012345678"}'));
  assert.equal(rowsOf(p, 80), 3);
  assert.equal(rowsOf(p, 10), 1 + 3 + 1);
});
