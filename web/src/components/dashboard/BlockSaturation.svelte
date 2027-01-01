<script lang="ts">
  // The body of a block of the form saturation, "full in how long": a row per disk that fills, the nearest full date first.
  // A row: the pictogram of the object, its name, a horizontal tank filled to the level of the disk (a gradient, never a flat colour), a dotted line
  // with an arrow from that level to the wall of 100 %, the days left and the date. The maxi of brokers adds one chart of all the curves; the mini
  // shows the nearest disk alone, in big. The layout is dashboardSaturation.ts.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  type Obj = DashboardBlockData['objects'][number];
  import { foldSteady, layoutSaturation, unlistedCalm, type SaturationRow } from '../../lib/dashboardSaturation';
  import { fitEnd, fitMiddle } from '../../lib/fitText';
  import { dateTime, locale, tz, pct as percent } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { pictos } from '../../lib/pictos';
  import { objectPath } from '../../lib/dashboardPage';
  import { hideTip, showTip, tip as bubble } from '../../lib/tip';
  import { fewest, reading, span as dated, type ReadLine, type Reading } from '../../lib/readout';
  import { fillTone } from '../../lib/saturation';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `sa${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let face = $state('sans-serif');
  $effect(() => {
    face = getComputedStyle(document.documentElement).getPropertyValue('--font').trim() || 'sans-serif';
  });

  // The limit watched: the disk (as ever), the retention of a group, the file descriptors of a broker, the memory of a machine.
  const limit = $derived(data.saturation?.limit ?? 'disk');
  const retention = $derived(limit === 'retention');
  const object = $derived(retention ? 'group' : block.object === 'host' || block.object === 'rack' ? block.object : 'broker');
  // The layout knows the three objects of the disk; a group is laid out as a machine (a wide name), its pictogram and its link are its own.
  // Only the disk of the brokers has a chart of curves beside its list: the other limits lay their rows as a machine's, over the whole width.
  const layoutObject = $derived(object === 'group' || (object === 'broker' && limit !== 'disk') ? 'host' : object);
  const picto = $derived(object === 'group' ? 'people' : object === 'host' ? 'host' : object === 'rack' ? 'rack' : 'broker');
  const headH = $derived(limit === 'disk' ? 0 : 18);
  // The rows of the other limits: the lost first, the stable last (the server's order inside each).
  const rank = (o: Obj) => {
    const st = o.status;
    return st === 'lost' ? 0 : st === 'stable' ? 4 : st === 'insufficient_history' ? 3 : st === 'unread' ? 2 : 1;
  };
  const ranked = $derived(limit === 'disk' ? data.objects : data.objects.map((o, i) => ({ o, i })).sort((a, b) => rank(a.o) - rank(b.o) || a.i - b.i).map((x) => x.o));
  // What is far from its limit and does not move takes no row (one line says how many, and under what), unless there is room for all of them:
  // then the calm ones the server names are drawn too.
  const isFar = (o: Obj) => !retention && o.status === 'stable' && typeof o.share === 'number' && o.share < 0.5;
  const steady = $derived(data.saturation?.steady ?? []);
  const whole = $derived(
    foldSteady(ranked, steady, (objects) =>
      layoutSaturation({ objects, saturation: data.saturation && { ...data.saturation, calm: unlistedCalm(data.saturation, data.objects, objects.length - ranked.length) }, object: layoutObject, size: { w, h: Math.max(0, h - headH), cols: block.w, rows: block.h }, now, tone: fillTone }),
    ),
  );
  const far = $derived(whole ? [] : ranked.filter(isFar));
  const objs = $derived(whole ?? ranked.filter((o) => !isFar(o)));
  const farLine = $derived.by(() => {
    if (!far.length) return '';
    const top = Math.max(...far.map((o) => o.share ?? 0)) * 100;
    const line = tn(`dashboard.saturation.far.${object}`, far.length, { max: percent(Math.max(1, Math.ceil(top))) });
    return limit === 'disk' ? line : t('dashboard.balance.named', { who: t(`dashboard.saturation.limit.${limit}`), what: line });
  });
  const farSaid = $derived([farLine, ...far.map((o) => `${o.name} · ${pct(o.share ?? null)}`)].join('\n'));
  const highest = $derived(far.reduce<Obj | undefined>((a, b) => (!a || (b.share ?? 0) > (a.share ?? 0) ? b : a), undefined));
  const farH = $derived(far.length ? 18 : 0);
  const cluster = $derived(block.clusters[0] ?? '');
  // One reading of the clock per answer, not one per derivation.
  const now = $derived.by(() => {
    void data;
    return Date.now();
  });
  const layout = $derived(layoutSaturation({ objects: objs, saturation: data.saturation && { ...data.saturation, calm: unlistedCalm(data.saturation, data.objects, whole ? whole.length - ranked.length : 0) }, object: layoutObject, size: { w, h: Math.max(0, h - headH - farH), cols: block.w, rows: block.h }, now, tone: fillTone }));

  type Row = SaturationRow & { kind: 'full' | 'short' | 'lost' | 'stable'; topic?: string; /** Followed, but nothing says how it goes: the positions or the projection were not read. */ unread: boolean };
  const rows: Row[] = $derived(
    layout.rows.map((r, i) => {
      const st = objs[i]?.status ?? '';
      const kind: Row['kind'] = st === 'lost' ? 'lost' : st === 'stable' ? 'stable' : r.insufficient ? 'short' : 'full';
      return { ...r, kind, unread: st === 'unread', topic: objs[i]?.of, tone: kind === 'lost' ? 'severe' : kind === 'full' ? r.tone : null };
    }),
  );
  const colorOf = (tone: SaturationRow['tone']) => (tone === 'severe' ? 'var(--bad)' : tone === 'warn' ? 'var(--warn)' : 'var(--series-1)');
  const inkOf = (tone: SaturationRow['tone']) => (tone === 'severe' ? 'var(--bad-ink)' : tone === 'warn' ? 'var(--warn-ink)' : 'var(--series-1)');
  const tones = ['severe', 'warn', 'plain'] as const;
  const key = (tone: SaturationRow['tone']) => tone ?? 'plain';
  const toneClass = (tone: SaturationRow['tone']) => (tone === 'severe' ? 'bad' : tone === 'warn' ? 'warn' : '');
  /** A calm line: "stable", or for a consumer group "no loss expected" (the retention reaches none of what it has not read). */
  const stableText = $derived(t(retention ? 'dashboard.saturation.retention.calm' : 'dashboard.saturation.stable'));
  const pct = (share: number | null) => (share === null ? '–' : percent(share * 100));

  /** A retention delay: under 2 days in hours and minutes ("10 h 30"), else in days. */
  function span(days: number): string {
    if (days >= 2) return t('dashboard.saturation.days', { n: (Math.round(days * 10) / 10).toLocaleString(locale()) });
    const m = Math.max(1, Math.round(days * 1440));
    if (m < 60) return t('dashboard.saturation.retention.min', { m });
    return m % 60 === 0 ? t('dashboard.saturation.retention.h', { h: m / 60 }) : t('dashboard.saturation.retention.hm', { h: Math.floor(m / 60), m: String(m % 60).padStart(2, '0') });
  }
  function delay(r: Row): string {
    if (retention && r.daysLeft !== null) return t('dashboard.saturation.retention.in', { x: span(r.daysLeft) });
    if (r.amount === null) return t('dashboard.saturation.short');
    if (r.unit === 'hours') return t('dashboard.saturation.hoursLeft', { n: r.amount });
    return t('dashboard.saturation.daysLeft', { n: r.amount.toLocaleString(locale(), { maximumFractionDigits: 1 }) });
  }
  /** The big figure of the mini: "3,5 j". */
  function figure(r: Row): string {
    if (retention && r.daysLeft !== null) return span(r.daysLeft);
    if (r.amount === null) return '–';
    const n = r.amount.toLocaleString(locale(), { maximumFractionDigits: 1 });
    return t(r.unit === 'hours' ? 'dashboard.saturation.hours' : 'dashboard.saturation.days', { n });
  }
  function date(ms: number): string {
    const day = new Date(ms).toLocaleDateString(locale(), { day: 'numeric', month: 'short', ...tz() });
    const hour = new Intl.DateTimeFormat(locale(), { hour: 'numeric', hourCycle: 'h23', ...tz() }).format(ms);
    return t('dashboard.saturation.fullAt', { date: day, h: Number.parseInt(hour, 10) });
  }
  /** The title of a row: "broker 1", "rack an1-a", the mount point of a machine. */
  function titleOf(r: Row): string {
    if (retention) return r.name;
    if (object === 'broker' && /^\d+$/.test(r.name)) return t('dashboard.saturation.broker', { id: r.name });
    if (object === 'rack') return t('dashboard.saturation.rack', { id: r.name });
    return r.title;
  }
  const subOf = (r: Row) => (retention ? (r.topic ? t('dashboard.saturation.to', { topic: r.topic }) : '') : r.broker ? t('dashboard.saturation.by', { id: r.broker }) : (r.host ?? ''));
  // What the bubble of a row says: who, the level, then the delay and the date, or that the history is too short.
  function said(r: Row): string {
    const end = r.kind === 'lost' ? t('dashboard.saturation.lost') : r.kind === 'stable' ? stableText : r.unread ? t('dashboard.saturation.unread') : r.insufficient || r.fullAt === null ? t('dashboard.saturation.insufficient') : `${delay(r)} · ${dateTime(r.fullAt)}`;
    const level = retention ? '' : r.share === null ? t('dashboard.saturation.noShare') : t('dashboard.saturation.level', { p: pct(r.share) });
    return [titleOf(r), subOf(r), level, end].filter(Boolean).join(' · ');
  }
  /** The foot: the disks listed but not drawn, and the calm ones. The longest text that measures within `avail` wins (long, short, then the first mention alone);
   * `full` is the whole sentence, for the bubble when what is drawn is shorter. A limit other than the disk (a group, its retention) is not named: the short
   * mention of the hidden rows and a neutral count of the calm ones. The text is measured in sans-serif but drawn in the page's font, a few per cent wider:
   * the room keeps that margin. */
  function foot(avail: number, mini = false): { text: string; full: string } {
    const hid = layout.hidden;
    const calm = !mini ? layout.calm : 0;
    const join = (a: string, b: string) => [a, b].filter(Boolean).join(' · ');
    const any = limit !== 'disk';
    const long = join(hid > 0 ? tn(any ? 'dashboard.saturation.laterShort' : 'dashboard.saturation.later', hid) : '', calm > 0 ? tn(any ? 'dashboard.saturation.calmMoreAny' : 'dashboard.saturation.calmMore', calm) : '');
    const short = join(hid > 0 ? tn('dashboard.saturation.laterShort', hid) : '', calm > 0 ? tn('dashboard.saturation.calmShort', calm) : '');
    const one = hid > 0 ? tn('dashboard.saturation.laterShort', hid) : calm > 0 ? tn('dashboard.saturation.calmShort', calm) : '';
    const font = '12px sans-serif';
    const room = Math.max(0, avail * 0.94 - 2);
    const fits = (s: string) => fitMiddle(s, room, font) === s;
    const text = [long, short, one].find(fits) ?? fitMiddle(one, room, font);
    return { text, full: long };
  }
  // Under the pointer, each disk at that time of the chart: measured over the 7 days past, on the trend (≈) over the days to come.
  const SLOT = 6 * 3_600_000;
  const SLOTS = (14 * 24 * 3_600_000) / SLOT;
  function readAt(i: number, aimed?: string): Reading | null {
    const t0 = now - (SLOTS / 2) * SLOT;
    const at = t0 + (i + 0.5) * SLOT;
    const lines = rows.flatMap((r, k): ReadLine[] => {
      if (r.kind === 'stable') return []; // a calm line has no curve
      const points = objs[k]?.points ?? [];
      let v: number | null = null;
      if (at <= now) v = points.find((p) => Math.abs(p.t * 1000 - at) <= SLOT / 2)?.v ?? null;
      else {
        const level = r.share ?? points.at(-1)?.v ?? null;
        if (r.fullAt === null || level === null) return [];
        v = Math.min(1, level + ((1 - level) * (at - now)) / Math.max(1, r.fullAt - now));
      }
      return [{ key: r.key, colour: inkOf(r.tone), name: titleOf(r), value: v === null ? null : `${at > now ? '≈ ' : ''}${pct(v)}`, rank: v ?? undefined, on: r.key === aimed }];
    });
    // Past the last measure and without a trend, there is nothing to say.
    return lines.length ? { when: dated(t0 + i * SLOT, SLOT), ...fewest(lines) } : null;
  }
  const sideW = (p: { w: number; sideX: number; x: number }) => Math.max(0, p.x + p.w - p.sideX);
  const nameW = (p: { x: number; trackX: number }) => Math.max(0, p.trackX - p.x - 36); // between the pictogram and the tank
  // The retention of a group draws no tank: its name and its topic run up to the column of the delay.
  const nameRoom = (p: { x: number; trackX: number; sideX: number }) => (retention ? Math.max(0, p.sideX - p.x - 42) : nameW(p));
  const per = (rate: number) => t('dashboard.saturation.perDay', { n: (rate * 100).toLocaleString(locale(), { maximumFractionDigits: 1, minimumFractionDigits: 1 }) });
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-saturation" data-state={layout.state} data-id={block.id}>
  {#if layout.state === 'off'}
    <div class="note" data-testid="dashboard-saturation-off">
      <p>{t('dashboard.saturation.off')}</p>
      <p class="muted">{t('dashboard.saturation.settings')}</p>
    </div>
  {:else if layout.state === 'none'}
    <p class="muted" data-testid="dashboard-saturation-none">{t(limit === 'disk' ? 'dashboard.saturation.none' : 'dashboard.saturation.noneAny')}</p>
  {:else if layout.state === 'empty' && far.length}
    <div class="far" data-testid="dashboard-saturation-far" use:bubble={farSaid}>
      <p>{farLine}</p>
      {#if highest}
        <!-- The highest of them, against the two marks of the health of a broker. -->
        <a href={objectPath(cluster, object, highest.name)}>
          <span>{object === 'broker' ? t('dashboard.saturation.broker', { id: highest.name }) : highest.name}</span>
          <span class="bar"><i style:width="{(highest.share ?? 0) * 100}%"></i><b class="warn"></b><b class="bad"></b></span>
          <span>{pct(highest.share ?? null)}</span>
        </a>
      {/if}
    </div>
  {:else if layout.state === 'empty'}
    <p class="muted" data-testid="dashboard-saturation-empty">{t(limit === 'disk' ? 'dashboard.saturation.empty' : 'dashboard.saturation.emptyAny')} {t(limit === 'disk' ? 'dashboard.saturation.calm' : 'dashboard.saturation.calmAny', { n: layout.followed })}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.saturation')}>
      <defs>
        <linearGradient id="{uid}-track" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: color-mix(in srgb, var(--muted) 8%, var(--surface))" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--muted) 20%, var(--surface))" />
        </linearGradient>
        <linearGradient id="{uid}-alert" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: color-mix(in srgb, var(--bad) 55%, white)" />
          <stop offset="1" style="stop-color: var(--bad)" />
        </linearGradient>
        {#each tones as tone}
          <linearGradient id="{uid}-f-{tone}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: color-mix(in srgb, {colorOf(tone === 'plain' ? null : tone)} 55%, white)" />
            <stop offset="1" style="stop-color: {colorOf(tone === 'plain' ? null : tone)}" />
          </linearGradient>
          {#if layout.chart && limit === 'disk'}
            <linearGradient id="{uid}-c-{tone}" gradientUnits="userSpaceOnUse" x1={layout.chart.box.x} x2={Math.max(layout.chart.box.x + 1, layout.chart.nowX)} y1="0" y2="0">
              <stop offset="0" style="stop-color: {inkOf(tone === 'plain' ? null : tone)}; stop-opacity: 0.3" />
              <stop offset="1" style="stop-color: {inkOf(tone === 'plain' ? null : tone)}" />
            </linearGradient>
          {/if}
        {/each}
      </defs>
      {#snippet alert(x: number, y: number)}
        <path d="M{x},{y + 13} L{x + 7},{y} L{x + 14},{y + 13} Z" fill="url(#{uid}-alert)" stroke="var(--bad-ink)" stroke-width="1" stroke-linejoin="round" />
        <line x1={x + 7} x2={x + 7} y1={y + 5} y2={y + 9} stroke="white" stroke-width="1.6" stroke-linecap="round" />
        <circle cx={x + 7} cy={y + 11} r="0.9" fill="white" />
      {/snippet}
      {#if headH > 0}
        <text class="sub" x="2" y="13" data-testid="dashboard-saturation-limit">{t(`dashboard.saturation.limit.${limit}`)}</text>
      {/if}
      <g transform="translate(0 {headH})">
      {#if layout.mini}
        {@const m = layout.mini}
        {@const r = rows[0]}
        <a href={objectPath(cluster, object, r.name)} data-testid="dashboard-saturation-row" data-tone={key(r.tone)} data-object={r.name} data-kind={r.kind} class:calm={r.kind === 'stable'} aria-label={said(r)} onpointerenter={(e) => showTip(e.currentTarget, said(r))} onpointerleave={(e) => hideTip(e.currentTarget)} onfocus={(e) => showTip(e.currentTarget, said(r))} onblur={(e) => hideTip(e.currentTarget)}>
          <rect class="hit" x="0" y="0" width={w} height={Math.max(0, m.footY - 16)} />
          {#if m.tank.h >= 30 && !retention}
            <rect x={m.tank.x} y={m.tank.y} width={m.tank.w} height={m.tank.h} rx="9" fill="url(#{uid}-track)" style="stroke: var(--border-strong)" />
            {#if m.fillH > 0}
              <rect x={m.tank.x + 2} y={m.tank.y + m.tank.h - 2 - m.fillH} width={m.tank.w - 4} height={m.fillH} rx="7" fill="url(#{uid}-f-{key(r.tone)})" />
              <line x1={m.tank.x + 6} x2={m.tank.x + m.tank.w - 6} y1={m.tank.y + m.tank.h - 2 - m.fillH + 4} y2={m.tank.y + m.tank.h - 2 - m.fillH + 4} stroke="white" stroke-opacity="0.6" stroke-width="1.4" stroke-linecap="round" />
            {/if}
            <text class="sub" x={m.tank.x + m.tank.w / 2} y={m.pctY} text-anchor="middle">{pct(r.share)}</text>
          {/if}
          {#if r.kind === 'lost'}
            {@render alert(m.textX, m.y.value - 17)}
            <text class="big bad" x={m.textX + 20} y={m.y.value}>{fitMiddle(t('dashboard.saturation.lost'), Math.max(0, w - m.textX - 20), '600 24px sans-serif')}</text>
          {:else if r.kind === 'stable'}
            <text class="big sub" x={m.textX} y={m.y.value}>{fitMiddle(stableText, Math.max(0, w - m.textX), '600 24px sans-serif')}</text>
          {:else if r.unread}
            <text class="sub" x={m.textX} y={m.y.label}>{fitMiddle(t('dashboard.saturation.unread'), Math.max(0, w - m.textX), '12px sans-serif')}</text>
          {:else if r.insufficient && limit !== 'disk'}
            <text class="sub" x={m.textX} y={m.y.label}>{fitMiddle(t('dashboard.saturation.insufficient'), Math.max(0, w - m.textX), '12px sans-serif')}</text>
          {:else if r.insufficient}
            <text class="sub" x={m.textX} y={m.y.label}>{fitMiddle(t('dashboard.saturation.shortA'), Math.max(0, w - m.textX), '12px sans-serif')}</text>
            <text class="sub" x={m.textX} y={m.y.label + 16}>{fitMiddle(t('dashboard.saturation.shortB'), Math.max(0, w - m.textX), '12px sans-serif')}</text>
          {:else}
            <text class="sub" x={m.textX} y={m.y.label}>{t(retention ? 'dashboard.saturation.retention.label' : 'dashboard.saturation.fullIn')}</text>
            <text class="big {toneClass(r.tone)}" x={m.textX} y={m.y.value}>{fitMiddle(figure(r), Math.max(0, w - m.textX), '600 24px sans-serif')}</text>
          {/if}
          <text class="name f2" x={m.textX} y={m.y.name}>{fitEnd(retention && r.topic ? `${titleOf(r)} → ${r.topic}` : titleOf(r), Math.max(0, w - m.textX), `600 13px ${face}`)}</text>
          {#if m.showDate && r.fullAt !== null}
            <text class="sub" x={m.textX} y={m.y.date}>{fitMiddle(date(r.fullAt), Math.max(0, w - m.textX), '12px sans-serif')}</text>
          {/if}
          {#if m.showRate && r.rate !== null}
            <text class="sub" x={m.textX} y={m.y.rate}>{fitMiddle(per(r.rate), Math.max(0, w - m.textX), '12px sans-serif')}</text>
          {/if}
        </a>
        {#if layout.footer}
          {@const f = foot(Math.max(0, w - m.textX), true)}
          <text class="sub" x={m.textX} y={m.footY} data-testid="dashboard-saturation-foot" role="img" aria-label={f.full} onpointerenter={(e) => f.text !== f.full && showTip(e.currentTarget, f.full)} onpointerleave={(e) => hideTip(e.currentTarget)}>{f.text}</text>
        {/if}
      {:else}
        {#each rows as r, i (r.key)}
          {@const p = layout.places[i]}
          {@const cy = p.y + p.h / 2}
          {@const th = Math.min(16, p.tankH)}
          {@const sub = subOf(r)}
          <a href={objectPath(cluster, object, r.name)} data-testid="dashboard-saturation-row" data-tone={key(r.tone)} data-object={r.name} data-kind={r.kind} class:calm={r.kind === 'stable'} aria-label={said(r)} onpointerenter={(e) => showTip(e.currentTarget, said(r))} onpointerleave={(e) => hideTip(e.currentTarget)} onfocus={(e) => showTip(e.currentTarget, said(r))} onblur={(e) => hideTip(e.currentTarget)}>
            <rect class="hit" x={p.x} y={p.y} width={p.w} height={p.h} />
            <svg class="picto" x={p.x + 2} y={cy - 11} width="22" height="22" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">
              {@html pictos[picto]}
            </svg>
            <text class="name {p.fs > 12 ? 'f2' : ''}" x={p.x + 30} y={sub ? cy - 3 : cy + 4}>{fitEnd(titleOf(r), nameRoom(p), `600 ${p.fs}px ${face}`)}</text>
            {#if sub}
              <text class="sub {p.fs > 12 ? 'f2' : ''}" x={p.x + 30} y={cy + 13}>{fitEnd(sub, nameRoom(p), `${p.fs}px ${face}`)}</text>
            {/if}
            {#if p.trackW > 0 && !retention}
              {@const lvl = Math.min(p.fillW, p.trackW)}
              <rect x={p.trackX} y={cy - th / 2} width={p.trackW} height={th} rx="8" fill="url(#{uid}-track)" style="stroke: var(--border-strong)" />
              {#if lvl > 0}
                <rect x={p.trackX + 2} y={cy - th / 2 + 2} width={Math.max(0, lvl - 4)} height={th - 4} rx="6" fill="url(#{uid}-f-{key(r.tone)})" />
                <line x1={p.trackX + 8} x2={p.trackX + Math.max(8, lvl - 6)} y1={cy - th / 2 + 4.7} y2={cy - th / 2 + 4.7} stroke="white" stroke-opacity="0.55" stroke-width="1.4" stroke-linecap="round" />
              {/if}
              {#if r.share === null}
                <text class="lvl sub" x={p.trackX + 10} y={cy + 4}>–</text>
              {:else}
                <text class="lvl {p.fs > 12 ? 'f2' : ''}" x={p.trackX + Math.max(40, lvl - 6)} y={cy + 4} text-anchor="end">{pct(r.share)}</text>
              {/if}
              {#if !r.insufficient && r.share !== null && p.trackW - lvl > 12}
                <line class="dot" x1={p.trackX + lvl + 3} x2={p.trackX + p.trackW - 6} y1={cy} y2={cy} />
                <path class="dot" d="M{p.trackX + p.trackW - 11},{cy - 4} L{p.trackX + p.trackW - 5},{cy} L{p.trackX + p.trackW - 11},{cy + 4}" />
              {/if}
              <line class="mark warn" x1={p.trackX + p.trackW * 0.85} x2={p.trackX + p.trackW * 0.85} y1={cy - th / 2 - 3} y2={cy + th / 2 + 3} />
              <line class="mark bad" x1={p.trackX + p.trackW * 0.95} x2={p.trackX + p.trackW * 0.95} y1={cy - th / 2 - 3} y2={cy + th / 2 + 3} />
              {#if !r.insufficient}
                <line class="wall {toneClass(r.tone)}" x1={p.trackX + p.trackW + 2} x2={p.trackX + p.trackW + 2} y1={cy - th / 2 - 4} y2={cy + th / 2 + 4} />
              {/if}
            {/if}
            {#if sideW(p) > 0}
              {#if r.kind === 'lost'}
                {@render alert(p.sideX, cy - 16)}
                <text class="days bad {p.fs > 12 ? 'f3' : ''}" x={p.sideX + 20} y={cy - 3}>{fitMiddle(t('dashboard.saturation.lost'), Math.max(0, sideW(p) - 20), `600 ${p.fs + 1}px sans-serif`)}</text>
              {:else if r.kind === 'stable'}
                <text class="sub" x={p.sideX} y={cy + 4}>{fitMiddle(stableText, sideW(p), '12px sans-serif')}</text>
              {:else if r.unread}
                <text class="sub" x={p.sideX} y={cy + 4}>{fitMiddle(t('dashboard.saturation.unread'), sideW(p), '12px sans-serif')}</text>
              {:else if r.insufficient && limit !== 'disk'}
                <text class="sub" x={p.sideX} y={cy + 4}>{fitMiddle(t('dashboard.saturation.insufficient'), sideW(p), '12px sans-serif')}</text>
              {:else if r.insufficient}
                <text class="sub" x={p.sideX} y={cy - 3}>{fitMiddle(t('dashboard.saturation.shortA'), sideW(p), '12px sans-serif')}</text>
                <text class="sub" x={p.sideX} y={cy + 13}>{fitMiddle(t('dashboard.saturation.shortB'), sideW(p), '12px sans-serif')}</text>
              {:else}
                <text class="days {toneClass(r.tone)} {p.fs > 12 ? 'f3' : ''}" x={p.sideX} y={cy - 3}>{fitMiddle(delay(r), sideW(p), `600 ${p.fs + 1}px sans-serif`)}</text>
                {#if r.fullAt !== null}
                  <text class="sub" x={p.sideX} y={cy + 13}>{fitMiddle(date(r.fullAt), sideW(p), '12px sans-serif')}</text>
                {/if}
              {/if}
            {/if}
          </a>
        {/each}
        {#if layout.chart && limit === 'disk'}
          {@const c = layout.chart}
          <g class="traj" data-testid="dashboard-saturation-trajectory" aria-hidden="true" use:reading={{ n: SLOTS, x0: c.box.x, x1: c.box.x + c.box.w, top: c.box.y, bottom: c.box.y + c.box.h, read: readAt }}>
            <rect x={c.box.x} y={c.box.y} width={c.box.w} height={c.box.h} fill="transparent" />
            {#each c.ticks as tk}
              <line class={tk.v === 1 ? 'wall bad' : 'gl'} x1={c.box.x} x2={c.box.x + c.box.w} y1={tk.y} y2={tk.y} />
              <text class="sub tick" x={c.box.x - 6} y={tk.y + 4} text-anchor="end">{Math.round(tk.v * 100)} %</text>
            {/each}
            {#each c.days as d}
              <line class="gl" x1={d.x} x2={d.x} y1={c.box.y} y2={c.box.y + c.box.h} />
              <text class="sub tick" x={d.x} y={c.box.y + c.box.h + 16} text-anchor={d.at}>{t(d.kind === 'past' ? 'dashboard.saturation.past' : d.kind === 'now' ? 'dashboard.saturation.maint' : 'dashboard.saturation.future')}</text>
            {/each}
            {#each rows as r, i (r.key)}
              {@const cv = c.curves[i]}
              {@const tj = cv.tr}
              {#if tj.measured}<path class="measured" data-curve={r.key} d={tj.measured} stroke="url(#{uid}-c-{key(r.tone)})" />{/if}
              {#if tj.projection}
                <line class="dot" style="stroke: {inkOf(r.tone)}" x1={tj.projection.x1} y1={tj.projection.y1} x2={tj.projection.x2} y2={tj.projection.y2} />
                {#if tj.projection.exits}
                  <path class="dot arrow" style="stroke: {inkOf(r.tone)}" d="M{tj.projection.x2 - 6},{tj.projection.y2 - 4} L{tj.projection.x2},{tj.projection.y2} L{tj.projection.x2 - 6},{tj.projection.y2 + 4}" />
                {:else}
                  <circle cx={tj.projection.x2} cy={tj.projection.y2} r="4" style="fill: {inkOf(r.tone)}" />
                {/if}
                <text class="cname {toneClass(r.tone)}" x={cv.labelX} y={cv.labelY} text-anchor="middle">{r.name}</text>
              {/if}
            {/each}
            <line class="measured" style="stroke: var(--muted)" x1={c.box.x + 8} x2={c.box.x + 30} y1={c.box.y + c.box.h - 12} y2={c.box.y + c.box.h - 12} />
            <text class="sub tick" x={c.box.x + 36} y={c.box.y + c.box.h - 8}>{t('dashboard.saturation.trend')}</text>
            <line class="dot" x1={c.nowX + 8} x2={c.nowX + 30} y1={c.box.y + c.box.h - 12} y2={c.box.y + c.box.h - 12} />
            <text class="sub tick" x={c.nowX + 36} y={c.box.y + c.box.h - 8}>{t('dashboard.saturation.projection')}</text>
          </g>
        {/if}
        {#if layout.footer}
          {@const f = foot(Math.max(0, w - 4))}
          <text class="sub" x="2" y={layout.footerY + 16} data-testid="dashboard-saturation-foot" role="img" aria-label={f.full} onpointerenter={(e) => f.text !== f.full && showTip(e.currentTarget, f.full)} onpointerleave={(e) => hideTip(e.currentTarget)}>{f.text}</text>
        {/if}
      {/if}
      </g>
      {#if far.length}
        <text class="sub" x="2" y={h - 4} data-testid="dashboard-saturation-far" role="img" aria-label={farSaid} use:bubble={farSaid}>{fitMiddle(farLine, Math.max(0, w - 4), `12px ${face}`)}</text>
      {/if}
    </svg>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  svg.picto {
    position: static;
  }
  text {
    fill: var(--text);
    font-size: var(--t1);
  }
  .name {
    font-weight: 600;
  }
  .sub {
    fill: var(--muted);
  }
  .lvl {
    font-weight: 600;
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .days {
    font-size: var(--t2);
    font-weight: 600;
  }
  .days.bad {
    fill: var(--bad-ink);
  }
  .days.warn {
    fill: var(--warn-ink);
  }
  .dot {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.4;
    stroke-dasharray: 2 4;
    stroke-linecap: round;
  }
  path.dot {
    stroke-dasharray: none;
  }
  .mark {
    stroke-width: 1.4;
  }
  .mark.warn {
    stroke: var(--warn);
  }
  .mark.bad {
    stroke: var(--bad);
  }
  .far {
    display: grid;
    gap: var(--s2);
    font-size: var(--t2);
    color: var(--muted);
  }
  .far a {
    display: grid;
    grid-template-columns: auto 1fr auto;
    align-items: center;
    gap: var(--s2);
    color: var(--text);
  }
  .bar {
    position: relative;
    height: 14px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
  }
  .bar i {
    position: absolute;
    inset: 0 auto 0 0;
    min-width: 3px;
    border-radius: var(--r2);
    background: var(--series-1);
  }
  .bar b {
    position: absolute;
    top: -3px;
    bottom: -3px;
    width: 1.4px;
  }
  .bar b.warn {
    left: 85%;
    background: var(--warn);
  }
  .bar b.bad {
    left: 95%;
    background: var(--bad);
  }
  .wall {
    stroke: var(--muted);
    stroke-width: 1.6;
  }
  .wall.bad {
    stroke: var(--bad-ink);
  }
  .wall.warn {
    stroke: var(--warn-ink);
  }
  a {
    cursor: pointer;
    outline: none;
  }
  a.calm {
    opacity: 0.55;
  }
  a:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  a:hover .hit {
    fill: color-mix(in srgb, var(--muted) 10%, transparent);
  }
  .hit {
    fill: transparent;
    stroke: none;
    rx: 8;
  }
  .measured {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.6;
    stroke-linejoin: round;
  }
  .gl {
    stroke: var(--border);
    stroke-width: 1;
  }
  .f2 {
    font-size: var(--t2);
  }
  .days.f3 {
    font-size: var(--t3);
  }
  .cname {
    font-weight: 600;
    fill: var(--muted);
  }
  .cname.bad {
    fill: var(--bad-ink);
  }
  .cname.warn {
    fill: var(--warn-ink);
  }
  .big {
    font-size: var(--t5);
    font-weight: 600;
  }
  .big.bad {
    fill: var(--bad-ink);
  }
  .big.warn {
    fill: var(--warn-ink);
  }
  .dot.bad {
    stroke: var(--bad-ink);
  }
  .dot.warn {
    stroke: var(--warn-ink);
  }
  .note {
    display: grid;
    gap: var(--s2);
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
