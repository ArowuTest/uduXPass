import 'fake-indexeddb/auto';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { syncOfflineQueue } from './offlineSync';
import {
  clearOfflineData, getOfflineValidation, getSyncQueue, getSyncConflicts,
  saveOfflineValidation, settleReceipt, type SyncQueueItem,
} from './offlineDB';

const { submit, identity, proof } = vi.hoisted(() => ({
  submit: vi.fn(), identity: vi.fn(), proof: vi.fn(),
}));

vi.mock('./api', () => ({ scannerApi: { syncOfflineBatch: submit } }));
vi.mock('./manifestApi', () => ({}));
vi.mock('./registerServiceWorker', () => ({ isOnline: () => true }));
vi.mock('./deviceIdentity', () => ({
  getLocalDevice: async () => ({ status: 'ACTIVE', deviceId: 'device' }),
  currentScannerId: identity,
  deviceProofHeaders: proof,
  reconcileDeviceSubject: () => 'subject',
}));

const accepted = {
  client_validation_id: 'valid', result: 'ACCEPTED', valid: true, already_validated: false, message: 'Accepted',
};
const rejected = { ...accepted, result: 'STALE_EPOCH', valid: false, message: 'Stale' };

function receipt(id: string): SyncQueueItem {
  return {
    id, ticket_code: id, event_id: 'event', session_id: 'session', scanner_id: 'operator',
    device_id: 'device', manifest_session_id: 'session', manifest_id: 'manifest', lease_id: 'lease',
    lease_token: 'fixture', validated_at: 100, retry_count: 0, created_at: 100,
  };
}

async function seed(...items: SyncQueueItem[]) {
  await new Promise<void>((resolve, reject) => {
    const request = indexedDB.open('uduxpass-scanner-offline');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const tx = db.transaction('sync_queue', 'readwrite');
      tx.oncomplete = () => { db.close(); resolve(); };
      tx.onabort = () => reject(tx.error);
      for (const item of items) tx.objectStore('sync_queue').put(item);
    };
  });
}

beforeEach(async () => {
  vi.clearAllMocks();
  identity.mockReturnValue('operator');
  proof.mockResolvedValue({});
  submit.mockResolvedValue([accepted]);
  vi.stubGlobal('sessionStorage', { getItem: () => 'test-session' });
  await clearOfflineData();
  for (const result of ['valid', 'invalid', 'already_validated'] as const) {
    await saveOfflineValidation({
      id: result, event_id: 'event', session_id: 'session', validated_at: 100,
      result, message: 'Local', synced: false,
    });
  }
  await seed(receipt('valid'));
});

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('preserves old refusals as audit only and retains unclassified receipts for review', async () => {
  await seed(receipt('invalid'), receipt('already_validated'), receipt('missing'));
  expect(await syncOfflineQueue()).toEqual({ synced: 1, failed: 1, conflicts: 0 });
  expect(submit).toHaveBeenCalledTimes(1);
  expect(submit.mock.calls[0][1]).toEqual([expect.objectContaining({ client_validation_id: 'valid' })]);
  for (const id of ['invalid', 'already_validated', 'valid']) {
    expect(await getOfflineValidation(id)).toMatchObject({ result: id, synced: true });
  }
  expect(await getSyncQueue()).toEqual([receipt('missing')]);
});

it.each([null, 'another-operator'])('leaves receipts untouched for identity %s', async (id) => {
  identity.mockReturnValue(id);
  await syncOfflineQueue();
  expect(submit).not.toHaveBeenCalled();
  expect(await getSyncQueue()).toEqual([receipt('valid')]);
  expect(proof).not.toHaveBeenCalled();
});

it('does not attempt a batch with a saved profile but no session token', async () => {
  vi.stubGlobal('sessionStorage', { getItem: () => null });
  await syncOfflineQueue();
  expect(submit).not.toHaveBeenCalled();
  expect(await getSyncQueue()).toEqual([receipt('valid')]);
});

it('stops when the account changes while a device proof is in progress', async () => {
  proof.mockImplementationOnce(async () => { identity.mockReturnValue('another-operator'); return {}; });
  await syncOfflineQueue();
  expect(proof).toHaveBeenCalledOnce();
  expect(submit).not.toHaveBeenCalled();
  expect(await getSyncQueue()).toEqual([receipt('valid')]);
});

