import { describe, it, expect, afterEach } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import BatteryPanel from '../../pages/BatteryPanel.jsx';

afterEach(cleanup);

function renderPanel(overrides = {}) {
  const view = {
    title: 'Battery · PiSugar 3', level: 'warn', pct: 19, cells: [true, true, false],
    history: [21, 20, 19], rows: [['Status', 'On battery', 'warn']], ...overrides,
  };
  return render(<BatteryPanel view={view} />);
}

describe('BatteryPanel', () => {
  it('shows the level, cell and history', () => {
    const { container } = renderPanel();
    expect(screen.getByText('Battery · PiSugar 3')).toBeTruthy();
    expect(container.querySelector('.big-num.warn').textContent).toBe('19%');
    expect(container.querySelectorAll('.batt-cell .on')).toHaveLength(2);
    expect(container.querySelectorAll('.spark > span')).toHaveLength(3);
    expect(screen.getByText('2m ago')).toBeTruthy();
    expect(screen.getByText('On battery').className).toContain('warn');
  });

  it('shows a dash and no history without data', () => {
    const { container } = renderPanel({ pct: null, level: '', history: [] });
    expect(container.querySelector('.big-num.muted').textContent).toBe('—');
    expect(container.querySelector('.spark')).toBeNull();
  });
});
