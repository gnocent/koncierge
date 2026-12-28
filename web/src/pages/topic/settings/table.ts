// The rows of the table of the settings of a topic, in the order of the facts (the worst first). Pure: the words are given.
import { DASH } from '../../../lib/groupSay.ts';
import type { Only } from './boxes.ts';
import type { Setting, SettingsFacts } from './facts.ts';
import { originSay, settingSay, valueSay } from './say.ts';
import type { Words } from './top.ts';

export interface SettingRow {
  key: string;
  setting: Setting;
  value: string;
  def: string;
  from: string;
  /** Set here and not the default. */
  strong: boolean;
  ok: boolean | null;
  level: 'warn' | 'bad' | null;
  says: string;
}

export function settingRows({ facts, only, q = '', words }: { facts: SettingsFacts; only?: Only; q?: string; words: Words }): SettingRow[] {
  const source = only === 'set' ? facts.mine : only === 'default' ? facts.rest : facts.settings;
  const asked = q.trim().toLowerCase();
  return source
    .filter((s) => s.key.toLowerCase().includes(asked))
    .map((s) => {
      const said = settingSay(s, facts, words);
      return {
        key: s.key,
        setting: s,
        value: valueSay(s, s.key, words),
        def: s.default ? valueSay(s.default, s.key, words) : DASH,
        from: originSay(s, words),
        strong: s.mine && !s.same,
        ok: s.ok,
        level: s.level,
        says: [said.says, said.why].filter(Boolean).join('. '),
      };
    });
}
