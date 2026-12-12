<script lang="ts">
  // The clusters as cards, one per cluster, and the card that adds one: its name, its brokers, the transport and the gestures it opens, its
  // guard. A long name is cut (the whole of it on hover), and only two brokers are cited.
  import { t, tn } from '../../lib/i18n';
  import * as sum from '../../lib/clusterForm';
  import { itemPath, type SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, onopen, onadd }: { form: SettingsForm; onopen: (i: number) => void; onadd: () => void } = $props();

  const items = $derived(form.list('') as Record<string, unknown>[]);
</script>

<div class="cards" data-testid="settings-clusters-cards">
  {#each items as c, i (c)}
    {@const at = itemPath('', i)}
    {@const opens = sum.opensOf(c)}
    {@const approval = sum.approvalLine(c)}
    {@const errors = form.errorsUnder(at)}
    <div class="card" data-testid="settings-cluster-card:{at}" data-id={c.id ?? ''}>
      <h4><span class="nm" title={String(c.name || c.id || '')}>{c.name || c.id || t('settings.form.clusters.newOne')}</span></h4>
      <span class="small muted">{t('settings.form.clusters.idIs')} <span class="mono">{c.id || '—'}</span> · {tn('settings.form.clusters.brokers', Array.isArray(c.bootstrap) ? c.bootstrap.length : 0)}</span>
      <span class="bs mono">{sum.brokersLine(c)}</span>
      <div class="pills">
        <span class="tg ok">{sum.transportOf(c)}</span>
        {#if opens}<span class="tg open">{opens}</span>{:else}<span class="tg lock">{t('settings.form.clusters.readOnly')}</span>{/if}
        {#if approval}<span class="tg">{approval}</span>{/if}
        {#if errors > 0}<span class="tg bad" data-testid="settings-cluster-card-errors">{tn('settings.form.errors', errors)}</span>{/if}
      </div>
      <span class="small muted">{sum.guardLine(c)}</span>
      <div class="foot"><button type="button" onclick={() => onopen(i)} data-testid="settings-cluster-open:{at}">{t('settings.form.clusters.edit')}</button></div>
    </div>
  {/each}
  <div class="card addc">
    <b>{t('settings.form.clusters.add')}</b>
    <span class="small muted">{t('settings.form.clusters.addBody')}</span>
    <div class="foot"><button type="button" class="go" onclick={onadd} data-testid="settings-cluster-add">{t('settings.form.clusters.add')}</button></div>
  </div>
</div>
{#if form.error('')}<span class="ferr" role="alert" data-testid="settings-field-error">{form.error('')}</span>{/if}

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 19rem), 1fr));
    gap: var(--s2);
  }
  .card {
    display: grid;
    gap: var(--s1);
    align-content: start;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .card.addc {
    border-style: dashed;
    border-color: var(--border-strong);
    background: transparent;
  }
  h4 {
    margin: 0;
    font-size: var(--t2);
    min-width: 0;
  }
  .nm {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .small {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .bs {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .pills {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .tg {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    white-space: nowrap;
    line-height: 1.5;
  }
  .tg.ok {
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
    color: var(--ok-ink);
  }
  .tg.open {
    background: color-mix(in srgb, var(--warn) 18%, var(--surface));
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
    color: var(--warn-ink);
    font-weight: 600;
    white-space: normal;
  }
  .tg.lock {
    color: var(--muted);
  }
  .tg.bad {
    background: color-mix(in srgb, var(--bad) 12%, var(--surface));
    border-color: color-mix(in srgb, var(--bad) 50%, var(--border));
    color: var(--bad-ink);
    font-weight: 600;
  }
  .foot {
    margin-top: var(--s1);
  }
  .go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
    box-shadow: var(--go-shadow);
  }
  .ferr {
    font-size: var(--t1);
    color: var(--bad-ink);
  }
</style>
