<script lang="ts">
  // VP-12 (v34 P6 w6): « Avant et après, par rack ». Every rack, every broker: its replicas before (grey) and after (colour), the dark part of a bar
  // being its leaders, and what changed in words (gone, joined, mute). Presentation only: the parent gives the racks (`compareRacks`).
  // A broker is a button that opens its sheet in the column on the right (`onopen`); a state is told by a word, never by the colour alone.
  import { num } from '../../lib/format';
  import { t, tnk, type Key } from '../../lib/i18n';
  import type { BrokerChange, RackChange } from '../../lib/physique/compare';
  import { tip } from '../../lib/tip';

  let { racks, mute = [], open = null, onopen }: { racks: RackChange[]; mute?: number[]; open?: number | null; onopen?: (id: number) => void } = $props();

  const widest = $derived(Math.max(1, ...racks.flatMap((r) => r.brokers.flatMap((b) => [b.before?.replicas ?? 0, b.after?.replicas ?? 0]))) * 1.04);
  const signed = (d: number) => (d === 0 ? '→ 0' : `${d > 0 ? '↗ +' : '↘ −'}${num(Math.abs(d))}`);
  const muted = (b: BrokerChange) => mute.includes(b.id);
  const count = (r: RackChange, status: BrokerChange['status']) => r.brokers.filter((b) => b.status === status).length;
  const quiet = (r: RackChange) => r.brokers.every((b) => b.status === 'both' && b.before?.replicas === b.after?.replicas && b.before?.leaders === b.after?.leaders);
  const word = (r: RackChange): { level: 'ok' | 'bad' | 'mute' | 'warn'; text: string } => {
    const gone = count(r, 'left');
    const joined = count(r, 'joined');
    const silent = r.brokers.filter(muted).length;
    if (gone) return { level: 'bad', text: tnk('compare.rack.left', gone, { n: gone }) };
    if (silent) return { level: 'mute', text: tnk('compare.rack.mute', silent, { n: silent }) };
    if (joined) return { level: 'warn', text: tnk('compare.rack.joined', joined, { n: joined }) };
    return { level: 'ok', text: t(quiet(r) ? 'compare.rack.same' : 'compare.rack.moved', { n: r.brokers.length }) };
  };
  const bar = (f: { replicas: number; leaders: number } | null) => ({ w: f ? (f.replicas / widest) * 100 : 0, l: f && f.replicas ? (f.leaders / f.replicas) * 100 : 0 });
  const bubble = (b: BrokerChange) =>
    [
      t('compare.b.tip', { id: b.id, host: b.host }),
      t('compare.b.tipReplicas', { a: num(b.before?.replicas ?? 0), b: num(b.after?.replicas ?? 0) }),
      t('compare.b.tipLeaders', { a: num(b.before?.leaders ?? 0), b: num(b.after?.leaders ?? 0) }),
    ].join('\n');
  const state = (b: BrokerChange): Key | null => (b.status === 'left' ? 'compare.b.left' : b.status === 'joined' ? 'compare.b.joined' : muted(b) ? 'compare.b.mute' : null);
</script>

<div class="racks" data-testid="compare-racks">
  {#each racks as r (r.rack)}
    {@const w = word(r)}
    <section class="rack {w.level}" data-testid={`compare-rack-${r.rack || 'none'}`}>
      <header>
        <b>{r.rack ? t('compare.rack.title', { name: r.rack }) : t('compare.rack.unnamed')}</b>
        <span class="pill {w.level}">{w.text}</span>
        <span class="tot">
          {t('compare.rack.totals', { r0: num(r.before.replicas), r1: num(r.after.replicas), l0: num(r.before.leaders), l1: num(r.after.leaders) })}
          · {signed(r.after.replicas - r.before.replicas)}
        </span>
      </header>
      {#each r.brokers as b (b.id)}
        {@const s = state(b)}
        {@const x = bar(b.before)}
        {@const y = bar(b.after)}
        <button type="button" class="broker" class:on={open === b.id} aria-pressed={open === b.id} onclick={() => onopen?.(b.id)} data-menu-node={`b${b.id}`} use:tip={bubble(b)} data-testid={`compare-broker-${b.id}`}>
          <span class="name"><b>{b.id}</b><span class:bad={b.status === 'left'}>{s ? t(s) : b.host}</span></span>
          <span class="bars">
            <span class="bar before"><u><i style:width="{x.w}%"><s style:width="{x.l}%"></s></i></u></span>
            <span class="bar after" class:gone={b.status === 'left'} class:silent={muted(b)}><u><i style:width="{y.w}%"><s style:width="{y.l}%"></s></i></u></span>
          </span>
          <span class="delta">
            <span>{t('compare.d.replicas')} {signed((b.after?.replicas ?? 0) - (b.before?.replicas ?? 0))}</span>
            <span>{t('compare.d.leaders')} {signed((b.after?.leaders ?? 0) - (b.before?.leaders ?? 0))}</span>
          </span>
        </button>
      {/each}
    </section>
  {/each}
</div>
<p class="legend muted">{t('compare.legend')}</p>

<style>
  .racks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(17rem, 1fr));
    gap: var(--s2);
  }
  .rack {
    min-width: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .rack.bad {
    border-color: var(--bad);
  }
  .rack.mute {
    border-style: dashed;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--s2);
    margin-bottom: var(--s1);
  }
  .tot {
    flex: 1 0 100%;
    font-size: var(--t1);
    color: var(--muted);
  }
  .pill {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
  }
  .pill.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .pill.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .pill.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .broker {
    display: grid;
    grid-template-columns: 4.4rem minmax(0, 1fr) 6.2rem;
    align-items: center;
    gap: var(--s1);
    width: 100%;
    padding: var(--s1);
    border: 0;
    border-top: 1px solid var(--border);
    background: transparent;
    color: inherit;
    font-family: inherit;
    font-size: var(--t2);
    text-align: left;
    cursor: pointer;
  }
  .broker.on {
    background: var(--accent-soft);
  }
  .name {
    display: flex;
    flex-direction: column;
    min-width: 0;
    line-height: 1.25;
  }
  .name span {
    font-size: var(--t1);
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .name .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .bars {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .bar u {
    display: block;
    height: 8px;
    border-radius: var(--r1);
    background: var(--surface-2);
    overflow: hidden;
  }
  .bar.after u {
    height: 10px;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--border-strong);
    position: relative;
  }
  .bar s {
    position: absolute;
    inset: 0 auto 0 0;
    background: var(--muted);
  }
  .bar.after i {
    background: color-mix(in srgb, var(--accent) 40%, var(--surface-2));
  }
  .bar.after s {
    background: var(--accent);
  }
  .bar.gone u {
    outline: 1px dashed var(--bad);
    outline-offset: -1px;
  }
  .bar.silent i,
  .bar.silent s {
    background: repeating-linear-gradient(135deg, var(--border-strong) 0 3px, transparent 3px 6px);
  }
  .delta {
    display: flex;
    flex-direction: column;
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .legend {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
</style>
