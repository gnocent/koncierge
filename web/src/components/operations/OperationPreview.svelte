<script lang="ts">
  import { operationFailure } from '../../lib/operationError';
  // What the declaration would do, before any click: the units, for each one whether the alert of its loss will be expected (nothing
  // sent) or will go out, the topics whose minimum equals their factor, the state the cluster starts from. Computed by the server
  // from the collection: nothing is read from the cluster, nothing is written.
  import { untrack } from 'svelte';
  import { api, type OperationBody, type OperationPreview } from '../../lib/api';
  import { dateTime, duration, num } from '../../lib/format';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { kindLabel } from '../../lib/operations';
  import Icon from '../Icon.svelte';

  let { cluster, body, topics }: { cluster: string; body: OperationBody; topics: string } = $props();

  let preview = $state.raw<OperationPreview | null>(null);
  let failure = $state('');
  let timer: ReturnType<typeof setTimeout> | undefined;

  // Computed again at each choice, a moment after the last one.
  $effect(() => {
    const [c, b] = [cluster, body];
    untrack(() => {
      clearTimeout(timer);
      timer = setTimeout(async () => {
        try {
          const p = await api.operationPreview(c, b);
          preview = p;
          failure = '';
        } catch (e) {
          failure = operationFailure(e);
        }
      }, 250);
    });
    return () => clearTimeout(timer);
  });

  const units = $derived(preview?.units ?? []);
  const goes = $derived(units.filter((u) => !u.expected));
  const lost = $derived(t(`operation.preview.goes${body.unit === 'machine' ? '' : `.${body.unit}`}` as Key, { n: '{n}' }));
  const every = $derived(t(`operation.every${body.parallel === 2 ? '2' : ''}.${body.unit}` as Key));
  const lossOf = (n: number) => lost.replace('{n}', num(n));
</script>

<div class="preview" data-testid="operation-preview">
  {#if failure}
    <p class="banner warn" role="alert">{failure}</p>
  {:else if !preview}
    <p class="muted small">{t('operation.preview.loading')}</p>
  {:else}
    <p class="sum" data-testid="operation-preview-sum">
      <b>{t('operation.preview.sum', { count: tn(`operation.preview.noun.${body.unit}` as PluralKey, units.length), every })}</b>
      <span class="muted">{tn('operation.scope.some' as PluralKey, body.brokers.length)}</span>
      {#if preview.usual_ms > 0}
        <span>· {t('operation.preview.usual', { usual: duration(preview.usual_ms), total: duration(preview.usual_ms * Math.ceil(units.length / body.parallel)) })}</span>
      {:else}
        <span class="muted">· {t('operation.preview.nousual')}</span>
      {/if}
    </p>

    {#if preview.overlap}
      <p class="co warn" role="alert" data-testid="operation-preview-overlap">
        <Icon name="bolt" size={16} />
        <span>{t('operation.preview.overlap', { kind: kindLabel(preview.overlap.kind), from: dateTime(preview.overlap.start), to: dateTime(preview.overlap.end) })}</span>
      </p>
    {/if}

    <div class="held">
      <div data-testid="operation-preview-expected">
        <b class="ok-ink">{t('operation.preview.held')}</b>
        <ul>
          <li>{t('operation.preview.held.1')}</li>
          <li>{t('operation.preview.held.2')}</li>
          <li>{t('operation.preview.held.3')}</li>
          <li>{t('operation.preview.held.4')}</li>
        </ul>
        <p class="small muted">{t('operation.preview.held.note', { kind: kindLabel(body.kind) })}</p>
        <p class="small muted" data-testid="operation-preview-late">{t('operation.preview.held.late')}</p>
      </div>
      <div data-testid="operation-preview-sent">
        <b class="bad-ink">{t('operation.preview.sent')}</b>
        <ul>
          <li>{t('operation.preview.sent.1')}</li>
          <li>{t('operation.preview.sent.2')}</li>
          <li>{t('operation.preview.sent.3')}</li>
        </ul>
      </div>
    </div>

    <div class="units" data-testid="operation-preview-units">
      <span class="muted small">{t('operation.preview.perUnit')}</span>
      <ul class="small">
        {#each units as u (u.unit)}
          <li data-unit={u.unit} data-expected={u.expected}>
            <span class="mono">{u.unit}</span>&nbsp;:
            {#if u.expected}
              <span class="ok-ink">{t('operation.preview.expected')}</span>
            {:else}
              <b class="bad-ink" data-testid="operation-preview-goes">{lossOf(u.under_min_isr + u.offline)}</b>
            {/if}
          </li>
        {/each}
      </ul>
    </div>

    {#if preview.structural?.length}
      <div class="co warn" data-testid="operation-preview-structural">
        <Icon name="bolt" size={18} />
        <div>
          <b>{t('operation.preview.structural.title', { n: preview.structural.length })}</b>
          <p>
            {t('operation.preview.structural.text', { topics: preview.structural.map((s) => s.name).join(', ') })}
            <a href={topics}>{t('operation.preview.structural.link')}</a>
          </p>
        </div>
      </div>
    {/if}

    {@const reserve = preview.safe && !!preview.units?.some((u) => u.quorum_unplaced)}
    <div class="co {preview.safe && !reserve ? 'ok' : 'warn'}" data-testid="operation-preview-safe" data-safe={preview.safe}>
      <Icon name={preview.safe && !reserve ? "check" : "bolt"} size={18} />
      <div>
        <b>{preview.safe ? t('operation.preview.safe') : t('operation.preview.unsafe')}{reserve ? ` ${t('operation.advice.reserve')}` : ''}</b>
        <p>{t('operation.preview.before', { brokers: preview.before.brokers, offline: num(preview.before.offline), under: num(preview.before.under_min_isr), replicated: num(preview.before.under_replicated) })}</p>
      </div>
    </div>
    {#if goes.length === 0 && units.length}<span hidden data-testid="operation-preview-all-expected"></span>{/if}
  {/if}
</div>

<style>
  .preview {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .sum {
    margin: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .held {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(18rem, 1fr));
    gap: var(--s2);
    font-size: var(--t1);
  }
  .held ul,
  .units ul {
    margin: var(--s1) 0;
    padding-left: var(--s4);
  }
  .units ul {
    list-style: none;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
  }
  .ok-ink {
    color: var(--ok-ink);
  }
  .bad-ink {
    color: var(--bad-ink);
  }
  .co {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    margin: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .co p {
    margin: var(--s1) 0 0;
  }
  .co.warn {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
  .co.ok {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 8%, transparent);
  }
</style>
