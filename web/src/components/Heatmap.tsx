import { Link } from "react-router-dom";
import type { HeatmapCell } from "../types";
import { domainShort } from "../format";

export function Heatmap({ cells }: { cells: HeatmapCell[] }) {
  return (
    <div className="heatmap">
      {cells.map((cell) => (
        <Link
          key={cell.resourceId}
          to={`/resources/${cell.resourceId}`}
          className={`heat-cell ${cell.level}`}
          title={`${cell.module} · ${domainShort[cell.domain]}`}
        >
          <div className="heat-domain">{domainShort[cell.domain]}</div>
          <div className="heat-name">{cell.module}</div>
          <div className="heat-value">
            {cell.level === "unknown" ? "—" : `${cell.waterLevel.toFixed(0)}%`}
          </div>
        </Link>
      ))}
    </div>
  );
}
