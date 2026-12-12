<script lang="ts">
  // The profile of a topic (TOP-14): five figures and a bar by day over the period of the time bar. The server cuts the ends kept into
  // days of the zone shown; nothing is asked of the cluster.
  import { api, type EffectiveRetention, type ProfileDay, type TopicProfile } from '../lib/api';
  import { bytes, dateTime, duration, num, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';
  import { periodColumns } from '../lib/period';
  import { prefs } from '../lib/prefs.svelte';

  let { cluster, name, at, win, retention, meanSize }: { cluster: string; name: string; at: number | undefined; win: string | null; retention: EffectiveRetention | undefined; meanSize: number | undefined } = $props();

  let profile = $state<TopicProfile | null>(null);
  let failure = $state('');
  let shown = '';
  // The cluster that does not answer (the state the home screen shows): since its last contact, what is shown is the last collection.
  let lastContact = $state<number | undefined>(undefined);
  // The page is read again every minute: a cluster that answers again, or stops answering, is told without a reload.
  let tick = $state(0);
  $effect(() => {
    const id = setInterval(() => tick++, 60_000);
    return () => clearInterval(id);
  });
  $effect(() => {
    tick;
    const ctrl = new AbortController();
    api
      .fleet({ q: cluster }, ctrl.signal)
      .then((f) => {
        const c = f.items?.find((x) => x.id === cluster);
        if (!ctrl.signal.aborted) lastContact = c?.state === 'unreachable' ? c.last_contact : undefined;
      })
      .catch(() => {
        if (!ctrl.signal.aborted) lastContact = undefined; // not known: not said, and not kept from an earlier answer
      });
    return () => {
      ctrl.abort();
      lastContact = undefined;
    };
  });

  const zone = () => (prefs.zone === 'utc' ? 'UTC' : Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC');
  const locale = () => (prefs.lang === 'fr' ? 'fr-FR' : 'en-GB');

  $effect(() => {
    tick;
    const { cols, step } = periodColumns(win);
    const to = at ?? Date.now();
    const q = { tz: zone(), from: to - cols * step * 1000, to };
    const ctrl = new AbortController();
    failure = '';
    // Another topic, cluster or period: the figures of the one before are not kept under the new title. A reading again keeps them until it answers.
    const key = `${cluster}/${name}/${win}/${at}`;
    if (key !== shown) profile = null;
    api
      .topicProfile(cluster, name, q, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && ((profile = r), (shown = key)))
      .catch((e) => {
        if (ctrl.signal.aborted) return;
        profile = null;
        failure = t('profile.error', { msg: e instanceof Error ? e.message : String(e) });
      });
    return () => ctrl.abort();
  });

  // A day as « lun. 16/11 », written from its YYYY-MM-DD (a date with no hour: read as UTC, written as UTC).
  const dayText = (d: ProfileDay, weekday: 'short' | 'long' = 'short') =>
    new Date(`${d.day}T12:00:00Z`).toLocaleDateString(locale(), { weekday, day: '2-digit', month: '2-digit', timeZone: 'UTC' });

  const compacted = $derived(profile?.compacted === true);
  const days = $derived(profile?.days ?? []);
  const max = $derived(Math.max(1, ...days.map((d) => d.messages)));
  const ages = $derived((retention?.partitions ?? []).flatMap((p) => (p.age_min_ms !== undefined && p.age_max_ms !== undefined ? [[p.age_min_ms, p.age_max_ms]] : [])));
  const age = $derived.by(() => {
    if (!ages.length) return '—';
    const lo = duration(Math.min(...ages.map((a) => a[0])));
    const hi = duration(Math.max(...ages.map((a) => a[1])));
    return lo === hi ? lo : `${lo} ${t('reteff.to')} ${hi}`;
  });
  const fill = $derived(retention?.fill_max !== undefined ? `${num(Math.round(retention.fill_max * 100))} %` : '—');
  const barText = (d: ProfileDay) => (d.open ? t('profile.running', { n: num(d.messages) }) : !d.complete ? t('profile.partial', { n: num(d.messages) }) : num(d.messages));
</script>

<section class="panel zone profile" aria-label={t('profile.title')} data-testid="topic-profile">
  <div class="hd">
    <b>{t('profile.title')}</b>
    {#if profile}<span class="muted small" data-testid="profile-span">{t('profile.span', { from: dateTime(profile.from * 1000).slice(0, 10), to: dateTime(profile.to * 1000).slice(0, 10), n: profile.complete })}</span>{/if}
  </div>
  {#if lastContact !== undefined && at === undefined}<p class="say" data-testid="profile-unreachable">{t('profile.unreachable', { at: timeOfDay(lastContact) })}</p>{/if}
  {#if failure}
    <p class="muted" data-testid="profile-error">{failure}</p>
  {:else if profile}
    <div class="kx" data-testid="profile-figures">
      <div class="c" data-testid="profile-median"><b class="n">{profile.median !== undefined ? num(profile.median) : '—'}</b><span class="l">{t('profile.median')}</span></div>
      <div class="c" data-testid="profile-peak"><b class="n">{profile.peak ? num(profile.peak.messages) : '—'}</b><span class="l">{profile.peak ? t('profile.peak', { day: dayText(profile.peak, 'long') }) : t('profile.peak', { day: '—' })}</span></div>
      <div class="c" data-testid="profile-mean"><b class="n">{compacted ? t('profile.compacted') : meanSize !== undefined ? bytes(meanSize) : '—'}</b><span class="l">{t('profile.mean')}</span></div>
      <div class="c" data-testid="profile-age"><b class="n">{age}</b><span class="l">{t('profile.age')}</span></div>
      <div class="c" data-testid="profile-fill"><b class="n">{compacted ? t('profile.compacted') : fill}</b><span class="l">{t('profile.fill')}</span></div>
    </div>
    {#if profile.median === undefined && days.length}
      <p class="say" data-testid="profile-short">{t('profile.short')}{#if profile.peak_hour} {t('profile.peakHour', { n: num(profile.peak_hour.messages), h: new Date(profile.peak_hour.start * 1000).toLocaleTimeString(locale(), { hour: '2-digit', timeZone: prefs.zone === 'utc' ? 'UTC' : undefined }) })}{/if}</p>
    {/if}
    {#if compacted}<p class="sayline small muted" data-testid="profile-compacted">{t('profile.compactedNote')}</p>{/if}
    {#if days.length}
      <ul class="bars" data-testid="profile-days">
        {#each days as d (d.day)}
          <li data-testid="profile-day" data-day={d.day} data-open={d.open ? '1' : undefined} data-complete={d.complete ? '1' : '0'}>
            <span class="pn">{dayText(d)}</span>
            <span class="tk"><i class:w={profile.peak?.day === d.day} class:run={d.open} class:hole={!d.complete && !d.open} style:width={d.messages ? `${Math.max(1, Math.round((d.messages / max) * 100))}%` : '0'}></i></span>
            <span class="r">{barText(d)}</span>
          </li>
        {/each}
      </ul>
      <p class="sayline small muted">{t('profile.note')}</p>
    {:else}
      <p class="muted" data-testid="profile-none">{t('profile.none')}</p>
    {/if}
  {/if}
</section>

<style>
  .hd { display: flex; align-items: center; gap: var(--s2); justify-content: space-between; flex-wrap: wrap; }
  .kx { display: grid; grid-template-columns: repeat(auto-fit, minmax(10rem, 1fr)); gap: var(--s2); margin: var(--s2) 0; }
  .c { display: flex; flex-direction: column; }
  .n { font-size: var(--t3); font-variant-numeric: tabular-nums; }
  .l { color: var(--muted, #6b7280); font-size: var(--t1); }
  .say { margin: var(--s2) 0 var(--s1); }
  .sayline { margin: var(--s1) 0; }
  .bars { list-style: none; margin: var(--s1) 0; padding: 0; display: grid; gap: var(--s1); }
  .bars li { display: grid; grid-template-columns: 7rem 1fr 9rem; gap: var(--s2); align-items: center; }
  .pn { font-size: var(--t1); }
  .tk { display: block; height: 0.7rem; background: var(--track, rgba(127, 127, 127, 0.15)); border-radius: 0; overflow: hidden; }
  .tk i { display: block; height: 100%; background: var(--accent, #3b82f6); }
  .tk i.w { background: var(--warn, #d97706); }
  .tk i.run, .tk i.hole { background-image: repeating-linear-gradient(45deg, var(--accent, #3b82f6) 0 4px, transparent 4px 8px); background-color: transparent; }
  .r { text-align: right; font-variant-numeric: tabular-nums; font-size: var(--t1); }
  @media (max-width: 600px) { .bars li { grid-template-columns: 5.5rem 1fr 7rem; } }
</style>
