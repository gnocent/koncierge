<script lang="ts">
  // The gaps between the brokers: one measure of the brokers (or of the racks) against the mean of those online. The screen reads the map and the
  // figures of the cards as the home does, and writes nothing. What it says of itself (brokers with no figure, a mean that falls short) is its state.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import BrokerSpread from '../components/BrokerSpread.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import BrokerSheet from '../components/physique/BrokerSheet.svelte';
  import { api, type ConfigGaps, type MapBroker, type Versions } from '../lib/api';
  import { BrokerHealth } from '../lib/brokerHealth.svelte';
  import { SPREAD_MEASURES, spreadOf, type SpreadBy, type SpreadMeasure } from '../lib/brokerSpread';
  import { rankClass, rankOf, sinceLine, standingAt, tally } from '../lib/versions';
  import { clusters } from '../lib/clusters.svelte';
  import { t, tn, tnk, type Key } from '../lib/i18n';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { spreadFacts, spreadFigures } from '../lib/physique/spread';
  import { spreadState } from '../lib/physique/state';
  import { Poll } from '../lib/poll.svelte';
  import { eachBroker, Reading } from '../lib/reading.svelte';
  import { router } from '../lib/router.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const reading = new Reading();
  const health = new BrokerHealth(() => reading.map, () => clusters.diskTarget());
  $effect(() => register(reading.poll));
  $effect(() => {
    const [c, d] = [cluster, at];
    return untrack(() => reading.watch(c, d, undefined));
  });
  const hasAgents = $derived(!!clusters.byId(cluster)?.agents);
  // At a date in the past each image of a replay asks for another: the figures wait for it to stop for a moment.
  const SETTLE_MS = 300;
  $effect(() => {
    const [c, d, agents] = [cluster, at, hasAgents];
    const timer = setTimeout(() => untrack(() => health.start(c, d, agents)), d === undefined ? 0 : SETTLE_MS);
    return () => clearTimeout(timer);
  });
  $effect(() => () => health.stop());

  // The configurations that differ are the collection's (once a minute live, once at a past date); a failure is said in the block, the rest of the screen stays.
  const CONFIG_EVERY_MS = 60_000;
  let gaps = $state.raw<ConfigGaps | null>(null);
  const gapsPoll = new Poll();
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      gaps = null;
      gapsPoll.reset();
      gapsPoll.start(
        async (signal) => {
          const r = await api.configGaps(c, d, signal);
          if (!signal.aborted) gaps = r;
        },
        d === undefined,
        CONFIG_EVERY_MS,
      );
    });
    return () => gapsPoll.stop();
  });

  // The versions in service: the last minute read, as the reminder of the pages of a cluster reads them.
  let versions = $state.raw<{ v: Versions; now: number } | null>(null);
  const versionsPoll = new Poll();
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      versions = null;
      versionsPoll.reset();
      versionsPoll.start(
        async (signal) => {
          const now = d ?? Date.now();
          const v = await api.versions(c, now - 60_000, d === undefined ? 0 : now, signal);
          if (!signal.aborted) versions = { v, now };
        },
        d === undefined,
        CONFIG_EVERY_MS,
      );
    });
    return () => versionsPoll.stop();
  });
  const vsum = $derived(versions ? tally(versions.v, versions.now) : null);
  const vsentence = $derived.by(() => {
    if (!versions || !vsum) return '';
    if (vsum.versions.length === 0) return t('phys.spread.ver.unread');
    if (!vsum.mixed) return t('phys.spread.ver.same', { v: vsum.versions.map((x) => x.label).join(', ') });
    return `${t('phys.spread.ver.mixed', { parts: vsum.versions.map((x) => `${x.n} × ${x.label}`).join(', ') })} ${sinceLine(vsum, versions.now, versions.v.upgrade)}`;
  });
  const vblocks = $derived(
    versions && vsum
      ? (versions.v.brokers ?? [])
          .map((b) => {
            const st = standingAt(b, versions!.now);
            return { id: b.broker, kind: st.kind, label: st.kind === 'version' ? st.label : '', cls: st.kind === 'version' ? rankClass(rankOf(vsum, st.label)) : st.kind };
          })
          .sort((a, b) => a.id - b.id)
      : [],
  );

  const asked = $derived(router.query.get('measure'));
  const measure = $derived<SpreadMeasure>(SPREAD_MEASURES.includes(asked as SpreadMeasure) ? (asked as SpreadMeasure) : 'produced');
  const by = $derived<SpreadBy>(router.query.get('by') === 'rack' ? 'rack' : 'broker');
  const etat = $derived(
    reading.map && health.summary ? spreadState(spreadFacts(spreadOf(health.summary, reading.map, measure, by)), (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params))) : undefined,
  );

  // The band: the four gaps the farthest from the mean (a click puts that measure on the screen), the settings that differ (the block below) and
  // the versions in service (the screen of the versions). A figure that cannot be said is a dash, and its bubble says why.
  const checksHref = $derived(keep(`${base}/checks`, { control: 'broker_config_differs' }));
  const gapText = (g: number) => `${g > 0 ? '+' : g < 0 ? '−' : ''}${Math.abs(Math.round(g * 100))} %`;
  const LEVEL = { ok: 'ok', warm: 'warn', hot: 'bad', none: 'mute' } as const;
  const band = $derived.by<Indicateur[] | null>(() => {
    if (!reading.map || !health.summary) return null;
    const items: Indicateur[] = spreadFigures(health.summary, reading.map).map((f) => ({
      id: f.measure,
      valeur: f.gap === null ? '—' : gapText(f.gap),
      libelle: t(`phys.spread.ind.${f.measure}` as Key),
      detail: f.broker === null ? undefined : t('phys.spread.ind.detail', { id: f.broker }),
      niveau: LEVEL[f.level],
      bulle: f.gap === null ? t('phys.spread.ind.none') : t('phys.spread.ind.tip', { id: f.broker as number, gap: gapText(f.gap) }),
      href: keep(`${base}/spread`, { measure: f.measure === 'produced' ? undefined : f.measure }),
      testid: `spread-ind-${f.measure}`,
    }));
    const differing = gaps ? gaps.gaps?.length ?? 0 : null;
    items.push({
      id: 'cfg',
      valeur: differing === null ? '—' : String(differing),
      libelle: t('phys.spread.ind.cfg'),
      detail: gaps ? tn('phys.spread.ind.cfg.detail', gaps.tracked ?? 0, { n: gaps.tracked ?? 0 }) : undefined,
      niveau: differing === null ? 'mute' : differing > 0 ? 'warn' : 'ok',
      bulle: differing === null ? t('phys.spread.ind.cfg.none') : t('phys.spread.ind.cfg.tip'),
      href: checksHref,
      testid: 'spread-ind-cfg',
    });
    const nver = vsum && vsum.versions.length > 0 ? vsum.versions.length : null;
    items.push({
      id: 'ver',
      valeur: nver === null ? '—' : String(nver),
      libelle: t('phys.spread.ind.ver'),
      detail: nver === null ? undefined : t('phys.spread.ind.ver.detail'),
      niveau: nver === null ? 'mute' : nver > 1 ? 'warn' : 'ok',
      bulle: nver === null ? t('phys.spread.ind.ver.none') : t('phys.spread.ind.ver.tip'),
      href: keep(`${base}/versions`),
      testid: 'spread-ind-ver',
    });
    return items;
  });

  // The broker open in the column: `b` in the address, so a link, a reload and the replay keep it. A second click on it, or the button, closes it.
  const openId = $derived.by(() => {
    const raw = router.query.get('b');
    return raw !== null && /^\d+$/.test(raw) ? Number(raw) : null;
  });
  const opened = $derived.by(() => {
    const map = reading.map;
    if (!map || openId === null) return null;
    const found: { broker: MapBroker; rack: string; machine: string }[] = [];
    eachBroker(map, (b, m, r) => void (b.id === openId && found.push({ broker: b, rack: r, machine: m })));
    return found[0] ?? null;
  });
  const openSheet = (id: number) => router.set({ b: openId === id ? null : String(id) });
  const closeSheet = () => router.set({ b: null });
