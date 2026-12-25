const tones = ["brand", "discovery", "info", "warning", "success"] as const;

/** The first letters of the first and the last word. A name is written by a person, so a letter can be several units long. */
function initials(name: string): string {
  const words = name.trim().split(/\s+/);
  const ends = words.length > 1 ? [words[0], words.at(-1)] : words;
  return ends.map((word) => Array.from(word ?? "")[0] ?? "").join("").toUpperCase();
}

interface AvatarProps {
  name: string;
  large?: boolean;
  /** Of an organisation: a square, and no colour that tells it from others. */
  square?: boolean;
}

/** Initials beside a name, which says who it is. The same name always has the same colour, which means nothing. */
export function Avatar({ name, large = false, square = false }: AvatarProps) {
  const sum = Array.from(name).reduce((total, letter) => total + (letter.codePointAt(0) ?? 0), 0);
  const tone = square ? "neutral" : (tones[sum % tones.length] ?? "brand");
  return (
    <span aria-hidden="true" className={`q-avatar q-tone-${tone} ${square ? "q-avatar--square" : ""} ${large ? "q-avatar--lg" : ""}`}>
      {initials(name)}
    </span>
  );
}
