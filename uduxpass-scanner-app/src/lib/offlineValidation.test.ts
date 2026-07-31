import { describe, expect, it } from 'vitest';

import { SERIAL_RE } from './offlineValidation';

describe('offline ticket serial recognition', () => {
  it.each([
    'TIX-ABC123-XYZ789',
    'tix-abc123-xyz789',
    'UDUX-ABC123-XYZ789',
    'udux-abc123-xyz789',
  ])('accepts supported serial %s', (serial) => {
    expect(SERIAL_RE.test(serial)).toBe(true);
  });

  it.each([
    'TIX-ABC12-XYZ789',
    'TIX-ABC123-XYZ78',
    'PASS-ABC123-XYZ789',
    'TIX_ABC123_XYZ789',
    'TIX-ABC123-XYZ789-extra',
    'javascript:alert(1)',
  ])('rejects malformed serial %s', (serial) => {
    expect(SERIAL_RE.test(serial)).toBe(false);
  });
});
