<script lang="ts">
  // The list of a reading: one line per message, only those that show whole are mounted; behind them the rail (`Rail`), at their foot what
  // is to look at, counted. It takes the height the card leaves it and the list alone scrolls.
  import { untrack } from 'svelte';
  import JsonText from '../../../components/messages/JsonText.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import type { Message, ReadBy, TopicLog } from '../../../lib/api/messages';
  import { textWidth } from '../../../lib/fitText';
  import { indented, oneLine, piecesOf, rowsOf } from '../../../lib/messages/jsonText';
  import { bytes, dateTime, num, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { undecodedWords } from '../../../lib/undecoded';
  import type { Facts } from './facts';
  import { frameOf, revealOf, ROW, scrollOf } from './frame';
  import Rail from './Rail.svelte';
  import Readers from './Readers.svelte';
  import { hasRead } from './facts';
  import type { Mark } from './back';
  import { groupsOf, readOf } from './readers';
  import type { Order } from './tools';
  import { blindOf, cellOf, formOf, idOf, isJson, plainText, type Column, cutKey } from './rows';

  let { items, facts, marks, group, by, log, ag, columns, chosen, json, partitions, spanLabel, order, picked, jump, onorder, onpick, onshown }: {
    /** The newest first. */
    items: Message[];
    /** Who has read them, on the tab of a topic. */
    by?: ReadBy;
    log?: TopicLog | null;
    /** The clicks on the consumer groups of the rail. */
    ag?: ReturnType<typeof import('../../../lib/again.svelte').again>;
    marks: Map<string, Mark[]>;
    group?: string;
    facts: Facts;
    columns: Column[];
    /** The index of the chosen message. */
    chosen: number;
    /** The values as JSON text, the chosen one unfolded under its line. */
    json: boolean;
    partitions: number[];
    spanLabel: string;
    order: Order;
    /** The ids of the ticked messages. */
    picked: ReadonlySet<string>;
    /** Asks to bring a line into view. */
    jump: { i: number } | null;
    onorder: (by: Order) => void;
    onpick: (m: Message) => void;
    /** The columns that the width holds. */
    onshown: (names: string[]) => void;
  } = $props();

  let scroller = $state<HTMLDivElement | null>(null);
  // The drawing keeps room at its head for the tools, which stand in the head of the card: it is drawn that much higher.
  const LIFT = 48;

  let box = $state<HTMLDivElement | null>(null);
  let width = $state(0);
  let height = $state(0);
  let scroll = $state(0);
  let sideways = $state(0);
  let font = $state('sans-serif');

  $effect(() => {
    const el = box;
    if (!el) return;
    let frame = 0;
    const measure = () => {
      frame = 0;
      width = Math.floor(el.clientWidth);
      height = Math.floor(el.clientHeight) + LIFT;
      font = getComputedStyle(el).fontFamily;
    };
    const size = new ResizeObserver(() => (frame ||= requestAnimationFrame(measure)));
    size.observe(el);
    measure();
    return () => {
      cancelAnimationFrame(frame);
      size.disconnect();
    };
  });

  // « Lu par n sur m », on the tab of a topic.
  const readers = $derived(by ? groupsOf(by, items) : []);
  const readWords = (r: ReturnType<typeof readOf>) =>
    [r.waiting.length ? `${t('mread.readers.notRead')} : ${r.waiting.join(', ')}` : '', r.unknown ? tn('mread.readers.unknownN', r.unknown, { n: num(r.unknown) }) : ''].filter(Boolean).join(' · ');

  const forms = $derived(items.map((m) => formOf(m, facts)));
  const all = $derived(partitions.length ? partitions : [...new Set(items.map((m) => m.partition))].sort((a, b) => a - b));
  // The longest texts decide the width of a column: the first lines are enough to tell.
  const measured = $derived(
    columns.map((c) => ({
      name: c.name,
      head: c.head || t('mread.list.value'),
      masked: c.masked,
      number: c.number,
      texts: items.slice(0, 60).filter((m) => !blindOf(m) && !plainText(m)).map((m) => wordOf(m, c.name)),
    })),
  );
  const longest = $derived(items.reduce((a, m) => (!m.key_null && m.key.text.length > a.length ? m.key.text : a), ''));
  // Room kept at the right of the lines for their marks, only when one has any.
  const MARKS = 180; // « ancien schéma » and « masquée » side by side
  const room = $derived(marks.size ? MARKS : 0);
  // The unfolded document: its pieces, and the height its rows ask for (mono 12 px: a character is 7.2 wide, a row 18 high).
  const DOC_ROWS = 18;
  const doc = $derived.by(() => {
    const m = json ? items[chosen] : undefined;
    return m && isJson(m) ? indented(piecesOf(m.value.text)) : null;
  });
  // The box begins about 120 from the edge of a wide list, and keeps 32 for its padding and its scrollbar.
  const docHeight = $derived(doc ? Math.min(DOC_ROWS, rowsOf(doc, (width - 152) / 7.2)) * 18 + 22 : 0);
  const frame = $derived(
    width && height
      ? frameOf({
          width: width - room,
          height,
          messages: items.map((m, i) => ({
            timestamp: m.timestamp,
            partition: m.partition,
            offset: m.offset,
            size: m.size ?? 0,
            tall: !!blindOf(m) && forms[i] === 'bad' ? true : i === chosen && forms[i] === 'warn',
          })),
          partitions: all,
          columns: measured,
          key: longest,
          groups: by ? Math.max(1, by.groups_total) : null,
          scroll,
          oldest: facts.oldest ?? undefined,
          json,
          open: doc ? { i: chosen, h: docHeight } : undefined,
          measure: (s) => textWidth(s, `13px ${font}`),
        })
      : null,
  );
  const words = (k: Mark) => (k === 'next' ? t('log.next', { group: group! }) : t(k === 'pivot' ? 'messages.pivot' : k === 'old' ? 'messages.markOld' : 'messages.markMasked'));
  const names = $derived(JSON.stringify(frame?.columns.map((c) => c.name) ?? []));
  $effect(() => {
    const n = JSON.parse(names) as string[];
    untrack(() => onshown(n));
  });
  const most = $derived(Math.max(1, ...items.map((m) => m.size ?? 0)));

  // The message asked for, else the one the address reads around, once the list is measured.
  const measuredList = $derived(!!frame);
  $effect(() => {
    const [to, list, ready] = [jump, items, measuredList];
    if (!ready) return;
    untrack(() => {
      const i = to?.i ?? list.findIndex((m) => m.offset === router.num('around'));
      if (i >= 0) scroller?.scrollTo({ top: scrollOf(frame!, i) });
    });
  });

  // A message chosen anew is shown whole with its document; the list stays where the person left it otherwise.
  const unfolded = $derived(doc && chosen > 0 ? idOf(items[chosen]) : '');
  $effect(() => {
    if (!unfolded || !measuredList) return;
    untrack(() => {
      if (scroller) scroller.scrollTop = revealOf(frame!, chosen, scroller.scrollTop);
    });
  });
  function wordOf(m: Message, name: string): string {
    const c = cellOf(m, name);
    return c.kind === 'absent' ? t('mread.list.absent') : c.kind === 'tombstone' ? t('mread.list.tombstone') : c.text;
  }
  // The time alone: the day is in the bubble.
  const clock = (ms: number) => timeOfDay(ms, true).split(' ').pop()!;
  const milli = (ms: number) => String(Math.floor(ms) % 1000).padStart(3, '0');
  // What folds above the line clicked would carry it away: the list moves as much, so that it stays under the pointer.
  function choose(m: Message) {
    const before = frame?.open;
    if (scroller && before && before.i < items.indexOf(m)) {
      const to = scroller.scrollTop - before.h;
      // The list grows again by the height of the next document: moved once it is drawn.
      if (to > 0) scroller.scrollTop = to;
    }
    router.set({ m: idOf(m) });
  }

  const lackOf = (m: Message) => facts.lacks.find((l) => l.shape === m.shape);
  const counts = $derived.by(() => {
    const broken = facts.broken.length;
    return { warn: forms.filter((f) => f === 'warn').length - broken, broken, bad: forms.filter((f) => f === 'bad').length };
  });
</script>

<DrawDefs />
<div class="list" role="group" aria-label={t('mread.list.label')}>
  <div class="box" bind:this={box} onscroll={(e) => (sideways = e.currentTarget.scrollLeft)}>
    {#if frame}
      {@const x = frame.x}
      {@const left = x.time - 29}
      <div class="drawing" style={`top:-${LIFT}px;width:${frame.width + room}px;height:${frame.height}px`}>
        <Rail {order} {json} {frame} {forms} partitions={all} {chosen} {columns} {spanLabel} {font} odd={items.flatMap((m, i) => (forms[i] ? [{ i, text: `p${m.partition}` }] : []))} />
        {#if by}<Readers mode="rail" {by} {items} {frame} {log} {ag} />{/if}
        <button type="button" class="sort" style={`left:${x.time}px;width:90px`} aria-pressed={order === 'written'} aria-label={t('mread.list.written')} onclick={() => onorder('written')} data-testid="messages-sort-written"></button>
        <button type="button" class="sort" style={`left:${x.size - 70}px;width:74px`} aria-pressed={order === 'size'} aria-label={t('mread.list.size')} onclick={() => onorder('size')} data-testid="messages-sort-size"></button>
        <div class="scroller" bind:this={scroller} style={`top:${frame.top}px;height:${frame.bottom - frame.top}px`} onscroll={(e) => (scroll = e.currentTarget.scrollTop)}>
          <div class="spacer" style={`height:${frame.scrolls}px`}>
            {#each frame.lines as l (idOf(items[l.i]))}
              {@const m = items[l.i]}
              {@const blind = blindOf(m)}
              {@const long = m.key_null ? null : cutKey(m.key.text)}
              {@const lack = lackOf(m)}
              {@const previous = l.i ? clock(items[l.i - 1].timestamp) : ''}
              <button
                type="button"
                class="row {forms[l.i] ?? ''}"
                class:on={l.i === chosen}
                aria-pressed={l.i === chosen}
                style={`top:${l.y - frame.top + scroll}px;left:${left}px;width:${x.end - x.time + 36 + room}px;height:${l.h - l.open - 2}px`}
                onclick={() => choose(m)}
                data-testid={`message-row-${idOf(m)}`}
              >
                <span class="at" style={`left:${x.time - left}px`} use:tip={dateTime(m.timestamp, true)}><span class:new={clock(m.timestamp) !== previous} class:old={clock(m.timestamp) === previous}>{clock(m.timestamp)}</span><span class="old">,{milli(m.timestamp)}</span></span>
                <span class="chip {forms[l.i] ?? ''}" class:on={l.i === chosen} style={`left:${l.lane - frame.chip / 2 - left}px;width:${frame.chip}px`} use:tip={t('mread.list.place', { p: m.partition, o: num(m.offset) })}>p{m.partition}</span>
                {#if by && x.read !== null}
                  {@const r = readOf(by, readers, m)}
                  <span class="readby {r.state}" style={`left:${x.read - left}px`} title={readWords(r)} data-testid={`message-readby-${idOf(m)}`}>{r.of ? t('mread.readers.ofN', { n: num(r.read), total: num(r.of) }) : '–'}</span>
                {/if}
                <span class="n" style={`left:${x.size - 90 - left}px;width:90px`}>{m.size === undefined ? '—' : bytes(m.size)}</span>
                {#if !json && x.key - x.size > 52 && m.size}<span class="bar" style={`left:${x.size + 8 - left}px;width:${3 + 41 * Math.sqrt(m.size / most)}px`}></span>{/if}
                {#if long}
                  <span class="key long" style={`left:${x.key - left}px;width:${frame.keyWidth - 8}px`} title={m.key.text}><span class="cut">{long.head}</span><span>{long.tail}</span><small class="muted" data-testid="message-key-cut">{t('messages.keyChars', { n: num(long.chars) })}</small></span>
                {:else}
                  <span class="cut key" style={`left:${x.key - left}px;width:${frame.keyWidth - 8}px`} data-testid={m.masked?.some((f) => f.path === 'key') ? 'masked-field' : undefined}>{m.key_null ? '—' : m.key.text}</span>
                {/if}
                {#if marks.has(idOf(m))}
                  <span class="marks" style={`left:${x.end - left + 36}px;width:${room - 8}px`}>
                    {#each marks.get(idOf(m))! as k (k)}<span class="mark {k}" use:tip={k === 'old' ? t('messages.markOldTip') : words(k)} data-testid={k === 'next' ? 'message-next' : `message-mark-${k}`}>{k === 'next' ? t('mread.list.nextMark') : words(k)}</span>{/each}
                  </span>
                {/if}
                {#if json && isJson(m)}
                  <span class="json" style={`left:${x.columns - left}px;right:${8 + room}px`} data-testid="message-line-json"><JsonText pieces={oneLine(piecesOf(m.value.text.slice(0, 2000)))} /></span>
                  {#if l.h - l.open > ROW && lack}<span class="cut under warn-ink" style={`left:${x.columns - left}px;right:${8 + room}px`}>{tn('mread.list.lack', lack.messages, { field: lack.fields[0], parts: lack.partitions.map((p) => `p${p}`).join(', ') })}</span>{/if}
                  {#if l.h - l.open > ROW && m.invalid_json}<span class="cut under warn-ink" style={`left:${x.columns - left}px;right:${8 + room}px`}>{t('messages.invalid.at', { line: num(m.invalid_json.line), col: num(m.invalid_json.column) })}</span>{/if}
                {:else if json && m.value_null}
                  <span class="cut muted" style={`left:${x.columns - left}px;right:${8 + room}px`}>{t('mread.list.tombstone')}</span>
                {:else if blind}
                  <span class="cut" style={`left:${x.columns - left}px;right:${8 + room}px`}>
                    {#if blind.hidden}<b>{t('mread.list.maskedWhole')}</b>{:else}<span class="mono muted">{m.value.undecoded ? m.value.text : ''}</span>{/if}
                  </span>
                  {#if forms[l.i] === 'bad'}<span class="cut under bad-ink" style={`left:${x.columns - left}px;right:${8 + room}px`}>{t('mread.list.why', { why: blind.hidden && !m.value.undecoded ? t('mread.list.maskedWhole') : undecodedWords(m.value) })}</span>{/if}
                {:else if json || (plainText(m) && frame.columns.some((c) => c.name))}
                  <span class="cut" style={`left:${x.columns - left}px;right:${8 + room}px`} title={m.value.text} data-testid="message-plain">{m.value.text}</span>
                  {#if l.h - l.open > ROW && m.invalid_json}<span class="cut under warn-ink" style={`left:${x.columns - left}px;right:${8 + room}px`}>{t('messages.invalid.at', { line: num(m.invalid_json.line), col: num(m.invalid_json.column) })}</span>{/if}
                {:else}
                  {#each frame.columns as c (c.name)}
                    {@const cell = cellOf(m, c.name)}
                    {@const at = `left:${c.x - left}px;width:${c.w - 12}px`}
                    {#if cell.kind === 'absent' && facts.variable}
                      <span class="muted" style={at} use:tip={t('mread.list.absentField', { name: c.name })}>–</span>
                    {:else if cell.kind === 'absent'}
                      <span class="absent" style={`left:${c.x - left}px;width:${Math.min(c.w - 12, 58)}px`} use:tip={t('mread.list.absentField', { name: c.name })}>{t('mread.list.absent')}</span>
                    {:else if cell.kind === 'tombstone'}
                      <span class="cut muted" style={at}>{t('mread.list.tombstone')}</span>
                    {:else if cell.kind === 'masked'}
                      <span class="cut hidden" style={at} data-testid="masked-field" use:tip={t('mread.list.maskedBy', { rule: cell.rule, category: cell.category })}>{cell.text}</span>
                    {:else}
                      <span class="cut" class:n={c.number} class:first={c === frame.columns[0]} style={c.number ? `left:${c.x - left}px;width:${c.w - 16}px` : at} title={cell.text}>{cell.text}</span>
                    {/if}
                  {/each}
                  {#if l.h - l.open > ROW && lack}<span class="cut under warn-ink" style={`left:${x.columns - left}px;right:${8 + room}px`}>{tn('mread.list.lack', lack.messages, { field: lack.fields[0], parts: lack.partitions.map((p) => `p${p}`).join(', ') })}</span>{/if}
                  {#if l.h - l.open > ROW && m.invalid_json}<span class="cut under warn-ink" style={`left:${x.columns - left}px;right:${8 + room}px`}>{t('messages.invalid.at', { line: num(m.invalid_json.line), col: num(m.invalid_json.column) })}</span>{/if}
                {/if}
              </button>
              <input type="checkbox" class="tick" style={`top:${l.y - frame.top + scroll + 5}px;left:${x.time - 21}px`} checked={picked.has(idOf(m))} onchange={() => onpick(m)} aria-label={t('messages.sel.pick', { offset: num(m.offset) })} data-testid={`message-pick-${idOf(m)}`} />
              {#if l.open && doc}
                <!-- A drawing wider than the page gives the box all the width that is seen, and follows its sideways scroll. -->
                {@const at = width < frame.width ? sideways : left}
                <!-- Scrolls by itself, so it takes the keyboard. It follows the sideways scroll of a narrow page. -->
                <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
                <div class="doc mono" role="region" aria-label={t('mread.list.doc', { p: m.partition, o: num(m.offset) })} tabindex="0" style={`top:${l.y - frame.top + scroll + l.h - l.open}px;left:${at}px;width:${Math.min(width, frame.width + room - at) - 4}px;height:${l.open - 4}px`} data-testid="message-doc"><JsonText pieces={doc} /></div>
              {/if}
            {/each}
          </div>
        </div>
        <div class="foot" style={`top:${frame.bottom + 6}px;width:${frame.width}px`}>
          {#if counts.warn}<span class="pill"><i class="sq warn"></i>{t('mread.list.otherShape')} <b>{num(counts.warn)}</b></span>{/if}
          {#if counts.broken}<span class="pill"><i class="sq warn"></i>{t('mread.list.broken')} <b>{num(counts.broken)}</b></span>{/if}
          {#if counts.bad}<span class="pill"><i class="sq bad"></i>{t('mread.list.unreadable')} <b>{num(counts.bad)}</b></span>{/if}
          {#if !facts.variable && (counts.warn || counts.broken || counts.bad)}<span class="pill"><i class="sq"></i>{t('mread.list.sameShape')} <b>{num(items.length - counts.warn - counts.broken - counts.bad)}</b></span>{/if}
          <span class="legend"><i class="trait"></i>{t('mread.list.legend')}</span>
          {#if frame.older}<b class="older">{t('mread.list.older', { n: num(frame.older) })}</b>{/if}
        </div>
      </div>
    {/if}
  </div>
</div>

<style>
  .list {
    flex: 1 1 0;
    min-height: 360px;
    display: flex;
    flex-direction: column;
  }
  .box {
    position: relative;
    flex: 1 1 0;
    min-width: 0;
    overflow: auto hidden;
  }
  .drawing {
    position: absolute;
    left: 0;
  }
  .scroller {
    position: absolute;
    left: 0;
    right: 0;
    overflow: hidden auto;
    scrollbar-width: thin;
  }
  .spacer {
    position: relative;
  }
  .tick {
    position: absolute;
    width: 13px;
    height: 13px;
    margin: 0;
  }
  .sort {
    position: absolute;
    top: 60px;
    z-index: 1;
    height: 20px;
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .row {
    position: absolute;
    box-sizing: border-box;
    margin: 0;
    padding: 0;
    border: 1px solid transparent;
    border-bottom-color: color-mix(in srgb, var(--border) 75%, transparent);
    background: none;
    color: var(--text);
    font-family: inherit;
    font-size: var(--t2);
    text-align: left;
    cursor: pointer;
  }
  .readby {
    padding: 0 var(--s1);
    margin-left: calc(-1 * var(--s1));
    border: 1px solid transparent;
    border-radius: var(--r1);
    white-space: nowrap;
  }
  .readby.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .readby.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
    font-weight: 600;
  }
  .row.bad,
  .row.warn,
  .row.on {
    border-radius: var(--r2);
    border-width: 1.5px;
  }
  .row.bad {
    border-color: var(--bad);
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 6%, transparent), color-mix(in srgb, var(--bad) 11%, transparent));
  }
  .row.warn {
    border-color: var(--warn);
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 5%, transparent), color-mix(in srgb, var(--warn) 11%, transparent));
  }
  .row.on {
    border-color: var(--accent);
    border-width: 2px;
  }
  /* The pieces of a line stand at the places of the drawing; the border of the line is not counted. */
  .row > span {
    position: absolute;
    top: 3px;
    line-height: 18px;
    white-space: nowrap;
  }
  /* One line of JSON, faded where it is cut. */
  .row > span.json {
    overflow: hidden;
    font-family: var(--mono);
    font-size: var(--t1);
    white-space: nowrap;
    mask-image: linear-gradient(90deg, #000 calc(100% - 3rem), transparent);
  }
  .doc {
    position: absolute;
    box-sizing: border-box;
    overflow: auto;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--accent);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t1);
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    scrollbar-width: thin;
  }
  .row > span.under {
    top: 20px;
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .long {
    display: flex;
  }
  .long small {
    flex: none;
    margin-left: var(--s1);
  }
  .new {
    font-weight: 600;
  }
  .old,
  .muted {
    color: var(--muted);
  }
  .n {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .first {
    font-weight: 600;
  }
  .row > span.chip {
    box-sizing: border-box;
    border: 1px solid var(--series-2);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--series-2) 16%, var(--surface)), color-mix(in srgb, var(--series-2) 42%, var(--surface)));
    font-size: var(--t1);
    font-weight: 600;
    line-height: 16px;
    text-align: center;
  }
  .row > span.chip.bad {
    border: 2px solid var(--bad);
    line-height: 14px;
  }
  .row > span.chip.warn {
    border: 2px solid var(--warn);
    line-height: 14px;
  }
  .row > span.chip.on {
    border: 2px solid var(--accent);
    line-height: 14px;
  }
  .row > span.bar {
    top: 8px;
    box-sizing: border-box;
    height: 8px;
    border: 1px solid var(--series-2);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--series-2) 12%, transparent), color-mix(in srgb, var(--series-2) 46%, transparent));
  }
  .row > span.hidden {
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--muted) 10%, transparent), color-mix(in srgb, var(--muted) 20%, transparent));
    color: var(--muted);
  }
  .row > span.absent {
    box-sizing: border-box;
    border: 1.4px dashed var(--warn);
    border-radius: var(--r1);
    color: var(--warn-ink);
    line-height: 15px;
    text-align: center;
  }
  .row > span.marks {
    display: flex;
    gap: var(--s1);
    overflow: hidden;
  }
  .mark {
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .mark.old,
  .mark.next {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .bad-ink {
    color: var(--bad-ink);
  }
  .warn-ink {
    color: var(--warn-ink);
  }
  .foot {
    position: absolute;
    left: 0;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s3);
    font-size: var(--t2);
    white-space: nowrap;
    overflow: hidden;
  }
  .pill {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s3);
    min-height: 24px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .sq {
    width: 13px;
    height: 12px;
    box-sizing: border-box;
    border: 1.6px solid var(--series-2);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--series-2) 16%, var(--surface)), color-mix(in srgb, var(--series-2) 42%, var(--surface)));
  }
  .sq.warn {
    border-color: var(--warn);
    background: var(--surface);
  }
  .sq.bad {
    border-color: var(--bad);
    background: var(--surface);
  }
  .legend {
    display: inline-flex;
    flex: 0 1 auto;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
    overflow: hidden;
    color: var(--muted);
    text-overflow: ellipsis;
  }
  .trait {
    width: 16px;
    border-top: 2px solid var(--series-2);
  }
  .older {
    flex: none;
    margin-left: auto;
  }
</style>