it('retains legacy orphans and records attributable legacy admissions for manual review', async () => {
  const missing = { ...receipt('missing'), lease_token: '' };
  await seed(missing, { ...receipt('valid'), lease_token: '' });
  await syncOfflineQueue();
  expect(submit).not.toHaveBeenCalled();
  expect(await getSyncQueue()).toEqual([missing]);
  expect(await getSyncConflicts()).toMatchObject([{ id: 'valid', scanner_id: 'operator' }]);
});

it.each([
  [rejected, accepted], [accepted, rejected], [], [{ ...accepted, valid: false }],
  [{ ...rejected, result: 'PENDING' }], [{ ...rejected, result: 'UNAVAILABLE' }],
  [{ ...rejected, result: 'UNKNOWN' }], [{ ...accepted, already_validated: true }],
  [{ ...accepted, client_validation_id: 'unrelated' }],
].map(replies => ({ replies })))('keeps ambiguous or transient replies pending %#', async ({ replies }) => {
  submit.mockResolvedValueOnce(replies);
  expect(await syncOfflineQueue()).toEqual({ synced: 0, conflicts: 0, failed: 1 });
  expect(await getSyncQueue()).toEqual([receipt('valid')]);
  expect(await getSyncConflicts()).toEqual([]);
  expect((await getOfflineValidation('valid'))?.synced).toBe(false);
  expect((await syncOfflineQueue()).synced).toBe(1);
});

it('rejects mismatched local evidence before submission', async () => {
  await seed({ ...receipt('valid'), event_id: 'other' });
  await syncOfflineQueue();
  expect(submit).not.toHaveBeenCalled();
  expect(await getSyncQueue()).toHaveLength(1);
});

it('serializes two tabs settling the same conflict', async () => {
  const settle = () => settleReceipt(receipt('valid'), { result: 'valid', server: rejected });
  expect((await Promise.all([settle(), settle()])).sort()).toEqual([false, true]);
  expect(await getSyncQueue()).toEqual([]);
  expect(await getSyncConflicts()).toHaveLength(1);
});

it('rolls back the audit and conflict if dequeue aborts, then retries', async () => {
  submit.mockResolvedValue([rejected]);
  vi.spyOn(IDBObjectStore.prototype, 'delete').mockImplementationOnce(function (this: IDBObjectStore) {
    this.transaction.abort();
    return {} as IDBRequest<undefined>;
  });
  expect((await syncOfflineQueue()).failed).toBe(1);
  expect(await getSyncQueue()).toEqual([receipt('valid')]);
  expect(await getSyncConflicts()).toEqual([]);
  expect((await getOfflineValidation('valid'))?.synced).toBe(false);
  expect(await syncOfflineQueue()).toEqual({ synced: 1, failed: 0, conflicts: 1 });
  expect(await getSyncQueue()).toEqual([]);
  expect(await getSyncConflicts()).toMatchObject([{ id: 'valid', server_message: 'Stale' }]);
});

it('replays the same receipt after a lost response and records prior admission', async () => {
  submit.mockRejectedValueOnce(new Error('connection dropped')).mockResolvedValueOnce([
    { ...rejected, result: 'ALREADY_ADMITTED', already_validated: true, message: 'Duplicate' },
  ]);
  expect((await syncOfflineQueue()).failed).toBe(1);
  expect(await getSyncQueue()).toEqual([receipt('valid')]);
  expect(await syncOfflineQueue()).toEqual({ synced: 1, failed: 0, conflicts: 1 });
  expect(submit.mock.calls[1][1]).toEqual(submit.mock.calls[0][1]);
  expect(await getSyncConflicts()).toMatchObject([{ server_already_validated: true }]);
});

it('does not apply a delayed response to a changed receipt', async () => {
  const changed = { ...receipt('valid'), ticket_code: 'replacement' };
  submit.mockImplementationOnce(async () => {
    await seed(changed);
    return [accepted];
  });
  expect((await syncOfflineQueue()).failed).toBe(1);
  expect(await getSyncQueue()).toEqual([changed]);
  expect((await getOfflineValidation('valid'))?.synced).toBe(false);
});

it('retains revoked-device evidence without submitting under a replacement device', async () => {
  const old = { ...receipt('valid'), device_id: 'retired' };
  await seed(old);
  expect((await syncOfflineQueue()).failed).toBe(1);
  expect(submit).not.toHaveBeenCalled();
  expect(proof).not.toHaveBeenCalled();
  expect(await getSyncQueue()).toEqual([old]);
});
