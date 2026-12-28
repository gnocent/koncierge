<script lang="ts">
  // The cluster chosen, in the right column: its three first points, its figures, what catches up and what is under way, and the ways
  // in. One that is not read says why, and dates what it still shows.
  import See from '../../components/frame/See.svelte';
  import Ways from '../../components/frame/Ways.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import FleetOps from '../../components/fleet/FleetOps.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api/home';
  import { clusters } from '../../lib/clusters.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { lineTarget } from '../../lib/fleet';
  import { failureLabel } from '../../lib/issues';
  import { t } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { checksPath, companions, figures, resorbing, unconfigured } from './detail';
  import { noPoint, point, problems, sayAt, statePoint, type Words } from './says';

  let { c, body, words }: { c: FleetItem; body?: FleetBlock; words: Words } = $props();

  const lines = $derived(body?.lines ?? []);
  const morning = $derived({ answer: fleetView.morning, failed: fleetView.morningFailed });
  const summary = $derived(body?.summary ?? c.summary);
  const points = $derived.by(() => {
    const lost = statePoint(c, words);
    const own = problems(lines).filter((l) => !(lost && l.kind === 'collection_failed'));
    return [
      ...(lost ? [{ ...lost, bad: c.state !== 'reading' && c.state !== 'never', href: null }] : []),
      ...own.map((l) => {
        const to = lineTarget(c.id, l);
        return { ...point(l, words), bad: l.severity === 'severe', href: href(to.path, to.query) };
      }),
    ].slice(0, 3);
  });
  const unread = $derived(points.length ? null : noPoint(c, words));
  const catching = $derived(resorbing(summary, words));
  const rows = $derived(
    [
      ...figures(c, summary, { now: Date.now(), writable: !!clusters.byId(c.id)?.actions, info: lines.filter((l) => l.severity === 'info').length, topology: body?.topology }, words),
      ...companions(c, body?.summary, morning, words).filter((r) => !r.quiet),
    ].map((r) => ({ label: r.label, value: r.value, tone: r.tone, title: r.title, testid: `fleet-detail-${r.id}-${c.id}` })),
  );
  const without = $derived(unconfigured(c, body?.summary, words));
  const checks = $derived(checksPath(c, morning, words));
  const enter = $derived(href(`/c/${enc(c.id)}`));
  const links = $derived([
    { href: enter, testid: c.state === 'unreachable' || c.state === 'never' ? `fleet-detail-open-${c.id}` : `fleet-detail-enter-${c.id}` },
    { href: href(`/c/${enc(c.id)}/alerts`), testid: `fleet-detail-alerts-${c.id}` },
    ...(checks ? [{ href: href(checks), testid: `fleet-detail-checks-${c.id}` }] : []),
  ]);
</script>

<div class="chosen" data-testid={`fleet-detail-${c.id}`}>
  <ObjectDetail icon="cluster" title={c.name} {rows} {links}>
    {#if unread}<p>{unread}</p>{/if}
    {#if c.failing_since}<p data-testid={`fleet-detail-stale-${c.id}`}>{t('park.row.stale', { time: sayAt(c.memo_at ?? c.failing_since) })}</p>{/if}
    {#if points.length}
      <ul class="box" data-ways>
        {#each points as p, i (i)}
          <li class:bad={p.bad}>
            {#if p.href}<See row href={p.href} name={p.text} />{:else}<span><svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><DrawPicto name={p.picto} x={0} y={0} size={24} /></svg>{p.text}</span>{/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if c.state !== 'ok' && c.error}<p data-testid={`fleet-detail-cause-${c.id}`}>{failureLabel(c.error)}</p>{/if}
    {#snippet below()}
      {#if without}<p class="without" data-testid={`fleet-detail-unconfigured-${c.id}`}>{without}</p>{/if}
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
    {/snippet}
  </ObjectDetail>
</div>

<style>
  .box {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  li + li {
    border-top: 1px solid var(--border);
  }
  li > span {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-height: 28px;
    padding: var(--s1) var(--s2);
    overflow-wrap: anywhere;
  }
  li svg {
    flex: none;
  }
  li.bad,
  li.bad :global(b) {
    color: var(--bad-ink);
  }
  .catching {
    margin-bottom: var(--s2);
  }
  p {
    margin: 0 0 var(--s2);
  }
  .without {
    color: var(--muted);
  }
  .ops {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-bottom: var(--s2);
  }
</style>
