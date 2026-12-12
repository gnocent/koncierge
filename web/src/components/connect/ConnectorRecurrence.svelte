<script lang="ts">
  // The map of recurrences of a connector (figure E1, 5): its failures over 13 weeks by day of the week and hour, then the 13 weeks day by
  // day. Read from the journal, never from Connect. A click on a cell lists its dates (20 at most, the rest counted); a date opens the
  // journal at that day, even beyond the 15 days of the history. A period with no reading is hatched, never "no failure".
  import type { ConnectRecurrence } from '../../lib/api';
  import { cellKey, cellLevel, dayWord, journalAt, recurrenceSentence, recurrenceView } from '../../lib/connectHistory';
  import { dateTime, num, shortDate } from '../../lib/format';
  import { t } from '../../lib/i18n';

  // The cell picked is held by the page: a date opens the journal at its day and the card stays, with the same cell picked.
  let { rec, failed, onopen, picked, onpick }: { rec: ConnectRecurrence | null; failed: string; onopen: (at: number | null) => void; picked: string | null; onpick: (k: string | null) => void } = $props();

  const view = $derived(rec ? recurrenceView(rec) : null);
  const days = [1, 2, 3, 4, 5, 6, 7];
  const hours = Array.from({ length: 24 }, (_, h) => h);
  const chosen = $derived(rec && picked ? rec.cells.find((c) => cellKey(c.day, c.hour) === picked) : undefined);
  const KEPT = 91;
</script>

