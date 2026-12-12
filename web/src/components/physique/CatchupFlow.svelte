<script lang="ts">
  // "Ce que le broker rattrape" (BR-8, v34 P3a c11), the flow of catching up of the Réplication block: on the left the leaders that the broker copies
  // from and the incoming reassignments, in the middle the broker, on the right the outgoing reassignments. Presentation only: the parent gives the
  // result of `catchupFlow` (nothing is read here, no clock) and the address of the job. All the ribbons share one scale. What is deduced (the end)
  // is marked « ≈ »; a broker the reading does not name is said unknown, never guessed. A state is told by a word or a stroke, not by colour alone.
  import { aboutClock, bytes } from '../../lib/format';
  import { bytesPerSecond as shortRate } from '../../lib/volume';
  import { t, tn } from '../../lib/i18n';
  import type { Catchup } from '../../lib/physique/catchup';
  import { tip } from '../../lib/tip';

  let { flow, broker, jobHref }: { flow: Catchup; broker: number; jobHref?: string } = $props();

  const ROW = 56;
  const W = 1000;
  const X = [0, 370, 740] as const;
  const NODE_W = 260;

  interface Row {
    id: string;
    name: string;
    facts: string;
    weight: number;
    thin: boolean;
    unknown: boolean;
  }
  const incoming = $derived(flow.moves.find((m) => m.direction === 'in'));
  const outgoing = $derived(flow.moves.find((m) => m.direction === 'out'));
  const moveFacts = (bytesLeft: number | null, replicas: number) => [tn('phys.cf.copies', replicas), bytesLeft === null ? t('phys.cf.missing.none') : t('phys.cf.left', { n: bytes(bytesLeft) })].join(' · ');
  const left = $derived<Row[]>([
    ...flow.leaders.map((l) => ({
      id: `leader-${l.leader}`,
      name: t('phys.cf.leader', { id: l.leader }),
      facts: [tn('phys.cf.copies', l.partitions), l.bytes === null ? t('phys.cf.missing.none') : t('phys.cf.missing', { n: bytes(l.bytes) }), l.rate ? t('phys.cf.rate', { n: shortRate(l.rate) }) : '', l.unread && l.bytes !== null ? t('phys.cf.unread', { n: l.unread }) : ''].filter(Boolean).join(' · '),
      weight: l.weight,
      thin: l.bytes === null,
      unknown: false,
    })),
    ...(incoming ? [{ id: 'move-in', name: t('phys.cf.in'), facts: `${t('phys.cf.in.origin')} · ${moveFacts(incoming.bytes, incoming.replicas)}`, weight: incoming.weight, thin: incoming.bytes === null, unknown: true }] : []),
  ]);
  const right = $derived<Row[]>(outgoing ? [{ id: 'move-out', name: t('phys.cf.out'), facts: `${t('phys.cf.out.dest')} · ${moveFacts(outgoing.bytes, outgoing.replicas)}`, weight: outgoing.weight, thin: outgoing.bytes === null, unknown: true }] : []);

  const height = $derived(Math.max(ROW, left.length * ROW, right.length * ROW));
  const edge = (n: number) => (height - n * ROW) / 2;
  const mid = $derived(edge(1) + (ROW - 8) / 2);
  const curve = (i: number, n: number, side: 'l' | 'r') => {
    const y = edge(n) + i * ROW + (ROW - 8) / 2;
    const x1 = side === 'l' ? X[0] + NODE_W : X[1] + NODE_W;
    const x2 = side === 'l' ? X[1] : X[2];
    const y1 = side === 'l' ? y : mid;
    const y2 = side === 'l' ? mid : y;
    const m = (x1 + x2) / 2;
    return `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`;
  };
  const stroke = (r: Row) => (r.thin ? 1 : 1 + r.weight * 11);

  const selfFacts = $derived(
    [
      flow.rate ? t('phys.cf.rate', { n: shortRate(flow.rate) }) : '',
      flow.moveRate ? `${t('phys.cf.in')} : ${t('phys.cf.rate', { n: shortRate(flow.moveRate) })}` : '',
    ]
      .filter(Boolean)
      .join(' · '),
  );
  const end = $derived(
    flow.endMs === null
      ? flow.leaders.length
        ? t('phys.cf.end.none')
        : ''
      : flow.open > 0
        ? tn('phys.cf.end.open', flow.open, { clock: aboutClock(flow.endMs, 0) })
        : t('phys.cf.end', { clock: aboutClock(flow.endMs, 0) }),
  );
  const jobEnd = $derived(flow.jobEndMs !== null ? t('phys.cf.end', { clock: aboutClock(flow.jobEndMs, 0) }) : '');
  const colTitle = $derived([t('phys.cf.before'), t('phys.cf.self'), t('phys.cf.after')]);
