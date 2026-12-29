import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import axios from 'axios';
import api, { scannerApi } from './api';

const values = new Map<string, string>();
const store = {
  getItem(key: string): string | null { return values.get(key) ?? null; },
  setItem(key: string, value: string): void { values.set(key, value); },
  removeItem(key: string): void { values.delete(key); },
  clear(): void { values.clear(); },
};

beforeEach(() => {
  values.clear();
  vi.stubGlobal('sessionStorage', store);
  store.setItem('scanner_token', 'synthetic-scanner-token');
  store.setItem('scanner_refresh_token', 'synthetic-refresh-token');
  store.setItem('scanner_user', JSON.stringify({ id: '11111111-1111-4111-8111-111111111111' }));
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('Scanner logout revocation authority', () => {
  it('calls the server before clearing browser credentials', async () => {
    const revoke = vi.spyOn(api, 'post').mockImplementation(async (path) => {
      expect(path).toBe('/v1/scanner/logout');
      expect(store.getItem('scanner_token')).toBe('synthetic-scanner-token');
      return { data: { success: true } };
    });
    await expect(scannerApi.logout()).resolves.toEqual({ serverRevoked: true });
    expect(revoke).toHaveBeenCalledTimes(1);
    expect(store.getItem('scanner_token')).toBeNull();
    expect(store.getItem('scanner_refresh_token')).toBeNull();
    expect(store.getItem('scanner_user')).toBeNull();
  });

  it('fails closed to an unconfirmed local-only logout if revocation fails', async () => {
    vi.spyOn(api, 'post').mockRejectedValue(new Error('network unavailable'));
    await expect(scannerApi.logout()).resolves.toEqual({ serverRevoked: false });
    expect(values.size).toBe(0);
  });

  it('never claims an unconfirmed server response revoked authority', async () => {
    vi.spyOn(api, 'post').mockResolvedValue({ data: { success: false } });
    await expect(scannerApi.logout()).resolves.toEqual({ serverRevoked: false });
    expect(values.size).toBe(0);
  });
});

describe('Scanner sign-in recovery', () => {
  it.each(['/v1/scanner/auth/login', '/v1/scanner/validate/batch'])(
    'does not refresh or reload the login page after an unauthenticated 401 from %s',
    async (url) => {
      if (!url.endsWith('/login')) values.clear();
      const refresh = vi.spyOn(axios, 'post').mockRejectedValue(new Error('unexpected refresh'));
      const location = { href: '/login?stable' };
      vi.stubGlobal('window', { location });
      const response = { status: 401 };
      await expect(api.post(url, {}, {
        adapter: async (config) => { throw { config, response }; },
      })).rejects.toMatchObject({ response });
      expect(refresh).not.toHaveBeenCalled();
      expect(location.href).toBe('/login?stable');
    },
  );
});
