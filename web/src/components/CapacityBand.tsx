import type { Level, Threshold } from "../types";

interface Props {
  value: number;
  level: Level;
  threshold?: Threshold;
  size?: "sm" | "lg";
  showValue?: boolean;
}

/**
 * A capacity band is a policy view, not a progress bar. The zones are policy
 * (low / normal / high) and the marker is the observed P95.
 */
export function CapacityBand({ value, level, threshold, size = "sm", showValue = true }: Props) {
  const low = threshold?.low ?? 40;
  const high = threshold?.high ?? 80;
  const v = Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  const unknown = level === "unknown";

  return (
    <div className={`capacity-band ${size === "lg" ? "capacity-band-lg" : ""} is-${level}`}>
      <div className="capacity-band-track">
        {unknown ? (
          // No series means no level. Drawing the coloured zones anyway would
          // read as a measurement, so the track stays neutral and empty.
          <div className="zone none" />
        ) : (
          <>
            <div className="zone low" style={{ left: 0, width: `${low}%` }} />
            <div className="zone normal" style={{ left: `${low}%`, width: `${Math.max(0, high - low)}%` }} />
            <div className="zone high" style={{ left: `${high}%`, width: `${Math.max(0, 100 - high)}%` }} />
            <div className="marker" style={{ left: `${v}%` }} />
          </>
        )}
      </div>
      {showValue && (
        <span className="capacity-band-value">{level === "unknown" ? "—" : `${v.toFixed(1)}%`}</span>
      )}
    </div>
  );
}
