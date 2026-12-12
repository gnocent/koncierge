// The bytes of a header, key or value as the RAW view gives them (base64), and the ways to read them: text when they are text, hexadecimal,
// base64. Only the RAW view has them: where a masking rule aims at the topic the server sends none, and nothing here is asked of the cluster.

/** The bytes of a base64 text; empty for what is not base64. */
export function fromBase64(b64: string): Uint8Array {
  try {
    const s = atob(b64);
    return Uint8Array.from(s, (c) => c.charCodeAt(0));
  } catch {
    return new Uint8Array();
  }
}

/** Whether the bytes are text a person reads: valid UTF-8 with no control character but the tab and the line breaks. */
export function isText(bytes: Uint8Array): boolean {
  try {
    const s = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    // eslint-disable-next-line no-control-regex
    return !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(s);
  } catch {
    return false;
  }
}

/** « a3 f1 9c 04 »: two lower-case digits a byte, a space between them. */
export const hexOf = (bytes: Uint8Array): string => Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join(' ');

/** The bytes read as UTF-8, what does not fit shown as �. */
export const lossyText = (bytes: Uint8Array): string => new TextDecoder('utf-8').decode(bytes);

export const base64Of = (bytes: Uint8Array): string => btoa(String.fromCharCode(...bytes));
