<script module lang="ts">
  export type SankeyLevel = 'deny' | 'broad' | 'allow';
  /** A node of a column: two lines (the name, then the facts), the exact figure on the right, a mark when something is denied. */
  export interface SankeyNode {
    id: string;
    name: string;
    facts: string;
    count: number;
    marked: boolean;
    level: SankeyLevel;
  }
  /** A ribbon from a node of a column to a node of the next; `width` is in units of the drawing. */
  export interface SankeyLink {
    id: string;
    from: string;
    to: string;
    width: number;
    level: SankeyLevel;
    title: string;
  }
</script>

<script lang="ts">
  // Three columns of nodes joined by ribbons, for what has a source, a middle and a target (the rights: principals, operations, resources).
  // Geometry and structure of the sankey of the replays: a table of places by column, ribbons by identifiers. A level is told by a word
  // or a mark, never by colour alone. Nothing is read here: the parent gives the columns and hears the pick.
  import { middleCut } from '../../lib/actions';
  import { num } from '../../lib/format';
  import { tip } from '../../lib/tip';

  let {
    cols,
    links,
    heads,
    mark,
    label,
    legend,
    picked = null,
    onpick,
  }: {
    cols: [SankeyNode[], SankeyNode[], SankeyNode[]];
    links: SankeyLink[];
    heads: [string, string, string];
    mark: string;
    label: string;
    /** The levels told in words, beside the colours; a level the screen has not (the teams have no refusal) is left out. */
    legend: Partial<Record<SankeyLevel, string>>;
    /** The identifier of the node or of the ribbon picked: what is of it stays, the rest fades. */
    picked?: string | null;
    onpick?: (id: string | null) => void;
  } = $props();

  const ROW = 56;
  const W = 1000;
  const X = [0, 370, 740] as const;
  const NODE_W = 260;

  const height = $derived(Math.max(ROW, ...cols.map((c) => c.length * ROW)));
  const slot = $derived(cols.map((list) => new Map(list.map((n, i) => [n.id, (height - list.length * ROW) / 2 + i * ROW]))));
  const colOf = (id: string): number => cols.findIndex((c) => c.some((n) => n.id === id));

  const geom = (l: SankeyLink) => {
    const a = colOf(l.from);
    const b = colOf(l.to);
    if (a < 0 || b < 0) return null;
    const ya = slot[a].get(l.from);
    const yb = slot[b].get(l.to);
    if (ya === undefined || yb === undefined) return null;
    const y1 = ya + (ROW - 8) / 2;
    const y2 = yb + (ROW - 8) / 2;
    const x1 = X[a] + NODE_W;
    const x2 = X[b];
    const m = (x1 + x2) / 2;
    return `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`;
  };
  // What is of the pick: for a node, itself, its ribbons and the nodes at their other end; for a ribbon, itself and its two ends; the rest fades.
  const pickedLink = $derived(picked === null ? undefined : links.find((l) => l.id === picked));
  const near = $derived.by(() => {
    if (picked === null) return null;
    if (pickedLink) return new Set([pickedLink.from, pickedLink.to]);
    const ids = new Set([picked]);
    for (const l of links) if (l.from === picked || l.to === picked) (ids.add(l.from), ids.add(l.to));
    return ids;
  });
  const fadedNode = (id: string) => near !== null && !near.has(id);
  const fadedLink = (l: SankeyLink) => picked !== null && (pickedLink ? l.id !== picked : l.from !== picked && l.to !== picked);
  const activate = (e: KeyboardEvent, go: () => void) => {
    if (e.key === 'Escape' && picked !== null) onpick?.(null);
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      go();
    }
  };
  const pick = (id: string) => onpick?.(picked === id ? null : id);
  // The key of the menu of the detail a node opens (`data-menu-node`): the node of a principal, a resource, a topic or a group is its own
  // identifier, the node of a team is `team:<name>`. An operation, the folded rest of a team (`ta:`, `ga:`) have no detail, so no menu.
  const menuKey = (id: string): string | null => (/^[prtg]:/.test(id) ? id : id.startsWith('e:') ? `team:${id.slice(2)}` : null);
  const LEVELS: SankeyLevel[] = ['allow', 'broad', 'deny'];
</script>

