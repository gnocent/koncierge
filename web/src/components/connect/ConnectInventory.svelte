<script lang="ts">
  // The inventory of a Connect cluster (figure 7c): two zones folded under the workers, the internal topics and the risky configurations.
  // Each zone says its count as a bar before it opens; everything comes from the last readings (the route never asks Connect). What is not read
  // is said so, never "none".
  import type { ConnectInternalTopics, ConnectRisk } from '../../lib/api';
  import { enc } from '../../lib/api/http';
  import { middleCut } from '../../lib/connect';
  import { duration, num } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { clusters } from '../../lib/clusters.svelte';
  import { session } from '../../lib/session.svelte';
  import { href } from '../../lib/router.svelte';
  import ConnectPlugins from './ConnectPlugins.svelte';

  let { cluster, connect, internal, risks, judged = true, link }: { cluster: string; connect: string; internal: ConnectInternalTopics | null; risks: ConnectRisk[]; judged?: boolean; link: (connector: string) => string } = $props();
  let open = $state({ internal: false, risks: false });

  // A configuration not read is "not verified", counted apart: it is not a defect found.
  const defects = $derived(internal?.items.reduce((n, i) => n + i.defects.filter((d) => d.code !== 'config_unread').length, 0) ?? 0);
  const unverified = $derived(internal?.items.filter((i) => i.defects.some((d) => d.code === 'config_unread')).length ?? 0);
  const topicHref = (topic: string) => `/c/${enc(cluster)}/t/${enc(topic)}`;
  const str = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '');
  const withs = (v: unknown) => (Array.isArray(v) ? v.join(', ') : '');
  const connectors = $derived(new Set(risks.map((r) => r.connector)).size);
  const codes = $derived(Object.entries(risks.reduce<Record<string, number>>((m, r) => ({ ...m, [r.code]: (m[r.code] ?? 0) + 1 }), {})));
</script>

<div class="inv" data-testid="connect-inventory">
  <section data-testid="connect-inventory-internal" data-defects={defects}>
    <button type="button" class="head" aria-expanded={open.internal} onclick={() => (open.internal = !open.internal)} data-testid="connect-inventory-internal-toggle">
      <b>{t('connect.inv.internal')}</b>
      <span class="small" class:muted={!defects && !unverified}>
        {#if !internal}{t('connect.inv.unread')}{:else if !internal.found}{t('connect.inv.reason.' + (internal.reason ?? 'none') as Key)}{:else}{#if defects || !unverified}{defects ? tn('connect.inv.defects', defects) : t('connect.inv.sound')}{/if}{#if defects && unverified}{' · '}{/if}{#if unverified}{tn('connect.inv.unverified', unverified)}{/if}{/if}
      </span>
      {#if internal?.found}<span class="bar" aria-hidden="true">{#each internal.items as i (i.role)}<i class:bad={i.defects.some((d) => d.code !== 'config_unread')}></i>{/each}</span>{/if}
    </button>
    {#if internal && !internal.found && internal.reason === 'ambiguous'}
      {#if session.info?.super}
        <a class="go small" href={href('/settings', { section: 'clusters' })} data-testid="connect-inventory-declare">{t('connect.inv.declare')} ↗</a>
      {:else}
        <p class="small muted" data-testid="connect-inventory-declare-ask">{t('connect.inv.declareAsk')}</p>
      {/if}
    {/if}
    {#if open.internal && internal?.found}
      <p class="small muted" data-testid="connect-inventory-byname">{t(internal.declared ? 'connect.inv.byDeclared' : 'connect.inv.byName')}</p>
      <ul>
        {#each internal.items as i (i.role)}
          <li data-testid="connect-inventory-topic">
            <span data-role={i.role}>
              {#if i.defects.some((d) => d.code === 'absent')}
                <span class="mono" title={i.topic}>{middleCut(i.topic)}</span>
              {:else}
                <a class="mono" href={topicHref(i.topic)} title={i.topic}>{middleCut(i.topic)}<span class="go" aria-hidden="true">↗</span></a>
              {/if}
              <span class="muted small">{t(`connect.inv.role.${i.role}` as Key)}</span>
            </span>
            {#each i.defects as d (d.code)}<p class="small" data-testid="connect-inventory-defect" data-code={d.code}>{t(`connect.inv.defect.${d.code}` as Key, { topic: i.topic, n: num(d.value ?? 0) })}</p>{/each}
            {#if i.defects.some((d) => d.code === 'replication')}
              <a class="go small" href={topicHref(i.topic)} data-testid="connect-inventory-raise">{t('connect.inv.raise')} ↗</a>
            {/if}
            {#if !i.defects.length}<p class="small muted">{t('connect.inv.sound')}</p>{/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
  <section data-testid="connect-inventory-risks" data-risks={risks.length}>
    <button type="button" class="head" aria-expanded={open.risks} onclick={() => (open.risks = !open.risks)} data-testid="connect-inventory-risks-toggle">
      <b>{t('connect.inv.risks')}</b>
      <span class="small" class:muted={!risks.length}>{risks.length ? tn('connect.inv.connectors', connectors) : t(judged ? 'connect.inv.noRisk' : 'connect.inv.noRiskUnread')}{#if risks.length && !judged}{' · '}{t('connect.inv.partlyJudged')}{/if}</span>
      {#if risks.length}<span class="bar" aria-hidden="true">{#each codes as [c, n] (c)}<i class="bad" style="flex:{n}" title="{c} {n}"></i>{/each}</span>{/if}
    </button>
    {#if open.risks}
      {#if !risks.length}
        <p class="small muted" data-testid="connect-inventory-risks-none">{t('connect.inv.noRiskWhy')}</p>
      {:else}
        <ul>
          {#each risks as r (r.connector + r.code)}
            <li data-testid="connect-inventory-risk" data-code={r.code}>
              <a class="mono" href={link(r.connector)} title={r.connector}>{middleCut(r.connector)}<span class="go" aria-hidden="true">↗</span></a>
              <p class="small">
                {t(`connect.inv.risk.${r.code}` as Key, {
                  topic: str(r.values?.topic),
                  max: str(r.values?.tasks_max),
                  n: str(r.values?.partitions),
                  keep: duration(Number(r.values?.retention_ms ?? 0)),
                  replication: String(r.values?.replication ?? ''),
                  want: String(r.values?.want ?? ''),
                  group: str(r.values?.group),
                  with: withs(r.values?.with),
                  converter: str(r.values?.converter),
                  subject: str(r.values?.subject),
                })}
              </p>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
  </section>
  {#if clusters.roleOn(cluster) === 'operator'}<ConnectPlugins {cluster} {connect} />{/if}
</div>

<style>
  .inv {
    margin-top: var(--s2);
  }
  section {
    border-top: 1px solid var(--border, transparent);
    padding: var(--s1) 0;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    cursor: pointer;
    text-align: left;
  }
  .bar {
    display: flex;
    gap: var(--s1);
    width: 6rem;
    height: 8px;
  }
  .bar i {
    flex: 1;
    border-radius: var(--r1);
    background: var(--ok, #3a8);
  }
  .bar i.bad {
    background: var(--warn, #c80);
  }
  ul {
    list-style: none;
    margin: var(--s1) 0;
    padding: 0 0 0 var(--s2);
  }
  p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
