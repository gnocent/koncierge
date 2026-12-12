<script lang="ts">
  // The check after a restart face to the state it started from, point by point. A verdict is said as « comme avant », « pas pire »,
  // « pas encore » or « pire »: never a score. Shared by the units of an operation and by a restart seen.
  import type { CheckPoint, UnitChecks } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';

  /** A restart seen: its leaders are awaited 15 minutes, not the interval of the automatic rebalance. */
  let { checks, seen = false }: { checks: UnitChecks; seen?: boolean } = $props();

  const detail = (p: CheckPoint) => {
    const n = [p.before !== undefined ? t('operation.point.before', { n: p.before }) : '', p.now !== undefined ? t('operation.point.now', { n: p.now }) : ''].filter(Boolean).join(' · ');
    // The server names a note by a code; the changed keys of a configuration come as a list.
    const why = !p.detail ? '' : tk(`operation.point.note.${p.detail}${seen && p.detail === 'not_back' ? '.seen' : ''}`, {}, t('operation.point.keys', { keys: p.detail.replaceAll(',', ', ') }));
    return [n, why].filter(Boolean).join(' · ');
  };
</script>

<div class="check" data-testid="operation-check" data-verdict={checks.verdict}>
  <h4>{t('operation.check.title')} <span class="muted small">{timeOfDay(checks.at)}</span> <b class="v {checks.verdict}">{t(`operation.verdict.${checks.verdict}` as Key)}</b></h4>
  <ul>
    {#each checks.points as p (p.name)}
      <li data-point={p.name} data-verdict={p.verdict}>
        <span class="pn">{t(`operation.point.${p.name}` as Key)}</span>
        <b class="v {p.verdict}">{t(`operation.verdict.${p.verdict}` as Key)}</b>
        <span class="muted small">{detail(p)}</span>
      </li>
    {/each}
  </ul>
</div>

<style>
  h4 {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  ul {
    list-style: none;
    margin: var(--s1) 0 0;
    padding: 0;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    align-items: baseline;
    font-size: var(--t1);
  }
  .pn {
    min-width: 8rem;
  }
  .v.same,
  .v.not_worse {
    color: var(--ok-ink);
  }
  .v.wait {
    color: var(--warn-ink);
  }
  .v.worse {
    color: var(--bad-ink);
  }
</style>
