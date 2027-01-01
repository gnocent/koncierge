<script lang="ts">
  import Ways from '../../components/frame/Ways.svelte';
  import type { Way } from '../../lib/ways';
  import { newTab } from './newTab';
  // The thresholds of the alerts drawn: a line each, the clusters that hold before it, those past it after. The one chosen (`lu`) opens
  // at the right. What is not worked out is said so, never counted as zero.
  import CurveIcon from '../../components/CurveIcon.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { get } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { bytes, num } from '../../lib/format';
  import { goDuration } from '../../lib/goDuration';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { enc, href, router } from '../../lib/router.svelte';
  import type { SettingsSection } from '../../lib/settings';
  import { settingsState } from '../../lib/settingsState.svelte';
  import { tip } from '../../lib/tip';
  import DiskAxis from './DiskAxis.svelte';
  import { addressOf } from './facts';
  import { GROUP, changed, diskFacts, isDefault, parts, said, span, type Limit, type LimitCluster, type LimitKey, type Limits } from './limitsFacts';
  import { panel } from './panel.svelte';

  interface Alerts {
    min_duration?: string;
    exclude?: string[];
    webhook?: { url?: string };
    mail?: { addr?: string; to?: string[] };
    procedures?: unknown[];
  }

  let { value, info, onopen }: { value: unknown; info: SettingsSection; onopen: (lu: string) => void } = $props();

  const PICTOS: Record<LimitKey, Picto> = { disk_full: 'disk', disk_saturation: 'chart-line', cert_expiring: 'certificate', producer_silent: 'net-in', future_timestamp: 'stopwatch', split_under: 'messages', split_over: 'copies', abandoned: 'people' };

  let got = $state.raw<Limits>();
  let failure = $state('');
  $effect(() => {
    // Read again after a save.
    void settingsState.overview?.saved;
    get<Limits>('/rules/limits').then(
      (l) => ((got = l), (failure = '')),
      (e) => (failure = (e as Error).message),
    );
  });

  const a = $derived((value ?? {}) as Alerts);
  const limits = $derived(got?.limits ?? []);
  const names = $derived(new Map(clusters.list.map((c) => [c.id, c.name])));
  const nameOf = (id: string) => names.get(id) ?? id;
  const lu = $derived(addressOf(router.query).lu);
  const chosen = $derived(limits.find((l) => l.key === lu) ?? limits[0]);
  const first = $derived(clusters.list[0]);

  const spanText = (s: number) => {
    const { n, unit } = span(s);
    return t(`settingsLimits.limits.span.${unit}`, { n: num(n) });
  };
  const perSecond = (n: number) => `${bytes(n)}/s`;
  const percent = (l: Limit) => Math.round(l.value * 100);
  function pill(l: Limit): string {
    if (!l.value) return t('settingsLimits.limits.pill.off');
    const key = `settingsLimits.limits.pill.${l.key}` as Key;
    if (l.unit === 'ratio') return t(key, { n: percent(l) });
    if (l.unit === 'bytes_per_second') return t(key, { rate: perSecond(l.value) });
    return t(key, { span: spanText(l.value) });
  }
  function more(l: Limit): string {
    if (l.key === 'disk_full' && l.severe) return t('settingsLimits.limits.more.disk_full', { n: Math.round(l.severe * 100) });
    if (l.key === 'cert_expiring' && l.severe) return t('settingsLimits.limits.more.cert_expiring', { span: spanText(l.severe) });
    if (l.key === 'split_under') return t('settingsLimits.limits.more.split_under', { n: num(l.extra?.under_disk_share) });
    return l.key === 'split_over' ? t('settingsLimits.limits.more.split_over') : '';
  }
  function sub(l: Limit): string {
    const key = `settingsLimits.limits.sub.${l.key}` as Key;
    if (l.key === 'producer_silent') return t(key, { rate: num(l.extra?.min_rate) });
    if (l.key === 'split_under') return t(key, { rate: perSecond(l.extra?.target_rate ?? 0) });
    return l.key === 'split_over' ? t(key, { n: num(l.extra?.over_factor) }) : t(key);
  }
  const counted = (l: Limit, n: number) => tn(`settingsLimits.limits.unit.${l.past_unit}` as PluralKey, n);
  function past(l: Limit, c: LimitCluster) {
    const s = said(c);
    return s.kind === 'atLeast' ? t('settingsLimits.limits.atLeast', { what: counted(l, s.n) }) : counted(l, s.n);
  }
  const list = (ids: { id: string }[]) => ids.map((c) => nameOf(c.id)).join(', ');
  const notYet = (l: Limit) => l.key === 'split_under' || l.key === 'split_over';
  const clusterHref = (id: string, l: Limit) => `/c/${enc(id)}/org?tab=${l.past_unit === 'group' ? 'groups' : 'topics'}`;

  const boxes = $derived.by(() => {
    const channels = [a.mail?.addr ? tn('settingsLimits.limits.box.channels.mail', a.mail.to?.length ?? 0) : '', a.webhook?.url ? t('settingsLimits.limits.box.channels.webhook') : ''].filter(Boolean);
    const waiting = goDuration(a.min_duration ?? '2m');
    return [
      { id: 'waiting', picto: 'hourglass' as Picto, name: t('settingsLimits.limits.box.waiting'), sub: t('settingsLimits.limits.box.waiting.sub', { span: waiting === null ? (a.min_duration ?? '') : spanText(waiting / 1000) }) },
      { id: 'excluded', picto: 'bell' as Picto, name: t('settingsLimits.limits.box.excluded'), sub: a.exclude?.length ? tn('settingsLimits.limits.box.excluded.n', a.exclude.length) : t('settingsLimits.limits.box.excluded.default') },
      { id: 'channels', picto: 'mail' as Picto, name: t('settingsLimits.limits.box.channels'), sub: channels.join(', ') || t('settingsLimits.limits.box.channels.none') },
      { id: 'procedures', picto: 'note' as Picto, name: t('settingsLimits.limits.box.procedures'), sub: a.procedures?.length ? tn('settingsLimits.limits.box.procedures.n', a.procedures.length) : t('settingsLimits.limits.box.procedures.none') },
    ];
  });

  const axis = $derived.by(() => {
    const own = new Map((limits.find((l) => l.key === 'disk_full')?.clusters ?? []).flatMap((c) => (c.value === undefined ? [] : [[c.id, Math.round(c.value * 100)] as const])));
    return clusters.list.map((c) => ({ id: c.id, name: c.name, dots: c.disk_percents ?? [], own: own.get(c.id) }));
  });
  const dotsOver = (v: number) => axis.reduce((n, c) => n + c.dots.filter((d) => d.percent >= v).length, 0);

  const side_ = $derived.by(() => {
    const l = chosen;
    if (!l) return undefined;
    const p = parts(l);
    let rows: { label: string; value: string; tone?: 'warn' }[];
    if (l.key === 'disk_full') {
      const d = diskFacts(l);
      const n = d.shared;
      const own = d.own.length;
      const unread = t('settingsLimits.limits.axis.unread');
      rows = [
        { label: n === undefined ? t('settingsLimits.limits.side.overOwn') : t('settingsLimits.limits.side.over', { n }), value: p.unknown.length === l.clusters.length ? unread : counted(l, d.over), tone: d.over ? 'warn' : undefined },
        // Five points under: only said when one objective stands for all.
        ...(n !== undefined && n > 60 && axis.some((c) => c.dots.length) ? [{ label: t('settingsLimits.limits.side.over', { n: n - 5 }), value: dotsOver(n - 5) === dotsOver(n) ? t('settingsLimits.limits.side.same') : counted(l, dotsOver(n - 5)) }] : []),
        ...(l.severe ? [{ label: t('settingsLimits.limits.side.severe'), value: t('settingsLimits.limits.side.at', { n: Math.round(l.severe * 100) }) }] : []),
        { label: t('settingsLimits.limits.side.apart'), value: own ? t('settingsLimits.limits.side.apart.n', { n: own, total: l.clusters.length }) : t('settingsLimits.limits.side.apart.none', { total: l.clusters.length }) },
        ...d.own.map((c) => ({ label: nameOf(c.id), value: t('settingsLimits.limits.side.own', { what: c.unread ? unread : counted(l, c.objects), n: c.pct }), tone: c.objects ? ('warn' as const) : undefined })),
      ];
    } else {
      rows = [
        { label: t('settingsLimits.limits.side.threshold'), value: pill(l) },
        { label: t('settingsLimits.limits.side.applies'), value: t(l.apply === 'hot' ? 'settingsFrame.when.now' : 'settingsFrame.when.restart') },
        ...p.past.map((c) => ({ label: nameOf(c.id), value: past(l, c), tone: 'warn' as const })),
        ...p.unknown.map((c) => ({ label: nameOf(c.id), value: c.unjudged ? tn('settingsLimits.limits.unjudged', c.unjudged) : t(notYet(l) ? 'settingsLimits.limits.axis.unread' : 'settingsLimits.limits.sign.unknown') })),
      ];
    }
    const worst = p.past[0];
    const links: Way[] = l.rings
      ? first
        ? [{ ...newTab(href(`/c/${enc(first.id)}/alerts`, { view: 'rules', lu: `shipped:${l.key}` })), more: t('settingsLimits.limits.side.shipped') }]
        : []
      : worst
        ? [{ ...newTab(clusterHref(worst.id, l)), name: t(l.past_unit === 'group' ? 'settingsLimits.limits.side.groups' : 'settingsLimits.limits.side.topics', { cluster: nameOf(worst.id) }) }]
        : [];
    return { l, rows, links };
  });

  /** The objective of a cluster that has its own, in percent. */
  const ownPct = (l: Limit, v: number | undefined) => (l.key === 'disk_full' && v !== undefined && v !== l.value ? Math.round(v * 100) : undefined);

  $effect(() => {
    const worst = chosen ? parts(chosen).past[0] : undefined;
    panel.seen =
      chosen && worst
        ? {
            section: 'alerts',
            key: chosen.key,
            cluster: nameOf(worst.id),
            what: counted(chosen, worst.objects ?? 0),
            limit: chosen.key === 'disk_full' ? `${Math.round((worst.value ?? chosen.value) * 100)} %` : chosen.key === 'disk_saturation' ? spanText(chosen.value) : pill(chosen),
            others: parts(chosen).past.length - 1,
            apart: chosen.key === 'disk_full' && diskFacts(chosen).apart,
          }
        : undefined;
  });
  $effect(() => {
    panel.side = side;
    panel.tool = tool;
    panel.signs = [
      { signe: signCalm, texte: t('settingsLimits.limits.sign.calm') },
      { signe: signUnknown, texte: t('settingsLimits.limits.sign.unknown') },
      { signe: signDefault, texte: t('settingsLimits.limits.sign.default') },
      { signe: signAlert, texte: t('settingsLimits.limits.sign.alert') },
      { signe: signInfo, texte: t('settingsLimits.limits.sign.info') },
    ];
    return () => ((panel.side = undefined), (panel.tool = undefined), (panel.signs = []), (panel.seen = undefined));
  });
