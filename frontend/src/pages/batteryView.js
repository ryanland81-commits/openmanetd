// =============================================================================
// batteryView.js — pure helpers behind the dashboard's battery panel
// =============================================================================

import { BatteryState } from '../gen/openmanet/battery/v1/battery_pb.js';

const LOW_PCT = 20;
// Used when the automatic shutdown is off or its level is unknown.
const DEFAULT_CRITICAL_PCT = 10;
// Several missed polls. An old level must not pass for a live one.
const STALE_MS = 30_000;
const CELLS = 10;

const STATE_LABELS = {
  [BatteryState.CHARGING]: 'Charging',
  [BatteryState.DISCHARGING]: 'On battery',
  [BatteryState.FULL]: 'Full',
  [BatteryState.IDLE]: 'Steady',
};

export function formatTimeLeft(seconds) {
  if (seconds == null || !Number.isFinite(seconds) || seconds < 0) return '—';
  const totalMin = Math.floor(seconds / 60);
  if (totalMin < 1) return 'under 1m';
  const h = Math.floor(totalMin / 60);
  const m = totalMin % 60;
  return h > 0 ? `about ${h}h ${m}m` : `about ${m}m`;
}

function noData(sensor, rows) {
  return {
    title: sensor ? `Battery · ${sensor}` : 'Battery',
    level: '',
    pct: null,
    cells: Array(CELLS).fill(false),
    history: [],
    chip: null,
    alert: null,
    rows,
  };
}

function levelFor(pct, onPower, counting, criticalPct) {
  if (counting) return 'crit';
  if (onPower) return 'ok';
  if (pct <= criticalPct) return 'crit';
  return pct <= Math.max(LOW_PCT, criticalPct) ? 'warn' : 'ok';
}

function alertFor(level, counting) {
  if (counting) return 'shutdown';
  if (level === 'crit') return 'critical';
  return level === 'warn' ? 'low' : null;
}

// batteryView turns a useBatteryStatus snapshot into what the panel shows, or
// null when this node has no battery monitor. A row is [label, value, class].
export function batteryView(snapshot, nowMs) {
  const status = snapshot?.status;
  const details = snapshot?.details;
  if (!status) return null;
  if (!status.available && !details?.supported) return null;

  const ageMs = nowMs - snapshot.receivedAtMs;
  if (ageMs > STALE_MS) {
    return noData(status.sensor, [['Status', 'No answer from node', 'warn']]);
  }

  if (!status.available) {
    return status.sensor
      ? noData(status.sensor, [['Status', 'Cannot read battery', 'warn'], ['Check', 'Pins and wiring']])
      : noData('', [['Status', 'No battery data', ''], ['Check', 'PiSugar pins or sensor wiring']]);
  }

  const pct = Math.round(status.percentage);
  const shutdownPct = details?.shutdownPercent ?? null;
  const counting = details?.shutdownInSeconds != null;
  const charging = status.state === BatteryState.CHARGING;
  const onPower = charging || status.state === BatteryState.FULL || details?.externalPower === true;
  const level = levelFor(pct, onPower, counting, shutdownPct || DEFAULT_CRITICAL_PCT);

  const rows = [['Status', counting ? 'Shutting down safely' : STATE_LABELS[status.state] ?? 'Unknown', level]];
  if (counting) {
    const left = Math.max(0, Math.ceil(details.shutdownInSeconds - Math.max(0, ageMs) / 1000));
    rows.push(['Powering off in', `${left}s`, 'crit']);
  } else if (details?.externalPower === true) {
    rows.push(['Power input', 'Connected', '']);
  } else if (status.state === BatteryState.DISCHARGING) {
    rows.push(['Time left', formatTimeLeft(details?.timeLeftSeconds), '']);
  }
  rows.push(['Voltage', `${status.voltageV.toFixed(2)} V`, '']);
  if (details?.boardTempC != null) rows.push(['Board temp', `${Math.round(details.boardTempC)} °C`, '']);
  if (shutdownPct != null) rows.push(['Shutdown at', shutdownPct > 0 ? `${shutdownPct}%` : 'Off', '']);

  const lit = Math.round(pct / CELLS);
  return {
    title: `Battery · ${status.sensor}`,
    level,
    pct,
    cells: Array.from({ length: CELLS }, (_, i) => i < lit),
    history: status.history.map((s) => s.percentage),
    chip: `BATT ${pct}%${charging ? ' · CHARGING' : ''}`,
    alert: alertFor(level, counting),
    rows,
  };
}

// The texts hold no live numbers: ACK ALL matches alerts by text, so a
// changing number would bring an acknowledged alert back.
const ALERTS = {
  low: { level: 'warn', text: `BATTERY LOW · ${LOW_PCT}% OR LESS` },
  critical: { level: 'crit', text: 'BATTERY CRITICAL · CHARGE NOW' },
  shutdown: { level: 'crit', text: 'BATTERY CRITICAL · POWERING OFF' },
};

export function batteryAlert(kind) {
  return ALERTS[kind] ?? null;
}
