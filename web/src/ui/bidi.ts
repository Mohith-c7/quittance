/*
 * Titles, names and patterns come from uploaded files and from other people, and can hold characters that turn the
 * direction of the text after them. Beside other words such a character would rearrange those of the application, up to
 * another host name in a form that somebody confirms.
 */

/** The characters that begin and end an embedding, an override or an isolate. Text needs none of them to be read. */
const controls = /[\u202a-\u202e\u2066-\u2069]/g;

/** Letters and marks that run from right to left. */
const rightToLeft = /[\u0590-\u08ff\u200f\ufb1d-\ufdff\ufe70-\ufefc\u{10800}-\u{10fff}\u{1e800}-\u{1efff}]/u;

/**
 * Text from outside for a place beside other words. Without the control characters only letters that run from right to
 * left can still move its neighbours, so only text that has some is wrapped (U+2068 and U+2069). All other text stays as it
 * is, for whoever copies it or searches for it.
 */
export function isolated(text: string): string {
  const plain = text.replace(controls, "");
  return rightToLeft.test(plain) ? `\u2068${plain}\u2069` : plain;
}

/** For evidence, which leaves nothing out: the same characters by their number, as JSON writes them. */
export function visible(text: string): string {
  return text.replace(controls, (char) => `\\u${char.charCodeAt(0).toString(16)}`);
}
