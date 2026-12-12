<script lang="ts">
  // VP-12 (v34 P6 w9): the sheet of the column on the right of the comparison. Either a broker (its replicas and leaders at both dates, what it
  // received, ceded and lost) or the list of the topics or of the groups that changed. It reads nothing: the parent gives what `api.diff` answered.
  import type { TopologyDiff } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import type { BrokerChange } from '../../lib/physique/compare';
  import { enc } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  let {
    broker = null,
    list = null,
    diff,
    base,
    from,
    to,
    keep,
    onclose,
  }: {
    broker?: BrokerChange | null;
    list?: 'topics' | 'groups' | null;
    diff: TopologyDiff;
    base: string;
    from: number;
    to: number;
    /** Builds a link that keeps the date, the window and the simulation. */
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    onclose: () => void;
  } = $props();

  const signed = (d: number) => (d === 0 ? '→ 0' : `${d > 0 ? '↗ +' : '↘ −'}${num(Math.abs(d))}`);
  const into = $derived(broker ? (diff.moves ?? []).filter((m) => m.to === broker.id) : []);
  const out = $derived(broker ? (diff.moves ?? []).filter((m) => m.from === broker.id) : []);
  const loss = $derived(broker ? (diff.losses ?? []).find((l) => l.id === broker.id) : undefined);
  const peer = (id: number) => (id < 0 ? t('compare.flow.none') : t('compare.flow.broker', { id }));
  const at = (path: string, when: number, extra: Record<string, string> = {}) => keep(`${base}${path}`, { at: String(when), ...extra });
  // The shortcuts of a broker all leave the screen: all go under « Open ».
  const ouvrir = $derived<Entree[]>(
    broker
      ? [
          ...(broker.before ? [{ key: 'before', picto: 'broker' as const, label: t('compare.sheet.brokerBefore'), href: at(`/b/${broker.id}`, from), testid: 'compare-sheet-broker-before' }] : []),
          ...(broker.after ? [{ key: 'after', picto: 'broker' as const, label: t('compare.sheet.brokerAfter'), href: at(`/b/${broker.id}`, to), testid: 'compare-sheet-broker-after' }] : []),
          { key: 'moves', picto: 'reassign' as const, label: t('compare.sheet.moves'), href: keep(`${base}/moves`), testid: 'compare-sheet-moves' },
          { key: 'events', picto: 'events' as const, label: t('compare.back.events'), href: keep(`${base}/events`), testid: 'compare-sheet-events' },
        ]
      : [],
  );
  const others = (total: number, shown: number) => total - shown;
</script>

