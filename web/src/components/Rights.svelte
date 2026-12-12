<script lang="ts">
  // The rights that the ACLs make of a principal on a resource: a chip per
  // operation, allowed or denied, and per host where the effect differs. The
  // ACLs that decide a right are in its bubble. Not the colour alone: a denial
  // is marked with a cross.
  import type { Effect, Right } from '../lib/api';
  import { t } from '../lib/i18n';
  import { aclText } from '../lib/security';
  import { tip } from '../lib/tip';

  let { rights }: { rights: Right[] } = $props();

  const decided = (r: Right) => t('security.right.decided', { acls: r.acls.map(aclText).join(' | ') });
  const mark = (e: Effect) => (e === 'deny' ? '✕' : '✓');

  interface Chip {
    key: string;
    op: string;
    effect: Effect;
    host?: string;
    why: string;
  }
  // The effect from the hosts that no ACL names, then the hosts that differ.
  const chips = $derived<Chip[]>(
    rights.flatMap((r) => [
      ...(r.effect === 'none' ? [] : [{ key: r.operation, op: r.operation, effect: r.effect, why: decided(r) }]),
      ...(r.hosts ?? []).map((h) => ({ key: `${r.operation}@${h.host}`, op: r.operation, effect: h.effect, host: h.host, why: decided(r) })),
    ]),
  );
</script>

<span class="rights">
  {#each chips as c (c.key)}
    <span class="right {c.effect}" data-op={c.op} data-effect={c.effect} data-host={c.host} use:tip={c.why}>
      <b aria-hidden="true">{mark(c.effect)}</b>
      {c.op}{#if c.host}<small>{t('security.right.from', { host: c.host })}</small>{/if}
      <span class="sr">{c.effect}</span>
    </span>
  {/each}
</span>

<style>
  .rights {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s1);
  }
  .right {
    display: inline-flex;
    align-items: baseline;
    gap: var(--s1);
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
    line-height: 1.5;
  }
  .right b {
    font-size: var(--t1);
  }
  .right small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .right.allow {
    color: var(--ok-ink);
    border-color: color-mix(in srgb, var(--ok) 45%, transparent);
    background: color-mix(in srgb, var(--ok) 10%, transparent);
  }
  .right.deny {
    color: var(--bad-ink);
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    background: color-mix(in srgb, var(--bad) 10%, transparent);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
</style>
