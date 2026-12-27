import 'fake-indexeddb/auto';
import { expect, it } from 'vitest';
import {
  acknowledgeSyncConflict, getOfflineReview, saveOfflineValidation, saveSyncConflict,
  type SyncConflict,
} from './offlineDB';

it('limits review and acknowledgement to the capturing operator on a shared device', async () => {
  const conflict: SyncConflict = {
    id: 'first', scanner_id: 'east', session_id: 's', event_id: 'event',
    local_result: 'valid', validated_at: 1, reconciled_at: 2,
    acknowledged: false, server_valid: false, server_already_validated: false,
    server_message: 'Revoked',
  };
  await saveSyncConflict(conflict);
  await saveSyncConflict({ ...conflict, id: 'legacy', scanner_id: undefined });
  await saveSyncConflict({ ...conflict, id: 'unassigned', scanner_id: undefined });
  await saveOfflineValidation({
    id: 'legacy', scanner_id: 'west', session_id: 's', event_id: 'event',
    result: 'valid', validated_at: 1, synced: true, message: 'Provisional',
  });

  const east = await getOfflineReview('east');
  expect(east.conflicts).toEqual([conflict]);
  expect(east.restricted).toBe(2);
  await expect(acknowledgeSyncConflict('first', 'west')).rejects.toThrow();
  await expect(acknowledgeSyncConflict('unassigned', 'east')).rejects.toThrow();
  expect((await getOfflineReview('west')).conflicts.map(c => c.id)).toEqual(['legacy']);
  await acknowledgeSyncConflict('legacy', 'west');
  await acknowledgeSyncConflict('first', 'east');
  expect(await getOfflineReview('east')).toEqual({ pending: 0, restricted: 1, conflicts: [] });
});
