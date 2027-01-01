<script lang="ts">
  // The cluster chosen, in the right column and alone: its name, how grave it is, its three first points, its figures in a grid, and in grey
  // what else is known of it (what catches up, what is under way, Connect, the registry, the configuration), then the ways in.
  import Ways from '../../components/frame/Ways.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import FleetOps from '../../components/fleet/FleetOps.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api/home';
  import { clusters } from '../../lib/clusters.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { lineTarget } from '../../lib/fleet';
  import { failureLabel } from '../../lib/issues';
  import { t, type Key } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { checksPath, companions, figures, resorbing, unconfigured } from './detail';
  import Line from './Line.svelte';
  import { countsOf, linesOf } from './park';
  import { fullest } from './shape';
  import { noPoint, point, sayAt, statePoint, type Words } from './says';

  let { c, body, words, onleave }: { c: FleetItem; body?: FleetBlock; words: Words; onleave: () => void } = $props();

  // Until the block comes, the lines of the list of the server stand in for it, as on the card.
  const actions = $derived(fleetView.fleet?.actions.items ?? []);
  const morning = $derived({ answer: fleetView.morning, failed: fleetView.morningFailed });
  const summary = $derived(body?.summary ?? c.summary);
  const lost = $derived(statePoint(c, words));
  const all = $derived.by(() => {
    const own = linesOf(c, body, actions).filter((l) => !(lost && l.kind === 'collection_failed'));
    return [
      ...(lost ? [{ ...lost, bad: c.state !== 'reading' && c.state !== 'never', href: null }] : []),
      ...own.map((l) => {
        const to = lineTarget(c.id, l);
        return { ...point(l, words), bad: l.severity === 'severe', href: href(to.path, to.query) };
      }),
    ];
  });
  const points = $derived(all.slice(0, 3));
  const unread = $derived(all.length ? null : noPoint(c, words));
  // How grave, by the rule of the card: only a cluster that is read says it.
  const grave = $derived(countsOf(c, body, actions));
  const info = $derived((body?.lines ?? []).filter((l) => l.severity === 'info').length);
  const catching = $derived(resorbing(summary, words));
  const GRID = ['topics', 'partitions', 'groups', 'brokers', 'racks', 'disks', 'offline', 'under_replicated', 'under_min_isr'];
  const shown = $derived([
    ...figures(c, summary, { now: Date.now(), writable: !!clusters.byId(c.id)?.actions, info, topology: body?.topology }, words),
    ...companions(c, body?.summary, morning, words).filter((r) => !r.quiet),
  ]);
  const grid = $derived(shown.filter((f) => GRID.includes(f.id)));
  const companion = $derived(shown.filter((f) => ['connect', 'registry', 'config'].includes(f.id)));
  const max = $derived(fullest(body?.topology));
  // The names of the figures are small and in lower case; the disks say the fullest one.
  const label = (id: string, text: string) => (id === 'disks' && max !== null ? t('park.side.disks', { max: Math.round(max) }) : id === 'under_min_isr' ? t('park.side.min') : text.toLocaleLowerCase(words.t('park.detail.locale')));
  // What else is known, in one grey sentence; each piece keeps its own identifier.
  const said = $derived.by(() => {
    const v = (id: string) => shown.find((f) => f.id === id);
    const out: { id: string; text: string; tone?: 'bad'; title?: string }[] = [];
    const at = (id: string, text: string) => {
      const f = v(id);
      if (f) out.push({ id, text, tone: f.tone });
    };
    const version = v('version');
    if (version && version.value !== '–' && version.value !== '-') out.push({ id: 'version', text: t('park.side.kafka', { v: version.value }), title: version.title });
    if (v('leaders_off')) out.push({ id: 'leaders_off', text: t('park.side.leaders', { n: v('leaders_off')!.value }) });
    if (v('access')) out.push({ id: 'access', text: t('park.side.readonly') });
    if (v('id')) out.push({ id: 'id', text: t('park.side.id', { id: v('id')!.value }) });
    if (v('found')) out.push({ id: 'found', text: v('found')!.value });
    if (v('read_at')) at('read_at', t('park.side.readAt', { at: v('read_at')!.value }));
    if (v('attempt')) out.push({ id: 'attempt', text: t('park.side.attempt', { at: v('attempt')!.value }) });
    if (c.partial) out.push({ id: 'partial', text: t('park.row.partial') });
    if (c.failing_since) out.push({ id: 'stale', text: t('park.row.stale', { time: sayAt(c.memo_at ?? c.failing_since) }) });
    return out;
  });
  const without = $derived(unconfigured(c, body?.summary, words));
  const checks = $derived(checksPath(c, morning, words));
  const enter = $derived(href(`/c/${enc(c.id)}`));
  const links = $derived([
    { href: enter, testid: c.state === 'unreachable' || c.state === 'never' ? `fleet-detail-open-${c.id}` : `fleet-detail-enter-${c.id}` },
    { href: href(`/c/${enc(c.id)}/alerts`), testid: `fleet-detail-alerts-${c.id}` },
    ...(checks ? [{ href: href(checks), testid: `fleet-detail-checks-${c.id}` }] : []),
  ]);
  const alerts = $derived(href(`/c/${enc(c.id)}/alerts`));
