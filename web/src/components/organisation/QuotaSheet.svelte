<script lang="ts">
  // The sheet of a quota, in the column of the right of Security: its limits as gauges (the tick is the default of the type of entity),
  // the defaults that apply, and the way to the rights of the principal it names. Read, never written.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import type { GaugeRow, QuotaGauges } from '../../lib/quotaGauges';
  import { limitText } from '../../lib/security';
  import { t } from '../../lib/i18n';

  let { gauges, row, id, journal, principalHref, isDefault }: { gauges: QuotaGauges | null; row: GaugeRow | null; id: string; journal: string; principalHref: (p: string) => string; isDefault?: boolean } = $props();

  const name = $derived(row ? row.entity.map((p) => `${p.type} ${p.name === '' ? t('security.quotas.default') : p.name}`).join(' + ') : id);
  // The principal a quota names: the user of its entity, when it has a name.
  const user = $derived(row?.entity.find((p) => p.type === 'user' && p.name !== '')?.name ?? null);

  // The rights of the principal open its sheet on the same screen (« In this screen »); the journal leaves it (« Open »).
  const ici = $derived<Entree[]>(user ? [{ key: 'rights', picto: 'people', label: t('security.quota.rights'), href: principalHref(`User:${user}`), testid: 'quota-sheet-rights' }] : []);
  const ouvrir = $derived<Entree[]>([{ key: 'journal', picto: 'journal', label: t('security.sheet.journal'), href: journal, testid: 'quota-sheet-journal' }]);
</script>

<div data-testid="quota-sheet" data-entity={id}>
  <h2 class="head mono" data-testid="quota-sheet-name">{name}</h2>
  {#if !row}
    <p class="muted" data-testid="quota-sheet-gone">{t('security.quota.gone')}</p>
  {:else}
    {#if isDefault ?? row.isDefault}<p class="muted small" data-testid="quota-sheet-kind" data-kind="default">{t('security.quota.isDefault')}</p>{/if}
    <dl class="kv">
      {#each row.cells as c (c.key)}
        <dt class="mono">{c.key}</dt>
        <dd data-testid="quota-sheet-limit" data-key={c.key}>
          {#if c.value !== null}
            <span class="bar"><i style:width="{Math.max(3, c.share)}%"></i>{#if c.fallbackShare !== null}<u style:left="{c.fallbackShare}%"></u>{/if}</span>
            <b>{limitText(c.key, c.value)}</b>
          {:else if c.inherited && c.fallback !== null}
            <span class="bar her"><i style:width="{c.share}%"></i></span>
            <span class="muted">{t('security.quota.inheritsOf', { value: limitText(c.key, c.fallback) })}</span>
          {:else}
            <span class="muted">{t('security.quotas.noLimit')}</span>
          {/if}
          {#if c.value !== null && c.fallback !== null}<span class="muted small" data-testid="quota-sheet-default"> · {t('security.quotas.defaultIs', { value: limitText(c.key, c.fallback) })}</span>{/if}
        </dd>
      {/each}
    </dl>
  {/if}
  <div class="go"><ObjectMenu {ici} {ouvrir} cle={`q:${id}`} titre={`${name} · ${t('security.menu.quota')}`} testid="quota-sheet-menu" /></div>
</div>

<style>
  .head {
    margin: var(--s2) 0;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .kv {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: var(--s2) var(--s3);
    margin: 0;
  }
  .kv dt {
    color: var(--muted);
    font-size: var(--t1);
  }
  .kv dd {
    margin: 0;
    min-width: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .bar {
    position: relative;
    display: block;
    height: 6px;
    margin-bottom: var(--s1);
    border-radius: var(--r1);
    background: var(--border);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .bar.her i {
    background: repeating-linear-gradient(45deg, var(--border-strong) 0 3px, transparent 3px 6px);
    border: 1px solid var(--border-strong);
  }
  .bar u {
    position: absolute;
    top: -3px;
    width: 2px;
    height: 12px;
    background: var(--text);
    text-decoration: none;
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
