/**
 * 轻量 SVG 图表引擎：折线（平滑曲线+面积）/ 柱状 / 环形 / 迷你趋势线。
 * 零依赖，带悬浮提示与入场动画；1:1 移植自设计稿 assets/js/charts.js。
 */
import { esc, fmtNum } from "./format";

/* ---------------- 提示框单例 ---------------- */
let tip: HTMLDivElement | null = null;
function getTip(): HTMLDivElement {
  if (!tip) {
    tip = document.createElement("div");
    tip.className = "chart-tip";
    document.body.appendChild(tip);
  }
  return tip;
}
function showTip(x: number, y: number, html: string) {
  const t = getTip();
  t.innerHTML = html;
  t.style.display = "block";
  const w = t.offsetWidth;
  const hgt = t.offsetHeight;
  let left = x - w / 2;
  let top = y - hgt - 14;
  left = Math.max(8, Math.min(left, window.innerWidth - w - 8));
  if (top < 8) top = y + 18;
  t.style.left = left + "px";
  t.style.top = top + "px";
}
/** hideTip 隐藏悬浮提示（路由切换时调用）。 */
export function hideTip() {
  if (tip) tip.style.display = "none";
}

const NS = "http://www.w3.org/2000/svg";
function el(tag: string, attrs: Record<string, string | number>): SVGElement {
  const e = document.createElementNS(NS, tag);
  for (const k in attrs) e.setAttribute(k, String(attrs[k]));
  return e;
}
function niceMax(v: number): number {
  if (v <= 0) return 10;
  const exp = Math.floor(Math.log10(v));
  const base = Math.pow(10, exp);
  const n = v / base;
  const step = n <= 1 ? 1 : n <= 2 ? 2 : n <= 2.5 ? 2.5 : n <= 5 ? 5 : 10;
  return step * base;
}
function fmtAxis(v: number): string {
  if (v >= 10000) return (v / 10000).toFixed(v % 10000 === 0 ? 0 : 1) + "w";
  if (v >= 1000) return (v / 1000).toFixed(v % 1000 === 0 ? 0 : 1) + "k";
  return "" + Math.round(v);
}

type Pt = [number, number, number?];

/** 平滑曲线路径（Catmull-Rom → Bezier）。 */
function smoothPath(pts: Pt[]): string {
  if (pts.length < 2) return "";
  let d = "M" + pts[0][0] + "," + pts[0][1];
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[Math.max(0, i - 1)];
    const p1 = pts[i];
    const p2 = pts[i + 1];
    const p3 = pts[Math.min(pts.length - 1, i + 2)];
    const c1x = p1[0] + (p2[0] - p0[0]) / 6;
    const c1y = p1[1] + (p2[1] - p0[1]) / 6;
    const c2x = p2[0] - (p3[0] - p1[0]) / 6;
    const c2y = p2[1] - (p3[1] - p1[1]) / 6;
    d += `C${c1x.toFixed(1)},${c1y.toFixed(1)} ${c2x.toFixed(1)},${c2y.toFixed(1)} ${p2[0].toFixed(1)},${p2[1].toFixed(1)}`;
  }
  return d;
}

