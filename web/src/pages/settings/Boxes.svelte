<script lang="ts">
  // The clusters drawn: a column per environment, a box each, its four rights at the same places, so the one unlike the others is seen
  // without reading. A right open or shut is a choice (slate); amber is for what waits for a restart.
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { router } from '../../lib/router.svelte';
  import type { SettingsSection } from '../../lib/settings';
  import { itemPath, type SettingsForm } from '../../lib/settingsForm.svelte';
  import ClusterSide from './ClusterSide.svelte';
  import { CROWD, RIGHTS, addressOf, clusterFacts, columns, gone, moves, sharedPrefix, type ClusterFacts, type Right } from './facts';
  import { panel } from './panel.svelte';

  let { form, info, readOnly, onopen }: { form: SettingsForm; info: SettingsSection; readOnly: boolean; onopen: (i: number) => void } = $props();

  const PICTOS: Record<Right, Picto> = { write: 'gesture', security: 'shield', produce: 'messages', approval: 'stamp' };

  const items = $derived(form.list(''));
  const clusters = $derived(items.map(clusterFacts));
  const byId = (value: unknown) => new Map((Array.isArray(value) ? value : []).map((c) => [clusterFacts(c).id, c as unknown]));
  const saved = $derived(byId(form.loaded?.value));
  const running = $derived(Array.isArray(panel.running) ? byId(panel.running) : undefined);
  const states = $derived(
    clusters.map((c, i) => {
      const was = running?.get(c.id);
      return {
        moves: was ? moves(clusterFacts(was), c) : [],
        added: !!running && !was,
        draft: JSON.stringify(items[i]) !== JSON.stringify(saved.get(c.id)),
        errors: form.errorsUnder(itemPath('', i)),
      };
    }),
  );
  const cols = $derived(columns(clusters));
  const lu = $derived(addressOf(router.query).lu);
  // Removed from the saved text and still followed: a box of their own, as long as no restart has passed.
  const left = $derived(running ? gone(panel.running, form.loaded?.value) : []);
  const asked = $derived(left.find((c) => c.id === lu));
  const chosen = $derived.by(() => {
    if (asked) return -1;
    const found = clusters.findIndex((c) => c.id === lu);
    if (found >= 0) return found;
    const waiting = states.findIndex((s) => s.moves.length > 0);
    return waiting >= 0 ? waiting : clusters.length && !left.length ? 0 : -1;
  });

  const away = $derived(chosen < 0 ? (asked ?? left[0]) : undefined);

  $effect(() => {
    panel.side = side;
    return () => (panel.side = undefined);
  });
  $effect(() => {
    panel.chosen = (away ?? clusters[chosen])?.id || undefined;
    return () => (panel.chosen = undefined);
  });

  // In a crowd a box is a line, the shared start of the names is said once, and a name or an environment can be searched.
  const crowd = $derived(clusters.length > CROWD);
  const prefix = $derived(crowd ? sharedPrefix(clusters.map((c) => c.name)) : '');
  let search = $state('');
  const found = (i: number) => {
    const q = search.trim().toLowerCase();
    return !q || `${clusters[i].name} ${clusters[i].env} ${t(`settingsFrame.env.${(clusters[i].env || 'none') as 'none'}`)}`.toLowerCase().includes(q);
  };

  /** What is the same for all is said once. */
  const same = $derived.by(() => {
    if (!clusters.length) return '';
    const tls = clusters.filter((c) => c.tls).length;
    const strict = clusters.filter((c) => c.strict).length;
    const alike = clusters.every((c) => c.max === clusters[0].max && !c.strict);
    return [
      clusters.every((c) => c.sim) ? t('settingsFrame.same.sim') : '',
      !tls ? t('settingsFrame.same.noTls') : tls === clusters.length ? t('settingsFrame.same.tls') : t('settingsFrame.same.someTls', { n: tls, total: clusters.length }),
      alike ? tn('settingsFrame.same.max', clusters[0].max, { n: num(clusters[0].max) }) : strict ? tn('settingsFrame.same.strict', strict) : '',
    ]
      .filter(Boolean)
      .join(', ') + (prefix ? ` ; ${t('settingsFrame.same.prefix', { prefix })}` : '');
  });

  const also = (c: ClusterFacts) => (c.also.length ? c.also.map((k) => t(`settingsFrame.box.${k}`)).join(', ') : t('settingsFrame.box.brokers'));
</script>

