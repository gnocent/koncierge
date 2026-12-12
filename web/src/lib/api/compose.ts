// Types and calls of the domain "compose" of the koncierge REST API: the drafts of the composed message, their photos, the preview, the
// send and the journal. A photo carries a title, lines and bars taken from a screen, never the content of a Kafka message.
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
  kind: string;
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
export interface MessagePhotoBody {
  kind: string;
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

export const composeApi = {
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