</script>

{#snippet side()}
  {#if opened}
    {#key opened.broker.id}
      <BrokerSheet broker={opened.broker} rack={opened.rack} machine={opened.machine} {base} {keep} figures={health.summary?.figures.get(opened.broker.id)} health={health.summary} curve={{ cluster, at, win: router.query.get('win') }} onclose={closeSheet} />
    {/key}
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} droite={opened ? side : undefined}>
  {@render banners?.()}
  {#if reading.map}
    {#if band}<Indicators items={band} testid="spread-indicators" />{/if}
    <BrokerSpread {cluster} map={reading.map} health={health.summary} volume={health.volumeState} agents={hasAgents} {at} link={keep} {base} onopen={openSheet} {openId} />
    <section class="cfg" id="spread-configs" data-testid="spread-configs" aria-label={t('phys.spread.cfg.heading')}>
      <h3 data-testid="spread-configs-title">{t('phys.spread.cfg.heading')}</h3>
      <p class="muted" data-testid="spread-configs-moved">{t('phys.spread.cfg.moved')}</p>
      <p class="shortcut" data-testid="spread-checks-link-line"><a href={checksHref} data-testid="spread-checks-link"><CurveIcon name="checklist" size={14} testid="spread-checks-link-picto" /> {t('phys.spread.cfg.checks')} ↗</a></p>
    </section>
    <section class="vers" id="spread-versions" data-testid="spread-versions" aria-label={t('phys.spread.ver.title')}>
      <h3>{t('phys.spread.ver.title')}</h3>
      {#if versionsPoll.status === 'failed' && !versions}
        <p class="muted" data-testid="spread-versions-failed">{t('phys.spread.ver.failed', { msg: versionsPoll.message })}</p>
      {:else if !versions}
        <p class="muted" data-testid="spread-versions-waiting">{t('phys.spread.ver.waiting')}</p>
      {:else}
        <div class="strip" data-testid="spread-versions-strip">
          {#each vblocks as b (b.id)}
            <i class="blk {b.cls}" data-broker={b.id} data-state={b.kind} data-version={b.label} title={t('phys.spread.ver.broker', { id: b.id, state: b.label || b.kind })}></i>
          {/each}
        </div>
        <p data-testid="spread-versions-line" data-mixed={vsum?.mixed ? 'true' : 'false'}>{vsentence} <a href={keep(`${base}/versions`)} data-testid="spread-versions-link">{t('phys.spread.ver.link')} ↗</a></p>
      {/if}
    </section>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</Screen>

<style>
  .cfg h3 {
    font-size: var(--t3);
    margin: var(--s4) 0 var(--s2);
  }
  .cfg p {
    margin: var(--s2) 0 0;
  }
  .shortcut {
    margin: var(--s2) 0 0;
  }
  .shortcut a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .vers h3 {
    font-size: var(--t3);
    margin: var(--s4) 0 var(--s2);
  }
  .vers p {
    margin: var(--s2) 0 0;
  }
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .blk {
    display: block;
    width: 1.5rem;
    height: 1rem;
    border-radius: var(--r1);
    border: 1px solid var(--border);
  }
  .blk.r0 {
    background: color-mix(in srgb, var(--role-moving) 35%, var(--panel));
  }
  .blk.r1 {
    background: color-mix(in srgb, var(--role-follower) 45%, var(--panel));
  }
  .blk.r2 {
    background: color-mix(in srgb, var(--role-leader) 35%, var(--panel));
  }
  .blk.r3 {
    background: color-mix(in srgb, var(--role-out) 30%, var(--panel));
  }
  .blk.down {
    background: var(--role-out-pattern);
    border-color: var(--role-out);
  }
  .blk.unread {
    border: 1px dashed var(--muted);
  }
</style>
