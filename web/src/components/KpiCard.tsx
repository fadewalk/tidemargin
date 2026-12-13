interface Props {
  label: string;
  value: string;
  unit?: string;
  sub?: string;
  tone?: "accent" | "red" | "green" | "amber" | "violet";
}

export function KpiCard({ label, value, unit, sub, tone = "accent" }: Props) {
  return (
    <div className={`kpi is-${tone}`}>
      <div className="kpi-label">{label}</div>
      <div className="kpi-value">
        {value}
        {unit && <span className="kpi-unit">{unit}</span>}
      </div>
      {sub && <div className="kpi-sub">{sub}</div>}
    </div>
  );
}