</script>

<div class="flux" data-anchor="catchup" data-testid="catchup-flow" role="group" aria-label={t('phys.cf.label')}>
  {#if flow.empty}
    <p class="vide muted" data-testid="catchup-empty">{t('phys.cf.empty')}</p>
  {:else}
    <div class="entetes">
      {#each colTitle as h, i (i)}
        <span class="entete" style:left="{X[i] / 10}%">{h}</span>
      {/each}
    </div>
    <div class="dessin" style:height="{height}px">
      <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
        {#each left as r, i (r.id)}
          <path d={curve(i, left.length, 'l')} class="lien" class:unknown={r.unknown} class:thin={r.thin} stroke-width={stroke(r)} vector-effect="non-scaling-stroke" data-testid="catchup-link" data-link={r.id}><title>{r.name} · {r.facts}</title></path>
        {/each}
        {#each right as r, i (r.id)}
          <path d={curve(i, right.length, 'r')} class="lien" class:unknown={r.unknown} class:thin={r.thin} stroke-width={stroke(r)} vector-effect="non-scaling-stroke" data-testid="catchup-link" data-link={r.id}><title>{r.name} · {r.facts}</title></path>
        {/each}
      </svg>
      {#each left as r, i (r.id)}
        <div class="noeud" class:unknown={r.unknown} style:left="{X[0] / 10}%" style:top="{edge(left.length) + i * ROW}px" style:height="{ROW - 8}px" data-testid="catchup-node" data-node={r.id}>
          <div class="choix">
            <b class="nom" use:tip={r.name}>{r.name}</b>
            <span class="faits" use:tip={r.unknown ? t('phys.cf.unknown.tip') : r.facts}>{r.facts}</span>
          </div>
        </div>
      {/each}
      <div class="noeud self" style:left="{X[1] / 10}%" style:top="{edge(1)}px" style:height="{ROW - 8}px" data-testid="catchup-node" data-node="self">
        <div class="choix">
          <b class="nom">{t('phys.rf.broker', { id: broker })}</b>
          <span class="faits">{selfFacts}</span>
        </div>
      </div>
      {#each right as r (r.id)}
        <div class="noeud" class:unknown={r.unknown} style:left="{X[2] / 10}%" style:top="{edge(right.length)}px" style:height="{ROW - 8}px" data-testid="catchup-node" data-node={r.id}>
          <div class="choix">
            <b class="nom" use:tip={r.name}>{r.name}</b>
            <span class="faits" use:tip={t('phys.cf.unknown.tip')}>{r.facts}</span>
          </div>
        </div>
      {/each}
    </div>
    <ul class="legende" data-testid="catchup-legend">
      {#if end}<li data-testid="catchup-end" use:tip={t('phys.cf.estimated.tip')}>{end}</li>{/if}
      {#if incoming || outgoing}
        <li data-testid="catchup-job">
          {#if flow.jobId !== null && jobHref}<a href={jobHref}>{t('phys.cf.job', { id: flow.jobId })} ↗</a>{#if jobEnd} · <span class="muted">{jobEnd}</span>{/if}
          {:else if flow.outside}{t('phys.cf.outside')}{/if}
        </li>
      {/if}
      <li>{t('phys.cf.scale')}</li>
    </ul>
  {/if}
</div>

<style>
  .flux {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .vide {
    margin: 0;
    font-size: var(--t2);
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
    stroke: var(--accent);
    stroke-opacity: 0.4;
  }
  .lien.unknown {
    stroke: var(--muted);
    stroke-opacity: 0.55;
    stroke-dasharray: 6 4;
  }
  .lien.thin {
    stroke-dasharray: 1 4;
    stroke-opacity: 0.8;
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
    border-left: 4px solid var(--accent);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
  }
  .noeud.self {
    border-color: var(--accent);
  }
  .noeud.unknown {
    border-left-style: dashed;
    border-left-color: var(--muted);
  }
  .choix {
    display: flex;
    flex: 1;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
  }
  .nom,
  .faits {
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    line-height: 1.15;
  }
  .nom {
    font-size: var(--t2);
    font-weight: 600;
  }
  .faits {
    color: var(--muted);
  }
  .legende {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
