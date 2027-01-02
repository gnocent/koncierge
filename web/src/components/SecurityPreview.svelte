<script lang="ts">
  // What a plan on the security would do, for its preview and for the journal.
  // ACLs: the exact entries, then who gains and who loses which right, by the
  // difference of the effective rights before and after. An account: its
  // credentials before and after, never a secret. A quota: its limits before
  // and after.
  import type { ACL, ACLView, Grant, QuotaView, RightsRow, SCRAMView } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { limitText } from '../lib/security';
  import AclCopyDraw from './AclCopyDraw.svelte';

  let { kind, before, after }: { kind: string; before?: unknown; after?: unknown } = $props();

  const acls = $derived(kind.startsWith('acl.') ? (after as ACLView | undefined) : undefined);
  const creating = $derived(kind === 'acl.create');

  const grant = (g: Grant) => (g.host ? `${g.operation} (${t('security.right.from', { host: g.host })})` : g.operation);

  /** The resources of a row, in words: one by its name, several that a prefix or the wildcard covers, or names to come. */
  function resource(r: RightsRow): string {
    const type = tk(`plan.rights.type.${r.resource_type}`, {}, r.resource_type);
    if (r.count === 1) return `${type} ${r.name}`;
    const prefix = r.pattern === 'prefixed';
    if (r.count === 0) return prefix ? t('plan.rights.future', { type, name: r.name }) : t('plan.rights.futureAll', { type });
    const many = tn(`plan.rights.many.${r.resource_type === 'group' ? 'group' : 'topic'}` as 'plan.rights.many.topic', r.count);
    return prefix ? t('plan.rights.prefixed', { many, name: r.name }) : t('plan.rights.every', { many });
  }

  const aclLine = (a: ACL) => `${a.resource_type} ${a.name}`;

  const scramBefore = $derived(kind.startsWith('scram.') ? ((before ?? { exists: false, mechanisms: [] }) as SCRAMView) : undefined);
  const scramAfter = $derived(kind.startsWith('scram.') ? ((after ?? { exists: false, mechanisms: [] }) as SCRAMView) : undefined);
  const credential = (m: { mechanism: string; iterations: number }) => `${m.mechanism} · ${t('plan.scram.iterations', { n: num(m.iterations) })}`;

  const quota = $derived(kind.startsWith('quota.') ? { was: (before as QuotaView | undefined)?.values ?? {}, will: (after as QuotaView | undefined)?.values ?? {} } : undefined);
  const keys = $derived(quota ? [...new Set([...Object.keys(quota.was), ...Object.keys(quota.will)])].sort() : []);
</script>

