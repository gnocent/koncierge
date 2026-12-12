import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { resetFileText } from '../src/lib/groupGestures';

// The file of positions of a plan (resetFileText of the screen) and offsets.ResetFile of the server (the assistant, the bench) are one rule:
// the cases of internal/offsets/testdata/reset_file.json are played here and by `go test ./internal/offsets`. No browser.
type Case = {
  name: string;
  topics: string[];
  partitions: Record<string, number[]>;
  moves: { topic: string; partition: number; new: number }[];
  current: Record<string, Record<string, number>>;
  want?: string;
  error?: string;
};
const cases = JSON.parse(readFileSync(new URL('../../internal/offsets/testdata/reset_file.json', import.meta.url), 'utf8')) as Case[];

for (const c of cases) {
  test(c.name, () => {
    // The screen knows the partitions of the group as rows, with or without a position.
    const current = c.topics.flatMap((topic) => (c.partitions[topic] ?? []).map((partition) => ({ topic, partition, commit: c.current[topic]?.[String(partition)] })));
    const moves = c.moves.map((m) => ({ group: 'g', topic: m.topic, partition: m.partition, old: 0, new: m.new }));
    const text = resetFileText(c.topics, moves, current as never);
    if (c.error) expect(text).toBeNull();
    else expect(text).toBe(c.want);
  });
}
