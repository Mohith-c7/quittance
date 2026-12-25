/** The mark of the product and its name. A phone whose text is much larger has room for the mark alone. */
export function Logo() {
  return (
    <span className="inline-flex items-center gap-2 text-section font-bold text-ink">
      <svg width="26" height="20" viewBox="0 0 26 20" aria-hidden="true" className="shrink-0">
        <rect x="2" y="2.5" width="18" height="15" rx="7.5" fill="none" stroke="currentColor" strokeWidth="3" />
        <path d="M13 12.5 23 17.5" stroke="currentColor" strokeWidth="3" strokeLinecap="round" />
      </svg>
      <span className="max-[16rem]:sr-only">Quittance</span>
    </span>
  );
}
