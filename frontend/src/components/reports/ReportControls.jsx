import {
  REPORT_DATE_PRESETS,
  formatStatusLabel,
  getReportStatusBadgeClass,
} from "../../utils/reports.js";

export function ReportKpiCard({ label, value, subtitle, tone = "default" }) {
  const toneClasses = {
    default: "border-slate-200 bg-white",
    emerald: "border-emerald-200/80 bg-emerald-50/30",
    indigo: "border-indigo-200/80 bg-indigo-50/30",
    amber: "border-amber-200/80 bg-amber-50/30",
    rose: "border-rose-200/80 bg-rose-50/30",
  };

  return (
    <div
      className={`rounded-xl border p-4 shadow-xs transition-colors ${
        toneClasses[tone] || toneClasses.default
      }`}
    >
      <p className="text-xs font-medium text-slate-500 uppercase tracking-wide">{label}</p>
      <p className="mt-1.5 text-xl font-bold text-[#141b2b] tabular-nums">{value}</p>
      {subtitle && <p className="mt-1 text-xs text-slate-500">{subtitle}</p>}
    </div>
  );
}

export function ReportStatusBadge({ status }) {
  return (
    <span
      className={`inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-medium border ${getReportStatusBadgeClass(
        status
      )}`}
    >
      {formatStatusLabel(status)}
    </span>
  );
}

export function ReportTabs({ tabs, activeTab, onChange }) {
  return (
    <div className="flex flex-wrap items-center gap-2 border-b border-slate-200 pb-3">
      {tabs.map((tab) => {
        const isActive = tab.id === activeTab;
        return (
          <button
            key={tab.id}
            type="button"
            onClick={() => onChange(tab.id)}
            className={`px-4 py-2 rounded-lg text-sm font-medium transition-colors cursor-pointer ${
              isActive
                ? "bg-[#00685f] text-white shadow-xs"
                : "bg-white text-slate-600 border border-slate-200 hover:bg-slate-50 hover:text-[#141b2b]"
            }`}
          >
            {tab.label}
          </button>
        );
      })}
    </div>
  );
}

export function ExportCsvButton({ exporting, disabled, onClick, label = "Export CSV" }) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={exporting || disabled}
      className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-[#00685f] hover:bg-[#00554d] text-white text-sm font-semibold shadow-xs transition-colors disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer"
    >
      <svg className="w-4 h-4" fill="none" stroke="currentColor" strokeWidth="2" viewBox="0 0 24 24">
        <path
          strokeLinecap="round"
          strokeLinejoin="round"
          d="M4 16v2a2 2 0 002 2h12a2 2 0 002-2v-2M7 10l5 5m0 0l5-5m-5 5V3"
        />
      </svg>
      {exporting ? "Exporting..." : label}
    </button>
  );
}

