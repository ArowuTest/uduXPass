import { describe, expect, it } from 'vitest';

import { SERIAL_RE } from './offlineValidation';

describe('offline ticket serial recognition', () => {
  it.each([
    'TIX-ABC123-XYZ789',
    'tix-abc123-xyz789',
    'UDUX-ABC123-XYZ789',
    'udux-abc123-xyz789',
    'TIX-ABC123-ABCDEF00000040008000000000000001',
    'tix-abc123-abcdef00000040008000000000000001',
  ])('accepts supported serial %s', (serial) => {
    expect(SERIAL_RE.test(serial)).toBe(true);
  });

  it.each([
    'TIX-ABC12-XYZ789',
    'TIX-ABC123-XYZ78',
    'PASS-ABC123-XYZ789',
    'TIX_ABC123_XYZ789',
    'TIX-ABC123-XYZ789-extra',
    'UDUX-ABC123-ABCDEF00000040008000000000000001',
    'TIX-ABC123-ABCDEF0000004000800000000000000',
    'TIX-ABC123-ABCDEF000000400080000000000000011',
    'javascript:alert(1)',
  ])('rejects malformed serial %s', (serial) => {
    expect(SERIAL_RE.test(serial)).toBe(false);
  });
});
