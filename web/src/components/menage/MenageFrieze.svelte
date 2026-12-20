<script lang="ts">
  // The timeline of the cleanup screen (0.50): one line per candidate (topics above the axis, consumer groups below), and on the right a bar from
  // its last sign of life to the reading. An object that was never seen alive starts where the observation starts, and its bubble says so. The
  // marks are the delay (dashed), the reading (solid) and, for a group, the day Kafka erases its offsets by itself. A bar is checked like a tile of
  // the map: same key, same toggle. The paints (gradient and hatching of each reason) are the ones of the map (`MenageDefs`).
  import type { CleanupReason } from '../../lib/api/cleanup';
  import { bytes, fullDate, locale, timeOfDay, tz } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { Menage } from '../../lib/menage';
  import { friezeOf, type FriezeRow } from '../../lib/menageFrieze';
  import { colorKey, daysSince, selKey } from '../../lib/menageMap';
  import { tip } from '../../lib/tip';

  let { m, selected, ontoggle }: { m: Menage; selected: ReadonlySet<string>; ontoggle: (key: string) => void } = $props();

  const fz = $derived(friezeOf(m));
  const reasonText = (r: CleanupReason) => t(`menage.reason.${r}` as 'menage.reason.idle');
  const month = (ms: number) => new Date(ms).toLocaleDateString(locale(), { day: 'numeric', month: 'short', ...tz() });

  /** The bubble of a bar: what it says, and when. Nothing is guessed: no date, no day count. */
  function bubble(r: FriezeRow): string {
    const i = r.item;
    const days = daysSince(m.collectedAt, i.since);
    const bits: string[] = [];
    if (i.kind === 'group') {
      bits.push(
        days !== undefined && i.since !== undefined
          ? t('menage.fr.noMembers', { date: fullDate(i.since), n: days })
          : i.atLeastDays !== undefined
            ? t('menage.group.noMembersAtLeast', { n: i.atLeastDays })
            : `${reasonText(i.reason)}, ${t('menage.fr.noDate')}`,
      );
      if (i.offsetsErasedAt !== undefined) bits.push(i.offsetsErasedAt > m.collectedAt ? t('menage.group.erased', { date: fullDate(i.offsetsErasedAt) }) : t('menage.group.erasedAlready'));
    } else {
      const base = reasonText(i.reason);
      bits.push(
        days !== undefined && i.since !== undefined
          ? `${base}, ${t('menage.fr.written', { date: fullDate(i.since), n: days })}`
          : i.atLeastDays !== undefined
            ? t('menage.since.atLeast', { n: i.atLeastDays })
            : `${base}, ${t('menage.fr.noDate')}`,
      );
      if (i.bytes) bits.push(t('menage.fr.kept', { size: bytes(i.bytes) }));
    }
    return `${i.name} : ${bits.join(', ')}`;
  }

  const press = (e: KeyboardEvent, key: string) => {
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault();
      ontoggle(key);
    }
  };
</script>