function readVar(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

/* ---------------- 折线图 ---------------- */
export interface LineSeries {
  name: string;
  color: string;
  data: number[];
  area?: boolean;
}
export interface LineOpts {
  labels: string[];
  series: LineSeries[];
  height?: number;
  yFmt?: (v: number) => string;
}
/** lineChart 渲染折线图到容器。 */
export function lineChart(container: HTMLElement, opts: LineOpts) {
  container.innerHTML = "";
  const W = container.clientWidth || 600;
  const H = opts.height || 240;
  const pad = { l: 46, r: 14, t: 14, b: 26 };
  const iw = W - pad.l - pad.r;
  const ih = H - pad.t - pad.b;
  let maxV = 0;
  opts.series.forEach((s) => s.data.forEach((v) => (maxV = Math.max(maxV, v))));
  maxV = niceMax(maxV * 1.15);

  const svg = el("svg", { width: W, height: H, viewBox: `0 0 ${W} ${H}`, style: "display:block;overflow:visible" });
  const defs = el("defs", {});
  const gridColor = readVar("--chart-grid") || "rgba(148,163,216,.1)";
  const textColor = readVar("--text-3") || "#5C678F";

  /* 网格与 Y 轴 */
  const rows = 4;
  for (let g = 0; g <= rows; g++) {
    const gy = pad.t + ih - (ih / rows) * g;
    svg.appendChild(el("line", { x1: pad.l, y1: gy, x2: W - pad.r, y2: gy, stroke: gridColor, "stroke-width": 1 }));
    const val = (maxV / rows) * g;
    const txt = el("text", { x: pad.l - 8, y: gy + 4, "text-anchor": "end", "font-size": 10.5, fill: textColor });
    txt.textContent = (opts.yFmt || fmtAxis)(val);
    svg.appendChild(txt);
  }
  /* X 轴标签 */
  const stepX = iw / (opts.labels.length - 1 || 1);
  opts.labels.forEach((lb, i) => {
    const tx = pad.l + stepX * i;
    const t = el("text", { x: tx, y: H - 7, "text-anchor": "middle", "font-size": 10.5, fill: textColor });
    t.textContent = lb;
    svg.appendChild(t);
  });

  opts.series.forEach((s, si) => {
    const pts: Pt[] = s.data.map((v, i) => [pad.l + stepX * i, pad.t + ih - (v / maxV) * ih, v]);
    const gid = "lg" + si + Math.random().toString(36).slice(2, 7);
    if (s.area !== false) {
      const grad = el("linearGradient", { id: gid, x1: 0, y1: 0, x2: 0, y2: 1 });
      grad.appendChild(el("stop", { offset: "0%", "stop-color": s.color, "stop-opacity": 0.28 }));
      grad.appendChild(el("stop", { offset: "100%", "stop-color": s.color, "stop-opacity": 0 }));
      defs.appendChild(grad);
      const areaD = smoothPath(pts) + `L${pts[pts.length - 1][0]},${pad.t + ih}L${pts[0][0]},${pad.t + ih}Z`;
      const area = el("path", { d: areaD, fill: `url(#${gid})`, opacity: 0 });
      svg.appendChild(area);
      area.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 900, delay: 250, fill: "forwards" });
    }
    const path = el("path", { d: smoothPath(pts), fill: "none", stroke: s.color, "stroke-width": 2.4, "stroke-linecap": "round" }) as SVGPathElement;
    svg.appendChild(path);
    const len = path.getTotalLength ? path.getTotalLength() : 0;
    if (len) {
      path.style.strokeDasharray = String(len);
      path.style.strokeDashoffset = String(len);
      path.animate([{ strokeDashoffset: len }, { strokeDashoffset: 0 }], {
        duration: 1100,
        delay: si * 120,
        easing: "cubic-bezier(.4,0,.2,1)",
        fill: "forwards",
      });
    }
    pts.forEach((p) => {
      const dot = el("circle", {
        cx: p[0], cy: p[1], r: 3.2, fill: s.color, stroke: "var(--bg-surface)", "stroke-width": 2, opacity: 0,
      });
      svg.appendChild(dot);
      dot.animate(
        [
          { opacity: 0, transform: "scale(0)" },
          { opacity: 1, transform: "scale(1)" },
        ],
        { duration: 300, delay: 900 + si * 120, fill: "forwards" },
      );
    });
  });
  svg.insertBefore(defs, svg.firstChild);

  /* 悬浮十字 */
  const cross = el("line", {
    y1: pad.t, y2: pad.t + ih, stroke: readVar("--text-3") || "#888", "stroke-width": 1, "stroke-dasharray": "3 3", opacity: 0,
  });
  svg.appendChild(cross);
  const overlay = el("rect", { x: pad.l, y: pad.t, width: iw, height: ih, fill: "transparent" });
  svg.appendChild(overlay);
  overlay.addEventListener("mousemove", (e) => {
    const rect = svg.getBoundingClientRect();
    const mx = e.clientX - rect.left;
    let idx = Math.round((mx - pad.l) / stepX);
    idx = Math.max(0, Math.min(opts.labels.length - 1, idx));
    const cx = pad.l + stepX * idx;
    cross.setAttribute("x1", String(cx));
    cross.setAttribute("x2", String(cx));
    cross.setAttribute("opacity", "1");
    let rowsHtml = '<div class="ct-title">' + esc(opts.labels[idx]) + "</div>";
    opts.series.forEach((s) => {
      rowsHtml +=
        `<div class="ct-row"><span class="ct-dot" style="background:${s.color}"></span>` +
        esc(s.name) +
        `<span class="ct-val">${fmtNum(s.data[idx])}</span></div>`;
    });
    showTip(e.clientX, e.clientY, rowsHtml);
  });
  overlay.addEventListener("mouseleave", () => {
    cross.setAttribute("opacity", "0");
    hideTip();
  });

  container.appendChild(svg);
}

