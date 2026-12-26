import type { ScanningSession } from '@/lib/api';
import React, { createContext, useContext, useRef } from 'react';

export interface ValidationResultData {
  success: boolean;
  valid: boolean;
  offline?: boolean;
  already_validated: boolean;
  message: string;
  serial_number?: string;
  ticket_id?: string;
  event_name?: string;
  holder_name?: string;
  ticket_tier?: string;
  validated_at?: string;
  error?: string;
}

// Scoped to /scan and its two result pages. Leaving that flow, switching
// accounts or reloading discards both the session and the last visible result.
// Durable offline receipts are kept separately in IndexedDB.
interface ScanFlow {
  session: ScanningSession | null;
  result: ValidationResultData | null;
}

const ValidationResultContext = createContext<React.MutableRefObject<ScanFlow> | null>(null);

export function ValidationResultProvider({ children }: { children: React.ReactNode }) {
  const flow = useRef<ScanFlow>({ session: null, result: null });
  return <ValidationResultContext.Provider value={flow}>{children}</ValidationResultContext.Provider>;
}

export function useValidationResult() {
  const flow = useContext(ValidationResultContext);
  if (!flow) throw new Error('Scanner flow is unavailable');
  return flow;
}
