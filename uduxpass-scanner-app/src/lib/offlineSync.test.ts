import { expect, it, vi } from 'vitest';
import { syncOfflineQueue } from './offlineSync';

const { submit, remove, audit } = vi.hoisted(() => ({
  submit: vi.fn(), remove: vi.fn(), audit: vi.fn(),
}));

vi.mock('./api', () => ({ scannerApi: { syncOfflineBatch: submit } }));
vi.mock('./manifestApi', () => ({}));
vi.mock('./registerServiceWorker', () => ({ isOnline: () => true }));
vi.mock('./deviceIdentity', () => ({
  getLocalDevice: async () => ({ status: 'ACTIVE', deviceId: 'device' }),
  deviceProofHeaders: async () => ({}),
  reconcileDeviceSubject: () => 'subject',
}));
vi.mock('./offlineDB', () => ({
  getSyncQueue: async () => ['invalid', 'already_validated', 'valid', 'missing'].map(id => ({
    id, ticket_code: id, event_id: 'event', session_id: 'session',
    scanner_id: 'operator', device_id: 'device', manifest_session_id: 'session',
    manifest_id: 'manifest', lease_id: 'lease', lease_token: 'fixture', validated_at: 100,
  })),
  getOfflineValidation: async (id: string) => id === 'missing' ? null : { id, result: id },
  markValidationReconciled: vi.fn(),
  saveOfflineValidation: audit,
  removeFromSyncQueue: remove,
}));

it('preserves old refusals as audit only and retains unclassified receipts for review', async () => {
  submit.mockResolvedValue([{ client_validation_id: 'valid', valid: true }]);
  expect(await syncOfflineQueue()).toEqual({ synced: 1, failed: 1, conflicts: 0 });
  expect(submit).toHaveBeenCalledTimes(1);
  expect(submit.mock.calls[0][1]).toEqual([expect.objectContaining({ client_validation_id: 'valid' })]);
  for (const id of ['invalid', 'already_validated']) {
    expect(audit).toHaveBeenCalledWith({ id, result: id, synced: true });
    expect(remove).toHaveBeenCalledWith(id);
  }
  expect(remove).not.toHaveBeenCalledWith('missing');
});
