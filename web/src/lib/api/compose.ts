// Types and calls of the domain "compose" of the koncierge REST API: the drafts of the composed message, their photos, the preview, the
// send and the journal. A photo carries a title, lines and bars taken from a screen, never the content of a Kafka message.
import { zoneName } from '../localDate';
import { get, send, sendText } from './http';

export interface MessageAbout {
  cluster: string;
  episode: number;
}

export interface MessagePhotoBar {
  label: string;
  value: number;
  /** The figure as the screen writes it (the sheet shows this text, never a number it formats itself). */
  text?: string;
}

/** A photo as the author is given it; a photo whose role became lesser is masked by the server. */
export interface MessagePhoto {
  id: number;
  pos: number;
  kept: boolean;
  kind: MessagePhotoKind;
  clusters: string[];
  object: string;
  at: number;
  title: string;
  note: string;
  lines: string[];
  bars: MessagePhotoBar[];
  link: string;
  hasImage: boolean;
  /** The author's role became lesser: the server gives no content and leaves the photo out of every sheet. */
  masked?: boolean;
}

/** What a screen sends to add a photo (the server bounds, escapes and composes). */
/** The kinds the server knows. `view` is a screen by its name and link alone; `screen` says its verdict and figures, in lines. */
export type MessagePhotoKind = 'issue' | 'alert' | 'group' | 'topic' | 'broker' | 'curve' | 'view' | 'screen' | 'incident' | 'fleet' | 'events' | 'config';

export interface MessagePhotoBody {
  kind: MessagePhotoKind;
  clusters: string[];
  object?: string;
  at: number;
  title: string;
  lines?: string[];
  bars?: MessagePhotoBar[];
  link?: string;
  /** A PNG, base64 in JSON. */
  image?: string;
}

export interface MessageDraft {
  id: number;
  lang: 'fr' | 'en';
  template: string;
  subject: string;
  body: string;
  channels: string[];
  about: MessageAbout[];
  /** The offset of the screen of the author from UTC, in minutes (UTC+1 is 60). */
  tz?: number;
  /** The name of the zone of the author (Europe/Paris), when she gave it: each date is read with the offset of its day. */
  zone?: string;
  rev: number;
  created: number;
  updated: number;
  /** When the draft was sent, or may have been (a send of unknown result); absent while it was not. Set by the server with the end of the send. */
  sent_ms?: number;
  /** The line of the log of the sent mails it went on. */
  sent_id?: number;
  /** What the log says of the last send of the draft: sending, sent or unknown; absent while none is on record. */
  sent_state?: 'sending' | 'sent' | 'unknown' | '';
  /** The number of photos, given by the list (the photos themselves only by the draft read whole). */
  n_pieces?: number;
  pieces?: MessagePhoto[];
}

export interface MessageDraftBody {
  lang?: 'fr' | 'en';
  template?: string;
  subject?: string;
  body?: string;
  channels?: string[];
  about?: MessageAbout[];
  /** The offset of the screen from UTC, in minutes. */
  tz?: number;
  /** The name of the zone of the screen; `tz` is still sent, for the server that does not read it. */
  zone?: string;
  /** The revision the change is made on (a change). */
  rev?: number;
}

/** The mail channels a message may be addressed to; the addresses only for an operator. */
export interface MessageRecipient {
  channel: string;
  addresses?: string[];
  /** The readable name of the team of a team channel. */
  team?: string;
  /** The type the organization sets for the channel, when it sets one. */
  kind?: string;
}

/** The preview: the sheet, the text, the addresses of the moment and the token that a send consumes. */
export interface MessagePreview {
  /** Empty for whoever cannot send (a reader). */
  token: string;
  print: string;
  expires: number;
  rev: number;
  subject: string;
  text: string;
  /** The sheet as the recipient reads it; its images are `data:` URLs. */
  html: string;
  channels: string[];
  count: number;
  /** Given to an operator only. */
  recipients?: string[];
  pieces: number;
  excluded: number;
  clusters: string[];
  /** Why there is no token: no_relay, no_recipient, no_subject, missing_role, not_operator. */
  reason?: string;
  /** The clusters the message names that the author sees and does not operate. */
  missing?: string[];
}

