import { useEffect, useRef } from "react";
import * as echarts from "echarts";
import type { Point, Threshold } from "../types";
import { useTheme } from "../theme";

interface Props {
  series: Point[];
  forecast: Point[];
  threshold: Threshold;
}

/** 30 days of P95 plus a dashed 14-day projection. */
export function TrendChart({ series, forecast, threshold }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const { theme } = useTheme();
  const light = theme === "light";
  const c = light
    ? {
        tipBg: "#ffffff",
        tipBorder: "#dbe3ee",
        tipText: "#172033",
        axis: "#c9d4e3",
        label: "#8492a6",
        split: "#e8eef6",
        line: "#2f6bff",
        areaTop: "rgba(47,107,255,0.18)",
        areaBottom: "rgba(47,107,255,0)",
        mark: "#5d6b80",
        high: "rgba(212,60,60,0.55)",
        low: "rgba(18,160,92,0.45)",
        forecast: "#7150e8",
      }
    : {
        tipBg: "#0f1522",
        tipBorder: "#243149",
        tipText: "#e8effa",
        axis: "#22304a",
        label: "#5f718c",
        split: "#1a2333",
        line: "#5b8cff",
        areaTop: "rgba(91,140,255,0.26)",
        areaBottom: "rgba(91,140,255,0)",
        mark: "#8b9bb4",
        high: "rgba(255,92,92,0.55)",
        low: "rgba(47,212,122,0.45)",
        forecast: "#a78bfa",
      };

  useEffect(() => {
    if (!ref.current) return;
    const chart = echarts.init(ref.current, undefined, { renderer: "canvas" });

    const categories = [...series.map((p) => p.date), ...forecast.map((p) => p.date)];
    const actual: Array<number | null> = [
      ...series.map((p) => p.p95),
      ...forecast.map(() => null),
    ];
    const projected: Array<number | null> = [
      ...series.map((p, i) => (i === series.length - 1 ? p.p95 : null)),
      ...forecast.map((p) => p.p95),
    ];

    chart.setOption({
      animationDuration: 450,
      grid: { left: 42, right: 58, top: 16, bottom: 26 },
      tooltip: {
        trigger: "axis",
        backgroundColor: c.tipBg,
        borderColor: c.tipBorder,
        textStyle: { color: c.tipText, fontSize: 11 },
        valueFormatter: (v: number | string | null | undefined) =>
          v == null ? "—" : `${Number(v).toFixed(1)}%`,
      },
      xAxis: {
        type: "category",
        data: categories,
        boundaryGap: false,
        axisLine: { lineStyle: { color: c.axis } },
        axisTick: { show: false },
        axisLabel: {
          color: c.label,
          fontSize: 9,
          interval: Math.max(1, Math.floor(categories.length / 6)),
        },
      },
      yAxis: {
        type: "value",
        min: 0,
        max: 110,
        splitLine: { lineStyle: { color: c.split, type: "dashed" } },
        axisLabel: { color: c.label, fontSize: 9, formatter: "{value}%" },
      },
      series: [
        {
          name: "P95",
          type: "line",
          data: actual,
          smooth: true,
          symbol: "none",
          lineStyle: { width: 2, color: c.line },
          areaStyle: {
            color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
              { offset: 0, color: c.areaTop },
              { offset: 1, color: c.areaBottom },
            ]),
          },
          markLine: {
            silent: true,
            symbol: "none",
            label: {
              color: c.mark,
              fontSize: 9,
              position: "insideEndTop",
              formatter: (p: { name?: string; value?: number }) =>
                `${p.name ?? ""} ${p.value ?? ""}%`,
            },
            data: [
              {
                name: "高水位",
                yAxis: threshold.high,
                lineStyle: { color: c.high, type: "dashed" },
              },
              {
                name: "低水位",
                yAxis: threshold.low,
                lineStyle: { color: c.low, type: "dashed" },
              },
            ],
          },
        },
        {
          name: "预测",
          type: "line",
          data: projected,
          smooth: true,
          symbol: "none",
          lineStyle: { width: 1.5, color: c.forecast, type: "dashed" },
        },
      ],
    });

    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(ref.current);
    return () => {
      observer.disconnect();
      chart.dispose();
    };
  }, [series, forecast, threshold, theme]);

  return <div ref={ref} className="chart" />;
}
