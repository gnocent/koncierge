// The verdict and the figures at the head of the mails: what did not arrive first. Pure: the words and the formats are given.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { MessagesOutgoing } from '../../lib/api/compose';
import type { Tr } from '../../lib/fleetSummary';
import type { MailSpan } from './address.ts';
import { itemsOf, linesByRecipient, pageState, totalOf } from './read.ts';

export interface Words extends Tr {
  num: (n: number) => string;
  /** A date (ms) as the screen writes it. */
  when: (ms: number) => string;
}

export type TopItem = Omit<Indicateur, 'href'>;

/** `from`: the start of the period (ms). */
export function topline(data: MessagesOutgoing, span: MailSpan, from: number, words: Words): { verdict?: Verdict; items: TopItem[] } {
  const { t, tn, num, when } = words;
  const state = pageState(data);
  if (state === 'reserved') return { verdict: { niveau: 'warn', nom: t('mlb.verdict.reserved'), texte: t('mlb.verdict.reserved.text') }, items: [] };
  // Before `counted_since` the reminders are not counted: that is said, never taken for nothing sent.
  const counted = data.counted_since !== undefined && data.counted_since > from ? t('mlb.counted', { at: when(data.counted_since) }) : undefined;
  const uncounted: Verdict = { niveau: 'mute', nom: t('mlb.verdict.uncounted'), texte: counted ?? '' };
  if (state === 'empty') return { verdict: counted ? uncounted : undefined, items: [] };

  const lines = linesByRecipient(data);
  const items = itemsOf(data);
  const of = (s: string) => items.filter((i) => i.state === s).length;
  const { sent, waiting, failed, unsure } = totalOf(data);
  const late = waiting + failed;
  const broken = lines.filter((l) => l.tone === 'bad').length;
  const held = lines.reduce((s, l) => s + l.held, 0);
  const refused = of('refused');

  const verdict: Verdict = data.relay
    ? { niveau: 'bad', nom: t('mlb.verdict.relay'), texte: t('mlb.verdict.relay.text', { at: when(data.relay.since) }) }
    : late
      ? { niveau: 'bad', nom: tn('mlb.verdict.late', late, { n: num(late) }), texte: broken ? tn('mlb.verdict.at', broken) : '' }
      : broken
        ? { niveau: 'bad', nom: tn('mlb.verdict.broken', broken), texte: '' }
        : unsure
          ? { niveau: 'warn', nom: tn('mlb.verdict.unsure', unsure, { n: num(unsure) }), texte: t('mlb.verdict.unsure.text') }
          : held
            ? { niveau: 'note', nom: t('mlb.verdict.held'), texte: tn('mlb.verdict.held', held, { n: num(held) }) }
            : of('sending')
              ? { niveau: 'mute', nom: t('mlb.verdict.sending'), texte: t('mlb.verdict.sending.text') }
              : sent
                ? data.alerts
                  ? { niveau: 'ok', nom: t('mlb.verdict.ok'), texte: t('mlb.verdict.ok.text') }
                  : // The state of the channels is not read: nothing says they all work.
                    { niveau: 'mute', nom: t('mlb.verdict.mails'), texte: t('mlb.verdict.mails.text') }
                : counted
                  ? uncounted
                  : { niveau: 'mute', nom: t('mlb.verdict.none'), texte: t('mlb.verdict.none.text') };

  const tile = (id: string, n: number, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `mails-top-${id}`, valeur: num(n), libelle, ...more });
  const figure = (id: string, key: string, n: number, more?: Partial<TopItem>) => (n > 0 ? [tile(id, n, tn(key, n), more)] : []);
  const to = lines.filter((l) => l.sent > 0).length;
  // Not listed: what left by the channels less the messages written; unknown when the messages are cut.
  const alerts = data.alerts
    ? data.alerts.reduce((s, a) => s + a.sent, 0)
    : data.mails_partial
      ? undefined
      : sent - data.mails.filter((m) => m.state === 'sent').reduce((s, m) => s + (m.channels?.length ?? 0), 0);
  const written = items.filter((i) => i.mail && i.state === 'sent').length;
  return {
    verdict,
    items: [
      ...figure('waiting', 'mlb.fig.waiting', waiting, { niveau: 'bad' }),
      ...figure('refused', 'mlb.fig.refused', refused, { niveau: 'bad' }),
      ...figure('given-up', 'mlb.fig.givenUp', failed - refused, { niveau: 'bad' }),
      ...figure('unsure', 'mlb.fig.unsure', unsure, { niveau: 'warn' }),
      ...figure('held', 'mlb.fig.held', held),
      tile('sent', sent, tn('mlb.fig.sent', sent, { span: t(`mlb.span.${span}`), to: tn('mlb.fig.to', to) }), { detail: counted, bulle: counted }),
      ...(alerts === undefined ? [] : [tile('alerts', alerts, tn(data.partial ? 'mlb.fig.alertsAtLeast' : 'mlb.fig.alerts', alerts), { detail: data.mails_partial ? undefined : tn('mlb.fig.written', written, { n: num(written) }) })]),
    ].slice(0, 5),
  };
}