</script>

{#snippet signCalm()}<span class="sq"></span>{/snippet}
{#snippet signUnknown()}<span class="sq unknown"></span>{/snippet}
{#snippet signDefault()}<span class="key pill"></span>{/snippet}
{#snippet signAlert()}<span class="key chip alert"></span>{/snippet}
{#snippet signInfo()}<span class="key chip info"></span>{/snippet}

{#snippet tool()}
  {#if first}
    <a class="tool" href={href(`/c/${enc(first.id)}/alerts`, { view: 'rules' })} target="_blank" rel="noopener" data-testid="settings-alerts-rules-link">{info.count === undefined ? t('settingsLimits.limits.rules.none') : tn('settingsLimits.limits.rules', info.count)} ↗</a>
  {/if}
{/snippet}

{#snippet side()}
  {#if side_}
    <ObjectDetail
      icon={PICTOS[side_.l.key]}
      title={t(`settingsLimits.limits.name.${side_.l.key}`)}
      rows={side_.rows}
      links={[]}
      actions={[{ text: t('settings.form.clusters.edit'), onclick: () => onopen(side_.l.key), testid: 'settings-limit-edit' }]}
    >
      {#if side_.l.key === 'disk_full'}<DiskAxis rows={axis} target={percent(side_.l)} />{/if}
      {#snippet after()}
        <div class="ways">
          <Ways ways={side_.links} />
        </div>
      {/snippet}
    </ObjectDetail>
  {/if}
{/snippet}

<div class="limits" data-testid="settings-limits">
  {#if failure}
    <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
  {:else if !got}
    <p class="muted">{t('common.loading')}</p>
  {:else}
    <p class="muted said">{changed(limits) ? tn('settingsLimits.limits.title.changed', changed(limits)) : t('settingsLimits.limits.title')}&nbsp;; {t('settingsLimits.limits.title.apply')}</p>
    {#if got.partial}<p class="muted said">{t('settingsLimits.limits.partial')}</p>{/if}
    <div class="table">
      <div class="row head" aria-hidden="true">
        <span></span><span class="before">{t('settingsLimits.limits.head.calm')}</span><span class="at">{t('settingsLimits.limits.head.limit')}</span><span class="after">{t('settingsLimits.limits.head.past')}</span>
      </div>
      {#each limits as l (l.key)}
        {@const p = parts(l)}
        {@const shown = p.past.slice(0, p.past.length > 2 ? 1 : 2)}
        <div class="row" data-testid="settings-limit:{l.key}">
          <button type="button" class="what" aria-pressed={chosen?.key === l.key} onclick={() => router.set({ lu: l.key })}>
            <CurveIcon name={PICTOS[l.key]} size={26} testid="settings-limit-picto" />
            <span><b>{t(`settingsLimits.limits.name.${l.key}`)}</b><span class="muted">{sub(l)}</span></span>
          </button>
          <span class="before">
            {#if p.calm.length}
              <span class="squares" use:tip={tn('settingsLimits.limits.calm', p.calm.length, { names: list(p.calm) })}>
                {#each p.calm as c (c.id)}<span class="sq" data-state="calm"></span>{/each}
              </span>
            {/if}
            {#if p.unknown.length}
              <span class="squares" use:tip={tn('settingsLimits.limits.unknown', p.unknown.length, { names: list(p.unknown) })}>
                {#each p.unknown as c (c.id)}<span class="sq unknown" data-state="unknown"></span>{/each}
              </span>
            {/if}
          </span>
          <span class="at"><span class="pill" class:dflt={isDefault(l)}><b>{pill(l)}</b>{#if more(l)}<span class="muted">{more(l)}</span>{/if}</span></span>
          <span class="after">
            {#each shown as c (c.id)}
              <a class="chip" class:alert={l.rings} class:info={!l.rings} href={clusterHref(c.id, l)} target="_blank" rel="noopener"><span class="name">{nameOf(c.id)}</span><b>{past(l, c)}</b>{#if ownPct(l, c.value) !== undefined}<span class="muted">{t('settingsLimits.limits.chip.own', { n: ownPct(l, c.value)! })}</span>{/if}</a>
            {/each}
            {#if p.past.length > shown.length}<span class="muted" use:tip={list(p.past.slice(shown.length))}>{tn('settingsLimits.limits.others', p.past.length - shown.length)}</span>{/if}
            {#if notYet(l) && p.unknown.some((c) => !c.unjudged)}<span class="muted" data-testid="settings-limit-unknown:{l.key}">{tn('settingsLimits.limits.notYet', p.unknown.filter((c) => !c.unjudged).length)}</span>{/if}
            {#each p.unknown.filter((c) => c.unjudged) as c (c.id)}<span class="muted">{nameOf(c.id)}&nbsp;: {tn('settingsLimits.limits.unjudged', c.unjudged!)}</span>{/each}
          </span>
        </div>
      {/each}
    </div>
    <div class="boxes">
      {#each boxes as b (b.id)}
        <div class="boxwrap">
          <button type="button" class="box" onclick={() => onopen(b.id)} data-testid="settings-limit-box:{b.id}" data-group={GROUP[b.id as keyof typeof GROUP]}>
            <CurveIcon name={b.picto} size={22} testid="settings-limit-picto" />
            <span><b>{b.name}</b><span class="muted">{b.sub}</span></span>
          </button>
          {#if b.id === 'channels' && first}<a class="out" href={href(`/c/${enc(first.id)}/alerts`, { view: 'channels' })} target="_blank" rel="noopener" aria-label={t('settingsLimits.limits.box.channels.open')} title={t('settingsLimits.limits.box.channels.open')}>↗</a>{/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .limits {
    display: grid;
    gap: var(--s2);
    min-width: 0;
    container-type: inline-size;
    font-size: var(--t1);
  }
  .said {
    margin: 0;
  }
  .muted {
    color: var(--muted);
  }
  .bad {
    color: var(--bad-ink);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 15rem) 7.5rem 10.75rem minmax(0, 1fr);
    column-gap: 0;
    align-items: stretch;
  }
  .row > * {
    padding: var(--s1) 0;
    min-width: 0;
  }
  .head span {
    color: var(--muted);
    white-space: nowrap;
  }
  /* The threshold is one line across the rows: what holds on its left, what is past it on its right. */
  .before {
    display: flex;
    flex-direction: column;
    justify-content: center;
    align-items: flex-end;
    gap: var(--s1);
    background: color-mix(in srgb, var(--ok) 8%, transparent);
    margin-left: var(--s2);
  }
  .at {
    display: flex;
    justify-content: center;
    align-items: center;
    background:
      linear-gradient(var(--text), var(--text)) center / 1.5px 100% no-repeat,
      linear-gradient(90deg, color-mix(in srgb, var(--ok) 8%, transparent) 50%, color-mix(in srgb, var(--warn) 8%, transparent) 50%);
  }
  .after {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: var(--s1);
    padding-right: var(--s1);
    background: color-mix(in srgb, var(--warn) 8%, transparent);
  }
  .head .before,
  .head .at {
    background: none;
    display: block;
    text-align: center;
  }
  .head .after {
    background: none;
    display: block;
    text-align: right;
  }
  .what,
  .box {
    display: flex;
    gap: var(--s2);
    align-items: center;
    text-align: left;
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    min-width: 0;
    padding: var(--s1) var(--s2);
  }
  .what {
    margin: var(--s1) 0;
  }
  .what[aria-pressed='true'] {
    border: 2px solid var(--accent);
    color: inherit;
    background: var(--surface);
  }
  .what > span,
  .box > span:last-child {
    display: grid;
    min-width: 0;
  }
  .what b {
    font-size: var(--t2);
  }
  .squares {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--s1);
    max-width: 6.5rem;
  }
  .sq {
    display: inline-block;
    width: 9px;
    height: 9px;
    border-radius: 0;
    border: 1px solid var(--ok);
    background: color-mix(in srgb, var(--ok) 30%, var(--surface));
  }
  .sq.unknown {
    border: 1px dashed var(--mute);
    background: none;
  }
  .pill {
    display: grid;
    justify-items: center;
    text-align: center;
    width: calc(100% - var(--s3));
    padding: var(--s1);
    background: var(--surface);
    border: 1.5px solid var(--text);
    border-radius: var(--r1);
  }
  .pill.dflt {
    border-style: dashed;
  }
  .chip {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--mute);
    background: var(--layer);
    color: inherit;
    text-decoration: none;
    margin-left: var(--s2);
  }
  .chip .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .chip b {
    white-space: nowrap;
  }
  .chip.alert {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 18%, var(--surface));
  }
  .chip.alert b {
    color: var(--warn-ink);
  }
  .after > .muted {
    margin-left: var(--s2);
  }
  .boxes {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr));
    gap: var(--s2);
  }
  .boxwrap {
    position: relative;
    display: grid;
  }
  .out {
    position: absolute;
    right: var(--s2);
    top: var(--s1);
  }
  .key {
    display: inline-block;
    width: 1.4rem;
    height: 0.85rem;
    border-radius: var(--r1);
    border: 1px solid var(--mute);
    background: var(--layer);
  }
  .key.pill {
    border: 1px dashed var(--text);
    background: var(--surface);
    padding: 0;
  }
  .key.alert {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 30%, var(--surface));
  }
  .tool {
    display: inline-block;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: inherit;
    text-decoration: none;
    font-size: var(--t1);
  }
  .ways {
    display: grid;
    gap: var(--s1);
  }
  @container (max-width: 40rem) {
    .row {
      grid-template-columns: minmax(0, 1fr) 9rem;
    }
    .head {
      display: none;
    }
  }
</style>
