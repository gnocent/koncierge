<script lang="ts">
  // The client machines of an application, from the assignment of its group: what each one reads, drawn with one bar
  // (partitions of the topics read, then those of repartition) at the scale of the largest. A fact, not a deduction.
  // Up to 12 machines: one row each, a click opens its threads. Beyond: eight silhouettes, a count, the absent ones (three at most).
  import type { StreamApp } from '../lib/api';
  import { dateTime, duration } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { bar, silhouettes, LIMITS } from '../lib/streams';
  import type { Key } from '../lib/i18n';
  import CurveIcon from './CurveIcon.svelte';

  let { app }: { app: StreamApp; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const W = 220;
  const isRep = (topic: string) => topic.endsWith('-repartition');
  const split = (assigned: { topic: string; partitions: number[] }[]) => {
    let read = 0;
    let rep = 0;
    for (const a of assigned) (isRep(a.topic) ? (rep += a.partitions.length) : (read += a.partitions.length));
    return { read, rep };
  };
  const ins = $derived(app.instances);
  const rows = $derived((ins?.items ?? []).map((i, n) => ({ ...i, n: n + 1, ...split(i.assigned) })));
  const most = $derived(Math.max(0, ...rows.map((r) => r.read + r.rep)));
  const before = $derived(ins?.before);
  const absent = $derived(before && (before.state === 'dropped' || before.state === 'absent') ? Math.max(0, before.count - rows.length) : 0);
  const sil = $derived(silhouettes(rows.length, absent));
  const big = $derived(rows.length + absent > LIMITS.instances);
  const lo = $derived(Math.min(...rows.map((r) => r.partitions)));
  const hi = $derived(Math.max(...rows.map((r) => r.partitions)));
  let open = $state<string | null>(null);
  // One key by application and machine: what is open does not follow to the next application, nor to a machine of the same id on another host.
  const key = (r: { id: string; host: string }) => `${app.name}|${r.id}|${r.host}`;
  const threads = (r: (typeof rows)[number]) => r.threads.length;
  const carried = $derived(ins?.carried ?? []);
  const hasRecv = $derived(rows.some((r) => r.received && r.received.read + r.received.rep > 0));
  const recvW = (r: (typeof rows)[number]) => (r.received ? bar(r.received.read, r.received.rep, most, W) : null);
  const habitWhy = $derived(['short_history', 'too_many', 'unreadable'].includes(before?.why ?? '') ? before?.why : 'unknown');
  const gone = $derived(before?.drop_from ? t('streams.mach.left', { a: dateTime(before.drop_from), b: dateTime(before.drop_to) }) : t('streams.mach.leftUnknown'));
</script>

{#if ins}
  <section class="panel mach" data-slot="instances" data-app={app.name} data-testid="stream-instances" data-big={big}>
    {#if !ins.known}
      <p class="muted" data-testid="stream-instances-unknown">{t('streams.mach.unknown')}</p>
    {:else if big}
      <div class="sil" data-testid="stream-silhouettes" role="img" aria-label={`${tn('streams.mach.here', rows.length)}, ${tn('streams.mach.away', absent)}`}>
        {#each { length: sil.drawn } as _, i (i)}<CurveIcon name="machine" size={22} testid="stream-silhouette" />{/each}
        {#if sil.more > 0}<span class="muted" data-testid="stream-sil-more">{tn('streams.mach.more', sil.more)}</span>{/if}
        {#each { length: sil.absentDrawn } as _, i (i)}<span class="gone"><CurveIcon name="machine" size={22} testid="stream-silhouette-absent" /></span>{/each}
        {#if sil.absentMore > 0}<span class="muted">+ {sil.absentMore}</span>{/if}
      </div>
      {#if rows.length}<p class="muted small" data-testid="stream-group-line">{lo === hi ? tn('streams.mach.groupSame', lo, { m: tn('streams.mach.machines', rows.length) }) : t('streams.mach.group', { m: tn('streams.mach.machines', rows.length), a: lo, b: hi })}</p>{/if}
      {#if absent > 0}<p class="muted small" data-testid="stream-sil-absent">{tn('streams.mach.absent', absent)} {gone}</p>{/if}
    {:else}
      {#if !rows.length}<p class="muted" data-testid="stream-instances-none">{t('streams.mach.none')}</p>{/if}
      {#each rows as r (r.id + r.host + r.n)}
        <div class="row" data-testid="stream-instance" data-id={r.id}>
          <button class="who" aria-expanded={open === key(r)} onclick={() => (open = open === key(r) ? null : key(r))} data-testid="stream-instance-toggle">
            <CurveIcon name="machine" size={22} />
            <span><b>{r.at_least ? t('streams.mach.atLeast', { n: 1, th: threads(r) }) : r.no_suffix ? r.id : t('streams.mach.name', { n: r.n })}</b><br /><small>{r.host} · {tn('streams.mach.threads', threads(r))}</small></span>
          </button>
          <svg class="bar" width={W} height="12" aria-hidden="true">
            <defs><pattern id="recv-hatch-{r.n}" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="2" height="4" fill="var(--bg, #fff)" opacity="0.7" /></pattern></defs>
            <rect class="read" x="0" y="0" width={bar(r.read, r.rep, most, W).read} height="12" data-testid="stream-bar-read" />
            <rect class="rep" x={bar(r.read, r.rep, most, W).read} y="0" width={bar(r.read, r.rep, most, W).rep} height="12" data-testid="stream-bar-rep" />
            {#if recvW(r) && recvW(r)!.read + recvW(r)!.rep > 0}
              <rect class="recv" x={bar(r.read, r.rep, most, W).read + bar(r.read, r.rep, most, W).rep - recvW(r)!.read - recvW(r)!.rep} y="0" width={recvW(r)!.read + recvW(r)!.rep} height="12" fill="url(#recv-hatch-{r.n})" data-testid="stream-bar-received" />
            {/if}
          </svg>
          <span class="muted small" data-testid="stream-instance-reads">{tn('streams.mach.readsRead', r.read) + ', ' + t('streams.mach.readsRep', { n: r.rep })}</span>
          {#if open === key(r)}
            <div class="threads" data-testid="stream-threads">
              {#each r.threads as th (th.member_id)}
                <span class="small mono">{th.name}</span>
                <svg class="bar" width={W} height="8" aria-hidden="true"><rect class="read" x="0" y="0" width={bar(th.partitions, 0, most, W).read} height="8" /></svg>
                <span class="muted small">{tn('streams.mach.partitions', th.partitions)}</span>
              {/each}
            </div>
          {/if}
        </div>
      {/each}
      {#if carried.length}
        {#each carried as c, i (i)}
          <div class="row" data-testid="stream-instance-absent"><span class="gone"><CurveIcon name="machine" size={22} /></span><span class="muted small" data-testid="stream-instance-carried">{t('streams.mach.left', { a: dateTime(before?.drop_from ?? 0), b: dateTime(before?.drop_to ?? 0) })} ; {t('streams.mach.carried', { a: c.read, b: c.rep })}</span></div>
        {/each}
      {:else if absent > 0}
        <div class="row" data-testid="stream-instance-absent"><span class="gone"><CurveIcon name="machine" size={22} /></span><span class="muted small">{tn('streams.mach.absent', absent)} {gone}</span></div>
      {/if}
    {/if}
    {#if ins.past}<p class="muted small" data-testid="stream-past">{t('streams.mach.past')}</p>{/if}
    {#if before && before.state === 'dropped' && !before.drop_from && before.hole_ms}<p class="muted small" data-testid="stream-hole">{t('streams.mach.hole', { d: duration(before.hole_ms) })}</p>{/if}
    {#if ins.known && before?.state === 'unknown' && !ins.past}<p class="muted small" data-testid="stream-no-habit">{tn('streams.band.count', rows.length)}. {t(`streams.mach.noHabit.${habitWhy}` as Key)}</p>{/if}
    <p class="muted small keys"><i class="read"></i> {t('streams.mach.keyRead')} <i class="rep"></i> {t('streams.mach.keyRep')}{#if hasRecv} <i class="recv"></i> {t('streams.mach.keyRecv')}{/if}</p>
  </section>
{:else}
  <span hidden data-slot="instances" data-app={app.name}></span>
{/if}

<style>
  .mach {
    display: grid;
    gap: var(--s2);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(12rem, 16rem) auto 1fr;
    align-items: center;
    gap: var(--s3);
  }
  .who {
    display: flex;
    gap: var(--s2);
    align-items: center;
    text-align: left;
    background: none;
    border: 0;
    color: inherit;
    cursor: pointer;
    padding: 0;
  }
  .threads {
    grid-column: 1 / -1;
    display: grid;
    grid-template-columns: minmax(10rem, 16rem) auto 1fr;
    gap: var(--s1) var(--s3);
    padding-left: var(--s5);
    align-items: center;
  }
  .sil {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
  .gone {
    opacity: 0.4;
    display: inline-flex;
  }
  rect.read,
  i.read {
    fill: var(--accent);
    background: var(--accent);
  }
  rect.rep,
  i.rep {
    fill: var(--series-4);
    background: var(--series-4);
  }
  i.recv {
    background: repeating-linear-gradient(45deg, transparent 0 2px, var(--accent) 2px 4px);
    border: 1px solid var(--accent);
  }
  i {
    display: inline-block;
    width: 0.8rem;
    height: 0.8rem;
    border-radius: 0;
    vertical-align: middle;
  }
  .keys {
    display: flex;
    gap: var(--s1);
    align-items: center;
  }
</style>
