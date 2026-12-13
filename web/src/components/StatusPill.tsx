import type { Level, ReviewStatus } from "../types";
import { levelLabel, qualityClass, qualityLabel, statusLabel } from "../format";

export function LevelPill({ level }: { level: Level }) {
  return <span className={`pill level-${level}`}>{levelLabel[level]}</span>;
}

export function StatusPill({ status }: { status: ReviewStatus }) {
  return <span className={`pill status-${status}`}>{statusLabel[status]}</span>;
}

export function QualityText({ quality }: { quality: string }) {
  return <span className={`${qualityClass(quality)} small`}>{qualityLabel(quality)}</span>;
}

export function Dot({ level }: { level: Level }) {
  return (
    <span
      aria-hidden
      style={{
        display: "inline-block",
        width: 7,
        height: 7,
        borderRadius: 999,
        background:
          level === "high"
            ? "var(--red)"
            : level === "low"
              ? "var(--green)"
              : level === "normal"
                ? "var(--accent)"
                : "var(--muted-2)",
        boxShadow: level === "high" ? "0 0 8px rgba(240,138,149,.6)" : undefined,
      }}
    />
  );
}
