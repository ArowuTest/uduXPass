import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ScanningSession } from './api';
import { loadScanSession } from './scanSession';

const { online, current, authority } = vi.hoisted(() => ({
  online: vi.fn(), current: vi.fn(), authority: vi.fn(),
}));

vi.mock('./api', () => ({ scannerApi: { getCurrentSession: current } }));
vi.mock('./registerServiceWorker', () => ({ isOnline: online }));
vi.mock('./offlineValidation', () => ({ checkOfflineSession: authority }));

const session: ScanningSession = {
  id: 'session', scanner_id: 'operator', event_id: 'event', is_active: true,
  start_time: '2026-12-26T00:00:00Z', end_time: null, status: 'active',
  scans_count: 0, valid_scans: 0, invalid_scans: 0, total_revenue: 0,
};

describe('scan session continuity', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    online.mockReturnValue(false);
  });

  it('rechecks offline authority on each return without contacting the API', async () => {
    authority.mockResolvedValueOnce({ identity: {}, authority: {} })
      .mockResolvedValueOnce({ error: 'expired' });
    await expect(loadScanSession('operator', session)).resolves.toBe(session);
    await expect(loadScanSession('operator', session)).resolves.toBeNull();
    expect(authority).toHaveBeenCalledTimes(2);
    expect(authority).toHaveBeenCalledWith('operator', 'session', 'event');
    expect(current).not.toHaveBeenCalled();
  });

  it.each([
    null, { ...session, scanner_id: 'other' }, { ...session, is_active: false },
    { ...session, end_time: '2026-12-26T01:00:00Z' },
  ])('refuses missing, mismatched and closed sessions offline (%#)', async previous => {
    await expect(loadScanSession('operator', previous)).resolves.toBeNull();
    expect(authority).not.toHaveBeenCalled();
    expect(current).not.toHaveBeenCalled();
  });

  it('uses the server session on reconnect and respects its revocation', async () => {
    online.mockReturnValue(true);
    const fresh = { ...session, id: 'new' };
    current.mockResolvedValueOnce(fresh).mockResolvedValueOnce(null);
    await expect(loadScanSession('operator', session)).resolves.toBe(fresh);
    await expect(loadScanSession('operator', fresh)).resolves.toBeNull();
    expect(authority).not.toHaveBeenCalled();
  });

  it('does not fall back to a previous session after an API error', async () => {
    online.mockReturnValue(true);
    current.mockRejectedValue(new Error('session unavailable'));
    await expect(loadScanSession('operator', session)).rejects.toThrow('session unavailable');
    expect(authority).not.toHaveBeenCalled();
  });
});
