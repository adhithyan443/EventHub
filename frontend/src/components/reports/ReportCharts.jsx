import { toNumber } from "../../utils/reports.js";

/**
 * Renders proportional horizontal metric bars without external chart dependencies.
 */
export function HorizontalMetricBars({
  title,
  subtitle,
  items = [],
  valueFormatter = (v) => String(v),
  barColorClass = "bg-[#00685f]",
}) {
  const maxVal = items.reduce((acc, item) => Math.max(acc, Math.abs(toNumber(item.value))), 0);

  return (
    <div className="bg-white border border-slate-200 rounded-xl p-5 shadow-xs">
      <div className="mb-4">
        <h3 className="text-sm font-semibold text-[#141b2b]">{title}</h3>
        {subtitle && <p className="text-xs text-slate-500 mt-0.5">{subtitle}</p>}
      </div>

      {items.length === 0 ? (
        <div className="py-8 text-center text-xs text-slate-500">
          No breakdown data for the selected filters.
        </div>
      ) : (
        <div className="space-y-3">
          {items.map((item) => {
            const numericVal = Math.max(0, toNumber(item.value));
            const pct = maxVal > 0 ? Math.min(100, Math.round((numericVal / maxVal) * 100)) : 0;
            return (
              <div key={item.label} className="space-y-1">
                <div className="flex items-center justify-between text-xs gap-3">
                  <span className="font-medium text-slate-700 truncate" title={item.label}>
                    {item.label}
                  </span>
                  <span className="font-semibold text-[#141b2b] tabular-nums shrink-0">
                    {valueFormatter(item.value)}
                    {item.meta ? (
                      <span className="text-slate-400 font-normal ml-1.5">{item.meta}</span>
                    ) : null}
                  </span>
                </div>
                <div className="h-2 w-full rounded-full bg-slate-100 overflow-hidden">
                  <div
                    className={`h-full rounded-full transition-all duration-300 ${
                      item.colorClass || barColorClass
                    }`}
                    style={{ width: `${Math.max(pct, numericVal > 0 ? 3 : 0)}%` }}
                  />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

/**
 * Renders a stacked distribution bar + clean legend tiles using SVG segments.
 */
export function StatusDistributionChart({ title, subtitle, segments = [] }) {
  const cleanSegments = segments
    .map((seg) => ({
      ...seg,
      count: Math.max(0, toNumber(seg.count)),
    }))
    .filter((seg) => seg.count > 0 || seg.alwaysShow);

  const total = cleanSegments.reduce((sum, seg) => sum + seg.count, 0);

  return (
    <div className="bg-white border border-slate-200 rounded-xl p-5 shadow-xs">
      <div className="flex items-start justify-between gap-2 mb-4">
        <div>
          <h3 className="text-sm font-semibold text-[#141b2b]">{title}</h3>
          {subtitle && <p className="text-xs text-slate-500 mt-0.5">{subtitle}</p>}
        </div>
        <span className="text-xs font-semibold text-slate-500 tabular-nums">
          Total: {total}
        </span>
      </div>

      {total === 0 ? (
        <div className="py-8 text-center text-xs text-slate-500">
          No records match the current filters.
        </div>
      ) : (
        <div className="space-y-4">
          <svg
            viewBox="0 0 100 6"
            preserveAspectRatio="none"
            className="w-full h-3 rounded-full overflow-hidden bg-slate-100"
            role="img"
            aria-label={title}
          >
            {(() => {
              let offset = 0;
              return cleanSegments.map((seg) => {
                const width = (seg.count / total) * 100;
                const x = offset;
                offset += width;
                return (
                  <rect
                    key={seg.label}
                    x={x}
                    y="0"
                    width={width}
                    height="6"
                    fill={seg.hex || "#00685f"}
                  />
                );
              });
            })()}
          </svg>

          <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
            {cleanSegments.map((seg) => {
              const pct = total > 0 ? ((seg.count / total) * 100).toFixed(1) : "0.0";
              return (
                <div
                  key={seg.label}
                  className="flex items-center justify-between gap-2 rounded-lg border border-slate-100 bg-slate-50/70 px-3 py-2"
                >
                  <div className="flex items-center gap-2 min-w-0">
                    <span
                      className="w-2.5 h-2.5 rounded-full shrink-0"
                      style={{ backgroundColor: seg.hex || "#00685f" }}
                    />
                    <span className="text-xs text-slate-600 truncate">{seg.label}</span>
                  </div>
                  <span className="text-xs font-semibold text-[#141b2b] tabular-nums shrink-0">
                    {seg.count} <span className="text-slate-400 font-normal">({pct}%)</span>
                  </span>
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