<div class="rec" data-testid="connector-recurrence">
  <h3>{t('connect.rec.title')}</h3>
  {#if failed}
    <p data-testid="recurrence-error"><strong>{t('connect.rec.error', { msg: failed })}</strong></p>
  {:else if !rec || !view}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <p class="muted small">{t('connect.rec.hint', { weeks: rec.weeks, from: shortDate(rec.from), to: shortDate(rec.to), zone: rec.zone })}</p>
    <div class="grid">
      <div class="maps">
        <div class="hm" data-testid="recurrence-map">
          <span></span>
          {#each hours as h (h)}<span class="hd">{h % 6 === 0 ? h : ''}</span>{/each}
          {#each days as d (d)}
            <span class="dl">{dayWord(d).slice(0, 3)}</span>
            {#each hours as h (h)}
              {@const k = cellKey(d, h)}
              {@const c = view.cell.get(k)}
              {#if c}
                <button type="button" class="c l{cellLevel(c.n)}" class:sel={picked === k} aria-pressed={picked === k} title={t('connect.rec.cell', { day: dayWord(d), from: h, n: c.n, weeks: c.weeks })} data-testid="recurrence-cell" data-day={d} data-hour={h} data-n={c.n} onclick={() => onpick(picked === k ? null : k)}></button>
              {:else}
                <span class="c" class:no={view.hatched.has(k)} title={view.hatched.has(k) ? t('connect.rec.gapCell') : ''} data-testid="recurrence-empty" data-hatched={view.hatched.has(k)}></span>
              {/if}
            {/each}
          {/each}
        </div>
        <p class="muted small cal-title">{t('connect.rec.calendar', { weeks: rec.weeks })}</p>
        <div class="cal" data-testid="recurrence-calendar">
          {#each view.weeks as w, i (i)}
            <div class="wk">
              {#each w as d (d.key)}
                <span class="c l{cellLevel(d.n)}" class:off={d.off} class:no={!d.off && d.gap && !d.n} data-testid="recurrence-day" data-off={d.off} data-n={d.n} title={d.off ? `${d.key} : ${t('connect.rec.offJournal')}` : `${d.key}${d.n ? ` : ${d.n}` : ''}`}></span>
              {/each}
            </div>
          {/each}
        </div>
      </div>
      <div class="recs">
        <p class="big" data-testid="recurrence-sentence"><b>{recurrenceSentence(rec)}</b></p>
        <p class="muted small">{t('connect.rec.sumNote')} {t('connect.rec.click')}</p>
        <div class="kept" data-testid="recurrence-kept" data-kept={rec.kept_days}>
          {t('connect.rec.kept', { kept: rec.kept_days, of: KEPT })}
          <span class="kb"><i style="width:{Math.min(100, (rec.kept_days / KEPT) * 100)}%"></i></span>
        </div>
        {#if rec.kept_days < KEPT && !rec.strongest}<p class="muted small" data-testid="recurrence-short">{t('connect.rec.short', { kept: rec.kept_days })}</p>{/if}
        {#if rec.truncated}<p class="banner warn small" data-testid="recurrence-truncated">{t('connect.rec.truncated', { date: dateTime(rec.loaded_from) })}</p>{/if}
      </div>
    </div>
    {#if chosen}
      <div class="dates" data-testid="recurrence-dates" data-n={chosen.n}>
        <p>
          <b>{t('connect.rec.dates', { day: dayWord(chosen.day), from: chosen.hour, n: num(chosen.n) })}</b>
          <button type="button" class="link" onclick={() => onpick(null)} data-testid="recurrence-unselect">{t('connect.rec.unselect')}</button>
        </p>
        <ul>
          {#each chosen.at as ms (ms)}
            <li><button type="button" class="link mono" title={t('connect.rec.open')} onclick={() => onopen(journalAt(ms, Date.now()))} data-testid="recurrence-date" data-at={ms}>{dateTime(ms)}</button></li>
          {/each}
        </ul>
        {#if chosen.more}<p class="muted small" data-testid="recurrence-more">{t('connect.rec.more', { n: num(chosen.more) })}</p>{/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .rec { margin-top: var(--s3); }
  .grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(14rem, 22rem); gap: var(--s2) var(--s4); align-items: start; }
  @media (max-width: 720px) { .grid { grid-template-columns: minmax(0, 1fr); } }
  .hm { display: grid; grid-template-columns: 2.4rem repeat(24, minmax(10px, 1fr)); gap: var(--s1); font-size: var(--t1); }
  .hd, .dl { color: var(--muted); }
  .hd { text-align: center; }
  .dl { display: flex; align-items: center; }
  .c { height: 16px; border-radius: 0; border: 1px solid transparent; padding: 0; background: color-mix(in srgb, var(--muted) 9%, transparent); }
  button.c { cursor: pointer; }
  button.c:hover { border-color: var(--accent); }
  .c.sel { outline: 2px solid var(--accent); outline-offset: 1px; }
  .c.l1 { background: color-mix(in srgb, var(--bad) 28%, var(--surface)); }
  .c.l2 { background: color-mix(in srgb, var(--bad) 55%, var(--surface)); }
  .c.l3 { background: var(--bad); }
  .c.no { background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 22%, transparent) 0 2px, transparent 2px 5px); }
  .c.off { background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--muted) 35%, transparent) 0 1px, transparent 1px 4px); border-color: color-mix(in srgb, var(--muted) 25%, transparent); }
  .cal-title { margin: var(--s2) 0 var(--s1); }
  .cal { display: grid; grid-template-columns: repeat(13, minmax(8px, 1fr)); gap: var(--s1); }
  .wk { display: grid; gap: var(--s1); }
  .cal .c { height: 9px; }
  .recs { font-size: var(--t1); }
  .big { font-size: var(--t2); margin: var(--s1) 0; }
  .kept { display: flex; align-items: center; gap: var(--s1); margin-top: var(--s1); font-size: var(--t1); color: var(--muted); }
  .kb { flex: 1; height: 7px; border-radius: 0; background: color-mix(in srgb, var(--muted) 15%, transparent); position: relative; overflow: hidden; }
  .kb i { position: absolute; left: 0; top: 0; bottom: 0; background: var(--accent); opacity: 0.7; }
  .dates { margin-top: var(--s2); }
  .dates ul { list-style: none; margin: var(--s1) 0; padding: 0; display: flex; flex-wrap: wrap; gap: var(--s1) var(--s3); }
  .link { border: 0; background: none; padding: 0; color: var(--accent); cursor: pointer; font-family: inherit; font-size: inherit; }
</style>