/* ---------------- 柱状图 ---------------- */
export interface BarOpts {
  labels: string[];
  data: number[];
  color?: string;
  height?: number;
  yFmt?: (v: number) => string;
}
/** barChart 渲染柱状图到容器。 */
export function barChart(container: HTMLElement, opts: BarOpts) {
  container.innerHTML = "";
  const W = container.clientWidth || 400;
  const H = opts.height || 220;
  const pad = { l: 40, r: 10, t: 12, b: 26 };
  const iw = W - pad.l - pad.r;
  const ih = H - pad.t - pad.b;
  const maxV = niceMax(Math.max(...opts.data, 0) * 1.15);
  const svg = el("svg", { width: W, height: H, viewBox: `0 0 ${W} ${H}`, style: "display:block" });
  const gridColor = readVar("--chart-grid") || "rgba(148,163,216,.1)";
  const textColor = readVar("--text-3") || "#5C678F";
  const color = opts.color || "#6366F1";

  const rows = 4;
  for (let g = 0; g <= rows; g++) {
    const gy = pad.t + ih - (ih / rows) * g;
    svg.appendChild(el("line", { x1: pad.l, y1: gy, x2: W - pad.r, y2: gy, stroke: gridColor, "stroke-width": 1 }));
    const tv = el("text", { x: pad.l - 8, y: gy + 4, "text-anchor": "end", "font-size": 10.5, fill: textColor });
    tv.textContent = (opts.yFmt || fmtAxis)((maxV / rows) * g);
    svg.appendChild(tv);
  }
  const defs = el("defs", {});
  const gid = "bg" + Math.random().toString(36).slice(2, 7);
  const grad = el("linearGradient", { id: gid, x1: 0, y1: 0, x2: 0, y2: 1 });
  grad.appendChild(el("stop", { offset: "0%", "stop-color": color, "stop-opacity": 1 }));
  grad.appendChild(el("stop", { offset: "100%", "stop-color": color, "stop-opacity": 0.45 }));
  defs.appendChild(grad);
  svg.appendChild(defs);

  const n = opts.data.length;
  const slot = iw / n;
  const bw = Math.min(26, slot * 0.52);
  opts.data.forEach((v, i) => {
    const bh = Math.max(2, (v / maxV) * ih);
    const bx = pad.l + slot * i + (slot - bw) / 2;
    const by = pad.t + ih - bh;
    const bar = el("rect", { x: bx, y: by, width: bw, height: bh, rx: Math.min(6, bw / 2.4), fill: `url(#${gid})` });
    bar.style.transformOrigin = `${bx + bw / 2}px ${pad.t + ih}px`;
    svg.appendChild(bar);
    bar.animate([{ transform: "scaleY(0)" }, { transform: "scaleY(1)" }], {
      duration: 600,
      delay: i * 55,
      easing: "cubic-bezier(.34,1.3,.44,1)",
      fill: "backwards",
    });
    bar.addEventListener("mousemove", (e) => {
      bar.setAttribute("opacity", "0.8");
      showTip(
        e.clientX,
        e.clientY,
        `<div class="ct-title">${esc(opts.labels[i])}</div><div class="ct-row"><span class="ct-dot" style="background:${color}"></span>数量<span class="ct-val">${fmtNum(v)}</span></div>`,
      );
    });
    bar.addEventListener("mouseleave", () => {
      bar.setAttribute("opacity", "1");
      hideTip();
    });
    const tx = el("text", { x: pad.l + slot * i + slot / 2, y: H - 7, "text-anchor": "middle", "font-size": 10.5, fill: textColor });
    tx.textContent = opts.labels[i];
    svg.appendChild(tx);
  });
  container.appendChild(svg);
}

