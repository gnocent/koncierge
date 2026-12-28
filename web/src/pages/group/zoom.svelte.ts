// The two clicks of the tabs of a consumer group (see lib/again.svelte.ts): a topic, a family, a machine or a member is chosen, then
// shown alone (`q=`). The drawings ask here whether the thing chosen can be: the magnifying glass and the words of its bubble.
import { getContext, setContext } from 'svelte';
import { again } from '../../lib/again.svelte';
import { writeChoice, type Chosen } from '../../lib/groupChoice';
import type { GroupModel } from '../../lib/groupModel';
import { consumerGroupUndo, consumerGroupZoom } from '../../lib/zoomOn';

const KEY = Symbol('group-zoom');
/** The name of what a second click would show alone; undefined when it would do nothing. */
type Named = (c: Chosen) => string | undefined;

/** For a tab, at its creation. `model`: what is drawn; null when the view in place cannot be narrowed. */
export function groupAgain(model: () => GroupModel | null | undefined) {
  const z = again({ narrow: (q, lu) => consumerGroupZoom(q, lu, model() ?? null), widen: consumerGroupUndo });
  const named: Named = (c) => {
    if (!z.opens(writeChoice(c))) return undefined;
    return c.kind === 'member' ? model()!.members.find((m) => m.id === c.key)?.label : c.key;
  };
  setContext(KEY, named);
  return { ...z, named, onpick: (c: Chosen) => z.pick(writeChoice(c)) };
}

/** For a drawing: where the glass of the thing goes, when it has one. */
export function zoomable() {
  const named = getContext<Named | undefined>(KEY);
  return (c: Chosen, x: number, y: number) => {
    const name = named?.(c);
    return name === undefined ? undefined : { x, y, name };
  };
}
