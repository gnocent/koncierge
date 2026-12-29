// The axes of the board and the answer each one carries: who stands out among these brokers, else how far it goes;
// nothing when not known. The same on the map, a rack and a machine.
import { pct } from '../../../lib/format.ts';
import { t, type Key } from '../../../lib/i18n';
import { AXES, type BoardAxis } from './address';
import { oddOf, type BrokerFact } from './facts.ts';
import type { BoardGrids } from './read.svelte';
import { cpuNow } from './tiles';

export function boardAxes(of: readonly BoardAxis[], brokers: BrokerFact[] | null, grids: BoardGrids | null, agents: boolean, compared: readonly string[] = [], writeTag: string | null = null) {
  const live = (brokers ?? []).filter((b) => !b.lost);
  const who = (spread: Key, ...ms: ('bytes_in' | 'bytes_out' | 'leaders' | 'replicas')[]) => {
    if (!ms.some((m) => live.some((b) => b.cells[m]))) return undefined;
    // The one that the verdict names, not the first of the room.
    const odd = oddOf(live, ms);
    // « Spread » is a comparison: not said of brokers that were not compared.
    return odd ? t('pb.tile.name', { id: odd.broker.id }) : ms.some((m) => compared.includes(m)) ? t(spread) : undefined;
  };
  const most = (values: (number | null)[]) => {
    const all = values.filter((v): v is number => v !== null);
    return all.length ? pct(Math.max(...all) * 100) : undefined;
  };
  const tags: Partial<Record<BoardAxis, string>> = !brokers ? {} : {
    flow: who('pb.tag.spread', 'bytes_in', 'bytes_out'),
    disk: most(live.map((b) => b.cells.disk?.value ?? null)),
    leaders: who('pb.tag.spreadLeaders', 'leaders', 'replicas'),
    load: most(live.map((b) => cpuNow(b, grids))),
    // The mean time of a write in the cluster, as the route `writes` says it.
    write: writeTag ?? undefined,
  };
  return AXES.filter((a) => of.includes(a)).map((value) => {
    const unread = (value === 'load' || value === 'write') && !agents;
    return {
      value,
      testid: `board-axis-${value}`,
      text: t(`pb.axis.${value}` as Key),
      tag: unread ? (value === 'write' ? t('wr.axis.unmeasured') : t('pb.tag.unmeasured')) : tags[value],
      ...(unread ? { off: true, why: t('pb.axis.noAgent') } : {}),
    };
  });
}
