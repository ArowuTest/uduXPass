import React, { createContext, useContext, useState } from 'react';

export interface ValidationResultData {
  success: boolean;
  valid: boolean;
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

const SESSION_KEY = 'uduxpass_scan_result';

/** Write result to sessionStorage synchronously — readable by any component on next mount */
export function writeValidationResult(data: ValidationResultData | null): void {
  if (data) {
    sessionStorage.setItem(SESSION_KEY, JSON.stringify(data));
  } else {
    sessionStorage.removeItem(SESSION_KEY);
  }
}

/** Read result from sessionStorage synchronously */
export function readValidationResult(): ValidationResultData | null {
  try {
    const raw = sessionStorage.getItem(SESSION_KEY);
    return raw ? (JSON.parse(raw) as ValidationResultData) : null;
  } catch {
    return null;
  }
}

interface ValidationResultContextType {
  result: ValidationResultData | null;
  setResult: (result: ValidationResultData | null) => void;
  clearResult: () => void;
}

const ValidationResultContext = createContext<ValidationResultContextType>({
  result: null,
  setResult: () => {},
  clearResult: () => {},
});

export function ValidationResultProvider({ children }: { children: React.ReactNode }) {
  const [result, setResultState] = useState<ValidationResultData | null>(null);

  const setResult = (data: ValidationResultData | null) => {
    writeValidationResult(data);
    setResultState(data);
  };

  const clearResult = () => {
    writeValidationResult(null);
    setResultState(null);
  };

  return (
    <ValidationResultContext.Provider value={{ result, setResult, clearResult }}>
      {children}
    </ValidationResultContext.Provider>
  );
}

export function useValidationResult() {
  return useContext(ValidationResultContext);
}