/** What a send answers: the state, the entry of the journal and the number of addresses. */
export interface MessageSendAnswer {
  id: number;
  state: 'sent' | 'failed' | 'unknown' | 'sending';
  reason?: string;
  audit_id: number;
  recipients: number;
  log_incomplete?: boolean;
}

/** A line of the journal of the sent messages: the exact text, the list of the photos, the addresses; no image. */
export interface MessageSent {
  id: number;
  author: string;
  state: 'sending' | 'sent' | 'failed' | 'unknown';
  reason?: string;
  detail?: string;
  at: number;
  subject: string;
  text: string;
  pieces: unknown[];
  channels: string[];
  recipients: string[];
  clusters: string[];
  about: MessageAbout[];
  audit: number;
  /** The recipient the relay refused, when it did. */
  refused?: { code: number; address: string };
}

/** `GET /messages/outgoing`: what went out, to whom, and what did not arrive; counted on what the caller reads only. Dates in ms. */
export type ChannelState = 'failing' | 'given_up' | 'mail_failed' | 'unsure' | 'sending' | 'ok';

export interface OutgoingChannel {
  id: string;
  kind: 'webhook' | 'mail';
  team?: string;
  addresses?: number;
  /** Alerts and mails gone. */
  sent: number;
  last?: number;
  /** Not arrived, queued. */
  /** Absent, like `state` and `failing`: not measured, which is not zero nor "ok". */
  waiting?: number;
  /** Kept back by the hourly cap: no fault. */
  held: number;
  state?: ChannelState;
  /** The day (ms of its start in the zone asked) and what left that day. */
  days: [number, number][];
  /** Removed from the settings. */
  gone?: boolean;
  /** Without `tries`, `next` and `text` once given up. */
  failing?: { since: number; reason: string; tries?: number; max?: number; next?: number; text?: string; alert?: { cluster: string; id: number; title: string }; message?: OutgoingMessageRef };
  /** The alerts of the period for this channel, counted before the list is cut. */
  alerts?: { severe: number; warn: number; info: number };
  /** Distinct alerts not arrived: what waits may still leave, what is given up will not; never add the two. */
  undelivered?: { waiting: number; given_up: number };
  /** Messages given up that are no alert (an approval, an event): they are not in `undelivered`. */
  lost?: number;
  /** Mails refused, and mails of which nobody knows if they left. */
  refused?: number;
  unsure?: number;
  /** The last try of the channel; absent: none in 30 days. */
  last_trial?: { at: number; ok: boolean; reason?: string; duration_ms: number };
  /** The title of the last alert it sent in the period. */
  last_title?: string;
}

/** A message that no alert keeps: an approval request or a watched event. */
export interface OutgoingMessageRef {
  cluster: string;
  kind: 'approval' | 'event';
  title: string;
  /** The request an approval message was about; absent for an event and for the abandons written before it was kept. */
  approval?: { id: number; state: 'pending' | 'executed' | 'failed' | 'refused'; kind: string; target: string; unknown?: boolean };
}

/** A message given up in the period: the class of the cause, and the tries made. */
export interface OutgoingMessage extends OutgoingMessageRef {
  channel: string;
  at: number;
  error: string;
  tries: number;
}

export interface OutgoingAlert {
  id: number;
  cluster: string;
  title: string;
  severity: string;
  channel: string;
  first: number;
  last: number;
  sent: number;
  /** The class of the cause (`al.reason.*`) when it has not arrived. */
  error?: string;
  /** No new try is planned for it on this channel: counted in `undelivered.given_up`, not in `waiting`. */
  given_up?: boolean;
}

