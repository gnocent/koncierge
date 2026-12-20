<script lang="ts">
  // The checks of a cluster: the settings that differ or are risky. Six tiles, one per check, in the band; the one chosen (`?control=`)
  // is shown below with its findings and « Que faire ? ». The drawing of each check (axis of the families, grid of the brokers, triads)
  // goes in the place marked `checks-drawing`. The page reads the collection (the latest reading), never the cluster.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import FamilyAxis from '../components/checks/FamilyAxis.svelte';
  import BrokerGrid from '../components/checks/BrokerGrid.svelte';
  import ReplicaTriads from '../components/checks/ReplicaTriads.svelte';
  import FindingPills from '../components/checks/FindingPills.svelte';
  import LevelMark from '../components/band/LevelMark.svelte';
  import { api, type CheckFinding, type CheckId, type ChecksReport } from '../lib/api';
  import { ageText, allClear, CHECK_IDS, defaultCheck, findingLines, nothingJudged, readingAge, sortFindings, STALE_MS, tileSub, tiles, unjudgedCount, whyUnjudged, type BrokerLayout, type Tile } from '../lib/checks';
  import { timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { keep } from '../lib/links';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';

  let { cluster, screenId, fil, banners }: { cluster: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  const poll = new Poll();
  let report = $state.raw<ChecksReport | null>(null);
  /** At least one broker returned its configuration; false until the gaps are read (the broker checks are then not judged, never sound). */
  let brokersRead = $state(false);
  /** How many brokers returned their configuration (the « les mêmes sur les N brokers » of a sound broker check). */
  let brokersCount = $state(0);
  /** The brokers read and the settings followed (the grid of the brokers), and the brokers by rack as the map lays them out. */
  let comparedIds = $state.raw<number[]>([]);
  let tracked = $state(0);
  let layout = $state.raw<BrokerLayout[]>([]);
  /** The clock of the server at its answer (the `at` of the morning check): the age of a reading is against it, never the browser's clock. */
  let answerAt = $state(0);

  $effect(() => {
    const c = cluster;
    untrack(() => {
      report = null;
      poll.reset();
      poll.start(async (signal) => {
        const [r, gaps, morning, map] = await Promise.all([
          api.checks(c, signal),
          api.configGaps(c, undefined, signal).catch(() => null),
          api.checksMorning(signal).catch(() => null),
          api.map(c, undefined, signal).catch(() => null),
        ]);
        if (signal.aborted) return;
        report = r;
        brokersCount = gaps?.compared?.length ?? 0;
        brokersRead = brokersCount > 0;
        comparedIds = gaps?.compared ?? [];
        tracked = gaps?.tracked ?? 0;
        layout = (map?.racks ?? []).map((k) => ({ rack: k.name, brokers: k.machines.flatMap((m) => m.brokers.map((b) => b.id)) }));
        answerAt = morning?.at ?? 0;
      }, true, LIVE_MS);
    });
    return () => poll.stop();
  });

  const all = $derived<Tile[]>(report ? tiles(report, { brokersRead }) : []);
  const asked = $derived(router.query.get('control'));
  /** The check shown: the one of the address, else the one with the gravest findings, else the first. */
  const chosen = $derived<CheckId>(
    (CHECK_IDS as string[]).includes(asked ?? '') ? (asked as CheckId) : defaultCheck(all),
  );
  const tile = $derived(all.find((x) => x.check === chosen));
  const findings = $derived<CheckFinding[]>(report ? sortFindings(report.findings.filter((f) => f.check === chosen)) : []);
  const at = $derived(report ? timeOfDay(report.at) : '');
  const age = $derived(report ? (answerAt > 0 ? readingAge(answerAt, report.at) : 0) : 0);
  const old = $derived(!!report && (!report.live || age > STALE_MS));
  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tn(k as never, n, v) };
  const found = $derived(all.reduce((n, x) => n + x.count, 0));

  /** Why a check is not judged: the reason of its skipped entries (topics not read, replication factor not read, no broker read). */
  const why = (c: CheckId) => whyUnjudged(c, report?.skipped ?? [], brokersRead, tr);
  const NIVEAU = { severe: 'bad', warn: 'warn' } as const;
  const band = $derived<Indicateur[]>(
    all.map((x) => {
      const unjudged = x.level === 'unjudged';
      return {
        id: x.check,
        valeur: unjudged ? t('checks.tile.unjudged') : String(x.count),
        unite: unjudged ? undefined : tn('checks.tile.unit', x.count),
        libelle: t(`checks.check.${x.check}` as Key),
        // A check not judged is a hatched tile that says so; the reason is its sub-line and its bubble, never a sound figure.
        detail: unjudged ? why(x.check) : tileSub(x.check, report?.findings ?? [], brokersCount, tr),
        niveau: x.level === 'unjudged' ? 'mute' : x.level === 'info' ? undefined : x.level === 'ok' ? 'ok' : NIVEAU[x.level],
        bulle: unjudged ? why(x.check) : undefined,
        choisi: x.check === chosen,
        href: keep(`${base}/checks`, { control: x.check }),
        testid: `checks-tile-${x.check}`,
      };
    }),
  );

  const LEGEND = ['ok', 'warn', 'severe', 'info', 'unjudged'] as const;
  const MARK = { ok: 'ok', warn: 'warn', severe: 'bad', unjudged: 'mute' } as const;
  /** The cards of « Que faire ? » stop here; the others are counted. */
  const CARDS = 6;
  const cards = $derived(findings.slice(0, CARDS));
  /** The remediation box stands after the last card that is not for information (the cards are sorted gravest first). */
  const remedyAfter = $derived(cards.reduce((n, f, i) => (f.severity === 'info' ? n : i), -1));

  /** « Que faire ? » goes in the column of the frame (the detail of the screen), only while a check shows findings. */
  const todoShown = $derived(!!report && !nothingJudged(all) && !allClear(all) && tile?.level !== 'unjudged' && findings.length > 0);

  const NAMED = 6;
  const objects = (f: CheckFinding) => {
    const shown = f.objects.slice(0, NAMED);
    const more = f.total - shown.length;
    return more > 0 ? `${shown.join(', ')} · ${t('checks.list.objects', { n: more })}` : shown.join(', ');
  };
</script>

{#snippet mark(level: (typeof LEGEND)[number])}
  {#if level === 'info'}
    <svg class="info" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M6 1 L11 6 L6 11 L1 6 Z" fill="none" stroke="currentColor" stroke-width="1.5" /></svg>
  {:else}
    <LevelMark niveau={MARK[level]} />
  {/if}
{/snippet}

{#snippet que()}
  <div class="que" data-testid="checks-todo">
    <h3>{t('checks.todo.title')}</h3>
    <p class="muted small">{t(`checks.todo.${chosen}` as Key)}</p>
    {#each cards as f, i (i)}
      {@const l = findingLines(f, tr)}
      <div class="card {f.severity}" data-testid="checks-card" data-severity={f.severity}>
        <div class="c1">
          {#if f.severity === 'info'}{@render mark('info')}{:else}<LevelMark niveau={f.severity === 'severe' ? 'bad' : 'warn'} />{/if}
          <span class="nom">{objects(f)}</span>
        </div>
        {#if l.key}<div class="key mono small muted">{l.key}</div>{/if}
        <div class="at small">
          <span>{t('checks.list.expected')}</span><span>{l.expected}</span>
          <span>{t('checks.list.found')}</span><span>{l.found}</span>
        </div>
      </div>
      {#if i === remedyAfter}
        <div class="rem small" data-testid="checks-remedy">
          <div class="rt"><b>{t('checks.remedy.title')}</b><span class="tag">{t('checks.remedy.later')}</span></div>
          {t('checks.remedy.laterText')}
        </div>
      {/if}
    {/each}
    {#if findings.length > CARDS}<p class="muted small" data-testid="checks-more">{tn('checks.todo.more', findings.length - CARDS, { n: findings.length - CARDS })}</p>{/if}
  </div>
{/snippet}

<Screen id={screenId} {fil} droite={todoShown ? que : undefined} droiteSansTitre>
  {@render banners?.()}
  {#if report === null}
    {#if poll.status === 'failed'}
      <div class="panel" data-testid="checks-error">
        <p>{t('checks.error', { msg: poll.message })}</p>
        <button type="button" onclick={() => poll.reload()} data-testid="checks-retry">{t('checks.retry')}</button>
      </div>
    {:else}
      <p class="muted" data-testid="checks-loading">{t('common.loading')}</p>
    {/if}
  {:else}
    <div class="id muted small">
      <span data-testid="checks-summary">
        {t('checks.reading', { time: at })} · {t('checks.summary', { checks: CHECK_IDS.length, findings: tn('checks.tile.count', found), unjudged: tn('checks.summary.unjudged', unjudgedCount(all)) })}
      </span>
      <span class="legend" data-testid="checks-legend">
        {#each LEGEND as l (l)}<span data-level={l}>{@render mark(l)}{t(`checks.level.${l}` as Key)}</span>{/each}
      </span>
    </div>
    {#if old}<p class="panel" data-testid="checks-old">{t('checks.old', { age: ageText(age, tr) })}</p>{/if}
    <!-- Titles and sub-lines of the tiles are long (« Élection non propre », « les mêmes sur les 11 brokers »): two rows of three keep them whole. -->
    <Indicators items={band} testid="checks-tiles" minTile={200} />
    {#if nothingJudged(all)}
      <div class="panel six hatch" data-testid="checks-nothing">
        <div class="names">{#each all as x (x.check)}<span><LevelMark niveau="mute" />{t(`checks.check.${x.check}` as Key)}</span>{/each}</div>
        <p>{t('checks.empty.nothingRead', { time: at })}</p>
      </div>
    {:else if allClear(all)}
      <div class="panel six" data-testid="checks-clear">
        <div class="names">{#each all as x (x.check)}<span><LevelMark niveau="ok" />{t(`checks.check.${x.check}` as Key)}</span>{/each}</div>
        <p>{t('checks.empty.allClear', { time: at })}</p>
      </div>
    {:else}
        <section class="panel check" data-testid="checks-detail" data-check={chosen}>
          <h2>{t(`checks.check.${chosen}` as Key)}</h2>
          <p class="muted">{t(`checks.about.${chosen}` as Key)}</p>
          {#if tile?.level === 'unjudged'}
            <p data-testid="checks-unjudged">{t('checks.tile.unjudged')} · {why(chosen)}</p>
          {:else if findings.length === 0}
            <p data-testid="checks-none">{t('checks.level.ok')}</p>
          {:else}
            <!-- The drawing of the check (axis, grid, triads) comes here, above the list of the findings. -->
            <div data-testid="checks-drawing">
              {#if chosen === 'family_outlier'}<FamilyAxis {findings} />
              {:else if chosen === 'broker_config_differs' || chosen === 'listeners_differ'}<BrokerGrid {findings} {layout} compared={comparedIds} tracked={chosen === 'broker_config_differs' ? tracked : 0} />
              {:else if chosen === 'min_isr_one'}<ReplicaTriads {findings} />
              {:else}<FindingPills {findings} />{/if}
            </div>
            <ul class="findings" data-testid="checks-findings">
              {#each findings as f, i (i)}
                {@const l = findingLines(f, tr)}
                <li data-severity={f.severity}>
                  <b>{objects(f)}</b>
                  {#if l.key}<span class="muted mono">{l.key}</span>{/if}
                  <span>{t('checks.list.found')} : {l.found}</span>
                  <span class="muted">{t('checks.list.expected')} : {l.expected}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </section>
    {/if}
  {/if}
</Screen>

<style>
  .id {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
    white-space: nowrap;
  }
  .legend {
    display: flex;
    gap: var(--s3);
    margin-left: auto;
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .info {
    color: var(--muted);
  }
  .check {
    min-width: 0;
    margin-top: var(--s2);
  }
  .que {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .que h3 {
    margin: 0;
  }
  .card {
    --c: var(--mute);
    min-width: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--c);
    border-radius: var(--r2);
    background: linear-gradient(90deg, color-mix(in srgb, var(--c) 13%, var(--panel)), var(--panel) 70%);
  }
  .card.warn {
    --c: var(--warn);
  }
  .card.severe {
    --c: var(--bad);
  }
  .card.info {
    border-style: dashed;
    border-left-style: solid;
  }
  .c1 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .nom {
    min-width: 0;
    font-weight: 600;
    overflow-wrap: break-word;
  }
  .key {
    margin-top: 0;
    overflow-wrap: break-word;
  }
  .mono {
    font-family: var(--mono);
  }
  .at {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 0 var(--s2);
    margin-top: var(--s1);
    color: var(--muted);
    overflow-wrap: break-word;
  }
  .at > span:nth-child(odd) {
    font-weight: 600;
    color: var(--text);
  }
  .rem {
    padding: var(--s1) var(--s2);
    border: 1px dashed var(--mute);
    border-radius: var(--r2);
    color: var(--muted);
    background: var(--mute-hatch);
  }
  .rt {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 0;
    color: var(--text);
  }
  .six {
    margin-top: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .six.hatch {
    border-style: dashed;
    background: var(--mute-hatch), var(--panel);
  }
  .names {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .names span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .findings {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
  }
  .findings li {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    min-width: 0;
    overflow-wrap: break-word;
  }
  .findings li > * {
    min-width: 0;
  }
</style>