/* ---------------- 环形图 ---------------- */
export interface DonutItem {
  name: string;
  value: number;
  color: string;
}
export interface DonutOpts {
  data: DonutItem[];
  size?: number;
  thickness?: number;
  centerTitle?: string;
  centerValue?: string;
}
/** donutChart 渲染环形图到容器。 */
export function donutChart(container: HTMLElement, opts: DonutOpts) {
  container.innerHTML = "";
  const size = opts.size || 168;
  const th = opts.thickness || 20;
  let total = 0;
  opts.data.forEach((d) => (total += d.value));
  const svg = el("svg", { width: size, height: size, viewBox: `0 0 ${size} ${size}`, style: "display:block;margin:0 auto" });
  const cx = size / 2;
  const cy = size / 2;
  const r = (size - th) / 2 - 2;
  const C = 2 * Math.PI * r;
  let acc = 0;
  opts.data.forEach((d, i) => {
    const frac = total > 0 ? d.value / total : 0;
    const seg = el("circle", {
      cx, cy, r, fill: "none",
      stroke: d.color, "stroke-width": th,
      "stroke-dasharray": `${Math.max(0.1, frac * C - 2.5)} ${C - frac * C + 2.5}`,
      "stroke-dashoffset": -acc * C,
      "stroke-linecap": "butt",
      transform: `rotate(-90 ${cx} ${cy})`,
      style: "transition:stroke-width .2s;cursor:pointer",
    });
    svg.appendChild(seg);
    const from = acc;
    seg.animate(
      [
        { "stroke-dasharray": `0 ${C}`, "stroke-dashoffset": -from * C },
        { "stroke-dasharray": `${Math.max(0.1, frac * C - 2.5)} ${C - frac * C + 2.5}`, "stroke-dashoffset": -from * C },
      ] as Keyframe[],
      { duration: 800, delay: i * 90, easing: "cubic-bezier(.4,0,.2,1)", fill: "backwards" },
    );
    seg.addEventListener("mousemove", (e) => {
      seg.setAttribute("stroke-width", String(th + 5));
      showTip(
        e.clientX,
        e.clientY,
        `<div class="ct-row"><span class="ct-dot" style="background:${d.color}"></span>${esc(d.name)}<span class="ct-val">${fmtNum(d.value)} · ${(frac * 100).toFixed(1)}%</span></div>`,
      );
    });
    seg.addEventListener("mouseleave", () => {
      seg.setAttribute("stroke-width", String(th));
      hideTip();
    });
    acc += frac;
  });
  const t1 = el("text", { x: cx, y: cy - 4, "text-anchor": "middle", "font-size": 20, "font-weight": 750 });
  t1.textContent = opts.centerValue || fmtNum(total);
  t1.setAttribute("fill", readVar("--text-1") || "#fff");
  const t2 = el("text", { x: cx, y: cy + 15, "text-anchor": "middle", "font-size": 10.5 });
  t2.textContent = opts.centerTitle || "";
  t2.setAttribute("fill", readVar("--text-3") || "#888");
  svg.appendChild(t1);
  svg.appendChild(t2);
  container.appendChild(svg);
}

/* ---------------- 迷你趋势线（统计卡底部） ---------------- */
/** sparkline 渲染迷你面积趋势线。 */
export function sparkline(container: HTMLElement, data: number[], color: string) {
  container.innerHTML = "";
  let W = container.clientWidth || 200;
  const H = container.clientHeight || 34;
  if (W < 30) W = 200;
  const max = Math.max(...data);
  const min = Math.min(...data);
  const rng = max - min || 1;
  const pts: Pt[] = data.map((v, i) => [(i / (data.length - 1)) * W, H - 3 - ((v - min) / rng) * (H - 6)]);
  const svg = el("svg", { width: W, height: H, preserveAspectRatio: "none", style: "display:block" });
  const d = smoothPath(pts);
  const defs = el("defs", {});
  const gid = "sp" + Math.random().toString(36).slice(2, 7);
  const grad = el("linearGradient", { id: gid, x1: 0, y1: 0, x2: 0, y2: 1 });
  grad.appendChild(el("stop", { offset: "0%", "stop-color": color, "stop-opacity": 0.3 }));
  grad.appendChild(el("stop", { offset: "100%", "stop-color": color, "stop-opacity": 0 }));
  defs.appendChild(grad);
  svg.appendChild(defs);
  svg.appendChild(el("path", { d: `${d}L${W},${H}L0,${H}Z`, fill: `url(#${gid})` }));
  svg.appendChild(el("path", { d, fill: "none", stroke: color, "stroke-width": 1.6 }));
  container.appendChild(svg);
}

/** Charts 聚合导出，便于组件内统一引用。 */
export const Charts = {
  line: lineChart,
  bar: barChart,
  donut: donutChart,
  spark: sparkline,
  hideTip,
};
