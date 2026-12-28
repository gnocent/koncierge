<script lang="ts">
  // The answers without anything to delete: everything serves, too early to say, or the consumer groups were not all read.
  import type { CleanupKept } from '../../lib/api/cleanup';
  import { bytes, dateTime, fullDate, num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import CurveIcon from '../CurveIcon.svelte';

  interface Props {
    state: 'serving' | 'early' | 'partial';
    idle: number;
    readAt: number;
    observedDays?: number;
    judgeableFrom?: number;
    kept?: CleanupKept[];
    keptTotal?: number;
    onreread: () => void;
    /** Objects are drawn below: the days are not. */
    bare: boolean;
    /** The reading shown is not the one asked: never green. */
    old?: boolean;
  }
  let { state, idle, readAt, observedDays, judgeableFrom, kept = [], keptTotal = 0, onreread, bare, old = false }: Props = $props();

  const SHOWN = 12;
  const DAY = 86_400_000;
  const shown = $derived([...kept].sort((a, b) => (b.bytes ?? -1) - (a.bytes ?? -1) || a.name.localeCompare(b.name)).slice(0, SHOWN));
  const days = $derived(Array.from({ length: idle }, (_, i) => ({ at: readAt + (i - (observedDays ?? 0)) * DAY, seen: i < (observedDays ?? 0) })));
</script>

{#if state === 'partial'}
  <div class="calm warn" data-testid="menage-incomplete">
    <CurveIcon name="caution" size={20} testid="menage-incomplete-icon" />
    <div><b>{t('menage.incomplete.title')}.</b><span>{t('menage.incomplete.text', { time: dateTime(readAt) })}</span></div>
    <button type="button" onclick={onreread} data-testid="menage-reread">{t('cls.serve.reread')}</button>
  </div>
{:else if state === 'early'}
  <div class="calm" data-testid="menage-short">
    <CurveIcon name="hourglass" size={20} testid="menage-short-icon" />
    <div><b>{t('menage.short.title')}.</b><span>{t('menage.short.text', { observed: num(observedDays ?? 0), days: idle, date: judgeableFrom === undefined ? t('cls.pick.unknown') : fullDate(judgeableFrom) })}</span></div>
  </div>
  {#if observedDays !== undefined && !bare}
    <ol class="days" aria-label={t('cls.serve.days')} data-testid="menage-days">
      {#each days as d (d.at)}<li class:seen={d.seen} title={fullDate(d.at)}>{d.seen ? '✓' : ''}</li>{/each}
    </ol>
  {/if}
{:else}
  <div class="calm" class:ok={!old} data-testid="menage-nothing">
    <CurveIcon name="broom" size={20} testid="menage-nothing-icon" />
    <div><b>{t('menage.nothing.title')}.</b><span>{t('menage.nothing.text', { days: idle })}</span></div>
  </div>
  {#if shown.length}
    <p class="muted head">{t('cls.serve.title')}</p>
    <ul class="kept" data-testid="menage-serving">
      {#each shown as k (k.name)}
        <li>
          <p class="name" title={k.name}><b>{k.name}</b><span>{k.bytes === undefined ? t('cls.draw.unread') : bytes(k.bytes)}</span></p>
          <p class:muted={!k.reader}>{k.reader ? t('cls.why.held.reader.named', { name: k.reader }) : t('cls.serve.noReader')}</p>
          <p class:muted={k.written === undefined}>{k.written === undefined ? t('cls.why.unknown.write_date') : t('cls.serve.written', { at: new Date(k.written).toDateString() === new Date(readAt).toDateString() ? timeOfDay(k.written) : fullDate(k.written) })}</p>
        </li>
      {/each}
    </ul>
    {#if keptTotal > shown.length}<p class="muted head">{tn('cls.serve.more', keptTotal - shown.length, { n: num(keptTotal - shown.length) })}</p>{/if}
  {/if}
{/if}

<style>
  .calm {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-left: 4px solid var(--mute);
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--mute) 12%, var(--surface)), var(--surface) 60%);
  }
  .calm div {
    flex: 1;
    min-width: 12rem;
  }
  .calm b {
    display: block;
    font-size: var(--t3);
  }
  .calm span {
    font-size: var(--t2);
    color: var(--muted);
  }
  .calm.ok {
    border-left-color: var(--ok);
  }
  .calm.warn {
    border-left-color: var(--warn);
  }
  .days {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
  .days li {
    flex: 1 0 14px;
    max-width: 7rem;
    height: 44px;
    line-height: 44px;
    text-align: center;
    font-size: var(--t1);
    border: 1px dashed var(--mute);
    border-radius: var(--r1);
  }
  .days li.seen {
    border: 1px solid var(--ok);
    color: var(--ok-ink);
    background: linear-gradient(180deg, color-mix(in srgb, var(--ok) 10%, var(--surface)), color-mix(in srgb, var(--ok) 35%, var(--surface)));
  }
  .head {
    font-size: var(--t1);
  }
  .kept {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(230px, 1fr));
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .kept li {
    min-width: 0;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
  }
  .kept p {
    margin: 0;
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .name {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
  }
</style>
