<script lang="ts">
  // The essential settings of a consumer group that Koncierge serves: its protocol, its assignment strategy and, live on a classic group,
  // the session timeout the members declared. What is not served (heartbeat, auto.offset.reset, retention of the offsets) is not drawn.
  import type { GroupDetail } from '../../lib/api';
  import { duration } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { group, settingsHref }: { group: GroupDetail; settingsHref: string } = $props();

  const s = $derived(group.summary);
  const timeouts = $derived(Object.values(group.session_timeouts ?? {}).filter((v) => Number.isFinite(v)));
  const session = $derived(timeouts.length ? (Math.min(...timeouts) === Math.max(...timeouts) ? duration(timeouts[0]) : `${duration(Math.min(...timeouts))} – ${duration(Math.max(...timeouts))}`) : null);
  const tiles = $derived(
    [
      { key: 'protocol', value: s.type ?? s.protocol_type ?? null },
      { key: 'assignor', value: s.coordination === 'manual' ? t('group.identity.manual') : (s.protocol ?? null) },
      { key: 'session', value: session },
    ].filter((x): x is { key: string; value: string } => !!x.value),
  );
</script>

<!-- Always drawn: the access and team cards do not depend on the settings the group serves. -->
<section class="panel zone" aria-label={t('group.desc.set.title')} data-testid="group-desc-settings">
  <header>
    <h2>{t('group.desc.set.title')}</h2>
    <a class="go" href={settingsHref} data-testid="group-desc-settings-go">{t('group.view.access')} ↗</a>
  </header>
  <!-- One row at the great widths: the tiles, then the access and the team; the grid folds them on fewer columns on a narrower screen. -->
  <div class="cards">
    {#each tiles as x (x.key)}
      <div class="card" data-testid="group-desc-setting" data-key={x.key}>
        <span class="k">{t(`group.desc.set.${x.key}` as 'group.desc.set.protocol')}</span>
        <b class="v">{x.value}</b>
      </div>
    {/each}
    <div class="card" data-testid="group-desc-access">
      <span class="k">{t('group.desc.set.access')} <small>{t('group.desc.set.accessSub')}</small></span>
      <a class="v plain" href={settingsHref} use:tip={t('group.desc.set.accessNone')}>{t('group.desc.set.accessShort')} ↗</a>
    </div>
    <div class="card" data-testid="group-desc-team">
      <span class="k">{t('group.desc.set.team')} <small>{t('group.desc.set.teamSub')}</small></span>
      {#if s.team}
        <b class="v">{s.team}</b>
      {:else}
        <a class="v plain" href={settingsHref} use:tip={t('group.desc.set.teamNone')}>{t('group.desc.set.teamShort')} ↗</a>
      {/if}
    </div>
  </div>
</section>

<style>
  .zone { padding: var(--s2) var(--s3) var(--s3); min-width: 0; }
  header { display: flex; align-items: center; gap: var(--s3); margin-bottom: var(--s2); }
  h2 { margin: 0 auto 0 0; font-size: var(--t3); }
  .go { font-size: var(--t1); }
  .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(8.5rem, 1fr)); gap: var(--s2); }
  .card { display: grid; gap: var(--s1); padding: var(--s2); border: 1px solid var(--border); border-radius: var(--r1); background: var(--surface); min-width: 0; }
  .k { font-size: var(--t1); color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { font-weight: 400; }
  .v.plain { font-weight: 400; }
  .v { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
