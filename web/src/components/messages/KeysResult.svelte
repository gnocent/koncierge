<script lang="ts">
  import { t, tn } from '../../lib/i18n';
  import { num, dateTime } from '../../lib/format';
  import { router } from '../../lib/router.svelte';
  import type { MessageKeys } from '../../lib/api/messages';
  import CurveIcon from '../CurveIcon.svelte';
  import KeysFlow from './KeysFlow.svelte';

  // The result of « Analyser les clés » (figure 5), and the cases where it must say what it does not know (states e, g, h, k).
  let { result, onpartition }: { result: MessageKeys; onpartition?: (p: number) => void } = $props();

  const LIMIT = 1000;
  const first = $derived(result.keys[0]);
  const offsets = $derived(result.partitions.reduce((a, p) => a + (p.offsets ?? 0), 0));
  const read = $derived(result.partitions.reduce((a, p) => a + (p.read ?? 0), 0));
  const failed = $derived(result.partitions.filter((p) => p.state === 'failed'));
  const cut = $derived(result.partitions.filter((p) => p.state === 'cut'));
  const counted = $derived(result.partitions.filter((p) => p.state === 'counted'));
  const unread = $derived(result.partitions.length > LIMIT && result.partitions.some((p) => p.state === 'unread'));
  const ratio = (ps: MessageKeys['partitions']) => {
    const o = ps.reduce((a, p) => a + (p.offsets ?? 0), 0);
    return o > 0 ? Math.round((ps.reduce((a, p) => a + (p.read ?? 0), 0) / o) * 100) : 0;
  };
  const list = (ids: number[]) => ids.slice(0, 5).map((p) => `p${p}`).join(', ') + (ids.length > 5 ? t('msgkeys.andMore', { n: num(ids.length - 5) }) : '');
  const DETAIL = 20;
  const headline = $derived.by(() => {
    if (!first) return t('msgkeys.none');
    const share = num(Math.round(first.share * 100));
    if (first.only_on !== undefined) return t('msgkeys.headline', { key: first.key, share, p: first.only_on });
    if (first.partitions.length === 1) return t('msgkeys.headlineOne', { key: first.key, share, p: first.partitions[0].partition });
    const more = first.partitions.length - 4;
    return t('msgkeys.headlineMany', { key: first.key, share, ps: first.partitions.slice(0, 4).map((x) => x.partition).join(', ') + (more > 0 ? t('msgkeys.andMore', { n: num(more) }) : '') });
  });
  const others = $derived(Math.max(0, result.keys.length - 10) + (result.rest_keys ?? 0));
  const seen = $derived(result.partitions.filter((p) => p.state === 'counted' || p.state === 'cut'));
  const shown = $derived(seen.slice(0, DETAIL));
</script>

<section class="res" data-testid="keys-result" data-hidden={result.key_hidden} aria-label={t('msgkeys.title')}>
  <div class="hd">
    <b data-testid="keys-headline">{result.key_hidden ? t('msgkeys.hiddenTitle') : headline}</b>
    <span class="spacer"></span>
    <span class="muted small" data-testid="keys-read">{t('msgkeys.read', { messages: num(result.messages), offsets: num(offsets), pct: num(offsets > 0 ? Math.round((read / offsets) * 100) : 0), from: dateTime(result.from_ms), to: dateTime(result.to_ms) })}</span>
    {#if first?.only_on !== undefined && result.partition === undefined && onpartition}
      <button type="button" class="act" onclick={() => onpartition(first.only_on!)} data-testid="keys-propose">{t('msgkeys.partition', { p: first.only_on })}</button>
    {/if}
    <button type="button" class="act" onclick={() => router.set({ tab: 'partitions', partition: null })} data-testid="keys-partitions"><CurveIcon name="cylinder" size={16} testid="keys-partitions-picto" /> {t('msgkeys.partitionsLink')} ↗</button>
  </div>
  {#if result.key_hidden}
    <p class="note" data-testid="keys-hidden">{t('msgkeys.hidden')}</p>
  {:else}
    {#if result.key_hashed}<p class="note small" data-testid="keys-hashed">{t('msgkeys.hashed')}</p>{/if}
    {#if first}<KeysFlow {result} />{/if}
  {/if}
  {#if failed.length}<p class="note" role="status" data-testid="keys-failed">{t('msgkeys.failed', { read: num(seen.length), total: num(result.partitions.length), list: list(failed.map((p) => p.partition)) })}</p>{/if}
  {#if cut.length}<p class="note" role="status" data-testid="keys-cut">{t('msgkeys.cut', { list: list(cut.map((p) => p.partition)), a: ratio(cut) })}</p>{/if}
  {#if unread}<p class="note" role="status" data-testid="keys-toomany">{t('msgkeys.tooManyPartitions', { n: num(LIMIT) })}</p>{/if}
  <details data-testid="keys-detail">
    <summary>{t('msgkeys.byPartition')}{others > 0 ? ` · ${tn('msgkeys.others', others)}` : ''}</summary>
    <ul class="parts">
      {#each shown as p (p.partition)}
        <li data-testid="keys-part" data-partition={p.partition} data-state={p.state}>
          <b>p{p.partition}</b>
          <span class="bar" aria-hidden="true"><i style="width:{(p.read ?? 0) > 0 ? Math.round(((p.with_key ?? 0) / (p.read ?? 1)) * 100) : 0}%"></i></span>
          <span class="muted small">{t('msgkeys.partRead', { read: num(p.read ?? 0), offsets: num(p.offsets ?? 0) })} · {num(p.with_key ?? 0)} {t('msgkeys.withKey')} · {num(p.without_key ?? 0)} {t('msgkeys.withoutKey')}</span>
        </li>
      {/each}
      {#if seen.length > DETAIL}<li class="muted small" data-testid="keys-part-more">{t('msgkeys.moreParts', { n: num(seen.length - DETAIL) })}</li>{/if}
    </ul>
  </details>
</section>

<style>
  .res {    display: grid;    gap: var(--s2);    margin: var(--s2) 0;    padding: var(--s2) var(--s3);    border: 1px solid var(--border);    border-radius: var(--r2);    background: var(--surface);  }
  .hd b {    overflow-wrap: anywhere;    min-width: 0;  }
  .hd {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s3);  }
  .note {    margin: 0;    padding: var(--s1) var(--s2);    border-left: 3px solid var(--warn);    background: var(--layer);    border-radius: var(--r1);  }
  .small {    font-size: var(--t1);  }
  summary {    cursor: pointer;    font-size: var(--t1);    color: var(--muted);  }
  .parts {    list-style: none;    margin: var(--s1) 0 0;    padding: 0;    display: grid;    gap: var(--s1);  }
  .parts li {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s2);  }
  .bar {    display: inline-block;    width: 120px;    height: 8px;    border-radius: var(--r1);    background: var(--layer);    border: 1px solid var(--border);    overflow: hidden;  }
  .bar i {    display: block;    height: 100%;    background: var(--accent);  }
</style>