export function ReportFilterBar({
  filters,
  activePreset,
  onSelectPreset,
  onFilterChange,
  onReset,
  showDateRange = true,
  searchPlaceholder = "Search booking ref, event, customer...",
  selectControls = [],
  extraInputs = [],
}) {
  return (
    <div className="bg-white border border-slate-200 rounded-xl p-4 shadow-xs space-y-3">
      {showDateRange && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            {REPORT_DATE_PRESETS.map((preset) => {
              const selected = activePreset === preset.id;
              return (
                <button
                  key={preset.id}
                  type="button"
                  onClick={() => onSelectPreset(preset.id)}
                  className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors cursor-pointer ${
                    selected
                      ? "bg-[#141b2b] text-white"
                      : "bg-slate-100 text-slate-600 hover:bg-slate-200"
                  }`}
                >
                  {preset.label}
                </button>
              );
            })}
          </div>
          <button
            type="button"
            onClick={onReset}
            className="text-xs font-medium text-slate-500 hover:text-[#141b2b] underline cursor-pointer"
          >
            Reset Filters
          </button>
        </div>
      )}

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-6 gap-3">
        <div className="sm:col-span-2 lg:col-span-2">
          <label className="block text-[11px] font-medium text-slate-500 mb-1">Search</label>
          <input
            type="text"
            value={filters.search || ""}
            onChange={(e) => onFilterChange("search", e.target.value)}
            placeholder={searchPlaceholder}
            className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-[#141b2b] placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-[#00685f]/20 focus:border-[#00685f]"
          />
        </div>

        {showDateRange && (
          <>
            <div>
              <label className="block text-[11px] font-medium text-slate-500 mb-1">Start Date</label>
              <input
                type="date"
                value={filters.startDate || ""}
                onChange={(e) => onFilterChange("startDate", e.target.value, true)}
                className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-[#141b2b] focus:outline-none focus:ring-2 focus:ring-[#00685f]/20 focus:border-[#00685f]"
              />
            </div>
            <div>
              <label className="block text-[11px] font-medium text-slate-500 mb-1">End Date</label>
              <input
                type="date"
                value={filters.endDate || ""}
                onChange={(e) => onFilterChange("endDate", e.target.value, true)}
                className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-[#141b2b] focus:outline-none focus:ring-2 focus:ring-[#00685f]/20 focus:border-[#00685f]"
              />
            </div>
          </>
        )}

        {selectControls.map((ctrl) => (
          <div key={ctrl.key}>
            <label className="block text-[11px] font-medium text-slate-500 mb-1">
              {ctrl.label}
            </label>
            <select
              value={filters[ctrl.key] || ""}
              onChange={(e) => onFilterChange(ctrl.key, e.target.value)}
              className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-[#141b2b] focus:outline-none focus:ring-2 focus:ring-[#00685f]/20 focus:border-[#00685f]"
            >
              {ctrl.options.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>
        ))}

        {extraInputs.map((inputCtrl) => (
          <div key={inputCtrl.key}>
            <label className="block text-[11px] font-medium text-slate-500 mb-1">
              {inputCtrl.label}
            </label>
            <input
              type="text"
              value={filters[inputCtrl.key] || ""}
              onChange={(e) => onFilterChange(inputCtrl.key, e.target.value)}
              placeholder={inputCtrl.placeholder || ""}
              className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-[#141b2b] placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-[#00685f]/20 focus:border-[#00685f]"
            />
          </div>
        ))}
      </div>

      {!showDateRange && (
        <div className="flex justify-end">
          <button
            type="button"
            onClick={onReset}
            className="text-xs font-medium text-slate-500 hover:text-[#141b2b] underline cursor-pointer"
          >
            Reset Filters
          </button>
        </div>
      )}
    </div>
  );
}

export function ReportPagination({ page, limit, totalRecords, totalPages, onPageChange, onLimitChange }) {
  const safeTotalPages = Math.max(1, Number(totalPages) || 1);
  const safePage = Math.min(Math.max(1, Number(page) || 1), safeTotalPages);
  const startRecord = totalRecords > 0 ? (safePage - 1) * limit + 1 : 0;
  const endRecord = Math.min(safePage * limit, totalRecords);

  return (
    <div className="flex flex-col sm:flex-row items-center justify-between gap-3 px-4 py-3 border-t border-slate-200 bg-slate-50/70 rounded-b-xl">
      <div className="flex items-center gap-3 text-xs text-slate-600">
        <span>
          Showing <span className="font-semibold text-[#141b2b]">{startRecord}</span>–
          <span className="font-semibold text-[#141b2b]">{endRecord}</span> of{" "}
          <span className="font-semibold text-[#141b2b]">{totalRecords}</span> records
        </span>
        <select
          aria-label="Rows per page"
          value={limit}
          onChange={(e) => onLimitChange(Number(e.target.value))}
          className="rounded-md border border-slate-200 bg-white px-2 py-1 text-xs text-[#141b2b]"
        >
          {[10, 25, 50, 100].map((size) => (
            <option key={size} value={size}>
              {size} / page
            </option>
          ))}
        </select>
      </div>

      <div className="flex items-center gap-2">
        <button
          type="button"
          disabled={safePage <= 1}
          onClick={() => onPageChange(safePage - 1)}
          className="px-3 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
        >
          Previous
        </button>
        <span className="text-xs text-slate-600 tabular-nums px-1">
          Page {safePage} of {safeTotalPages}
        </span>
        <button
          type="button"
          disabled={safePage >= safeTotalPages}
          onClick={() => onPageChange(safePage + 1)}
          className="px-3 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
        >
          Next
        </button>
      </div>
    </div>
  );
}

export function ReportStateWrapper({ loading, error, isEmpty, onRetry, emptyMessage, children }) {
  if (loading) {
    return (
      <div className="bg-white border border-slate-200 rounded-xl p-10 text-center">
        <div className="inline-block w-6 h-6 border-2 border-[#00685f] border-t-transparent rounded-full animate-spin" />
        <p className="mt-3 text-sm text-slate-500">Loading report metrics...</p>
      </div>
    );
  }

  if (error) {
    return (
      <div className="bg-rose-50 border border-rose-200 rounded-xl p-6 text-center space-y-3">
        <p className="text-sm font-medium text-rose-800">{error}</p>
        {onRetry && (
          <button
            type="button"
            onClick={onRetry}
            className="px-4 py-1.5 rounded-lg bg-rose-600 hover:bg-rose-700 text-white text-xs font-semibold cursor-pointer"
          >
            Retry
          </button>
        )}
      </div>
    );
  }

  if (isEmpty) {
    return (
      <div className="bg-white border border-slate-200 rounded-xl p-10 text-center">
        <p className="text-sm font-medium text-[#141b2b]">No matching records</p>
        <p className="mt-1 text-xs text-slate-500">
          {emptyMessage || "Try widening your date range or clearing some filters."}
        </p>
      </div>
    );
  }

  return children;
}