</script>

<div class="chosen" data-testid={`fleet-detail-${c.id}`}>
  <button type="button" class="back" onclick={onleave} data-testid="fleet-back">← {t('park.side.all')}<kbd>{t('park.side.esc')}</kbd></button>
  <h2 class="who"><svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true"><DrawPicto name="cluster" x={0} y={0} size={24} /></svg><span>{c.name}</span></h2>
  <p class="state">
    <span class="full">{t(`home.environment.${c.environment || 'none'}` as Key)}{c.sim ? `, ${t('home.sim')}` : ''}</span>
    {#if c.state === 'ok'}
      {#each [['act', 'bad'], ['watch', 'warn'], ['ahead', 'soon']] as [g, tone] (g)}
        {#if grave[g as 'act']}<span><i class={`pt ${tone}`}></i><b>{grave[g as 'act']}</b> {t(`park.gravity.${g}` as Key)}</span>{/if}
      {/each}
    {/if}
    {#if info}<span>{t('park.side.info', { n: info })}</span>{/if}
  </p>
  {#if unread}<p class="no">{unread}</p>{/if}
  {#if points.length}
    <div class="box" data-ways>
      {#each points as p, i (i)}
        <Line picto={p.picto} href={p.href ?? undefined} label={p.text} bad={p.bad} />
      {/each}
      {#if all.length > 3}<Line picto="bell" href={alerts} label={t('park.side.alerts', { n: all.length - 3 })} />{/if}
    </div>
  {/if}
  {#if c.state !== 'ok' && c.error}<p class="no" data-testid={`fleet-detail-cause-${c.id}`}>{failureLabel(c.error)}</p>{/if}
  {#if grid.length}
    <div class="grid">
      {#each grid as f (f.id)}
        <div class:bad={f.tone === 'bad'} title={f.title} data-testid={`fleet-detail-${f.id}-${c.id}`}><b>{f.value}</b><span>{label(f.id, f.label)}</span></div>
      {/each}
    </div>
  {/if}
  {#if said.length}
    <p class="no">{#each said as piece, i (piece.id)}{i ? ', ' : ''}<span class:bad={piece.tone === 'bad'} title={piece.title} data-testid={`fleet-detail-${piece.id}-${c.id}`}>{piece.text}</span>{/each}</p>
  {/if}
  {#each companion as f (f.id)}
    <p class="no">{f.label}&nbsp;: <span class:bad={f.tone === 'bad'} title={f.title} data-testid={`fleet-detail-${f.id}-${c.id}`}>{f.value}</span></p>
  {/each}
  {#if without}<p class="no" data-testid={`fleet-detail-unconfigured-${c.id}`}>{without}</p>{/if}
  {#if catching}
    <div class="catching">
      <Ways ways={[{ href: href(`/c/${enc(c.id)}/g/${encodeURIComponent(catching.group)}`), name: catching.text, more: catching.more || undefined, under: [{ text: catching.group }], testid: `fleet-resorbing-${c.id}` }]} />
    </div>
  {/if}
  {#if body && body.operations.length}
    <div class="ops" data-testid={`fleet-detail-ops-${c.id}`}>
      <b>{t('park.detail.operations')}</b>
      <FleetOps {c} operations={body.operations} />
    </div>
  {/if}
  <div class="ways"><Ways ways={links} /></div>
</div>

<style>
  .back {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    margin: 0 0 var(--s3);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    box-shadow: none;
    color: var(--accent);
    font-family: inherit;
    font-size: var(--t2);
    cursor: pointer;
  }
  kbd {
    margin-left: auto;
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface-2);
    color: var(--muted);
    font-family: inherit;
    font-size: var(--t2);
  }
  .who {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
    margin: 0 0 var(--s1);
    font-size: var(--t3);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .who svg {
    flex: none;
  }
  .state {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0 0 var(--s3);
    font-size: var(--t2);
    color: var(--muted);
  }
  .state span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .state .full {
    flex-basis: 100%;
  }
  .state b {
    color: var(--text);
  }
  .pt {
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: var(--warn);
  }
  .pt.bad {
    background: var(--bad);
  }
  .pt.soon {
    background: repeating-linear-gradient(135deg, var(--up-ink) 0 2px, color-mix(in srgb, var(--up-ink) 25%, var(--surface)) 2px 4px);
  }
  .box {
    margin: 0 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr 1fr;
    margin: var(--s3) 0;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    overflow: hidden;
  }
  .grid div {
    min-width: 0;
    padding: var(--s1) var(--s1) var(--s1) var(--s2);
    background: var(--surface);
    box-shadow: inset -1px -1px 0 var(--border);
  }
  .grid b {
    display: block;
    overflow: hidden;
    font-size: var(--t3);
    font-weight: 600;
    line-height: 17px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .grid span {
    display: block;
    font-size: var(--t1);
    line-height: 15px;
    color: var(--muted);
  }
  .grid .bad b {
    color: var(--bad-ink);
  }
  .no {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
    line-height: 16px;
    color: var(--muted);
  }
  .no .bad {
    color: var(--bad-ink);
  }
  .catching,
  .ways {
    margin-top: var(--s3);
  }
  .ops {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-top: var(--s2);
    font-size: var(--t2);
  }
</style>
