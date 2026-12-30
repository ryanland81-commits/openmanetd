// =============================================================================
// BatteryPanel.jsx — battery KPI panel of the dashboard
// =============================================================================

// view comes from batteryView().
export default function BatteryPanel({ view }) {
  const hasLevel = view.pct !== null;
  const hasHistory = view.history.length > 1;

  return (
    <div className="lat-panel dashboard-battery">
      <div className="panel-head"><h3>{view.title}</h3></div>
      <div className="dashboard-battery-top">
        <div className={`big-num ${hasLevel ? view.level : 'muted'}`}>
          {hasLevel ? view.pct : '—'}
          {hasLevel && <span className="unit">%</span>}
        </div>
        <div className={`batt-cell ${view.level}`} aria-hidden="true">
          <div className="body">
            {view.cells.map((on, i) => <span key={i} className={on ? 'on' : ''} />)}
          </div>
          <div className="nub" />
        </div>
      </div>
      {hasHistory && (
        <div aria-hidden="true">
          <div className={`spark short ${view.level}`}>
            {view.history.map((pct, i) => (
              <span key={i} style={{ height: `${Math.max(2, pct)}%` }} />
            ))}
          </div>
          <div className="dashboard-battery-caption">
            <span>{`${view.history.length - 1}m ago`}</span>
            <span>now</span>
          </div>
        </div>
      )}
      {view.rows.map(([label, value, cls]) => (
        <div className="kv" key={label}>
          <span className="k">{label}</span>
          <span className={`v ${cls}`}>{value}</span>
        </div>
      ))}
    </div>
  );
}
