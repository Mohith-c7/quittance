// 32 characters that are hard to confuse when they are read aloud or typed. A random byte modulo 32 is
// still uniform.
const alphabet = "abcdefghjkmnpqrstuvwxyz23456789-";
const length = 24;

/** A password with 120 random bits. */
export function newTemporaryPassword(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(length));
  return Array.from(bytes, (byte) => alphabet.charAt(byte % alphabet.length)).join("");
}
