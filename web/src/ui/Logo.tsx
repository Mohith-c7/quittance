/** The mark of the product and its name. A phone whose text is much larger has room for the mark alone. */
export function Logo() {
  return (
    <span className="inline-flex items-center gap-2 text-heading-m tracking-[-0.01em] text-text">
      <svg viewBox="0 0 24 24" aria-hidden="true" className="q-logo">
        <rect width="24" height="24" rx="6" />
        <path d="m7 12.5 3.2 3.2L17 8.5" />
      </svg>
      <span className="max-[16rem]:sr-only">Quittance</span>
    </span>
  );
}
