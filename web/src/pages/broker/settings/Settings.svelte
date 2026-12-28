<script lang="ts">
  // Broker › Settings: is it set like the others? The answer and the figures first, then what differs, or every setting.
  import See from '../../../components/frame/See.svelte';
  import type { Snippet } from 'svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import type { ClusterMap } from '../../../lib/api';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { num, shortDate, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { enc, router } from '../../../lib/router.svelte';
  import Alike from './Alike.svelte';
  import All from './All.svelte';
  import { domainOf, exportRows, rowsOf, type Origin } from './all';
  import Apart from './Apart.svelte';
  import Detail from './Detail.svelte';
  import { chosenOf, todoOf } from './detail';
  import { othersOf, releaseOf, whoDiffers } from './peers';
  import { sayValue } from './say';
  import Kept from './Kept.svelte';
  import Refused from './Refused.svelte';
  import { keptOf } from './kept';
  import { readAddress } from './address';
  import { settingsData } from './data.svelte';
  import { alikeRacks, stopsOf } from './rail';
  import { apartOf, compareSaid, topline } from './top';

  let {
    id,
    cluster,
    at,
    map,
    onside,
    onadvice,
    onfoot,
  }: {
    id: number;
    cluster: string;
    at: number | undefined;
    map: ClusterMap | null;
    /** Hands the detail of the setting chosen to the column on the right. */
    onside?: (detail: Snippet | undefined) => void;
    /** Hands « Que faire ? » of the setting chosen, or of the right that lacks, to the head of that column. */
    onadvice?: (advice: Snippet | undefined) => void;
    /** Hands the export to the foot of the column. */
    onfoot?: (foot: Snippet | undefined) => void;
  } = $props();

  const address = $derived(readAddress(router.query));
  const read = settingsData(() => ({ cluster, id, at }));
  const settings = $derived(read.data.settings);
  const words = { t, tn, num, clock: (ms: number) => timeOfDay(ms), date: shortDate };
  const stale = $derived(read.staleAt === undefined ? undefined : timeOfDay(read.staleAt, true));
  const onMap = $derived(map?.racks.flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => b.id))));
  const top = $derived(topline({ id, settings, gaps: read.data.gaps, failed: read.poll.status === 'failed', stale, onMap, words }));
  const apart = $derived(settings ? apartOf(settings) : []);
  // « nothing » is only said of a comparison that was made.
  const said = $derived(compareSaid({ id, gaps: read.data.gaps, onMap, unsure: settings?.unsure, stale: stale !== undefined }));
  const compared = $derived(said.compared);
  const others = $derived(othersOf(read.data.gaps, id));
  const release = $derived(releaseOf(read.data.gaps, id));
  // A key that another broker holds otherwise is not « the same on every broker ».
  const kept = $derived(compared && settings ? keptOf(settings.settings, [...(settings.unsure ?? []), ...others.keys(), ...release.keys()]) : []);
  // Why nothing is compared, when the head does not say it all.
  const missing = $derived.by(() => {
    const gaps = read.data.gaps;
    if (!settings) return '';
    if (!gaps) return read.poll.status === 'failed' ? t('phys.gap.failed', { msg: read.poll.message }) : '';
    if (!gaps.brokers) return t('phys.gap.none');
    if (!gaps.compared?.includes(id)) return t('phys.gap.selfUnread');
    if (gaps.brokers < 2 && said.unread) return tn('bset.top.brokerUnread', said.unread, { n: num(said.unread) });
    return gaps.tracked ? '' : t('phys.gap.untracked');
  });
  // A single broker has nothing to compare: « All » is what there is to see.
  const alone = $derived(said.alone);
  const view = $derived(alone ? 'all' : address.view);
  let unticked = $state<Origin[]>([]);
  const domain = $derived(domainOf(settings?.settings ?? [], address.dom));
  const found = $derived(rowsOf(settings?.settings ?? [], { word: address.q, unticked }, domain));
  // Without any reading there is nothing to show but why; a reading that is only old keeps its settings, its hour in amber.
  const unread = $derived(!!settings && settings.read_at === undefined);
  const chosen = $derived(unread ? undefined : chosenOf(settings?.settings ?? [], address.lu));
  const todo = $derived(chosen ? todoOf(chosen, id, said.whole, others.get(chosen.key), at !== undefined) : null);
  $effect(() => {
    onside?.(!unread && chosen ? detail : undefined);
    onadvice?.(unread ? (settings?.failed?.reason === 'denied' ? refusedSide : undefined) : chosen && todo ? (stale ? staleSide : advice) : undefined);
  });
  const lines = $derived(view === 'all' ? found : [...apart, ...kept.map((k) => k.setting)]);
  $effect(() => {
    onfoot?.(settings && !unread ? exported : undefined);
    return () => onfoot?.(undefined);
  });
  const name = $derived(`broker-${id}-settings`);
  const exportLines = (format: Format, when: number) =>
    snapshotJob({ cluster, view: name, at: at ?? when, filters: view === 'all' ? { q: address.q || undefined, domain: address.q ? undefined : domain } : {}, format: format === 'json' ? 'json' : 'csv', items: () => exportRows(lines) });
  const axes = $derived([
    { value: 'gaps', text: t('bset.axis.gaps'), tag: apart.length ? num(apart.length) : said.tag === '—' ? said.tag : t(said.tag), testid: 'broker-settings-as-gaps', off: alone, why: alone ? t('bset.top.alone') : undefined },
    { value: 'all', text: t('bset.axis.all'), tag: settings ? num(settings.settings.length) : '—', testid: 'broker-settings-as-all' },
  ]);
  const brokers = $derived(read.data.gaps?.brokers ?? 0);
  // The legend says only the signs that the rails carry.
  const signs = $derived([
    { signe: mineSign, texte: t('bset.sign.mine') },
    { signe: otherSign, texte: t('bset.sign.others') },
    ...(apart.some((x) => stopsOf(x, id).some((s) => !s.brokers.length)) ? [{ signe: defaultSign, texte: t('bset.sign.default') }] : []),
  ]);
