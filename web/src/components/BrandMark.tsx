export function BrandMark({ size = 20 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M3.2 8.2H20.8" stroke="currentColor" strokeWidth="1.55" strokeLinecap="round" opacity=".48" />
      <path d="M3.2 16.2H20.8" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
      <path d="M7.2 20.2L16.8 3.8" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" opacity=".42" />
      <circle cx="14.8" cy="11.9" r="2.15" fill="currentColor" />
    </svg>
  );
}
