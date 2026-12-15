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
        tipBg: "#fffdf8",
        tipBorder: "#dedbd2",
        tipText: "#1c1f26",
        axis: "#d6d2c9",
        label: "#666c77",
        split: "#ebe8e0",
        line: "#3157d5",
        areaTop: "rgba(49,87,213,0.16)",
        areaBottom: "rgba(49,87,213,0)",
        mark: "#5c626d",
        high: "rgba(192,57,79,0.5)",
        low: "rgba(34,122,90,0.42)",
        forecast: "#a9681a",
      }
    : {
        tipBg: "#262932",
        tipBorder: "#3a3e4a",
        tipText: "#f3f1ea",
        axis: "#3a3e4a",
        label: "#9a9da7",
        split: "#2c2f39",
        line: "#93a9ff",
        areaTop: "rgba(147,169,255,0.22)",
        areaBottom: "rgba(147,169,255,0)",
        mark: "#c5c2ba",
        high: "rgba(240,138,149,0.5)",
        low: "rgba(103,214,166,0.42)",
        forecast: "#e6bb7c",
      };

  useEffect(() => {
    if (!ref.current) return;
    const chart = echarts.init(ref.current, undefined, { renderer: "canvas" });

    const categories = [...series.map((p) => p.date), ...forecast.map((p) => p.date)];
    // The newest bucket is still accumulating. Never join it to the solid line:
    // a half day of samples reads low and would look like a real drop. It is
    // drawn as a single labelled dot, and the forecast starts from the last
    // complete day.
    const n = series.length;
    const tail = n > 0 ? series[n - 1] : null;
    const tailPartial = Boolean(tail?.partial) && n >= 2;
    const cut = tailPartial ? n - 1 : n;
    const actual: Array<number | null> = [
      ...series.map((p, i) => (i < cut ? p.p95 : null)),
      ...forecast.map(() => null),
    ];
    const projected: Array<number | null> = [
      ...series.map((p, i) => (i === cut - 1 ? p.p95 : null)),
      ...forecast.map((p) => p.p95),
    ];
    const tailDots: Array<number | null> = series.map((p, i) => (i === n - 1 ? p.p95 : null));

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
          name: "当日未完整",
          type: "scatter",
          data: tailPartial ? tailDots : [],
          symbolSize: 7,
          itemStyle: { color: c.forecast },
          label: {
            show: true,
            position: "top",
            distance: 6,
            color: c.forecast,
            fontSize: 9,
            formatter: "当日未完整",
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