</script>

{#snippet mineSign()}<svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4.5" fill="var(--warn)" fill-opacity="0.5" stroke="var(--warn)" stroke-width="1.8" /></svg>{/snippet}
{#snippet otherSign()}<svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4.5" fill="var(--surface)" stroke="var(--muted)" stroke-width="1.8" /></svg>{/snippet}
{#snippet defaultSign()}<svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4.5" fill="none" stroke="var(--border-strong)" stroke-width="1.8" stroke-dasharray="2 2" /></svg>{/snippet}
{#snippet head()}
  <h2>{t('bset.apart.title')}</h2>
  <span class="note">{t(brokers > 24 ? 'bset.apart.noteCrowd' : 'bset.apart.note')}</span>
{/snippet}

{#snippet exported()}
  <ExportButton {cluster} view={name} title={t('bset.export.title')} {at} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportLines} what={t('bset.export.what')} off={lines.length ? undefined : t('bset.all.none')} />
{/snippet}
{#snippet advice()}
  {#if todo && chosen}
    <p data-testid="broker-settings-advice">
      {#if todo.kind === 'secret'}{t('bset.nothing')} {t('bset.detail.masked')}
      {:else if todo.kind === 'restart'}{t('bset.advice.restart')}
      {:else if todo.kind === 'none'}{t('bset.advice.same')}
      {:else if todo.kind === 'release'}{t('bset.advice.release')}
      {:else if todo.kind === 'majority'}{t('bset.advice.majority', { who: whoDiffers(todo.brokers, words) })}
      {:else}{t('bset.advice.align', { key: chosen.key, value: sayValue(chosen.key, todo.value) })}{todo.hot === undefined ? '' : ` ${t(todo.hot ? 'bset.advice.hot' : 'bset.change.restart')}`}.{/if}
    </p>
  {/if}
{/snippet}
{#snippet staleSide()}<p data-testid="broker-settings-advice">{t('bset.advice.stale')}</p>{/snippet}
{#snippet detail()}
  {#if chosen}
    <Detail x={chosen} {id} {cluster} compared={said.whole} unsure={settings?.unsure ?? []} differ={others.get(chosen.key)} />
  {/if}
{/snippet}
{#snippet refusedSide()}
  <div data-testid="broker-settings-todo">
    <p>{t('bset.refused.give', { right: settings?.right ?? 'DescribeConfigs' })}</p>
    <p>{t('bset.refused.without')}</p>
    <See href={`/c/${enc(cluster)}/security?tab=acls`} more={t('bset.refused.acl')} testid="broker-settings-acl" />
  </div>
{/snippet}

{#if top}<div><Indicators testid="broker-settings-band" verdict={top.verdict} items={top.items} /></div>{/if}
{#if !unread}<div class="choice" data-testid="broker-settings-bar">
  <ChoiceLine name="broker-settings" question={t('bset.by')} {axes} axe={view} onaxe={(v) => router.set({ view: v === 'all' ? 'all' : null, q: null, dom: null, lu: null })} />
</div>{/if}
{#if at !== undefined}<p class="past" data-testid="broker-settings-past">{t('bset.past')}</p>{/if}

<!-- An old reading: no green on what it drew. -->
<div class="drawn" class:old={stale !== undefined}>
{#if unread && settings}
  <Card testid="broker-settings-unread"><Refused {settings} seen={!!map?.racks.length} /></Card>
{:else if view === 'gaps' && apart.length}
  <Card testid="broker-settings-apart" outils={head} legende={signs}>
    <Apart rows={apart} {id} {brokers} chosen={chosen?.key} />
    {#if kept.length}<div class="kept"><Kept rows={kept} limit={12} title={said.kept} /></div>{/if}
  </Card>
{:else if view === 'gaps' && compared}
  <Card testid="broker-settings-same">
    <Alike racks={alikeRacks(map?.racks ?? [], read.data.gaps?.compared ?? [])} differ={[...others.values(), ...release.values()].flat()} {id} settings={settings?.settings.length ?? 0} stale={stale !== undefined} />
    <Kept rows={kept} limit={18} title={said.kept} />
  </Card>
{:else if view === 'gaps'}
  <!-- Nothing compared, or not all: the head says it, and nothing here says « identical ». -->
  {#if missing}<p class="past" data-testid="broker-settings-missing">{missing}</p>{/if}
{:else if settings}
  <Card testid="broker-settings-all">
    <All settings={settings.settings} rows={found} {domain} word={address.q} bind:unticked {id} compared={said.whole} unsure={settings.unsure ?? []} {others} />
  </Card>
{/if}
</div>

<style>
  .choice {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
  }
  .choice > :global(:first-child) {
    flex: 1;
    min-width: 0;
  }
  .drawn {
    display: contents;
  }
  .drawn.old {
    display: block;
    filter: grayscale(1);
    opacity: 0.6;
  }
  .past {
    margin: 0;
    font-size: var(--t2);
    color: var(--muted);
  }
  .kept {
    margin-top: var(--s4);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .note {
    margin-left: var(--s3);
    font-size: var(--t2);
    color: var(--muted);
  }
</style>