/** A mail of the journal, without its text; `draft` is 0 when the draft is gone, `template` absent on the old lines. */
export type OutgoingMail = Omit<MessageSent, 'text'> & { draft: number; template?: 'incident' | 'dossier' | 'free' | '' };

export interface MessagesOutgoing {
  channels: OutgoingChannel[];
  /** 200 at most, the failing first; `partial` beyond. Absent: the alerts are not listed, only counted in the channels. */
  alerts?: OutgoingAlert[];
  partial?: boolean;
  /** The messages given up that no alert keeps, the last first, 200 at most; `messages_partial` beyond. */
  messages?: OutgoingMessage[];
  messages_partial?: boolean;
  /** 200 at most; `mails_partial` beyond. */
  mails: OutgoingMail[];
  mails_partial?: boolean;
  relay?: { reason: string; since: number; channels: string[] };
  total?: { sent: number; waiting: number; failed: number; unsure: number; alerts_waiting?: number };
  /** Reminders are counted from this date only: before it, not measured, which is not "nothing sent". */
  counted_since?: number;
  /** Distinct alerts of the period by gravity; `here` are those of the cluster asked, absent without one. */
  rung?: Record<'severe' | 'warn' | 'info', { n: number; here?: number }>;
  /** The clusters the caller operates; `all`: the whole fleet. */
  scope?: { clusters: number; all: boolean };
  reserved: boolean;
}

export const composeApi = {
  messagesOutgoing: (from: number, to: number, tz: number, s?: AbortSignal, cluster?: string) => get<MessagesOutgoing>('/messages/outgoing', { from: String(from), to: String(to), tz: String(tz), zone: zoneName(), cluster }, s),
  messageSent: (id: number, s?: AbortSignal) => get<{ items: MessageSent[] }>('/messages/sent', { id: String(id) }, s),
  messageDrafts: (s?: AbortSignal) => get<{ items: MessageDraft[] }>('/messages/drafts', {}, s),
  messageDraft: (id: number, s?: AbortSignal) => get<MessageDraft>(`/messages/drafts/${id}`, {}, s),
  addMessageDraft: (b: MessageDraftBody) => send<MessageDraft>('POST', '/messages/drafts', b),
  changeMessageDraft: (id: number, b: MessageDraftBody) => send<MessageDraft>('PUT', `/messages/drafts/${id}`, b),
  deleteMessageDraft: (id: number) => send<void>('DELETE', `/messages/drafts/${id}`),
  addMessagePhoto: (draft: number, b: MessagePhotoBody) => send<MessagePhoto>('POST', `/messages/drafts/${draft}/pieces`, b),
  changeMessagePhoto: (draft: number, id: number, b: { kept?: boolean; note?: string; pos?: number }) => send<MessagePhoto>('PUT', `/messages/drafts/${draft}/pieces/${id}`, b),
  deleteMessagePhoto: (draft: number, id: number) => send<void>('DELETE', `/messages/drafts/${draft}/pieces/${id}`),
  orderMessagePhotos: (draft: number, ids: number[]) => send<{ items: MessagePhoto[] }>('PUT', `/messages/drafts/${draft}/pieces/order`, { ids }),
  messagePhotoImage: (draft: number, id: number) => `/api/v1/messages/drafts/${draft}/pieces/${id}/image`,
  previewMessage: (draft: number, channels: string[]) => send<MessagePreview>('POST', `/messages/drafts/${draft}/preview`, { channels }),
  exportMessage: (draft: number) => sendText('POST', `/messages/drafts/${draft}/export`),
  sendMessage: (draft: number, token: string) => send<MessageSendAnswer>('POST', `/messages/drafts/${draft}/send`, { token }),
  messageRecipients: (s?: AbortSignal) => get<{ items: MessageRecipient[] }>('/messages/recipients', {}, s),
  messagesSent: (since?: number, limit?: number, s?: AbortSignal) => get<{ items: MessageSent[] }>('/messages/sent', { since, limit }, s),
};

