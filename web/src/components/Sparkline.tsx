interface Props {
  values: number[];
  color?: string;
  width?: number;
  height?: number;
}

/** Tiny inline trend, deliberately not a chart library. */
export function Sparkline({ values, color = "var(--accent)", width = 76, height = 22 }: Props) {
  if (!values.length) return <span className="muted-2 small">—</span>;
  const min = Math.min(...values);
  const max = Math.max(...values);
  const range = max - min || 1;
  const points = values
    .map((v, i) => {
      const x = (i / Math.max(1, values.length - 1)) * width;
      const y = height - ((v - min) / range) * (height - 4) - 2;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");

  return (
    <svg width={width} height={height} aria-hidden style={{ display: "block" }}>
      <polyline points={points} fill="none" stroke={color} strokeWidth="1.5" strokeLinejoin="round" />
    </svg>
  );
}