{#snippet track(r: FriezeRow)}
  {@const k = colorKey(r.item.reason)}
  {@const key = r.item.key}
  <div class="track" use:tip={bubble(r)} data-testid="menage-frieze-track">
    <svg class="fond" width="100%" height="28" role="img" aria-label={bubble(r)}>
      {#if fz.observedPct !== undefined && fz.observedPct > 0}<rect x="0" y="0" width="{fz.observedPct}%" height="28" fill="url(#mg-hach)" opacity=".45" />{/if}
      {#each fz.ticks as k2 (k2.at)}<line x1="{k2.pct}%" x2="{k2.pct}%" y1="0" y2="28" class="grid" />{/each}
      <line x1="{fz.delayPct}%" x2="{fz.delayPct}%" y1="0" y2="28" class="delay" data-testid="menage-frieze-delay-mark" />
      <line x1="{fz.nowPct}%" x2="{fz.nowPct}%" y1="0" y2="28" class="now" />
      {#if r.erasePct !== undefined}
        <line x1="{fz.nowPct}%" x2="{r.erasePct}%" y1="14" y2="14" class="mg-k-{k} erase" stroke-width="1.6" stroke-dasharray="2 4" stroke-linecap="round" data-testid="menage-frieze-erase" />
        <line x1="{r.erasePct}%" x2="{r.erasePct}%" y1="4" y2="24" class="mg-k-{k}" stroke-width="1.6" />
      {/if}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <g class="pick" onclick={() => ontoggle(key)} aria-hidden="true" data-testid="menage-frieze-bar" data-checked={selected.has(key)}>
        <rect x="{r.left}%" y="6" width="{r.width}%" height="16" rx="6" fill="url(#mg-g-{k})" />
        <rect x="{r.left}%" y="6" width="{r.width}%" height="16" rx="6" fill="url(#mg-p-{k})" />
        <rect x="{r.left}%" y="6" width="{r.width}%" height="16" rx="6" fill="none" class="mg-k-{k}" stroke-opacity=".75" stroke-dasharray={r.item.reason === 'no_reader' ? '5 3' : undefined} stroke-width={selected.has(key) ? 2 : 1} />
      </g>
    </svg>
  </div>
{/snippet}

{#snippet line(r: FriezeRow)}
  {@const on = selected.has(r.item.key)}
  {@const k = colorKey(r.item.reason)}
  <div class="line" style="--c: var(--mg-{k})" data-testid="menage-frieze-row" data-name={r.item.name} data-kind={r.item.kind} data-checked={on}>
    <button type="button" class="lib" role="checkbox" aria-checked={on} aria-label={t('menage.map.pick', { name: r.item.name })} data-testid="menage-frieze-pick" onclick={() => ontoggle(r.item.key)} onkeydown={(e) => press(e, r.item.key)}>
      <svg class="box" viewBox="0 0 14 14" aria-hidden="true"><use href={on ? '#mg-i-coche' : '#mg-i-vide'} /></svg>
      <span class="who"><b data-testid="menage-frieze-name">{r.item.name}</b><span class="muted">{reasonText(r.item.reason)}{#if r.noDate} · {t('menage.fr.noDate')}{/if}</span></span>
    </button>
    {@render track(r)}
  </div>
{/snippet}

<div class="fr" data-testid="menage-frieze" role="group" aria-label={t('menage.fr.label')}>
  {#if fz.topics.length + fz.groups.length > 0}
    <div class="line head">
      <span class="muted"></span>
      <div class="axis" aria-hidden="true">
        {#each fz.ticks as k (k.at)}<span class="ax mid" style="left: {k.pct}%">{month(k.at)}</span>{/each}
        <span class="ax mid acc" style="left: {fz.delayPct}%; top: var(--s4)" data-testid="menage-frieze-delay">{t('menage.fr.delay', { n: m.idleDays, date: fullDate(fz.delayAt) })}</span>
      </div>
    </div>
    {#if fz.topics.length}
      <div class="sec"><b>{t('menage.tile.topics')}</b><span class="muted">{fz.topics.length}</span></div>
      {#each fz.topics as r (r.item.key)}{@render line(r)}{/each}
    {/if}
    {#if fz.groups.length}
      <div class="sec"><b>{t('menage.groups.title')}</b><span class="muted">{fz.groups.length}</span></div>
      {#each fz.groups as r (r.item.key)}{@render line(r)}{/each}
    {/if}
    <div class="line foot">
      <span></span>
      <div class="axis" aria-hidden="true">
        <span class="ax end" style="left: {fz.nowPct}%" data-testid="menage-frieze-now">{t('menage.fr.now', { date: fullDate(m.collectedAt), time: timeOfDay(m.collectedAt) })}</span>
        {#if fz.observedAt !== undefined && (fz.observedPct ?? 0) > 0}
          <span class="ax" style="left: 0; top: var(--s4)" data-testid="menage-frieze-unobserved">{t('menage.fr.unobserved', { date: fullDate(fz.observedAt) })}</span>
        {/if}
      </div>
    </div>
    <p class="muted note">{t('menage.fr.note')}</p>
  {/if}
</div>

<style>
  .fr {
    display: flex;
    flex-direction: column;
    overflow-x: auto;
  }
  .line {
    display: grid;
    grid-template-columns: minmax(12rem, 2fr) minmax(20rem, 5fr);
    gap: var(--s3);
    align-items: center;
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
  }
  .line.head,
  .line.foot {
    border-top: 0;
    font-size: var(--t1);
  }
  .sec {
    display: flex;
    gap: var(--s2);
    align-items: baseline;
    padding: var(--s2) 0 var(--s1);
    border-top: 1px solid var(--border);
    font-size: var(--t1);
  }
  .lib {
    all: unset;
    box-sizing: border-box;
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
    min-width: 0;
    cursor: pointer;
  }
  .lib:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .box {
    flex: none;
    width: 14px;
    height: 14px;
    margin-top: var(--s1);
  }
  .who {
    display: grid;
    min-width: 0;
    font-size: var(--t1);
    line-height: 1.3;
  }
  .who b {
    overflow-wrap: anywhere;
  }
  .track,
  .axis {
    position: relative;
    min-width: 0;
  }
  .track {
    height: 28px;
  }
  .axis {
    height: calc(var(--s4) * 2);
  }
  .fond {
    display: block;
    overflow: visible;
  }
  .fond .grid {
    stroke: var(--border);
  }
  .fond .delay {
    stroke: var(--accent);
    stroke-width: 1.4;
    stroke-dasharray: 6 4;
  }
  .fond .now {
    stroke: var(--text);
    stroke-width: 1.4;
  }
  .pick {
    cursor: pointer;
  }
  .ax {
    position: absolute;
    top: 0;
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .ax.mid {
    transform: translateX(-50%);
  }
  .ax.end {
    transform: translateX(-100%);
    color: var(--text);
    font-weight: 600;
  }
  .ax.acc {
    color: var(--accent);
  }
  .note {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    line-height: 1.35;
  }
</style>