{#snippet side()}
  {#if chosen >= 0}
    <ClusterSide cluster={clusters[chosen]} moves={states[chosen].moves} at={itemPath('', chosen)} {readOnly} reason={info.reason} onedit={() => onopen(chosen)} />
  {:else if away}
    <ClusterSide cluster={away} moves={[]} at="" readOnly={false} gone />
  {/if}
{/snippet}

<span class="muted">{same}</span>
{#if crowd}<input type="search" class="find" bind:value={search} placeholder={t('settingsFrame.search')} aria-label={t('settingsFrame.search')} data-testid="settings-cluster-search" />{/if}
{#if !clusters.length && !left.length}<p class="muted" data-testid="settings-clusters-none">{t('settingsFrame.none')}</p>
{:else if clusters.length && !clusters.some((_, i) => found(i))}<p class="muted">{t('settingsFrame.notFound')}</p>{/if}
<div class="cols" class:crowd data-testid="settings-clusters-cards">
  {#each cols as col (col.env)}
    {#if col.at.some(found)}
    <section class="col">
      <h4>
        <span>{t(`settingsFrame.env.${(col.env || 'none') as 'none'}`)}</span>
        <span class="muted">{col.apart === undefined ? col.at.length : col.apart ? t('settingsFrame.env.apart', { n: col.apart, total: col.at.length }) : t('settingsFrame.env.same', { n: col.at.length })}</span>
      </h4>
      {#each col.at as i, k (i)}
        {#if found(i)}
        {#if crowd && col.apart && k === col.apart && !search.trim()}<span class="muted others">{tn('settingsFrame.crowd.others', col.at.length - col.apart)}</span>{/if}
        {@const c = clusters[i]}
        {@const s = states[i]}
        <button type="button" class="box" class:late={s.moves.length > 0 || s.added} aria-pressed={chosen === i} onclick={() => router.set({ lu: c.id })} data-testid={`settings-cluster-card:${itemPath('', i)}`} data-id={c.id}>
          <span class="top">
            <CurveIcon name="cluster" size={24} testid="settings-cluster-picto" />
            <span class="names">
              <b title={c.name}>{c.name.slice(prefix.length) || t('settings.form.clusters.newOne')}</b>
              {#if s.errors > 0}<span class="bad" data-testid="settings-cluster-card-errors">{tn('settings.form.errors', s.errors)}</span>
              {:else if s.draft}<span class="draft">{t('settingsFrame.box.draft')}</span>
              {:else if s.moves.length}<span class="warn">{tn('settingsFrame.box.waits', s.moves.length)}</span>
              {:else if s.added}<span class="warn">{t('settingsFrame.box.added')}</span>
              {:else}<span class="muted">{also(c)}</span>{/if}
            </span>
          </span>
          {#if c.write || c.security || c.produce || c.families.length}
            <span class="rights">
              {#each RIGHTS as r (r)}
                {@const n = r === 'approval' ? c.families.length : c[r] ? 1 : 0}
                <span class="cell" class:open={n > 0} class:moved={s.moves.some((m) => m.k === r)} data-right={r} data-open={n > 0} aria-label="{t(`settingsFrame.right.${r}`)} : {n || t('settingsFrame.right.shut')}">
                  {#if n > 0}<CurveIcon name={PICTOS[r]} size={18} testid="settings-cluster-right" />{#if r === 'approval'}<b>{n}</b>{/if}{/if}
                </span>
              {/each}
            </span>
          {:else}
            <span class="rights none muted">{t('settingsFrame.box.readonly')}</span>
          {/if}
        </button>
        {/if}
      {/each}
    </section>
    {/if}
  {/each}
  {#if left.length}
    <section class="col" data-testid="settings-clusters-gone">
      <h4><span>{t('settingsFrame.env.gone')}</span><span class="muted">{left.length}</span></h4>
      {#each left as c (c.id)}
        <button type="button" class="box late" aria-pressed={away?.id === c.id} onclick={() => router.set({ lu: c.id })} data-testid={`settings-cluster-gone:${c.id}`}>
          <span class="top">
            <CurveIcon name="cluster" size={24} testid="settings-cluster-picto" />
            <span class="names"><b title={c.name}>{c.name}</b><span class="warn">{t('settingsFrame.box.gone')}</span></span>
          </span>
        </button>
      {/each}
    </section>
  {/if}
</div>
{#if form.error('')}<span class="bad" role="alert" data-testid="settings-field-error">{form.error('')}</span>{/if}

<style>
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
    gap: var(--s3);
    align-items: stretch;
  }
  .col {
    display: grid;
    align-content: start;
    gap: var(--s2);
    padding: var(--s2);
    border-top: 4px solid var(--mute);
    border-radius: var(--r1);
    background: var(--layer);
    min-width: 0;
  }
  h4 {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t2);
  }
  h4 .muted {
    font-weight: 400;
  }
  .box {
    display: grid;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    text-align: left;
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    min-width: 0;
  }
  .box.late {
    border: 2px solid var(--warn);
  }
  .box[aria-pressed='true'] {
    border: 2px solid var(--accent);
    background: var(--surface);
    color: inherit;
  }
  .box.late[aria-pressed='true'] {
    box-shadow: inset 0 0 0 2px var(--warn);
  }
  .top {
    display: flex;
    gap: var(--s2);
    align-items: center;
    min-width: 0;
  }
  .names {
    display: grid;
    min-width: 0;
    font-size: var(--t1);
  }
  .names b {
    font-size: var(--t2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .rights {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s1);
    min-height: 2.15rem;
  }
  .rights.none {
    display: flex;
    align-items: center;
    font-size: var(--t1);
  }
  .cell {
    display: flex;
    gap: var(--s1);
    align-items: center;
    justify-content: center;
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
  }
  .cell.open {
    border: 1px solid var(--mute);
    background: var(--layer);
  }
  .cell.moved {
    border: 2px solid var(--warn);
    background: var(--note);
  }
  .find {
    justify-self: start;
    width: min(100%, 18rem);
  }
  .others {
    font-size: var(--t1);
  }
  /* A line per cluster: the picture and the second line of words give way, what waits stays. */
  .crowd .col {
    gap: var(--s1);
  }
  .crowd .box {
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
  }
  .crowd .top :global(svg),
  .crowd .names .muted {
    display: none;
  }
  .crowd .rights {
    grid-template-columns: repeat(4, 1.6rem);
    min-height: 1.5rem;
  }
  .crowd .rights.none {
    display: flex;
  }
  .muted {
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .draft {
    color: var(--accent);
    font-weight: 600;
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
    font-size: var(--t1);
  }
</style>