<div class="flux" data-testid="sankey3" role="group" aria-label={label}>
  <div class="entetes">
    {#each heads as h, i (i)}
      <span class="entete" style:left="{X[i] / 10}%">{h}</span>
    {/each}
  </div>
  <div class="dessin" style:height="{height}px">
    <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none">
      {#each links as l (l.id)}
        {@const d = geom(l)}
        {#if d}
          <g role="button" tabindex="0" aria-label={l.title} class="ruban" class:faded={fadedLink(l)} class:picked={l.id === picked} aria-pressed={l.id === picked} use:tip={l.title} onclick={() => pick(l.id)} onkeydown={(e) => activate(e, () => pick(l.id))} data-testid="sankey3-link" data-link={l.id} data-level={l.level} data-width={l.width.toFixed(2)}>
            <path {d} class="lien {l.level}" stroke-width={l.width} vector-effect="non-scaling-stroke" />
            <path {d} class="prise" stroke-width="12" vector-effect="non-scaling-stroke" />
          </g>
        {/if}
      {/each}
    </svg>
    {#each cols as list, col (col)}
      {#each list as n (n.id)}
        <button type="button" class="noeud {n.level}" class:faded={fadedNode(n.id)} class:picked={n.id === picked} aria-pressed={n.id === picked} onclick={() => pick(n.id)} onkeydown={(e) => e.key === 'Escape' && picked !== null && onpick?.(null)} style:left="{X[col] / 10}%" style:top="{slot[col].get(n.id)}px" style:height="{ROW - 8}px" data-testid="sankey3-node" data-node={n.id} data-menu-node={menuKey(n.id)} data-level={n.level}>
          <span class="choix">
            <b class="nom" use:tip={n.name}>{middleCut(n.name, 30)}</b>
            <span class="faits">{n.facts}</span>
          </span>
          {#if n.marked}<span class="refus" data-testid="sankey3-mark">{mark}</span>{/if}
          <b class="chiffre" data-testid="sankey3-count">{num(n.count)}</b>
        </button>
      {/each}
    {/each}
  </div>
  <ul class="legende" data-testid="sankey3-legend">
    {#each LEVELS.filter((lv) => legend[lv]) as lv (lv)}
      <li data-level={lv}><span class="pastille {lv}" aria-hidden="true"></span>{legend[lv]}</li>
    {/each}
  </ul>
</div>

<style>
  .flux {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .entetes {
    position: relative;
    height: 22px;
  }
  .entete {
    position: absolute;
    top: 0;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .dessin {
    position: relative;
    min-width: 0;
  }
  .dessin > svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    overflow: visible;
  }
  .lien {
    pointer-events: none;
    fill: none;
    stroke: var(--ok);
    stroke-opacity: 0.4;
  }
  .lien.broad {
    stroke: var(--warn);
  }
  .lien.deny {
    stroke: var(--bad);
  }
  .ruban {
    cursor: pointer;
  }
  .ruban:hover .lien,
  .ruban:focus-visible .lien {
    stroke-opacity: 0.8;
  }
  .ruban:focus-visible {
    outline: 2px solid var(--accent);
  }
  .ruban.picked .lien {
    stroke-opacity: 0.9;
  }
  .legende {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
    color: var(--muted);
    font-size: var(--t1);
  }
  .legende li {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .pastille {
    width: 14px;
    height: 4px;
    border-radius: var(--r1);
    background: var(--ok);
  }
  .pastille.broad {
    background: var(--warn);
  }
  .pastille.deny {
    background: var(--bad);
  }
  .prise {
    fill: none;
    stroke: transparent;
    pointer-events: stroke;
  }
  .noeud {
    position: absolute;
    display: flex;
    align-items: center;
    gap: var(--s2);
    box-sizing: border-box;
    width: 26%;
    min-width: 0;
    padding: 0 var(--s2);
    overflow: hidden;
    border: 1px solid var(--border);
    border-left: 4px solid var(--ok);
    border-radius: var(--r1);
    background: var(--surface);
    color: inherit;
    font-family: inherit;
    font-size: var(--t1);
    text-align: left;
    cursor: pointer;
  }
  .noeud.broad {
    border-left-color: var(--warn);
  }
  .noeud.deny {
    border-left-color: var(--bad);
  }
  .noeud.picked {
    outline: 2px solid var(--accent);
  }
  .faded {
    opacity: 0.25;
  }
  .choix {
    display: flex;
    flex: 1;
    flex-direction: column;
    justify-content: center;
    gap: var(--s1);
    min-width: 0;
  }
  .nom,
  .faits {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nom {
    font-size: var(--t2);
    font-weight: 600;
  }
  .faits {
    color: var(--muted);
  }
  .refus {
    flex: none;
    padding: 0 var(--s1);
    border: 1px solid var(--bad);
    border-radius: var(--r1);
    color: var(--bad);
    font-size: var(--t1);
    font-weight: 600;
  }
  .chiffre {
    flex: none;
    font-variant-numeric: tabular-nums;
  }
</style>
