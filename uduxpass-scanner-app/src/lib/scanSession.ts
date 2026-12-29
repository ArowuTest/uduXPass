import { scannerApi, type ScanningSession } from './api';
import { checkOfflineSession } from './offlineValidation';
import { isOnline } from './registerServiceWorker';

// Only a session already observed online in this uninterrupted scan flow can
// continue offline. A network error or an online denial never enables fallback.
export async function loadScanSession(
  scannerId: string,
  previous: ScanningSession | null,
): Promise<ScanningSession | null> {
  const online = isOnline();
  const session = online ? await scannerApi.getCurrentSession() : previous;
  if (!session?.is_active || session.end_time || session.scanner_id !== scannerId) return null;
  if (!online) {
    const check = await checkOfflineSession(scannerId, session.id, session.event_id);
    if ('error' in check) return null;
  }
  return session;
}
