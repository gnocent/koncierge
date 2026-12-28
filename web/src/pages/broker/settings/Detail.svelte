<script lang="ts">
  // The setting chosen: here and elsewhere, its default, its origin, how it changes, and the chain of what could give its value.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { BrokerSetting } from '../../../lib/api/home';
  import { shortDate } from '../../../lib/format';
  import { t, tk } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { chainOf } from './detail';
  import { changeOf } from './rail';
  import { hereText, PICTOS, sayValue, thereText } from './say';
  import { originOf } from './all';

  let { x, id, cluster, compared, unsure, differ }: { x: BrokerSetting; id: number; cluster: string; compared: boolean; unsure: string[]; differ?: number[] } = $props();

  type Props = import('svelte').ComponentProps<typeof ObjectDetail>;

  const base = $derived(`/c/${enc(cluster)}`);
  const chain = $derived(chainOf(x));
  const doc = $derived(tk(`configdoc.${x.key}`, {}, ''));
  const masked = $derived(x.state === 'masked');
  const rows = $derived.by((): Props['rows'] => {
    const change = changeOf(x);
    const out: Props['rows'] = [
      { label: t('bset.found.here'), value: hereText(x), tone: x.state === 'apart' || x.state === 'waiting' ? 'warn' : undefined, testid: 'broker-settings-detail-here' },
      { label: t('bset.found.there'), value: thereText(x, id, compared, unsure, differ) ?? t('bset.detail.unknown') },
    ];
    // The default of a secret or of a path is not given: it is not said to be none.
    if (!masked && !x.path) out.push({ label: t('bset.origin.default'), value: x.default === undefined ? t('bset.detail.none') : sayValue(x.key, x.default) });
    out.push({ label: t('bset.found.origin'), value: originOf(x.source) === 'unsaid' ? t('bset.detail.originUnknown') : t(`bset.origin.${originOf(x.source)}`) });
    out.push({ label: t('bset.found.change'), value: t(`bset.change.${change === 'waiting' ? 'restart' : change}`), tone: change === 'waiting' ? 'warn' : undefined });
    if (x.set_at !== undefined) out.push({ label: t('bset.detail.setAt'), value: shortDate(x.set_at) });
    return out;
  });
  const links = $derived.by((): Props['links'] => {
    const out: Props['links'] = [];
    if (x.set_at !== undefined) out.push({ more: t('bset.detail.who'), href: href(`${base}/events`, { subject: String(id), of: 'broker', win: '1h', at: String(x.set_at + 30 * 60_000) }), testid: 'broker-settings-who' });
    // A setting read at start only: is the broker ready to be stopped?
    if (changeOf(x) === 'waiting' || changeOf(x) === 'restart') out.push({ more: t('bset.detail.ready'), href: href(`${base}/b/${id}`, { tab: 'restarts' }), testid: 'broker-settings-ready' });
    out.push({ more: t('bset.detail.spread'), href: href(`${base}/spread`, { b: String(id) }), testid: 'broker-settings-spread' });
    return out;
  });
</script>

<div data-testid="broker-settings-detail">
  <ObjectDetail icon={PICTOS[x.domain]} title={x.key} sub={t(`bset.dom.${x.domain}`)} {rows} {links} titleTestid="broker-settings-detail-key">
    {#snippet below()}
      {#if x.path}<p>{t('bset.detail.path')}</p>{/if}
      {#if changeOf(x) === 'waiting'}<p>{t('bset.apart.deduced')}</p>{/if}
      {#if doc}<p data-testid="config-doc-{x.key}">{doc}</p>{/if}
      {#if chain.length}
        <h3>{t('bset.detail.chain')}</h3>
        <ol data-testid="broker-settings-chain">
          {#each chain as l, i (i)}
            <li class:first={i === 0}>
              <span>{t(`bset.origin.${l.origin}`)}{#if l.other} <code>{l.name}</code>{/if}</span>
              <b title={l.value ?? ''}>{l.value === null ? t('bset.masked') : sayValue(l.name, l.value)}</b>
              <span class="force">{t(i === 0 ? 'bset.detail.inForce' : 'bset.detail.else')}</span>
            </li>
          {/each}
        </ol>
      {/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  p {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  h3 {
    margin: var(--s2) 0;
    font-size: var(--t2);
  }
  ol {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    flex-direction: column;
    padding: var(--s1) 0 var(--s1) var(--s2);
    border-left: 2px solid var(--border-strong);
    font-size: var(--t2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  li.first {
    border-color: var(--accent);
    color: var(--text);
  }
  .force {
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
