export function BrandMark({ size = 20 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M5.2 7.5H18.8" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" />
      <path d="M12 7.5V15.1" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" />
      <path
        d="M5.2 18.3C7.5 16.8 9.3 19.8 12 18.3C14.7 16.8 16.5 19.8 18.8 18.3"
        stroke="currentColor"
        strokeWidth="1.55"
        strokeLinecap="round"
        opacity=".6"
      />
      <circle cx="17.9" cy="10.7" r="1.3" fill="#F0BE7C" />
    </svg>
  );
}
