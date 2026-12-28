<script lang="ts">
  // « Nothing apart »: the brokers by rack, each with its tick; a broker whose settings were not read has none.
  import { rackPaint } from '../../../lib/groupDraw';
  import { num } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { tickOf } from './top';
  import type { RackOfBrokers } from './rail';

  let {
    racks,
    id,
    settings,
    differ = [],
    stale = false,
  }: { racks: RackOfBrokers[]; id: number; /** How many settings were compared. */ settings: number; /** Brokers that are not with the majority: no tick. */ differ?: number[]; /** An old reading: no tick. */ stale?: boolean } = $props();
  const names = $derived(racks.map((r) => r.name).filter(Boolean));
  const crowd = $derived(racks.reduce((n, r) => n + r.brokers.length, 0) > 24);
</script>

<div class="title">
  <h2>{t('bset.alike.title')}</h2>
  {#if !differ.length && !stale && racks.every((r) => r.brokers.every((b) => b.compared))}<span>{tn('bset.alike.note', settings, { n: num(settings) })}</span>{/if}
</div>
<ul class="racks" data-testid="broker-settings-alike">
  {#each racks as r (r.name)}
    <li style:--paint={rackPaint(r.name, names)}>
      {#if r.name}<b title={r.name}>{r.name}</b>{/if}
      <ol class:crowd>
        {#each r.brokers as b (b.id)}
          {@const odd = b.compared && differ.includes(b.id)}
          <li class:self={b.id === id} class:unread={!b.compared} class:odd title={!b.compared ? t('bset.alike.unread', { id: b.id }) : odd ? t('bset.alike.differs', { id: b.id }) : undefined}>
            <span class="tick" aria-hidden="true">{tickOf(b, odd, stale)}</span>{b.id}
          </li>
        {/each}
      </ol>
    </li>
  {/each}
</ul>

<style>
  .title {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .title span {
    font-size: var(--t2);
    color: var(--muted);
  }
  ul,
  ol {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .racks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr));
    gap: var(--s2);
    margin-bottom: var(--s4);
  }
  .racks > li {
    min-width: 0;
    padding: var(--s2) var(--s3);
    border-radius: var(--r2);
    border-left: 4px solid var(--paint);
    background: linear-gradient(color-mix(in srgb, var(--paint) 6%, var(--surface)), color-mix(in srgb, var(--paint) 14%, var(--surface)));
  }
  b {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t2);
    margin-bottom: var(--s2);
  }
  ol {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  ol li {
    flex: 1 1 3.5rem;
    display: flex;
    justify-content: center;
    align-items: center;
    gap: var(--s1);
    min-height: 3.5rem;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t2);
    font-weight: 600;
  }
  .crowd li {
    flex: 0 0 3.2rem;
    min-height: 1.8rem;
    font-size: var(--t1);
  }
  ol li.self {
    border: 2px solid var(--accent);
  }
  .tick {
    color: var(--ok-ink);
  }
  .odd .tick {
    color: var(--warn-ink);
  }
  .unread {
    color: var(--muted);
    border-style: dashed;
  }
  .unread .tick {
    color: var(--muted);
  }
</style>