<div class="sheet" data-testid="compare-sheet">
  {#if broker}
    <div class="head">
      <CurveIcon name="broker" size={20} testid="compare-sheet-icon" />
      <b>{t('broker.title', { id: broker.id })}</b>
      <span class="spacer"></span>
      <button type="button" class="close" aria-label={t('phys.sheet.close')} onclick={onclose} data-testid="compare-sheet-close"><Icon name="cross" size={16} /></button>
    </div>
    <p class="muted">{broker.host}{broker.rack ? ` · ${t('compare.rack.title', { name: broker.rack })}` : ''}</p>
    <p class="word {broker.status}" data-testid="compare-sheet-status">{t(broker.status === 'left' ? 'compare.sheet.left' : broker.status === 'joined' ? 'compare.sheet.joined' : 'compare.sheet.both')}</p>
    <dl>
      <dt>{t('compare.d.replicas')}</dt>
      <dd data-testid="compare-sheet-replicas">{num(broker.before?.replicas ?? 0)} → {num(broker.after?.replicas ?? 0)} {signed((broker.after?.replicas ?? 0) - (broker.before?.replicas ?? 0))}</dd>
      <dt>{t('compare.d.leaders')}</dt>
      <dd data-testid="compare-sheet-leaders">{num(broker.before?.leaders ?? 0)} → {num(broker.after?.leaders ?? 0)} {signed((broker.after?.leaders ?? 0) - (broker.before?.leaders ?? 0))}</dd>
    </dl>
    {#if into.length}
      <h3>{t('compare.sheet.received')}</h3>
      <ul data-testid="compare-sheet-received">
        {#each into as m (m.from)}<li>{t('compare.sheet.from', { n: num(m.count), who: peer(m.from) })}</li>{/each}
      </ul>
    {/if}
    {#if out.length}
      <h3>{t('compare.sheet.ceded')}</h3>
      <ul data-testid="compare-sheet-ceded">
        {#each out as m (m.to)}<li>{t('compare.sheet.to', { n: num(m.count), who: peer(m.to) })}</li>{/each}
      </ul>
    {/if}
    {#if loss}
      <p class="note bad" data-testid="compare-sheet-lost">{t('compare.sheet.lost', { replicas: num(loss.replicas), leaders: num(loss.leaders), offline: num(loss.offline), under: num(loss.under_min) })}</p>
      <ul>
        {#each loss.lost.items ?? [] as r (`${r.topic}/${r.partition}`)}
          <li><a class="mono" href={at(`/t/${enc(r.topic)}`, to, { tab: 'activity', view: 'history', partition: String(r.partition) })}>{r.topic}/{r.partition}</a>{#if r.leader}<b> {t('topic.legend.leader')}</b>{/if}</li>
        {/each}
      </ul>
      {#if others(loss.lost.total, loss.lost.items?.length ?? 0) > 0}<p class="muted">{t('events.others', { n: num(others(loss.lost.total, loss.lost.items?.length ?? 0)) })}</p>{/if}
    {/if}
    <div class="links"><ObjectMenu {ouvrir} cle={`b${broker.id}`} titre={t('broker.title', { id: broker.id })} testid="compare-sheet-menu" /></div>
  {:else if list}
    {@const topics = list === 'topics'}
    <div class="head">
      <CurveIcon name={topics ? 'cylinder' : 'people'} size={20} testid="compare-sheet-icon" />
      <b>{t(topics ? 'compare.sheet.topics' : 'compare.sheet.groups')}</b>
      <span class="spacer"></span>
      <button type="button" class="close" aria-label={t('phys.sheet.close')} onclick={onclose} data-testid="compare-sheet-close"><Icon name="cross" size={16} /></button>
    </div>
    <ul data-testid="compare-sheet-list">
      {#if topics}
        {#each diff.topics_created.items ?? [] as n (n)}<li><span class="tag">{t('event.topic_created')}</span> <a class="mono" href={at(`/t/${enc(n)}`, to)}>{n}</a></li>{/each}
        {#each diff.topics_deleted.items ?? [] as n (n)}<li><span class="tag">{t('event.topic_deleted')}</span> <a class="mono" href={at(`/t/${enc(n)}`, from)}>{n}</a></li>{/each}
        {#each diff.topic_partitions.items ?? [] as c (c.name)}<li><span class="tag">{t('event.partitions_added')}</span> <a class="mono" href={at(`/t/${enc(c.name)}`, to)}>{c.name}</a> {c.from} → {c.to}</li>{/each}
        {#each diff.topic_configs.items ?? [] as c (c.name)}
          <li><span class="tag">{t('event.topic_config_changed')}</span> <a class="mono" href={at(`/t/${enc(c.name)}`, to)}>{c.name}</a> <span class="muted">{c.changes.map((e) => `${e.key} : ${e.from || '—'} → ${e.to || '—'}`).join(' · ')}</span></li>
        {/each}
      {:else}
        {#each diff.groups_created.items ?? [] as n (n)}<li><span class="tag">{t('event.group_created')}</span> <a class="mono" href={at(`/g/${enc(n)}`, to)}>{n}</a></li>{/each}
        {#each diff.groups_deleted.items ?? [] as n (n)}<li><span class="tag">{t('event.group_deleted')}</span> <a class="mono" href={at(`/g/${enc(n)}`, from)}>{n}</a></li>{/each}
        {#each diff.group_states.items ?? [] as s (s.name)}<li><a class="mono" href={at(`/g/${enc(s.name)}`, to)}>{s.name}</a> <span class="muted">{s.from} → {s.to}</span></li>{/each}
      {/if}
    </ul>
    <div class="links">
      <a href={keep(`${base}/compare`, { open: topics ? 'groups' : 'topics' })} data-testid="compare-sheet-other">{t((topics ? 'compare.sheet.groups' : 'compare.sheet.topics') as Key)}</a>
      <a href={keep(`${base}/events`)}>{t('compare.back.events')} ↗</a>
    </div>
  {/if}
</div>

<style>
  .sheet {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .close {
    border: 0;
    background: transparent;
    color: inherit;
    cursor: pointer;
  }
  .word {
    margin: 0;
    font-size: var(--t2);
    font-weight: 600;
  }
  .word.left {
    color: var(--bad-ink);
  }
  dl {
    display: grid;
    grid-template-columns: 5rem minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    margin: 0;
    font-size: var(--t2);
  }
  dt {
    color: var(--muted);
    font-size: var(--t1);
  }
  dd {
    margin: 0;
  }
  h3 {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  li {
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
  }
  .note {
    margin: 0;
    padding: var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .note.bad {
    background: color-mix(in srgb, var(--bad) 10%, var(--surface));
    color: var(--bad-ink);
  }
  .tag {
    display: inline-block;
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    font-size: var(--t2);
  }
</style>
