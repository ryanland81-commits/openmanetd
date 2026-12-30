import { describe, it, expect } from 'vitest';
import { batteryAlert, batteryView, formatTimeLeft } from '../../pages/batteryView.js';
import { classifyAlerts } from '../../pages/dashboardAlerts.js';

const NOW = 1_000_000;
const CHARGING = 1;
const DISCHARGING = 2;
const IDLE = 4;

function snapshot(status = {}, details = {}, ageMs = 0) {
  return {
    receivedAtMs: NOW - ageMs,
    status: {
      available: true, sensor: 'PiSugar 3', voltageV: 3.89, percentage: 68,
      state: DISCHARGING, history: [{ percentage: 70 }, { percentage: 68 }], ...status,
    },
    details: details && {
      supported: true, shutdownPercent: 10, boardTempC: 38, externalPower: false,
      timeLeftSeconds: 7800, shutdownInSeconds: null, ...details,
    },
  };
}

const row = (view, label) => view.rows.find(([k]) => k === label)?.[1];

describe('BatteryView', () => {
  it('is null without a battery monitor', () => {
    expect(batteryView(null, NOW)).toBeNull();
    expect(batteryView(snapshot({ available: false }, { supported: false }), NOW)).toBeNull();
    expect(batteryView(snapshot({ available: false }, null), NOW)).toBeNull();
  });

  it('shows a battery that discharges', () => {
    const view = batteryView(snapshot(), NOW);
    expect(view).toMatchObject({
      title: 'Battery · PiSugar 3', level: 'ok', pct: 68, chip: 'BATT 68%', alert: null, history: [70, 68],
    });
    expect(view.cells.filter(Boolean)).toHaveLength(7);
    expect(row(view, 'Status')).toBe('On battery');
    expect(row(view, 'Time left')).toBe('about 2h 10m');
    expect(row(view, 'Voltage')).toBe('3.89 V');
    expect(row(view, 'Board temp')).toBe('38 °C');
    expect(row(view, 'Shutdown at')).toBe('10%');
  });

  it('leaves out what a bare fuel gauge cannot tell', () => {
    const view = batteryView(
      snapshot({ sensor: 'MAX17048', state: IDLE }, { boardTempC: null, externalPower: null }), NOW);
    expect(row(view, 'Status')).toBe('Steady');
    expect(row(view, 'Board temp')).toBeUndefined();
    expect(row(view, 'Power input')).toBeUndefined();
  });

  it('still shows the level when the details are missing', () => {
    const view = batteryView(snapshot({}, null), NOW);
    expect(view.pct).toBe(68);
    expect(row(view, 'Shutdown at')).toBeUndefined();
  });

  it.each([
    [21, {}, 'ok', null],
    [20, {}, 'warn', 'low'],
    [10, {}, 'crit', 'critical'],
    [5, { externalPower: true }, 'ok', null],
    [10, { shutdownInSeconds: 30 }, 'crit', 'shutdown'],
    [9, { shutdownPercent: 0 }, 'crit', 'critical'],
  ])('rates %i%% with %o as %s', (percentage, details, level, alert) => {
    expect(batteryView(snapshot({ percentage }, details), NOW)).toMatchObject({ level, alert });
  });

  it('marks charging in the chip', () => {
    const view = batteryView(snapshot({ state: CHARGING, percentage: 82 }, { externalPower: true }), NOW);
    expect(view.chip).toBe('BATT 82% · CHARGING');
    expect(row(view, 'Power input')).toBe('Connected');
  });

  it('counts down between polls and stops at zero', () => {
    expect(row(batteryView(snapshot({}, { shutdownInSeconds: 28 }, 3000), NOW), 'Powering off in')).toBe('25s');
    expect(row(batteryView(snapshot({}, { shutdownInSeconds: 2 }, 9000), NOW), 'Powering off in')).toBe('0s');
  });

  it('never passes an old level for a live one', () => {
    const view = batteryView(snapshot({}, {}, 31_000), NOW);
    expect(view).toMatchObject({ pct: null, chip: null, alert: null });
    expect(row(view, 'Status')).toBe('No answer from node');
  });

  it('tells missing hardware from a failed reading', () => {
    expect(row(batteryView(snapshot({ available: false, sensor: '' }), NOW), 'Status')).toBe('No battery data');
    expect(row(batteryView(snapshot({ available: false }), NOW), 'Status')).toBe('Cannot read battery');
  });
});

describe('BatteryAlerts', () => {
  it('formats the time left', () => {
    expect(formatTimeLeft(null)).toBe('—');
    expect(formatTimeLeft(30)).toBe('under 1m');
    expect(formatTimeLeft(1500)).toBe('about 25m');
    expect(formatTimeLeft(7800)).toBe('about 2h 10m');
  });

  it('puts the battery first so the cap cannot drop it', () => {
    const lostPeers = Array.from({ length: 9 }, (_, i) => ({ name: `P${i}` }));
    const out = classifyAlerts({ mesh: null, lostPeers, battery: batteryAlert('shutdown') });
    expect(out).toHaveLength(6);
    expect(out[0]).toEqual({ level: 'crit', text: 'BATTERY CRITICAL · POWERING OFF' });
    expect(batteryAlert(null)).toBeNull();
  });
});
