<script lang="ts">
  // The plugins of the Connect clusters side by side (figure 2): third zone of the inventory, folded, for the operators only (nothing at all
  // on a 403). One dot per Connect cluster on the axis of the versions; only the plugins that differ are drawn. The answer comes from the
  // background readings, never from Connect.
  import { onMount } from 'svelte';
  import { api, ApiError, type ConnectPluginDiff, type ConnectPluginsCompare } from '../../lib/api';
  import { middleCut } from '../../lib/connect';
  import { timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { cluster, connect }: { cluster: string; connect: string } = $props();
  let data = $state.raw<ConnectPluginsCompare | null>(null);
  let open = $state(false);
  // A reading that failed for another reason than the right (not a 403): said, the zone stays.
  let failed = $state(false);

  onMount(() => {
    const ac = new AbortController();
    api
      .connectPluginsCompare(ac.signal)
      .then((r) => (data = r))
      // A reader (403): the zone is not shown. Another failure is said, not hidden.
      .catch((e) => {
        if (!ac.signal.aborted && !(e instanceof ApiError && e.status === 403)) failed = true;
      });
    return () => ac.abort();
  });

  const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';
  // A Connect cluster is known by its Kafka cluster and its name: the name alone is unique only inside one Kafka cluster.
  const keyOf = (c: { cluster: string; connect: string }) => c.cluster + '/' + c.connect;
  const ambiguous = $derived.by(() => {
    const seen = new Set<string>();
    const twice = new Set<string>();
    for (const c of data?.connects ?? []) (seen.has(c.connect) ? twice : seen).add(c.connect);
    return twice;
  });
  /** The name of a Connect cluster, with its Kafka cluster when another one has the same name. */
  const label = (c: { cluster: string; connect: string }) => (ambiguous.has(c.connect) ? `${c.connect} (${c.cluster})` : c.connect);
  /** What tells the names apart: the initial after their common prefix (P, L, M for connect-par1, connect-lyo1, connect-mrs1); A, B, C if two initials are the same. */
  function initialsOf(names: string[]): string[] {
    let n = 0;
    while (names.length > 1 && names.every((x) => x.length > n && x[n] === names[0][n])) n++;
    const first = names.map((x) => (x[n] ?? '').toUpperCase());
    return first.every((f) => f !== '') && new Set(first).size === first.length ? first : names.map((_, i) => letters[i % letters.length]);
  }
  const initials = $derived(initialsOf(data?.connects.map(label) ?? []));
  const compared = $derived(data?.connects.filter((c) => c.at > 0) ?? []);
  const mine = $derived(data?.connects.find((c) => c.cluster === cluster && c.connect === connect));
  const letterOf = (k: string) => initials[data?.connects.findIndex((c) => keyOf(c) === k) ?? 0] ?? '?';
  const others = $derived(compared.filter((c) => !(c.cluster === cluster && c.connect === connect)));
  const mute = $derived(compared.filter((c) => !c.reachable));
  const never = $derived(data?.connects.filter((c) => c.at === 0) ?? []);
  // The plugins drawn on the axis: two versions said and different.
  const drawn = $derived((data?.differing ?? []).filter((d) => new Set(d.versions.map((v) => v.version)).size > 1));
  const absent = $derived((data?.differing ?? []).filter((d) => d.missing.length > 0));

  /** Numeric parts first: 14.0.12 before 14.1.0, 3.9 before 3.10. */
  function byVersion(a: string, b: string): number {
    const [x, y] = [a.split(/[.\-]/), b.split(/[.\-]/)];
    for (let i = 0; i < Math.max(x.length, y.length); i++) {
      const [p, q] = [x[i] ?? '0', y[i] ?? '0'];
      const [n, m] = [Number(p), Number(q)];
      const c = Number.isNaN(n) || Number.isNaN(m) ? p.localeCompare(q) : n - m;
      if (c) return c;
    }
    return 0;
  }

  /** The dots of one plugin: the Connect clusters at the same version share one. */
  function dots(d: ConnectPluginDiff) {
    const versions = [...new Set(d.versions.map((v) => v.version ?? ''))].sort(byVersion);
    return versions.map((v, i) => ({
      version: v,
      left: versions.length === 1 ? 50 : 8 + (84 * i) / (versions.length - 1),
      at: d.versions.filter((x) => (x.version ?? '') === v),
    }));
  }
  const simple = (cls: string) => cls.slice(cls.lastIndexOf('.') + 1);
</script>

{#if failed}
  <section data-testid="connect-inventory-plugins-failed">
    <p class="small"><b>{t('connect.plug.title')}</b> <span class="muted">{t('connect.plug.failed')}</span></p>
  </section>
{:else if data}
  <section data-testid="connect-inventory-plugins" data-differing={drawn.length}>
    <button type="button" class="head" aria-expanded={open} onclick={() => (open = !open)} data-testid="connect-inventory-plugins-toggle">
      <b>{t('connect.plug.title')}</b>
      <span class="small" class:muted={!drawn.length}>
        {#if mine}{t('connect.plug.on', { n: mine.plugins, name: label(mine) })}{:else}{t('connect.plug.none')}{/if}{#if drawn.length}{' · '}{tn('connect.plug.differ', drawn.length)}{/if}{#if mine && mine.at}{' · '}{t('connect.plug.readAt', { at: timeOfDay(mine.at) })}{/if}
      </span>
      {#if drawn.length}<span class="bar" aria-hidden="true">{#each drawn as d (d.class)}<i class="bad"></i>{/each}</span>{/if}
    </button>
    {#if open}
      {#each mute as c (keyOf(c))}
        <p class="banner warn small" data-testid="connect-plugins-mute">{t('connect.plug.mute', { name: label(c), at: timeOfDay(c.at) })}</p>
      {/each}
      {#each never as c (keyOf(c))}<p class="small muted" data-testid="connect-plugins-never">{t('connect.plug.never', { name: label(c) })}</p>{/each}
      {#if compared.length < 2}
        <p class="small" data-testid="connect-plugins-alone">{compared[0] ? t('connect.plug.on', { n: compared[0].plugins, name: label(compared[0]) }) + '. ' : ''}{t('connect.plug.alone')}</p>
      {:else}
        {#each drawn as d (d.class)}
          <div class="pl" data-testid="connect-plugin" data-class={d.class}>
            <span class="mono" title={d.class}>{middleCut(simple(d.class))}</span>
            <div class="ax" role="img" aria-label={d.versions.map((v) => `${label(v)} ${v.version}`).join(', ')}>
              {#each dots(d) as p (p.version)}
                <span class="dot" class:many={p.at.length > 1} style="left:{p.left}%" data-version={p.version} title={t('connect.plug.dot', { connects: p.at.map(label).join(', '), version: p.version })}>
                  <i>{p.at.length > 1 ? p.at.length : letterOf(keyOf(p.at[0]))}</i>{p.version}
                </span>
              {/each}
            </div>
          </div>
        {/each}
        {#each absent as d (d.class)}
          <p class="small" data-testid="connect-plugin-missing" data-class={d.class}><span class="mono" title={d.class}>{middleCut(simple(d.class))}</span> {t('connect.plug.missing', { names: d.missing.map(label).join(', ') })}</p>
        {/each}
        {#if data.differing.length}
          <p class="small muted">{compared.map((c) => `${letterOf(keyOf(c))} ${label(c)}`).join(' · ')} · {t('connect.plug.legend')}
            {#each others as c (c.cluster + '/' + c.connect)}{' '}<a class="go" href="/c/{encodeURIComponent(c.cluster)}/connect?in={encodeURIComponent(c.connect)}" data-testid="connect-plugins-go" data-connect={c.connect} data-cluster={c.cluster}>{label(c)} ↗</a>{/each}</p>
        {:else}
          <p class="small muted" data-testid="connect-plugins-nothing">{t(data.unversioned.length ? 'connect.plug.nothingSaid' : 'connect.plug.nothing')}</p>
        {/if}
        {#if data.same}<p class="small muted" data-testid="connect-plugins-same">{tn('connect.plug.same', data.same)}</p>{/if}
        {#if data.unversioned.length}<p class="small muted" data-testid="connect-plugins-unversioned">{t('connect.plug.unversioned', { names: data.unversioned.map(simple).join(', ') })}</p>{/if}
      {/if}
    {/if}
  </section>
{/if}

<style>
  section {
    border-top: 1px solid var(--border, transparent);
    padding: var(--s1) 0;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    cursor: pointer;
    text-align: left;
  }
  .bar {
    display: flex;
    gap: var(--s1);
    width: 6rem;
    height: 8px;
  }
  .bar i {
    flex: 1;
    border-radius: var(--r1);
    background: var(--warn, #c80);
  }
  p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .pl {
    display: grid;
    grid-template-columns: minmax(8rem, 14rem) 1fr;
    align-items: center;
    gap: var(--s2);
    margin: var(--s1) 0;
  }
  .ax {
    position: relative;
    height: 1.6rem;
    border-bottom: 1px solid var(--border, #888);
  }
  .dot {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .dot i {
    display: inline-grid;
    place-items: center;
    width: 1.1rem;
    height: 1.1rem;
    border-radius: 50%;
    font-style: normal;
    font-size: var(--t1);
    font-weight: 600;
    background: var(--panel, transparent);
    border: 1.5px solid var(--accent, #38a);
  }
  .dot.many i {
    background: var(--accent, #38a);
    color: var(--bg, #fff);
  }
</style>
