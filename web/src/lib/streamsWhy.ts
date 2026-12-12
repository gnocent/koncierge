// The cause the server gives of what it could not read, in words. Apart from streams.ts: it needs the texts, which a pure test of the drawing must not load.
import { t } from './i18n';

const CODES = ['describe_denied', 'coordinator_silent', 'describe_failed', 'broker_silent', 'no_history', 'history_unreadable', 'too_many_changes'];

export const whyText = (why?: string): string => t(`streams.why.${why && CODES.includes(why) ? why : 'unknown'}` as never);
