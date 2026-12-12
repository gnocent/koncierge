<script lang="ts">
  // v34 C3a.14, S-2: "Topics lus, groupe, machines", the sankey of a group, drawn from `groupSankey` (the three columns). The ribbons are as thick as
  // the rate read (the widest is the thickest, one scale for all), coloured by the state of the lag, and a state is also a word (! or !!), never the
  // colour alone. A long label is cut and its bubble tells it whole; a machine lists 12 partitions at most, then a count. A topic nobody reads has no
  // ribbon and says so. Presentation only: nothing is read here. Geometry and tokens of the broker sankey (BrokerFlow).
  import { rate as shortRate, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { GroupSankey } from '../../lib/groupSankey';
  import { tip } from '../../lib/tip';

  let {
    sankey,
    picked = null,
    onpick,
  }: {
    sankey: GroupSankey;
    /** The node whose sheet is open (its id), and the click on a topic or a machine; the page says what it opens. */
    picked?: string | null;
    onpick?: (id: string) => void;
  } = $props();

  const ROW = 56;
  const MROW = 72;
  const W = 1000;
  const X = [0, 370, 740] as const;
  const NODE_W = 260;

  type State = 'ok' | 'warn' | 'bad' | undefined;
  const left = $derived(sankey.topics);
  const right = $derived(sankey.machines);
  const height = $derived(Math.max(ROW, left.length * ROW, right.length * MROW));
  const mid = $derived(height / 2);
  const yLeft = (i: number) => (height - left.length * ROW) / 2 + i * ROW + (ROW - 8) / 2;
  const yRight = (i: number) => (height - right.length * MROW) / 2 + i * MROW + (MROW - 8) / 2;
  const top = $derived(Math.max(0, ...left.filter((n) => !n.unread).map((n) => n.rate), ...right.map((m) => m.rate)));
  const stroke = (r: number) => (top > 0 ? 1 + (r / top) * 11 : 1);
  const curve = (x1: number, y1: number, x2: number, y2: number) => `M${x1},${y1} C${(x1 + x2) / 2},${y1} ${(x1 + x2) / 2},${y2} ${x2},${y2}`;

  const topLinks = $derived(left.map((n, i) => ({ n, i })).filter(({ n }) => !n.unread));
  const groupName = $derived(sankey.group?.name ?? '');
  const machineName = (h?: string) => (h === undefined ? t('group.sk.unknown') : h);
  const mark = (s: State) => (s === 'bad' ? '!!' : s === 'warn' ? '!' : '');
  const lagWords = (lag?: number) => (lag === undefined ? '' : lag > 0 ? t('group.sk.lag', { n: num(lag) }) : '');
  const linkTitle = (source: string, target: string, rate: number, lag?: number) =>
    [t('group.sk.link', { source, target }), t('group.sk.rate', { n: shortRate(rate) }), lagWords(lag)].filter(Boolean).join(' · ');
  const partsText = (m: (typeof right)[number]) => [...m.partitions, m.more > 0 ? t('group.sk.more', { n: num(m.more) }) : ''].filter(Boolean).join(' · ');
  const machineTip = (m: (typeof right)[number]) =>
    [machineName(m.host), m.host === undefined ? t('group.sk.unknownHelp') : '', m.members.join(', '), partsText(m)].filter(Boolean).join('\n');
</script>

<div class="flux" data-testid="group-sankey" role="group" aria-label={t('group.sk.label')}>
  <div class="entetes">
    {#each [t('group.sk.topics'), t('group.sk.group'), t('group.sk.machines')] as h, i (i)}
      <span class="entete" style:left="{X[i] / 10}%">{h}</span>
    {/each}
  </div>
  <div class="dessin" style:height="{height}px">
    <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
      {#each topLinks as { n, i } (n.id)}
        <path d={curve(X[0] + NODE_W, yLeft(i), X[1], mid)} class="lien {n.state ?? 'ok'}" stroke-width={stroke(n.rate)} vector-effect="non-scaling-stroke" data-testid="group-sankey-link" data-link={n.id}>
          <title>{linkTitle(n.name, groupName, n.rate, n.lag)}</title>
        </path>
      {/each}
      {#each right as m, i (m.id)}
        <path d={curve(X[1] + NODE_W, mid, X[2], yRight(i))} class="lien {m.state ?? 'ok'}" stroke-width={stroke(m.rate)} vector-effect="non-scaling-stroke" data-testid="group-sankey-link" data-link={m.id}>
          <title>{linkTitle(groupName, machineName(m.host), m.rate, m.lag)}</title>
        </path>
      {/each}
    </svg>
    {#each left as n, i (n.id)}
      <div class="noeud {n.state ?? 'ok'}" class:stopped={n.unread} style:left="{X[0] / 10}%" style:top="{yLeft(i) - (ROW - 8) / 2}px" style:height="{ROW - 8}px" class:sel={picked === n.id} data-testid="group-sankey-topic" data-node={n.id}>
        <button type="button" class="choix" aria-pressed={picked === n.id} onclick={() => onpick?.(n.id)} data-menu-node={n.id}>
          <b class="nom" use:tip={n.name}>{n.name}</b>
          <span class="faits">{n.unread ? t('group.sk.unread') : [t('group.sk.rate', { n: shortRate(n.rate) }), lagWords(n.lag)].filter(Boolean).join(' · ')}{#if mark(n.state)} · <span class="alerte {n.state}">{mark(n.state)}</span>{/if}</span>
        </button>
      </div>
    {/each}
    {#if sankey.group}
      <div class="noeud self {sankey.group.state ?? 'ok'}" style:left="{X[1] / 10}%" style:top="{mid - (ROW - 8) / 2}px" style:height="{ROW - 8}px" data-testid="group-sankey-group">
        <div class="choix">
          <b class="nom" use:tip={sankey.group.name}>{sankey.group.name}</b>
          <span class="faits">{[t('group.sk.rate', { n: shortRate(sankey.group.rate) }), lagWords(sankey.group.lag)].filter(Boolean).join(' · ')}{#if mark(sankey.group.state)} · <span class="alerte {sankey.group.state}">{mark(sankey.group.state)}</span>{/if}</span>
        </div>
      </div>
    {/if}
    {#each right as m, i (m.id)}
      <div class="noeud {m.state ?? 'ok'}" class:inconnue={m.host === undefined} style:left="{X[2] / 10}%" style:top="{yRight(i) - (MROW - 8) / 2}px" style:height="{MROW - 8}px" class:sel={picked === m.id} data-testid="group-sankey-machine" data-machine={m.id}>
        <button type="button" class="choix" aria-pressed={picked === m.id} onclick={() => onpick?.(m.id)} use:tip={machineTip(m)}>
          <b class="nom">{machineName(m.host)}</b>
          <span class="faits">{[tn('group.sk.members', m.members.length), t('group.sk.rate', { n: shortRate(m.rate) }), lagWords(m.lag)].filter(Boolean).join(' · ')}{#if mark(m.state)} · <span class="alerte {m.state}">{mark(m.state)}</span>{/if}</span>
          <span class="faits parts">{partsText(m)}</span>
        </button>
      </div>
    {/each}
    {#if right.length === 0}
      <p class="vide" style:left="{X[2] / 10}%" data-testid="group-sankey-empty">{t('group.sk.empty')}</p>
    {/if}
  </div>
  {#if sankey.unheld > 0}
    <p class="note" data-testid="group-sankey-unheld">{tn('group.sk.unheld', sankey.unheld)}</p>
  {/if}
  <p class="note">{t('group.sk.scale')}</p>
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
    fill: none;
    stroke: var(--ok);
    stroke-opacity: 0.45;
  }
  .lien.warn {
    stroke: var(--warn);
    stroke-opacity: 0.6;
  }
  .lien.bad {
    stroke: var(--bad);
    stroke-opacity: 0.65;
  }
  .noeud {
    position: absolute;
    display: flex;
    align-items: center;
    box-sizing: border-box;
    width: 26%;
    min-width: 0;
    padding: 0 var(--s2);
    overflow: hidden;
    border: 1px solid var(--border);
    border-left: 4px solid var(--ok);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
  }
  .noeud.self {
    border-color: var(--accent);
  }
  .noeud.warn {
    border-left-color: var(--warn);
  }
  .noeud.bad {
    border-left-color: var(--bad);
  }
  .noeud.stopped,
  .noeud.inconnue {
    border-left-style: dashed;
  }
  .noeud.sel {
    border-color: var(--accent);
  }
  button.choix {
    cursor: pointer;
  }
  .choix {
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: var(--t1);
    text-align: left;
    align-self: stretch;
    display: flex;
    flex: 1;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
  }
  .nom,
  .faits {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .faits {
    color: var(--muted);
  }
  .alerte.warn {
    color: var(--warn);
  }
  .alerte.bad {
    color: var(--bad);
  }
  .vide {
    position: absolute;
    top: 0;
    width: 26%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .note {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