{#if acls}
  {#if acls.copy}
    <!-- A copy is drawn, each ACL of the source across to the other account: the drawing says what is written and what is held already. -->
    <AclCopyDraw copy={acls.copy} stopped={!acls.rights} />
  {:else}
    <h4>{t(creating ? 'plan.acl.create' : 'plan.acl.delete', { n: acls.bindings.length })}</h4>
  {/if}
  {#if acls.bindings.length && !acls.copy}
    <table class="data dense" data-testid="plan-acl-bindings">
      <thead>
        <tr>
          <th>{t('security.col.type')}</th>
          <th>{t('security.col.name')}</th>
          <th>{t('security.col.principal')}</th>
          <th>{t('security.col.host')}</th>
          <th>{t('security.col.operation')}</th>
          <th>{t('security.col.permission')}</th>
        </tr>
      </thead>
      <tbody>
        {#each acls.bindings as a, i (i)}
          <tr data-testid="plan-acl-binding" data-principal={a.principal} data-operation={a.operation} data-permission={a.permission}>
            <td class="mono">{a.resource_type}</td>
            <td class="mono">{a.name}{#if a.pattern === 'prefixed'} <span class="badge">{t('security.prefixed')}</span>{/if}</td>
            <td class="mono">{a.principal}</td>
            <td class="mono">{a.host}</td>
            <td class="mono">{a.operation}</td>
            <td><span class="perm {a.permission}">{a.permission === 'deny' ? '✕ ' : ''}{a.permission}</span></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  {#if acls.skipped?.length && !acls.copy}
    <p class="muted small" data-testid="plan-acl-skipped">{tn(creating ? 'plan.acl.skipped.create' : 'plan.acl.skipped.delete', acls.skipped.length)}: {acls.skipped.map(aclLine).slice(0, 5).join(', ')}{acls.skipped.length > 5 ? '…' : ''}</p>
  {/if}

  {#if acls.rights}<h4>{t('plan.rights.title')}</h4>{/if}
  {#if acls.rights?.rows.length}
    <table class="data dense" data-testid="plan-rights">
      <thead>
        <tr><th>{t('security.col.principal')}</th><th>{t('plan.rights.resource')}</th><th>{t('plan.rights.gains')}</th><th>{t('plan.rights.losses')}</th></tr>
      </thead>
      <tbody>
        {#each acls.rights.rows as r, i (i)}
          <tr data-testid="plan-rights-row" data-principal={r.principal} data-resource={r.name} data-gains={r.gains.map((g) => g.operation).join(',')} data-losses={r.losses.map((g) => g.operation).join(',')}>
            <td class="mono">{r.principal}{#if r.principal === 'User:*'}{' '}<span class="muted small">{t('security.access.everyone')}</span>{/if}</td>
            <td class="name">
              {resource(r)}
              {#if r.count > 1 && r.sample?.length}<span class="muted small sample">{r.sample.join(', ')}{r.count > r.sample.length ? ', …' : ''}</span>{/if}
            </td>
            <td>{#each r.gains as g (grant(g))}<span class="chip gain" data-testid="plan-gain">+ {grant(g)}</span>{/each}</td>
            <td>{#each r.losses as g (grant(g))}<span class="chip loss" data-testid="plan-loss">− {grant(g)}</span>{/each}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if acls.rights.total > acls.rights.rows.length}<p class="muted small">{t('plan.rights.more', { n: num(acls.rights.total - acls.rights.rows.length) })}</p>{/if}
  {:else if acls.rights}
    <p class="muted" data-testid="plan-rights-none">{t('plan.rights.none')}</p>
  {/if}
{:else if scramBefore && scramAfter}
  <dl data-testid="plan-scram">
    <dt>{t('action.before')}</dt>
    <dd data-testid="plan-scram-before">{#if scramBefore.mechanisms.length}{scramBefore.mechanisms.map(credential).join(' · ')}{:else}<span class="muted">{t('plan.scram.none')}</span>{/if}</dd>
    <dt>{t('action.after')}</dt>
    <dd class="strong" data-testid="plan-scram-after">{#if scramAfter.mechanisms.length}{scramAfter.mechanisms.map(credential).join(' · ')}{:else}<span class="muted">{t('plan.scram.none')}</span>{/if}</dd>
  </dl>
{:else if quota}
  <table class="data dense" data-testid="plan-quota">
    <thead>
      <tr><th>{t('plan.quota.key')}</th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
    </thead>
    <tbody>
      {#each keys as k (k)}
        <tr data-testid={`plan-quota-${k}`} data-before={quota.was[k] ?? ''} data-after={quota.will[k] ?? ''}>
          <td class="mono">{k}</td>
          <td>{quota.was[k] === undefined ? t('plan.quota.unset') : limitText(k, quota.was[k])}</td>
          <td class="strong">{quota.will[k] === undefined ? t('plan.quota.unset') : limitText(k, quota.will[k])}</td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}

<style>
  h4 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .small {
    font-size: var(--t1);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .name {
    white-space: normal;
    word-break: break-all;
  }
  .sample {
    margin-left: var(--s1);
  }
  .perm.deny {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .perm.allow {
    color: var(--ok-ink);
  }
  .chip {
    display: inline-block;
    margin: 0 var(--s1) 0 0;
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
    line-height: 1.5;
  }
  .chip.gain {
    color: var(--ok-ink);
    border-color: color-mix(in srgb, var(--ok) 45%, transparent);
    background: color-mix(in srgb, var(--ok) 10%, transparent);
  }
  .chip.loss {
    color: var(--bad-ink);
    border-color: color-mix(in srgb, var(--bad) 45%, transparent);
    background: color-mix(in srgb, var(--bad) 10%, transparent);
  }
  dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
  }
  .strong {
    font-weight: 600;
  }
</style>
