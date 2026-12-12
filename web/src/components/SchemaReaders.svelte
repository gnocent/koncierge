<script lang="ts">
  // Who reads a subject and which side to update first, under the preview of a level or of a registration (SCH-12). It comes from the
  // collection and stops nothing. A request for approval shows the readers of the time it was made, with the date of the reading.
  import CurveIcon from './CurveIcon.svelte';
  import type { SchemaReaders } from '../lib/api';
  import { num, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { enc, href } from '../lib/router.svelte';

  let { readers, cluster, subject, kept = false }: { readers: SchemaReaders; cluster: string; subject: string; kept?: boolean } = $props();
  const base = $derived(`/c/${enc(cluster)}`);
  const dot = (h?: string) => (h === 'ok' ? 'ok' : h === 'warn' ? 'warn' : h === 'bad' ? 'bad' : 'off');
  const groups = $derived(readers.topics?.reduce((n, x) => n + x.readers.length, 0) ?? 0);
  const example = $derived(readers.topics?.[0] ? { topic: readers.topics[0].name, n: groups } : null);
</script>

<section class="sr" data-testid="schema-readers" data-order={readers.order} data-kept={kept}>
  <p data-testid="schema-readers-order">
    <b>{t(`sr.order.${readers.order}` as Key, { level: readers.level })}</b>
    {t(`sr.why.${readers.order}` as Key)}
    {#if readers.order === 'producers_first' && example}{t('sr.example.producers', { topic: example.topic, n: example.n })}{:else if readers.order === 'consumers_first' && example}{t('sr.example.consumers', { topic: example.topic, n: example.n })}{/if}
  </p>
  {#if readers.followers !== undefined}
    <p class="muted small" data-testid="schema-readers-followers">{tn('sr.followers', readers.followers)}</p>
    {#if readers.unknown}<p class="muted small" data-testid="schema-readers-unknown">{tn('sr.unknown', readers.unknown)}</p>{/if}
  {:else if readers.unavailable}
    <p class="note warning" data-testid="schema-readers-unavailable">{t(`sr.unavailable.${readers.unavailable}` as Key)}</p>
  {:else if !readers.topics?.length}
    <p class="muted small" data-testid="schema-readers-notopic">{t('sr.noTopic', { subject })}</p>
  {:else}
    {#each readers.topics as tp (tp.name)}
      <p class="small" data-testid="schema-readers-topic" data-topic={tp.name}>
        {t('sr.tied')} <span class="mono">{tp.name}</span>
        <a class="go" href={`${base}/t/${enc(tp.name)}`} title={t('sreg.usage.topic')}>↗</a>
        {#if tp.rate !== undefined}<span class="muted">· {num(Math.round(tp.rate))} msg/s {t('sr.produced')}</span>{/if}
      </p>
      <p class="small" data-testid="schema-readers-count"><b>{tn('sr.readers', tp.readers.length)}</b>
        {#if readers.read_at}<span class="muted">{t('sr.readAt', { at: timeOfDay(readers.read_at) })}</span>{/if}
      </p>
      <ul class="rl">
        {#each tp.readers as r (r.group)}
          <li data-testid="schema-readers-group" data-group={r.group} data-health={r.health ?? ''}>
            <span class={['dot', dot(r.health)]} title={r.state}></span>
            <span class="mono">{r.group}</span>
            <a class="go" href={href(`${base}/g/${enc(r.group)}`)} title={t('sreg.usage.group')}>↗</a>
            <CurveIcon name="people" size={14} />
            {#if r.members === 0}<span class="muted small">{t('sr.stopped')}</span>
            {:else if r.health && r.health !== 'ok' && r.lag !== undefined}<span class="muted small">{t('sreg.usage.lag', { n: num(r.lag) })}</span>
            {:else}<span class="muted small">{t('sr.upToDate')}</span>{/if}
          </li>
        {/each}
      </ul>
    {/each}
  {/if}
</section>

<style>
  .sr { margin-top: var(--s2); padding: var(--s2) var(--s2); border: 1px solid var(--line, #ccc); border-radius: var(--r1); }
  .sr p { margin: var(--s1) 0; }
  .rl { list-style: none; margin: var(--s1) 0; padding: 0; display: grid; gap: var(--s1); }
  .dot { display: inline-block; width: 0.6rem; height: 0.6rem; border-radius: 50%; background: var(--muted, #999); }
  .dot.ok { background: var(--ok, #2a8); }
  .dot.warn { background: var(--warn, #db3); }
  .dot.bad { background: var(--bad, #c33); }
</style>
